// Ingestion service: raw event persistence, normalization, duplicate
// suppression and alert queries. All input is untrusted; the raw payload is
// always preserved for forensics before anything else happens.
package alerts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type Service struct {
	store       Store
	dedupWindow time.Duration
}

func NewService(store Store, dedupWindow time.Duration) *Service {
	return &Service{store: store, dedupWindow: dedupWindow}
}

// ---- DTOs (JSON shapes match the frontend contracts 1:1) ----

type IndicatorDTO struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Value      string `json:"value"`
	Confidence int    `json:"confidence"`
	TLP        string `json:"tlp"`
}

type EvidenceDTO struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Size       string `json:"size"`
	CapturedAt string `json:"capturedAt"`
	Preview    string `json:"preview,omitempty"`
}

type AlertDTO struct {
	ID           string    `json:"id"`
	DedupKey     string    `json:"dedupKey"`
	Title        string    `json:"title"`
	Description  string    `json:"description"`
	Severity     string    `json:"severity"`
	Confidence   int       `json:"confidence"`
	Category     string    `json:"category"`
	SourceType   string    `json:"sourceType"`
	Source       string    `json:"source"`
	SourceRef    string    `json:"sourceRef"`
	ReceivedAt   time.Time `json:"receivedAt"`
	SourceTS     *time.Time `json:"sourceTs"`
	Asset        AssetDTO  `json:"asset"`
	CorrelationID *string  `json:"correlationId"`
	Status       string    `json:"status"`
	Assignee     string    `json:"assignee"`
	AssigneeID   *string   `json:"assigneeId"`
	Labels       []string  `json:"labels"`
	DuplicateCount int     `json:"duplicateCount"`
	Indicators   []IndicatorDTO `json:"indicators"`
}

type AssetDTO struct {
	Hostname string `json:"hostname,omitempty"`
	IP       string `json:"ip,omitempty"`
	OS       string `json:"os,omitempty"`
	Owner    string `json:"owner,omitempty"`
}

type AlertDetail struct {
	AlertDTO
	Evidence []EvidenceDTO `json:"evidence"`
	RawEvent *string       `json:"rawEvent"`
}

type IngestResult struct {
	Alert      AlertDTO
	Deduped    bool
	RawEventID uuid.UUID
}

var ErrPayloadTooLarge = errors.New("payload too large")

// Ingest normalizes and stores an event, applying duplicate suppression.
func (s *Service) Ingest(ctx context.Context, sourceID *uuid.UUID, sourceName, sourceType, remoteAddr string, signatureValid bool, payload []byte) (IngestResult, error) {
	if len(payload) > 1<<20 {
		return IngestResult{}, ErrPayloadTooLarge
	}
	var raw map[string]any
	if err := json.Unmarshal(payload, &raw); err != nil {
		return IngestResult{}, fmt.Errorf("invalid JSON: %w", err)
	}

	// Always persist the raw event first (forensics before triage).
	rawID, err := s.store.InsertRawEvent(ctx, sourceID, sourceType, remoteAddr, signatureValid, payload)
	if err != nil {
		return IngestResult{}, fmt.Errorf("store raw event: %w", err)
	}

	return s.insertAlert(ctx, sourceID, sourceName, sourceType, remoteAddr, rawID, raw)
}

// maxEnvelopeItems bounds a single wrapped webhook batch.
const maxEnvelopeItems = 100

// IngestEnvelope accepts either a flat event or a wrapped batch shaped
// {"kind": "...", "at": "...", "data": {...} | [...]}. Sources such as the
// Aegis EDR push detections as arrays; every element becomes its own alert.
// The raw envelope is persisted once (forensics) and all alerts produced from
// it link back to that raw event.
func (s *Service) IngestEnvelope(ctx context.Context, sourceID *uuid.UUID, sourceName, remoteAddr string, signatureValid bool, payload []byte) ([]IngestResult, error) {
	if len(payload) > 1<<20 {
		return nil, ErrPayloadTooLarge
	}
	var raw map[string]any
	if err := json.Unmarshal(payload, &raw); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}

	data, wrapped := raw["data"]
	if !wrapped {
		data = raw // flat event: a single alert sharing the raw event
	}

	rawID, err := s.store.InsertRawWebhookEvent(ctx, sourceID, remoteAddr, signatureValid, payload)
	if err != nil {
		return nil, fmt.Errorf("store raw event: %w", err)
	}

	var out []IngestResult
	switch items := data.(type) {
	case map[string]any:
		res, err := s.insertAlert(ctx, sourceID, sourceName, "webhook", remoteAddr, rawID, items)
		if err != nil {
			return nil, err
		}
		out = append(out, res)
	case []any:
		if len(items) > maxEnvelopeItems {
			items = items[:maxEnvelopeItems]
		}
		for _, it := range items {
			m, ok := it.(map[string]any)
			if !ok {
				continue // non-object entries are ignored, not fatal
			}
			res, err := s.insertAlert(ctx, sourceID, sourceName, "webhook", remoteAddr, rawID, m)
			if err != nil {
				return out, err
			}
			out = append(out, res)
		}
	default:
		return nil, fmt.Errorf("unsupported data field")
	}
	if out == nil {
		out = []IngestResult{}
	}
	return out, nil
}

// insertAlert runs normalization, duplicate suppression and persistence for a
// single event map. rawID links the alert to its preserved raw payload.
func (s *Service) insertAlert(ctx context.Context, sourceID *uuid.UUID, sourceName, sourceType, remoteAddr string, rawID uuid.UUID, raw map[string]any) (IngestResult, error) {
	n := Normalize(raw)

	dedupKey := computeDedupKey(sourceType, sourceName, n.SourceRef, n.AssetHostname, n.Category, n.Title)

	// Duplicate suppression: same key inside the window is absorbed.
	absorbedID, absorbed, err := s.store.AbsorbDuplicate(ctx, dedupKey, s.dedupWindow.Seconds())
	if err != nil {
		return IngestResult{}, err
	}
	if absorbed {
		dto, err := s.Get(ctx, *absorbedID)
		if err != nil {
			return IngestResult{}, err
		}
		return IngestResult{Alert: *dto, Deduped: true, RawEventID: rawID}, nil
	}

	var srcTS any
	if n.SourceTS != nil {
		srcTS = *n.SourceTS
	}
	var correlation any // nil for now; correlation service arrives in Phase 5
	id, err := s.store.InsertAlert(ctx, InsertAlertParams{
		DedupKey:      dedupKey,
		Title:         n.Title,
		Description:   n.Description,
		Severity:      n.Severity,
		Confidence:    n.Confidence,
		Category:      n.Category,
		SourceType:    sourceType,
		SourceName:    sourceName,
		SourceRef:     n.SourceRef,
		SourceTS:      srcTS,
		AssetHostname: nullStr(n.AssetHostname),
		AssetIP:       nullStr(n.AssetIP),
		AssetOS:       nullStr(n.AssetOS),
		AssetOwner:    nullStr(n.AssetOwner),
		Labels:        n.Labels,
		RawEventID:    rawID,
		Correlation:   correlation,
		Indicators:    n.Indicators,
	})
	if err != nil {
		return IngestResult{}, fmt.Errorf("insert alert: %w", err)
	}

	dto, err := s.Get(ctx, id)
	if err != nil {
		return IngestResult{}, err
	}
	return IngestResult{Alert: *dto, Deduped: false, RawEventID: rawID}, nil
}

func computeDedupKey(parts ...string) string {
	h := sha256.Sum256([]byte(join(parts)))
	return "dk:" + hex.EncodeToString(h[:16])
}

func join(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += "|"
		}
		out += p
	}
	return out
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ---- queries ----

type ListFilter struct {
	Severity *string
	Status   *string
	Source   *string
	Q        string
	Limit    int
	Offset   int
}

func (s *Service) List(ctx context.Context, f ListFilter) ([]AlertDTO, int, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	out, total, err := s.store.ListAlerts(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	if len(out) == 0 {
		total, err = s.store.CountAlerts(ctx, f)
		if err != nil {
			return nil, 0, err
		}
	}
	return out, total, nil
}

// Get returns the full alert with indicators and evidence.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*AlertDTO, error) {
	dto, err := s.store.GetAlert(ctx, id)
	if err != nil {
		return nil, err
	}

	inds, err := s.store.ListIndicators(ctx, id)
	if err != nil {
		return nil, err
	}
	dto.Indicators = append(dto.Indicators, inds...)
	return dto, nil
}

var ErrNotFound = errors.New("not found")

// GetDetail returns the alert plus evidence (raw payload) for the drawer.
func (s *Service) GetDetail(ctx context.Context, id uuid.UUID) (*AlertDetail, error) {
	dto, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	detail := &AlertDetail{AlertDTO: *dto, Evidence: []EvidenceDTO{}}

	rawID, payload, receivedAt, err := s.store.GetRawEvent(ctx, id)
	if err == nil {
		size := len(payload)
		preview := string(payload)
		if size > 4096 {
			preview = preview[:4096] + "…"
		}
		detail.Evidence = append(detail.Evidence, EvidenceDTO{
			ID: rawID.String(), Kind: "raw", Name: "raw_event.json",
			Size: humanSize(size), CapturedAt: receivedAt.Format(time.RFC3339), Preview: preview,
		})
		pe := string(payload)
		if len(pe) > 0 {
			detail.RawEvent = &pe
		}
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	return detail, nil
}

func humanSize(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// Assign sets the assignee and moves new alerts to "assigned".
func (s *Service) Assign(ctx context.Context, id uuid.UUID, assigneeID *uuid.UUID) (string, error) {
	return s.store.Assign(ctx, id, assigneeID)
}

// SetStatus updates lifecycle status.
func (s *Service) SetStatus(ctx context.Context, id uuid.UUID, status string) error {
	n, err := s.store.SetStatus(ctx, id, status)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Correlate finds a recent alert sharing any indicator, links both to a
// shared correlation ID, and attaches the new alert to any open incident
// already investigating that alert. Returns what happened.
func (s *Service) Correlate(ctx context.Context, alertID uuid.UUID) (map[string]any, error) {
	// Most recent alert (7d) sharing at least one indicator value. As before,
	// any lookup failure means "nothing to do" - never fatal.
	relatedID, err := s.store.FindRecentRelated(ctx, alertID)
	if err != nil {
		// No correlation found - nothing to do.
		return map[string]any{"correlated": false, "reason": "no shared indicators within 7 days"}, nil
	}

	// Shared correlation ID: adopt the related alert's, or mint one.
	correlation, err := s.store.GetCorrelationID(ctx, relatedID)
	if err != nil || correlation == nil || *correlation == "" {
		cor := "cor-" + uuid.NewSHA1(uuid.NameSpaceOID, []byte(relatedID.String())).String()[:8]
		correlation = &cor
	}
	_ = s.store.SetCorrelationIfNull(ctx, alertID, *correlation, relatedID)
	_ = s.store.SetCorrelation(ctx, alertID, *correlation)

	// Open incident already linked to the related alert?
	incidentID, incidentRef, err := s.store.FindOpenIncident(ctx, relatedID)

	result := map[string]any{
		"correlated":    true,
		"relatedAlert":  relatedID.String(),
		"correlationId": *correlation,
	}
	if err == nil {
		_ = s.store.LinkIncidentAlert(ctx, incidentID, alertID)
		_ = s.store.AddIncidentTimeline(ctx, incidentID, "Alert "+alertID.String()+" auto-correlated via shared indicator and linked to this case.")
		_ = s.store.TouchIncident(ctx, incidentID)
		result["incident"] = incidentRef
	}
	return result, nil
}
