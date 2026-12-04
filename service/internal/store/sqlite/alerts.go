package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"soar/backend/alerts"
)

// AlertStore implements alerts.Store on SQLite.
type AlertStore struct {
	db *sql.DB
}

var _ alerts.Store = (*AlertStore)(nil)

func NewAlertStore(db *sql.DB) *AlertStore { return &AlertStore{db: db} }

// InsertRawEvent persists one raw payload for forensics before triage.
func (s *AlertStore) InsertRawEvent(ctx context.Context, sourceID *uuid.UUID, sourceType, remoteAddr string, signatureValid bool, payload []byte) (uuid.UUID, error) {
	return s.insertRawEvent(ctx, sourceID, sourceType, remoteAddr, signatureValid, payload)
}

// InsertRawWebhookEvent is the envelope variant; source_type is 'webhook'.
func (s *AlertStore) InsertRawWebhookEvent(ctx context.Context, sourceID *uuid.UUID, remoteAddr string, signatureValid bool, payload []byte) (uuid.UUID, error) {
	return s.insertRawEvent(ctx, sourceID, "webhook", remoteAddr, signatureValid, payload)
}

func (s *AlertStore) insertRawEvent(ctx context.Context, sourceID *uuid.UUID, sourceType, remoteAddr string, signatureValid bool, payload []byte) (uuid.UUID, error) {
	id := uuidNew()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO raw_events (id, source_id, source_type, remote_addr, signature_valid, payload, received_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, sourceID, sourceType, remoteAddr, boolInt(signatureValid), string(payload), nowTS())
	if err != nil {
		return uuid.Nil, err
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, err
	}
	return parsed, nil
}

// AbsorbDuplicate bumps duplicate_count on the newest in-window alert sharing
// the key and returns its ID. On a miss nothing was modified and ok=false.
func (s *AlertStore) AbsorbDuplicate(ctx context.Context, dedupKey string, windowSecs float64) (*uuid.UUID, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()

	// now() - make_interval(secs => $2) -> Go-computed cutoff (fixed-width
	// UTC text keeps the comparison chronological).
	cutoff := fmtTS(time.Now().UTC().Add(-time.Duration(windowSecs * float64(time.Second))))

	res, err := tx.ExecContext(ctx, `
		UPDATE alerts SET duplicate_count = duplicate_count + 1, updated_at = ?
		WHERE id = (
			SELECT id FROM alerts
			WHERE dedup_key = ? AND received_at > ?
			ORDER BY received_at DESC
			LIMIT 1
		)`, nowTS(), dedupKey, cutoff)
	if err != nil {
		return nil, false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		// No in-window duplicate: committing the empty tx is a no-op.
		if err := tx.Commit(); err != nil {
			return nil, false, err
		}
		return nil, false, nil
	}
	var existingID string
	if err := tx.QueryRowContext(ctx, `
		SELECT id FROM alerts WHERE dedup_key = ? ORDER BY received_at DESC LIMIT 1`,
		dedupKey).Scan(&existingID); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	parsed, err := uuid.Parse(existingID)
	if err != nil {
		return nil, false, err
	}
	return &parsed, true, nil
}

// InsertAlert persists one alert plus its indicators in a single transaction.
func (s *AlertStore) InsertAlert(ctx context.Context, p alerts.InsertAlertParams) (uuid.UUID, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = tx.Rollback() }()

	id := uuidNew()
	labels, err := json.Marshal(p.Labels)
	if err != nil {
		return uuid.Nil, fmt.Errorf("sqlite/alerts: labels: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO alerts (id, dedup_key, title, description, severity, confidence, category,
			source_type, source_name, source_ref, source_ts, asset_hostname, asset_ip, asset_os,
			asset_owner, labels, raw_event_id, correlation_id, received_at, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?, ?,?,?,?,?,?,?, ?,?,?,?,?,?,?)`,
		id, p.DedupKey, p.Title, p.Description, p.Severity, p.Confidence, p.Category,
		p.SourceType, p.SourceName, p.SourceRef, sqliteAny(p.SourceTS), sqliteAny(p.AssetHostname),
		sqliteAny(p.AssetIP), sqliteAny(p.AssetOS), sqliteAny(p.AssetOwner), string(labels), p.RawEventID.String(),
		sqliteAny(p.Correlation), nowTS(), nowTS(), nowTS()); err != nil {
		return uuid.Nil, err
	}

	for _, ind := range p.Indicators {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO alert_indicators (id, alert_id, type, value, confidence, tlp)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (alert_id, type, value) DO NOTHING`,
			uuidNew(), id, ind.Type, ind.Value, ind.Confidence, ind.TLP); err != nil {
			return uuid.Nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return uuid.Nil, err
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, err
	}
	return parsed, nil
}

// sqliteAny adapts the driver-agnostic any values the service passes
// (*time.Time / string / nil) to SQLite column values.
func sqliteAny(v any) any {
	switch t := v.(type) {
	case nil:
		return nil
	case *time.Time:
		return nullTS(t)
	case time.Time:
		return fmtTS(t)
	default:
		return v
	}
}

const alertSelectCols = `
	SELECT a.id, a.dedup_key, a.title, a.description, a.severity, a.confidence, a.category,
		a.source_type, a.source_name, a.source_ref, a.received_at, a.source_ts,
		COALESCE(a.asset_hostname,''), COALESCE(a.asset_ip,''), COALESCE(a.asset_os,''), COALESCE(a.asset_owner,''),
		a.correlation_id, a.status, COALESCE(u.name, 'unassigned'), a.assignee_id, a.labels, a.duplicate_count
	FROM alerts a LEFT JOIN users u ON u.id = a.assignee_id`

// scanAlert parses one alert row and finalizes the DTO (shared by
// ListAlerts and GetAlert).
func scanAlert(scan func(dest ...any) error) (*alerts.AlertDTO, error) {
	var (
		a             alerts.AlertDTO
		id            string
		hostname, ip  string
		osName, owner string
		assigneeID    sql.NullString
		labelsJSON    string
		receivedAt    string
		srcTS         sql.NullString
		correlation   sql.NullString
	)
	if err := scan(&id, &a.DedupKey, &a.Title, &a.Description, &a.Severity, &a.Confidence,
		&a.Category, &a.SourceType, &a.Source, &a.SourceRef, &receivedAt, &srcTS,
		&hostname, &ip, &osName, &owner,
		&correlation, &a.Status, &a.Assignee, &assigneeID, &labelsJSON, &a.DuplicateCount); err != nil {
		return nil, err
	}
	var err error
	if a.ID, err = idString(id); err != nil {
		return nil, err
	}
	if a.ReceivedAt, err = parseTS(receivedAt); err != nil {
		return nil, err
	}
	if a.SourceTS, err = parseNullTS(srcTS); err != nil {
		return nil, err
	}
	if correlation.Valid && correlation.String != "" {
		a.CorrelationID = &correlation.String
	}
	var assignee *uuid.UUID
	if assigneeID.Valid && assigneeID.String != "" {
		if assignee, err = uuidPtr(assigneeID.String); err != nil {
			return nil, err
		}
	}
	var labels []string
	if err := json.Unmarshal([]byte(labelsJSON), &labels); err != nil {
		labels = []string{}
	}
	alerts.FinalizeAlert(&a, assignee, hostname, ip, osName, owner, a.SourceTS, labels)
	return &a, nil
}

func idString(s string) (string, error) {
	if _, err := uuid.Parse(s); err != nil {
		return "", fmt.Errorf("sqlite/alerts: bad uuid %q: %w", s, err)
	}
	return s, nil
}

// ListAlerts returns newest-first alerts matching the filter plus total count.
func (s *AlertStore) ListAlerts(ctx context.Context, f alerts.ListFilter) ([]alerts.AlertDTO, int, error) {
	where := ` WHERE (?1 IS NULL OR a.severity = ?1)
		  AND (?2 IS NULL OR a.status = ?2)
		  AND (?3 IS NULL OR a.source_name = ?3)
		  AND (?4 = '' OR a.title LIKE '%'||?4||'%' OR a.description LIKE '%'||?4||'%'
		       OR a.asset_hostname LIKE '%'||?4||'%'
		       OR EXISTS (SELECT 1 FROM alert_indicators ai WHERE ai.alert_id = a.id AND ai.value LIKE '%'||?4||'%'))`
	args := []any{f.Severity, f.Status, f.Source, f.Q}

	rows, err := s.db.QueryContext(ctx, alertSelectCols+where+
		` ORDER BY a.received_at DESC LIMIT ?5 OFFSET ?6`,
		args[0], args[1], args[2], args[3], f.Limit, f.Offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []alerts.AlertDTO
	for rows.Next() {
		dto, err := scanAlert(rows.Scan)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *dto)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	// count(*) OVER() -> separate COUNT query (same WHERE incl. the
	// indicator EXISTS, matching the pgx ListAlerts total semantics).
	total := 0
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM alerts a`+where,
		args[0], args[1], args[2], args[3]).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// CountAlerts is the total-only variant (no indicator EXISTS clause, as before).
func (s *AlertStore) CountAlerts(ctx context.Context, f alerts.ListFilter) (int, error) {
	var total int
	err := s.db.QueryRowContext(ctx, `
		SELECT count(*) FROM alerts a
		WHERE (?1 IS NULL OR a.severity = ?1)
		  AND (?2 IS NULL OR a.status = ?2)
		  AND (?3 IS NULL OR a.source_name = ?3)
		  AND (?4 = '' OR a.title LIKE '%'||?4||'%' OR a.description LIKE '%'||?4||'%' OR a.asset_hostname LIKE '%'||?4||'%')`,
		f.Severity, f.Status, f.Source, f.Q).Scan(&total)
	return total, err
}

// GetAlert fetches one alert row; alerts.ErrNotFound when missing.
func (s *AlertStore) GetAlert(ctx context.Context, id uuid.UUID) (*alerts.AlertDTO, error) {
	row := s.db.QueryRowContext(ctx, alertSelectCols+` WHERE a.id = ?`, id.String())
	dto, err := scanAlert(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, alerts.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return dto, nil
}

// ListIndicators returns an alert's indicators, strongest confidence first.
func (s *AlertStore) ListIndicators(ctx context.Context, alertID uuid.UUID) ([]alerts.IndicatorDTO, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, type, value, confidence, tlp
		FROM alert_indicators WHERE alert_id = ? ORDER BY confidence DESC`, alertID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []alerts.IndicatorDTO
	for rows.Next() {
		var ind alerts.IndicatorDTO
		if err := rows.Scan(&ind.ID, &ind.Type, &ind.Value, &ind.Confidence, &ind.TLP); err != nil {
			return nil, err
		}
		out = append(out, ind)
	}
	return out, rows.Err()
}

// GetRawEvent returns the raw payload an alert was raised from.
func (s *AlertStore) GetRawEvent(ctx context.Context, alertID uuid.UUID) (*uuid.UUID, []byte, time.Time, error) {
	var rawID sql.NullString
	var payload []byte
	var receivedAt string
	err := s.db.QueryRowContext(ctx, `
		SELECT re.id, re.payload, re.received_at
		FROM alerts a JOIN raw_events re ON re.id = a.raw_event_id
		WHERE a.id = ?`, alertID.String()).Scan(&rawID, &payload, &receivedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, time.Time{}, alerts.ErrNotFound
	}
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	var raw *uuid.UUID
	if rawID.Valid && rawID.String != "" {
		if raw, err = uuidPtr(rawID.String); err != nil {
			return nil, nil, time.Time{}, err
		}
	}
	ts, err := parseTS(receivedAt)
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	return raw, payload, ts, nil
}

func uuidPtr(s string) (*uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// Assign sets the assignee and returns the assignee's display name. The pgx
// UPDATE...FROM join becomes an EXISTS-guarded UPDATE + name lookup in one
// transaction (ErrNotFound when the alert or user is missing — same as the
// join producing no rows).
func (s *AlertStore) Assign(ctx context.Context, id uuid.UUID, assigneeID *uuid.UUID) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE alerts SET assignee_id = ?,
			status = CASE WHEN status = 'new' THEN 'assigned' ELSE status END,
			updated_at = ?
		WHERE id = ? AND EXISTS (SELECT 1 FROM users u WHERE u.id = ?)`,
		assigneeID, nowTS(), id.String(), assigneeID)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", alerts.ErrNotFound
	}
	var assignee string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM users WHERE id = ?`, assigneeID).Scan(&assignee); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return assignee, nil
}

// SetStatus updates lifecycle status and returns rows affected.
func (s *AlertStore) SetStatus(ctx context.Context, id uuid.UUID, status string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE alerts SET status = ?, updated_at = ? WHERE id = ?`, status, nowTS(), id.String())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// FindRecentRelated returns the newest alert (7d) sharing at least one
// indicator value with alertID.
func (s *AlertStore) FindRecentRelated(ctx context.Context, alertID uuid.UUID) (uuid.UUID, error) {
	cutoff := fmtTS(time.Now().UTC().Add(-7 * 24 * time.Hour))
	var relatedID string
	err := s.db.QueryRowContext(ctx, `
		SELECT a.id FROM alerts a
		JOIN alert_indicators i2 ON i2.alert_id = a.id
		JOIN alert_indicators i1 ON i1.value = i2.value AND i1.type = i2.type
		WHERE i1.alert_id = ? AND a.id <> ? AND a.received_at > ?
		ORDER BY a.received_at DESC LIMIT 1`, alertID.String(), alertID.String(), cutoff).Scan(&relatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, alerts.ErrNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.Parse(relatedID)
}

// GetCorrelationID returns an alert's correlation ID.
func (s *AlertStore) GetCorrelationID(ctx context.Context, id uuid.UUID) (*string, error) {
	var correlation sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT correlation_id FROM alerts WHERE id = ?`, id.String()).Scan(&correlation)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, alerts.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !correlation.Valid || correlation.String == "" {
		return nil, nil
	}
	return &correlation.String, nil
}

// SetCorrelationIfNull stamps correlation on both alerts, leaving any
// existing value untouched.
func (s *AlertStore) SetCorrelationIfNull(ctx context.Context, alertID uuid.UUID, correlation string, relatedID uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE alerts SET correlation_id = ? WHERE id IN (?, ?) AND correlation_id IS NULL`,
		correlation, alertID.String(), relatedID.String())
	return err
}

// SetCorrelation force-stamps correlation on one alert.
func (s *AlertStore) SetCorrelation(ctx context.Context, id uuid.UUID, correlation string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE alerts SET correlation_id = ? WHERE id = ?`, correlation, id.String())
	return err
}

// FindOpenIncident returns the newest non-closed incident linked to an alert.
func (s *AlertStore) FindOpenIncident(ctx context.Context, alertID uuid.UUID) (uuid.UUID, string, error) {
	var incidentID, incidentRef string
	err := s.db.QueryRowContext(ctx, `
		SELECT i.id, i.ref FROM incident_alerts ia
		JOIN incidents i ON i.id = ia.incident_id AND i.status <> 'closed'
		WHERE ia.alert_id = ?
		ORDER BY ia.linked_at DESC LIMIT 1`, alertID.String()).Scan(&incidentID, &incidentRef)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, "", alerts.ErrNotFound
	}
	if err != nil {
		return uuid.Nil, "", err
	}
	parsed, err := uuid.Parse(incidentID)
	if err != nil {
		return uuid.Nil, "", err
	}
	return parsed, incidentRef, nil
}

// LinkIncidentAlert attaches an alert to an incident (idempotent).
func (s *AlertStore) LinkIncidentAlert(ctx context.Context, incidentID, alertID uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, `
			INSERT INTO incident_alerts (incident_id, alert_id) VALUES (?, ?)
			ON CONFLICT DO NOTHING`, incidentID.String(), alertID.String())
	return err
}

// AddIncidentTimeline appends an auto-generated timeline entry.
func (s *AlertStore) AddIncidentTimeline(ctx context.Context, incidentID uuid.UUID, text string) error {
	_, err := s.db.ExecContext(ctx, `
			INSERT INTO incident_timeline (id, incident_id, kind, text, ts)
			VALUES (?, ?, 'auto', ?, ?)`,
		uuidNew(), incidentID.String(), text, nowTS())
	return err
}

// TouchIncident bumps an incident's updated_at.
func (s *AlertStore) TouchIncident(ctx context.Context, incidentID uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, `UPDATE incidents SET updated_at = ? WHERE id = ?`, nowTS(), incidentID.String())
	return err
}
