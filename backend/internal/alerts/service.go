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
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	pool        *pgxpool.Pool
	dedupWindow time.Duration
}

func NewService(pool *pgxpool.Pool, dedupWindow time.Duration) *Service {
	return &Service{pool: pool, dedupWindow: dedupWindow}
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
	var rawID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO raw_events (source_id, source_type, remote_addr, signature_valid, payload)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id`,
		sourceID, sourceType, remoteAddr, signatureValid, payload).Scan(&rawID)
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

	var rawID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO raw_events (source_id, source_type, remote_addr, signature_valid, payload)
		VALUES ($1, 'webhook', $2, $3, $4)
		RETURNING id`,
		sourceID, remoteAddr, signatureValid, payload).Scan(&rawID)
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

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return IngestResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Duplicate suppression: same key inside the window is absorbed.
	var existingID uuid.UUID
	var existingDeduped bool
	err = tx.QueryRow(ctx, `
		UPDATE alerts SET duplicate_count = duplicate_count + 1, updated_at = now()
		WHERE id = (
			SELECT id FROM alerts
			WHERE dedup_key = $1 AND received_at > now() - make_interval(secs => $2)
			ORDER BY received_at DESC
			LIMIT 1
		)
		RETURNING id`,
		dedupKey, s.dedupWindow.Seconds()).Scan(&existingID)
	switch {
	case err == nil:
		existingDeduped = true
	case errors.Is(err, pgx.ErrNoRows):
		existingDeduped = false
	default:
		return IngestResult{}, err
	}

	if existingDeduped {
		if err := tx.Commit(ctx); err != nil {
			return IngestResult{}, err
		}
		dto, err := s.Get(ctx, existingID)
		if err != nil {
			return IngestResult{}, err
		}
		return IngestResult{Alert: *dto, Deduped: true, RawEventID: rawID}, nil
	}

	var id uuid.UUID
	var srcTS any
	if n.SourceTS != nil {
		srcTS = *n.SourceTS
	}
	var correlation any // nil for now; correlation service arrives in Phase 5
	err = tx.QueryRow(ctx, `
		INSERT INTO alerts (dedup_key, title, description, severity, confidence, category,
			source_type, source_name, source_ref, source_ts, asset_hostname, asset_ip, asset_os,
			asset_owner, labels, raw_event_id, correlation_id, received_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17, now())
		RETURNING id`,
		dedupKey, n.Title, n.Description, n.Severity, n.Confidence, n.Category,
		sourceType, sourceName, n.SourceRef, srcTS, nullStr(n.AssetHostname), nullStr(n.AssetIP),
		nullStr(n.AssetOS), nullStr(n.AssetOwner), n.Labels, rawID, correlation).
		Scan(&id)
	if err != nil {
		return IngestResult{}, fmt.Errorf("insert alert: %w", err)
	}

	for _, ind := range n.Indicators {
		_, err = tx.Exec(ctx, `
			INSERT INTO alert_indicators (alert_id, type, value, confidence, tlp)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (alert_id, type, value) DO NOTHING`,
			id, ind.Type, ind.Value, ind.Confidence, ind.TLP)
		if err != nil {
			return IngestResult{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return IngestResult{}, err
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
	q := f.Q
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.dedup_key, a.title, a.description, a.severity, a.confidence, a.category,
			a.source_type, a.source_name, a.source_ref, a.received_at, a.source_ts,
			COALESCE(a.asset_hostname,''), COALESCE(a.asset_ip,''), COALESCE(a.asset_os,''), COALESCE(a.asset_owner,''),
			a.correlation_id, a.status, COALESCE(u.name, 'unassigned'), a.assignee_id, a.labels, a.duplicate_count,
			count(*) OVER()
		FROM alerts a
		LEFT JOIN users u ON u.id = a.assignee_id
		WHERE ($1::text IS NULL OR a.severity = $1)
		  AND ($2::text IS NULL OR a.status = $2)
		  AND ($3::text IS NULL OR a.source_name = $3)
		  AND ($4 = '' OR a.title ILIKE '%'||$4||'%' OR a.description ILIKE '%'||$4||'%'
		       OR a.asset_hostname ILIKE '%'||$4||'%'
		       OR EXISTS (SELECT 1 FROM alert_indicators ai WHERE ai.alert_id = a.id AND ai.value ILIKE '%'||$4||'%'))
		ORDER BY a.received_at DESC
		LIMIT $5 OFFSET $6`,
		f.Severity, f.Status, f.Source, q, f.Limit, f.Offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []AlertDTO
	total := 0
	for rows.Next() {
		dto, t, err := scanAlertWithTotal(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *dto)
		total = t
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(out) == 0 {
		total, err = s.countAlerts(ctx, f)
		if err != nil {
			return nil, 0, err
		}
	}
	return out, total, nil
}

func (s *Service) countAlerts(ctx context.Context, f ListFilter) (int, error) {
	var total int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM alerts a
		WHERE ($1::text IS NULL OR a.severity = $1)
		  AND ($2::text IS NULL OR a.status = $2)
		  AND ($3::text IS NULL OR a.source_name = $3)
		  AND ($4 = '' OR a.title ILIKE '%'||$4||'%' OR a.description ILIKE '%'||$4||'%' OR a.asset_hostname ILIKE '%'||$4||'%')`,
		f.Severity, f.Status, f.Source, f.Q).Scan(&total)
	return total, err
}

type row interface{ Scan(dest ...any) error }

func scanAlertWithTotal(r row) (*AlertDTO, int, error) {
	var (
		a             AlertDTO
		hostname, ip  string
		osName, owner string
		assigneeID    *uuid.UUID
		labels        []string
		srcTS         *time.Time
		total         int
	)
	err := r.Scan(&a.ID, &a.DedupKey, &a.Title, &a.Description, &a.Severity, &a.Confidence,
		&a.Category, &a.SourceType, &a.Source, &a.SourceRef, &a.ReceivedAt, &srcTS,
		&hostname, &ip, &osName, &owner,
		&a.CorrelationID, &a.Status, &a.Assignee, &assigneeID, &labels, &a.DuplicateCount, &total)
	if err != nil {
		return nil, 0, err
	}
	finalizeAlert(&a, assigneeID, hostname, ip, osName, owner, srcTS, labels)
	return &a, total, nil
}

func scanAlert(r row) (*AlertDTO, error) {
	var (
		a             AlertDTO
		hostname, ip  string
		osName, owner string
		assigneeID    *uuid.UUID
		labels        []string
		srcTS         *time.Time
	)
	err := r.Scan(&a.ID, &a.DedupKey, &a.Title, &a.Description, &a.Severity, &a.Confidence,
		&a.Category, &a.SourceType, &a.Source, &a.SourceRef, &a.ReceivedAt, &srcTS,
		&hostname, &ip, &osName, &owner,
		&a.CorrelationID, &a.Status, &a.Assignee, &assigneeID, &labels, &a.DuplicateCount)
	if err != nil {
		return nil, err
	}
	finalizeAlert(&a, assigneeID, hostname, ip, osName, owner, srcTS, labels)
	return &a, nil
}

func finalizeAlert(a *AlertDTO, assigneeID *uuid.UUID, hostname, ip, osName, owner string, srcTS *time.Time, labels []string) {
	if assigneeID != nil {
		s := assigneeID.String()
		a.AssigneeID = &s
	}
	a.Asset = AssetDTO{Hostname: hostname, IP: ip, OS: osName, Owner: owner}
	a.SourceTS = srcTS
	a.Labels = labels
	a.Indicators = []IndicatorDTO{}
}

// Get returns the full alert with indicators and evidence.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*AlertDTO, error) {
	var dto *AlertDTO
	row := s.pool.QueryRow(ctx, `
		SELECT a.id, a.dedup_key, a.title, a.description, a.severity, a.confidence, a.category,
			a.source_type, a.source_name, a.source_ref, a.received_at, a.source_ts,
			COALESCE(a.asset_hostname,''), COALESCE(a.asset_ip,''), COALESCE(a.asset_os,''), COALESCE(a.asset_owner,''),
			a.correlation_id, a.status, COALESCE(u.name, 'unassigned'), a.assignee_id, a.labels, a.duplicate_count
		FROM alerts a LEFT JOIN users u ON u.id = a.assignee_id
		WHERE a.id = $1`, id)
	dto, err := scanAlert(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	irows, err := s.pool.Query(ctx, `
		SELECT id, type, value, confidence, tlp
		FROM alert_indicators WHERE alert_id = $1 ORDER BY confidence DESC`, id)
	if err != nil {
		return nil, err
	}
	defer irows.Close()
	for irows.Next() {
		var ind IndicatorDTO
		if err := irows.Scan(&ind.ID, &ind.Type, &ind.Value, &ind.Confidence, &ind.TLP); err != nil {
			return nil, err
		}
		dto.Indicators = append(dto.Indicators, ind)
	}
	if err := irows.Err(); err != nil {
		return nil, err
	}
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

	var rawID *uuid.UUID
	var payload []byte
	var receivedAt time.Time
	err = s.pool.QueryRow(ctx, `
		SELECT re.id, re.payload, re.received_at
		FROM alerts a JOIN raw_events re ON re.id = a.raw_event_id
		WHERE a.id = $1`, id).Scan(&rawID, &payload, &receivedAt)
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
	} else if !errors.Is(err, pgx.ErrNoRows) {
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
	var assignee string
	err := s.pool.QueryRow(ctx, `
		UPDATE alerts a SET assignee_id = $2,
			status = CASE WHEN a.status = 'new' THEN 'assigned' ELSE a.status END,
			updated_at = now()
		FROM users u
		WHERE a.id = $1 AND u.id = $2
		RETURNING u.name`, id, assigneeID).Scan(&assignee)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return assignee, err
}

// SetStatus updates lifecycle status.
func (s *Service) SetStatus(ctx context.Context, id uuid.UUID, status string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE alerts SET status = $2, updated_at = now() WHERE id = $1`, id, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Correlate finds a recent alert sharing any indicator, links both to a
// shared correlation ID, and attaches the new alert to any open incident
// already investigating that alert. Returns what happened.
func (s *Service) Correlate(ctx context.Context, alertID uuid.UUID) (map[string]any, error) {
	// Most recent alert (7d) sharing at least one indicator value.
	var relatedID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		SELECT a.id FROM alerts a
		JOIN alert_indicators i2 ON i2.alert_id = a.id
		JOIN alert_indicators i1 ON i1.value = i2.value AND i1.type = i2.type
		WHERE i1.alert_id = $1 AND a.id <> $1 AND a.received_at > now() - interval '7 days'
		ORDER BY a.received_at DESC LIMIT 1`, alertID).Scan(&relatedID)
	if err != nil {
		// No correlation found - nothing to do.
		return map[string]any{"correlated": false, "reason": "no shared indicators within 7 days"}, nil
	}

	// Shared correlation ID: adopt the related alert's, or mint one.
	var correlation *string
	err = s.pool.QueryRow(ctx, `SELECT correlation_id FROM alerts WHERE id = $1`, relatedID).Scan(&correlation)
	if err != nil || correlation == nil || *correlation == "" {
		cor := "cor-" + uuid.NewSHA1(uuid.NameSpaceOID, []byte(relatedID.String())).String()[:8]
		correlation = &cor
	}
	_, _ = s.pool.Exec(ctx, `
		UPDATE alerts SET correlation_id = $2 WHERE id IN ($1, $3) AND correlation_id IS NULL`,
		alertID, *correlation, relatedID)
	_, _ = s.pool.Exec(ctx, `UPDATE alerts SET correlation_id = $2 WHERE id = $1`, alertID, *correlation)

	// Open incident already linked to the related alert?
	var incidentID uuid.UUID
	var incidentRef string
	err = s.pool.QueryRow(ctx, `
		SELECT i.id, i.ref FROM incident_alerts ia
		JOIN incidents i ON i.id = ia.incident_id AND i.status <> 'closed'
		WHERE ia.alert_id = $1
		ORDER BY ia.linked_at DESC LIMIT 1`, relatedID).Scan(&incidentID, &incidentRef)

	result := map[string]any{
		"correlated":    true,
		"relatedAlert":  relatedID.String(),
		"correlationId": *correlation,
	}
	if err == nil {
		_, _ = s.pool.Exec(ctx, `
			INSERT INTO incident_alerts (incident_id, alert_id) VALUES ($1, $2)
			ON CONFLICT DO NOTHING`, incidentID, alertID)
		_, _ = s.pool.Exec(ctx, `
			INSERT INTO incident_timeline (incident_id, kind, text)
			VALUES ($1, 'auto', $2)`,
			incidentID, "Alert "+alertID.String()+" auto-correlated via shared indicator and linked to this case.")
		_, _ = s.pool.Exec(ctx, `UPDATE incidents SET updated_at = now() WHERE id = $1`, incidentID)
		result["incident"] = incidentRef
	}
	return result, nil
}
