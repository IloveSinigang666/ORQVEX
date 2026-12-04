// Package notify: outbound notification channels. When an alert is ingested
// (non-deduped), every enabled channel whose minimum severity is met receives
// a formatted push - Discord embeds, Slack text, or generic JSON. Dispatch is
// strictly best-effort: a failing channel is logged and skipped, never
// fatal to ingestion.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Channel struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	TargetURL   string `json:"targetUrl"`
	MinSeverity string `json:"minSev"`
	Enabled     bool   `json:"enabled"`
	CreatedAt   string `json:"createdAt"`
}

type Service struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

func NewService(pool *pgxpool.Pool, log *slog.Logger) *Service {
	return &Service{pool: pool, log: log}
}

func (s *Service) List(ctx context.Context) ([]Channel, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, kind, target_url, min_severity, enabled, created_at::text
		FROM notification_channels ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Channel{}
	for rows.Next() {
		var c Channel
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind, &c.TargetURL, &c.MinSeverity, &c.Enabled, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) Create(ctx context.Context, name, kind, url, minSev string) (Channel, error) {
	if minSev == "" {
		minSev = "high"
	}
	var c Channel
	err := s.pool.QueryRow(ctx, `
		INSERT INTO notification_channels (name, kind, target_url, min_severity)
		VALUES ($1, $2, $3, $4)
		RETURNING id, name, kind, target_url, min_severity, enabled, created_at::text`,
		name, kind, url, minSev).
		Scan(&c.ID, &c.Name, &c.Kind, &c.TargetURL, &c.MinSeverity, &c.Enabled, &c.CreatedAt)
	return c, err
}

// Get fetches one channel (used by the API test-fire).
func (s *Service) Get(ctx context.Context, id string) (Channel, error) {
	var c Channel
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, kind, target_url, min_severity, enabled, created_at::text
		FROM notification_channels WHERE id = $1`, id).
		Scan(&c.ID, &c.Name, &c.Kind, &c.TargetURL, &c.MinSeverity, &c.Enabled, &c.CreatedAt)
	return c, err
}

func (s *Service) Delete(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM notification_channels WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *Service) SetEnabled(ctx context.Context, id string, enabled bool) error {
	tag, err := s.pool.Exec(ctx, `UPDATE notification_channels SET enabled = $2 WHERE id = $1`, id, enabled)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

var severityRank = map[string]int{"info": 0, "low": 1, "medium": 2, "high": 3, "critical": 4}

// Dispatch pushes an alert to every enabled channel that accepts its
// severity. Called from the async ingestion path.
func (s *Service) Dispatch(ctx context.Context, alert map[string]any) {
	title, _ := alert["title"].(string)
	sev, _ := alert["severity"].(string)
	rank, ok := severityRank[strings.ToLower(sev)]
	if !ok {
		rank = 0
	}
	channels, err := s.List(ctx)
	if err != nil {
		s.log.Error("notify dispatch: list channels", "err", err)
		return
	}
	for _, c := range channels {
		if !c.Enabled {
			continue
		}
		if rank < severityRank[strings.ToLower(c.MinSeverity)] {
			continue
		}
		if err := s.deliver(ctx, c, alert); err != nil {
			s.log.Error("notify dispatch", "channel", c.Name, "kind", c.Kind, "err", err)
		} else {
			s.log.Info("notify delivered", "channel", c.Name, "kind", c.Kind, "alert", title)
		}
	}
}

func (s *Service) deliver(ctx context.Context, c Channel, alert map[string]any) error {
	sev, _ := alert["severity"].(string)
	var payload []byte
	switch c.Kind {
	case "discord":
		embed := map[string]any{
			"title":       alertTitle(alert),
			"description": fmt.Sprintf("%v", alert["description"]),
			"timestamp":   time.Now().UTC().Format(time.RFC3339),
			"color":       discordColor(sev, alert),
			"fields": []map[string]any{
				{"name": "Severity", "value": fmt.Sprintf("%v", alert["severity"]), "inline": true},
				{"name": "Asset", "value": assetLabel(alert), "inline": true},
				{"name": "Source", "value": fmt.Sprintf("%v %v", alert["sourceType"], alert["source"]), "inline": true},
			},
		}
		b, err := json.Marshal(map[string]any{"embeds": []map[string]any{embed}})
		if err != nil {
			return err
		}
		payload = b
	case "slack":
		b, err := json.Marshal(map[string]any{"text": fmt.Sprintf("[%v] %v on %v",
			strings.ToUpper(fmt.Sprintf("%v", alert["severity"])), alertTitle(alert), assetLabel(alert))})
		if err != nil {
			return err
		}
		payload = b
	default: // generic: full alert JSON
		b, err := json.Marshal(alert)
		if err != nil {
			return err
		}
		payload = b
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.TargetURL, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

func alertTitle(alert map[string]any) string {
	t, _ := alert["title"].(string)
	if t == "" {
		return "Untitled alert"
	}
	return t
}

func assetLabel(alert map[string]any) string {
	if a, ok := alert["asset"].(map[string]any); ok {
		if h, ok := a["hostname"].(string); ok && h != "" {
			return h
		}
	}
	return "unknown"
}

func discordColor(sev string, alert map[string]any) int {
	colors := map[string]int{"critical": 0xE74C3C, "high": 0xE67E22, "medium": 0xF1C40F, "low": 0x3498DB, "info": 0x95A5A6}
	if c, ok := colors[strings.ToLower(sev)]; ok {
		return c
	}
	return 0x95A5A6
}

// Test fires a sample payload at a channel (the UI "Test" button).
func (s *Service) Test(ctx context.Context, c Channel) error {
	sample := map[string]any{
		"id": "test-" + fmt.Sprint(time.Now().UnixMilli()),
		"title":       "SOAR notification test",
		"description": "If you can read this, the channel works.",
		"severity":    "high",
		"source":      "soar",
		"sourceType":  "test",
		"asset":       map[string]any{"hostname": "test-device"},
	}
	return s.deliver(ctx, c, sample)
}
