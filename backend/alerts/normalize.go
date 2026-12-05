// Normalization: convert arbitrary (untrusted) JSON payloads into the
// standard alert schema. Incoming data is treated as hostile: only known
// keys are read, values are size-limited and type-checked, and unknown
// content is preserved only inside the raw event record.
package alerts

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const maxFieldLen = 2048

type Indicator struct {
	Type       string
	Value      string
	Confidence int
	TLP        string
}

type Normalized struct {
	Title         string
	Description   string
	Severity      string
	Confidence    int
	Category      string
	SourceRef     string
	SourceTS      *time.Time
	AssetHostname string
	AssetIP       string
	AssetOS       string
	AssetOwner    string
	Labels        []string
	Indicators    []Indicator
}

// indicator key candidates, mapped to indicator types.
var indicatorKeys = map[string]string{
	"src_ip": "ip", "source_ip": "ip", "srcip": "ip", "client_ip": "ip",
	"dst_ip": "ip", "dest_ip": "ip", "destination_ip": "ip", "remote_ip": "ip",
	"ip": "ip", "ip_address": "ip",
	"domain": "domain", "fqdn": "domain", "dns_query": "domain",
	"url": "url",
	"sha256": "hash_sha256", "sha256_hash": "hash_sha256", "file_hash": "hash_sha256",
	"sha1": "hash_sha1_placeholder", // replaced below - sha1 unsupported by enum
	"md5":  "hash_md5",
	"email": "email", "sender": "email", "sender_address": "email",
	"user": "user", "username": "user", "account_name": "user", "account": "user",
}

// Normalize extracts the standard schema from an arbitrary payload map.
func Normalize(raw map[string]any) Normalized {
	n := Normalized{
		Title:       clip(firstString(raw, "title", "summary", "rule.name", "name", "event.name"), maxFieldLen),
		Description: clip(firstString(raw, "description", "msg", "message", "rule.description"), maxFieldLen),
		Category:    mapCategory(firstString(raw, "category", "event.category", "rule.groups.0")),
		SourceRef:   clip(firstString(raw, "external_id", "source_ref", "id", "event.id", "rule.id"), 128),
		Confidence:  firstInt(raw, "confidence", "confidence_score"),
	}
	if n.Title == "" {
		n.Title = "Untitled security event"
	}
	if n.Confidence < 0 || n.Confidence > 100 {
		n.Confidence = 50
	}
	if n.Category == "" {
		n.Category = "other"
	}

	// Severity: explicit field, then criticality, then numeric rule level.
	// "sev" covers Aegis EDR detections.
	if sev := firstString(raw, "severity", "criticality", "sev"); sev != "" {
		n.Severity = normalizeSeverityWord(sev)
	}
	if n.Severity == "" {
		if lvl, ok := firstNumber(raw, "rule.level", "level"); ok {
			n.Severity = severityFromLevel(int(lvl))
		}
	}
	if n.Severity == "" {
		n.Severity = "info"
	}

	// Timestamp.
	if ts := firstString(raw, "timestamp", "@timestamp", "event_time", "time", "ts"); ts != "" {
		if t, err := parseTime(ts); err == nil {
			n.SourceTS = &t
		}
	}
	if n.SourceTS == nil {
		if f, ok := firstNumber(raw, "timestamp", "epoch", "event_time", "ts"); ok {
			t := time.Unix(int64(f), 0).UTC()
			n.SourceTS = &t
		}
	}

	// Asset.
	n.AssetHostname = clip(firstString(raw, "asset.hostname", "asset.host", "host.name", "host", "hostname", "agent.name", "computer_name"), 128)
	n.AssetIP = clip(firstString(raw, "asset.ip", "asset.ip_address", "host.ip", "dest_ip", "src_ip"), 64)
	n.AssetOS = clip(firstString(raw, "asset.os", "host.os", "os.name"), 64)
	n.AssetOwner = clip(firstString(raw, "asset.owner", "asset.business_owner", "owner"), 64)

	// Labels.
	if tags, ok := raw["tags"].([]any); ok {
		for _, t := range tags {
			if s, ok := t.(string); ok && s != "" {
				n.Labels = append(n.Labels, clip(s, 64))
			}
		}
	}
	// MITRE technique (Aegis EDR detections carry it as a flat string).
	if mitre := firstString(raw, "mitre", "mitre_id", "mitre.technique"); mitre != "" {
		n.Labels = append(n.Labels, clip(mitre, 64))
	}
	if len(n.Labels) > 20 {
		n.Labels = n.Labels[:20]
	}
	if n.Labels == nil {
		n.Labels = []string{}
	}

	// Indicators: explicit list wins; otherwise deep-scan known keys.
	if list, ok := raw["indicators"].([]any); ok {
		for _, item := range list {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			typ := strings.ToLower(firstString(m, "type"))
			val := strings.TrimSpace(firstString(m, "value", "indicator", "data"))
			if !validIndicatorType(typ) || val == "" {
				continue
			}
			conf := 50
			if f, ok := firstNumber(m, "confidence"); ok && f >= 0 && f <= 100 {
				conf = int(f)
			}
			tlp := strings.ToLower(firstString(m, "tlp"))
			if tlp != "red" && tlp != "amber" && tlp != "green" && tlp != "clear" {
				tlp = "amber"
			}
			n.Indicators = append(n.Indicators, Indicator{Type: typ, Value: clip(val, 512), Confidence: conf, TLP: tlp})
		}
	}
	if len(n.Indicators) == 0 {
		n.Indicators = scanIndicators(raw, 0)
	}
	dedupeIndicators(&n.Indicators)
	return n
}

var ipKeyConfidence = map[string]int{"src_ip": 70, "dst_ip": 70, "source_ip": 70, "dest_ip": 70}

func scanIndicators(node any, depth int) []Indicator {
	if depth > 4 {
		return nil
	}
	var out []Indicator
	switch v := node.(type) {
	case map[string]any:
		for k, val := range v {
			lk := strings.ToLower(k)
			if typ, ok := indicatorKeys[lk]; ok {
				if s, ok := val.(string); ok && strings.TrimSpace(s) != "" && typ != "hash_sha1_placeholder" {
					conf := 60
					if c, ok := ipKeyConfidence[lk]; ok {
						conf = c
					}
					out = append(out, Indicator{Type: typ, Value: clip(strings.TrimSpace(s), 512), Confidence: conf, TLP: "amber"})
				}
			}
			out = append(out, scanIndicators(val, depth+1)...)
		}
	case []any:
		for _, item := range v {
			out = append(out, scanIndicators(item, depth+1)...)
		}
	}
	return out
}

func dedupeIndicators(list *[]Indicator) {
	seen := make(map[string]bool)
	var out []Indicator
	for _, ind := range *list {
		key := ind.Type + "|" + strings.ToLower(ind.Value)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ind)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Confidence > out[j].Confidence })
	if len(out) > 32 {
		out = out[:32]
	}
	*list = out
}

func validIndicatorType(t string) bool {
	switch t {
	case "ip", "domain", "url", "hash_sha256", "hash_md5", "email", "user":
		return true
	}
	return false
}

func normalizeSeverityWord(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical", "crit", "sev1", "emerg":
		return "critical"
	case "high", "sev2", "error", "err":
		return "high"
	case "medium", "med", "sev3", "warn", "warning":
		return "medium"
	case "low", "sev4", "notice":
		return "low"
	case "info", "informational", "debug", "sev5":
		return "info"
	default:
		return ""
	}
}

// severityFromLevel maps SIEM-style numeric levels (e.g. Wazuh 3–15).
func severityFromLevel(level int) string {
	switch {
	case level >= 15:
		return "critical"
	case level >= 12:
		return "high"
	case level >= 7:
		return "medium"
	case level >= 4:
		return "low"
	default:
		return "info"
	}
}

func mapCategory(raw string) string {
	c := strings.ToLower(strings.TrimSpace(raw))
	c = strings.ReplaceAll(c, " ", "_")
	switch c {
	case "authentication", "auth_anomaly", "authentication_anomaly":
		return "auth_anomaly"
	case "intrusion", "intrusion_detection":
		return "intrusion"
	case "phishing", "email":
		return "phishing"
	case "malware":
		return "malware"
	case "policy":
		return "policy"
	case "vulnerability":
		return "vulnerability"
	}
	if c == "" {
		return ""
	}
	return c
}

// ---- safe extraction helpers (all values size/type checked) ----

func getPath(m map[string]any, path string) any {
	parts := strings.Split(path, ".")
	var cur any = m
	for _, p := range parts {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur, ok = mm[p]
		if !ok {
			return nil
		}
	}
	return cur
}

func firstString(m map[string]any, paths ...string) string {
	for _, p := range paths {
		if v := getPath(m, p); v != nil {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func firstNumber(m map[string]any, paths ...string) (float64, bool) {
	for _, p := range paths {
		if v := getPath(m, p); v != nil {
			if f, ok := v.(float64); ok {
				return f, true
			}
		}
	}
	return 0, false
}

func firstInt(m map[string]any, paths ...string) int {
	if f, ok := firstNumber(m, paths...); ok {
		return int(f)
	}
	return 0
}

func clip(s string, max int) string {
	if len(s) > max {
		return s[:max]
	}
	return s
}

func parseTime(s string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized timestamp %q", s)
}
