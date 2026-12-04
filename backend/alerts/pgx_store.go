package alerts

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgxStore is the Postgres implementation of Store.
type pgxStore struct {
	pool *pgxpool.Pool
}

// NewPGXStore returns the Postgres-backed alert store.
func NewPGXStore(pool *pgxpool.Pool) *pgxStore { return &pgxStore{pool: pool} }

var _ Store = (*pgxStore)(nil)

// InsertRawEvent persists one raw payload for forensics before triage.
func (s *pgxStore) InsertRawEvent(ctx context.Context, sourceID *uuid.UUID, sourceType, remoteAddr string, signatureValid bool, payload []byte) (uuid.UUID, error) {
	var rawID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO raw_events (source_id, source_type, remote_addr, signature_valid, payload)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id`,
		sourceID, sourceType, remoteAddr, signatureValid, payload).Scan(&rawID)
	return rawID, err
}

// InsertRawWebhookEvent is the envelope variant; source_type is 'webhook'.
func (s *pgxStore) InsertRawWebhookEvent(ctx context.Context, sourceID *uuid.UUID, remoteAddr string, signatureValid bool, payload []byte) (uuid.UUID, error) {
	var rawID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO raw_events (source_id, source_type, remote_addr, signature_valid, payload)
		VALUES ($1, 'webhook', $2, $3, $4)
		RETURNING id`,
		sourceID, remoteAddr, signatureValid, payload).Scan(&rawID)
	return rawID, err
}

// AbsorbDuplicate bumps duplicate_count on the newest in-window alert sharing
// the key and returns its ID. On a miss nothing was modified and ok=false.
func (s *pgxStore) AbsorbDuplicate(ctx context.Context, dedupKey string, windowSecs float64) (*uuid.UUID, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var existingID uuid.UUID
	err = tx.QueryRow(ctx, `
		UPDATE alerts SET duplicate_count = duplicate_count + 1, updated_at = now()
		WHERE id = (
			SELECT id FROM alerts
			WHERE dedup_key = $1 AND received_at > now() - make_interval(secs => $2)
			ORDER BY received_at DESC
			LIMIT 1
		)
		RETURNING id`,
		dedupKey, windowSecs).Scan(&existingID)
	switch {
	case err == nil:
		if err := tx.Commit(ctx); err != nil {
			return nil, false, err
		}
		return &existingID, true, nil
	case errors.Is(err, pgx.ErrNoRows):
		// No in-window duplicate: the UPDATE matched nothing, so committing
		// the empty transaction is a no-op.
		if err := tx.Commit(ctx); err != nil {
			return nil, false, err
		}
		return nil, false, nil
	default:
		return nil, false, err
	}
}

// InsertAlert persists one alert plus its indicators in a single transaction.
func (s *pgxStore) InsertAlert(ctx context.Context, p InsertAlertParams) (uuid.UUID, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO alerts (dedup_key, title, description, severity, confidence, category,
			source_type, source_name, source_ref, source_ts, asset_hostname, asset_ip, asset_os,
			asset_owner, labels, raw_event_id, correlation_id, received_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17, now())
		RETURNING id`,
		p.DedupKey, p.Title, p.Description, p.Severity, p.Confidence, p.Category,
		p.SourceType, p.SourceName, p.SourceRef, p.SourceTS, p.AssetHostname, p.AssetIP,
		p.AssetOS, p.AssetOwner, p.Labels, p.RawEventID, p.Correlation).
		Scan(&id)
	if err != nil {
		return uuid.Nil, err
	}

	for _, ind := range p.Indicators {
		if _, err := tx.Exec(ctx, `
			INSERT INTO alert_indicators (alert_id, type, value, confidence, tlp)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (alert_id, type, value) DO NOTHING`,
			id, ind.Type, ind.Value, ind.Confidence, ind.TLP); err != nil {
			return uuid.Nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// ListAlerts returns newest-first alerts matching the filter plus total count.
func (s *pgxStore) ListAlerts(ctx context.Context, f ListFilter) ([]AlertDTO, int, error) {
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
		f.Severity, f.Status, f.Source, f.Q, f.Limit, f.Offset)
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
	return out, total, nil
}

// CountAlerts is the total-only variant (no indicator EXISTS clause, as before).
func (s *pgxStore) CountAlerts(ctx context.Context, f ListFilter) (int, error) {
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

// GetAlert fetches one alert row.
func (s *pgxStore) GetAlert(ctx context.Context, id uuid.UUID) (*AlertDTO, error) {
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
	return dto, nil
}

// ListIndicators returns an alert's indicators, strongest confidence first.
func (s *pgxStore) ListIndicators(ctx context.Context, alertID uuid.UUID) ([]IndicatorDTO, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, type, value, confidence, tlp
		FROM alert_indicators WHERE alert_id = $1 ORDER BY confidence DESC`, alertID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []IndicatorDTO
	for rows.Next() {
		var ind IndicatorDTO
		if err := rows.Scan(&ind.ID, &ind.Type, &ind.Value, &ind.Confidence, &ind.TLP); err != nil {
			return nil, err
		}
		out = append(out, ind)
	}
	return out, rows.Err()
}

// GetRawEvent returns the raw payload an alert was raised from.
func (s *pgxStore) GetRawEvent(ctx context.Context, alertID uuid.UUID) (*uuid.UUID, []byte, time.Time, error) {
	var rawID *uuid.UUID
	var payload []byte
	var receivedAt time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT re.id, re.payload, re.received_at
		FROM alerts a JOIN raw_events re ON re.id = a.raw_event_id
		WHERE a.id = $1`, alertID).Scan(&rawID, &payload, &receivedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, time.Time{}, ErrNotFound
	}
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	return rawID, payload, receivedAt, nil
}

// Assign sets the assignee and returns the assignee's display name.
func (s *pgxStore) Assign(ctx context.Context, id uuid.UUID, assigneeID *uuid.UUID) (string, error) {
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

// SetStatus updates lifecycle status and returns rows affected.
func (s *pgxStore) SetStatus(ctx context.Context, id uuid.UUID, status string) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE alerts SET status = $2, updated_at = now() WHERE id = $1`, id, status)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// FindRecentRelated returns the newest alert (7d) sharing at least one
// indicator value with alertID.
func (s *pgxStore) FindRecentRelated(ctx context.Context, alertID uuid.UUID) (uuid.UUID, error) {
	var relatedID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		SELECT a.id FROM alerts a
		JOIN alert_indicators i2 ON i2.alert_id = a.id
		JOIN alert_indicators i1 ON i1.value = i2.value AND i1.type = i2.type
		WHERE i1.alert_id = $1 AND a.id <> $1 AND a.received_at > now() - interval '7 days'
		ORDER BY a.received_at DESC LIMIT 1`, alertID).Scan(&relatedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	return relatedID, err
}

// GetCorrelationID returns an alert's correlation ID.
func (s *pgxStore) GetCorrelationID(ctx context.Context, id uuid.UUID) (*string, error) {
	var correlation *string
	err := s.pool.QueryRow(ctx, `SELECT correlation_id FROM alerts WHERE id = $1`, id).Scan(&correlation)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return correlation, err
}

// SetCorrelationIfNull stamps correlation on both alerts, leaving any
// existing value untouched.
func (s *pgxStore) SetCorrelationIfNull(ctx context.Context, alertID uuid.UUID, correlation string, relatedID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE alerts SET correlation_id = $2 WHERE id IN ($1, $3) AND correlation_id IS NULL`,
		alertID, correlation, relatedID)
	return err
}

// SetCorrelation force-stamps correlation on one alert.
func (s *pgxStore) SetCorrelation(ctx context.Context, id uuid.UUID, correlation string) error {
	_, err := s.pool.Exec(ctx, `UPDATE alerts SET correlation_id = $2 WHERE id = $1`, id, correlation)
	return err
}

// FindOpenIncident returns the newest non-closed incident linked to an alert.
func (s *pgxStore) FindOpenIncident(ctx context.Context, alertID uuid.UUID) (uuid.UUID, string, error) {
	var incidentID uuid.UUID
	var incidentRef string
	err := s.pool.QueryRow(ctx, `
		SELECT i.id, i.ref FROM incident_alerts ia
		JOIN incidents i ON i.id = ia.incident_id AND i.status <> 'closed'
		WHERE ia.alert_id = $1
		ORDER BY ia.linked_at DESC LIMIT 1`, alertID).Scan(&incidentID, &incidentRef)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", ErrNotFound
	}
	return incidentID, incidentRef, err
}

// LinkIncidentAlert attaches an alert to an incident (idempotent).
func (s *pgxStore) LinkIncidentAlert(ctx context.Context, incidentID, alertID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
			INSERT INTO incident_alerts (incident_id, alert_id) VALUES ($1, $2)
			ON CONFLICT DO NOTHING`, incidentID, alertID)
	return err
}

// AddIncidentTimeline appends an auto-generated timeline entry.
func (s *pgxStore) AddIncidentTimeline(ctx context.Context, incidentID uuid.UUID, text string) error {
	_, err := s.pool.Exec(ctx, `
			INSERT INTO incident_timeline (incident_id, kind, text)
			VALUES ($1, 'auto', $2)`,
		incidentID, text)
	return err
}

// TouchIncident bumps an incident's updated_at.
func (s *pgxStore) TouchIncident(ctx context.Context, incidentID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `UPDATE incidents SET updated_at = now() WHERE id = $1`, incidentID)
	return err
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
	FinalizeAlert(&a, assigneeID, hostname, ip, osName, owner, srcTS, labels)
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
	FinalizeAlert(&a, assigneeID, hostname, ip, osName, owner, srcTS, labels)
	return &a, nil
}
