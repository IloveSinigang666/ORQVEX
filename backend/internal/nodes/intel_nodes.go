// Intel, SIEM/EDR collection and notification nodes - all backed by the
// integration framework (fixture mode by default, live mode per integration).
package nodes

import (
	"fmt"
	"strings"
)

func registerIntel(r *Registry) {
	// ---- Threat intelligence ----
	r.Register(Definition{
		Type: "intel.abuseipdb", Label: "AbuseIPDB lookup", Category: CategoryIntel,
		Desc: "IP reputation via the connector framework (rate limited, cached)", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{{Key: "ip", Label: "IP (expression)", Type: "expression", Required: true}},
		New:    func() Node { return &intelLookup{provider: "abuseipdb", action: "lookup_ip", ipParam: "ip"} },
	})
	r.Register(Definition{
		Type: "intel.virustotal", Label: "VirusTotal lookup", Category: CategoryIntel,
		Desc: "Hash / URL / domain reputation", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "indicator", Label: "Indicator (expression)", Type: "expression", Required: true},
			{Key: "type", Label: "Type", Type: "select", Options: []string{"hash_sha256", "url", "domain", "ip"}, Default: "hash_sha256"},
		},
		New: func() Node { return &intelLookup{provider: "virustotal", action: "lookup"} },
	})
	r.Register(Definition{
		Type: "intel.otx", Label: "AlienVault OTX", Category: CategoryIntel,
		Desc: "Pulse lookup", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{{Key: "indicator", Label: "Indicator (expression)", Type: "expression", Required: true}},
		New:    func() Node { return &intelLookup{provider: "otx", action: "lookup"} },
	})
	r.Register(Definition{
		Type: "intel.threatfox", Label: "ThreatFox lookup", Category: CategoryIntel,
		Desc: "IOC database search", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{{Key: "indicator", Label: "Indicator (expression)", Type: "expression", Required: true}},
		New:    func() Node { return &intelLookup{provider: "threatfox", action: "lookup"} },
	})
	r.Register(Definition{
		Type: "intel.misp", Label: "MISP lookup", Category: CategoryIntel,
		Desc: "Internal threat platform search", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{{Key: "indicator", Label: "Indicator (expression)", Type: "expression", Required: true}},
		New:    func() Node { return &intelLookup{provider: "misp", action: "lookup"} },
	})

	// ---- Data collection ----
	r.Register(Definition{
		Type: "collect.siem_search", Label: "SIEM search", Category: CategoryCollection,
		Desc: "Query the connected SIEM", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "query", Label: "Query", Type: "textarea", Required: true},
			{Key: "timerange", Label: "Time range", Type: "select", Options: []string{"1h", "24h", "7d", "30d"}, Default: "24h"},
		},
		New: func() Node { return &siemSearch{} },
	})
	r.Register(Definition{
		Type: "collect.edr_alerts", Label: "EDR asset context", Category: CategoryCollection,
		Desc: "Asset status and detections from the EDR", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{{Key: "asset", Label: "Asset (expression)", Type: "expression", Required: true}},
		New:    func() Node { return &edrAsset{} },
	})

	// ---- Notifications ----
	r.Register(Definition{
		Type: "notify.discord", Label: "Discord message", Category: CategoryNotify,
		Desc: "Post to a Discord webhook via the connector (set the webhook URL on the Discord integration)", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "title", Label: "Title", Type: "text", Default: "SOAR alert"},
			{Key: "message", Label: "Message (expression)", Type: "textarea", Required: true,
				Default: "{{ alert.severity }} - {{ alert.title }} on {{ alert.asset.hostname }}"},
		},
		New: func() Node { return &notifyDiscord{} },
	})
	r.Register(Definition{
		Type: "notify.slack", Label: "Slack message", Category: CategoryNotify,
		Desc: "Post to a Slack channel via the connector", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "channel", Label: "Channel", Type: "text", Required: true, Default: "#soc-alerts"},
			{Key: "message", Label: "Message", Type: "textarea", Required: true},
		},
		New: func() Node { return &notifySlack{} },
	})
	r.Register(Definition{
		Type: "notify.email", Label: "Send email", Category: CategoryNotify,
		Desc: "Email via the SMTP connector (fixture simulates; live sends for real)", Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "to", Label: "To (comma separated)", Type: "text", Required: true, Default: "soc@company.com"},
			{Key: "subject", Label: "Subject", Type: "text", Required: true},
			{Key: "from", Label: "From (optional - defaults to the credential user)", Type: "text"},
			{Key: "body", Label: "Body", Type: "textarea"},
		},
		New: func() Node { return &notifyEmail{} },
	})
}

// ---- intel lookup ----

type intelLookup struct {
	provider string
	action   string
	ipParam  string // for abuseipdb the param key is "ip"
}

func (n *intelLookup) Execute(ec *ExecContext) (map[string]any, error) {
	if ec.Deps == nil || ec.Deps.Connectors == nil {
		return nil, fmt.Errorf("integration framework unavailable")
	}
	var params map[string]any
	if n.ipParam != "" {
		ip := cfgStr(ec.Config, n.ipParam)
		if ip == "" {
			return nil, fmt.Errorf("ip required")
		}
		params = map[string]any{"ip": ip}
	} else {
		ind := cfgStr(ec.Config, "indicator")
		if ind == "" {
			return nil, fmt.Errorf("indicator required")
		}
		typ := cfgStr(ec.Config, "type")
		params = map[string]any{"indicator": ind}
		if typ != "" {
			params["type"] = typ
		}
	}
	res, err := ec.Deps.Connectors.LookupIntel(ec.Context, n.provider, n.action, params)
	if err != nil {
		// Rate limits and circuit-open are retryable; surface them clearly.
		return nil, fmt.Errorf("%s: %w", n.provider, err)
	}
	ec.Logger.Info("enrichment via %s (cached=%v)", res["source"], "")
	return map[string]any{"intel": res}, nil
}

// ---- SIEM / EDR ----

type siemSearch struct{}

func (n *siemSearch) Execute(ec *ExecContext) (map[string]any, error) {
	query := cfgStr(ec.Config, "query")
	if query == "" {
		return nil, fmt.Errorf("query required")
	}
	timerange := cfgStr(ec.Config, "timerange")
	if ec.Deps == nil || ec.Deps.Connectors == nil {
		return nil, fmt.Errorf("integration framework unavailable")
	}
	res, err := ec.Deps.Connectors.SearchSIEM(ec.Context, query, timerange)
	if err != nil {
		return nil, fmt.Errorf("siem search: %w", err)
	}
	count, _ := res["count"].(float64)
	ec.Logger.Info("SIEM search returned %v related events (%s)", count, timerange)
	return map[string]any{"results": res["results"], "count": res["count"]}, nil
}

type edrAsset struct{}

func (n *edrAsset) Execute(ec *ExecContext) (map[string]any, error) {
	asset := cfgStr(ec.Config, "asset")
	if asset == "" {
		return nil, fmt.Errorf("asset required")
	}
	if ec.Deps == nil || ec.Deps.Connectors == nil {
		return nil, fmt.Errorf("integration framework unavailable")
	}
	res, err := ec.Deps.Connectors.EDRAsset(ec.Context, asset)
	if err != nil {
		return nil, fmt.Errorf("edr lookup: %w", err)
	}
	ec.Logger.Info("EDR asset %s status=%v detections=%v", asset, res["agentStatus"], res["detections"])
	return map[string]any{"edr": res}, nil
}

// ---- notifications ----

type notifySlack struct{}

func (n *notifySlack) Execute(ec *ExecContext) (map[string]any, error) {
	channel := cfgStr(ec.Config, "channel")
	message := cfgStr(ec.Config, "message")
	if channel == "" || message == "" {
		return nil, fmt.Errorf("channel and message required")
	}
	if ec.Deps == nil || ec.Deps.Connectors == nil {
		return nil, fmt.Errorf("integration framework unavailable")
	}
	res, err := ec.Deps.Connectors.PostSlack(ec.Context, channel, message)
	if err != nil {
		return nil, fmt.Errorf("slack post: %w", err)
	}
	ec.Logger.Info("Slack message delivered to %s", channel)
	return map[string]any{"delivered": true, "slack": res}, nil
}

type notifyEmail struct{}

func (n *notifyEmail) Execute(ec *ExecContext) (map[string]any, error) {
	to := cfgStr(ec.Config, "to")
	subject := cfgStr(ec.Config, "subject")
	if to == "" || subject == "" {
		return nil, fmt.Errorf("to and subject required")
	}
	body := cfgStr(ec.Config, "body")
	from := cfgStr(ec.Config, "from")
	if ec.Deps == nil || ec.Deps.Connectors == nil {
		return nil, fmt.Errorf("integration framework unavailable")
	}
	res, err := ec.Deps.Connectors.SendEmail(ec.Context, from, to, subject, body)
	if err != nil {
		return nil, fmt.Errorf("email send: %w", err)
	}
	ec.Logger.Info("email queued to %s (from %s)", to, res["from"])
	return map[string]any{"delivered": true, "email": res}, nil
}

type notifyDiscord struct{}

func (n *notifyDiscord) Execute(ec *ExecContext) (map[string]any, error) {
	title := cfgStr(ec.Config, "title")
	message := cfgStr(ec.Config, "message")
	if message == "" {
		return nil, fmt.Errorf("message required")
	}
	if ec.Deps == nil || ec.Deps.Connectors == nil {
		return nil, fmt.Errorf("integration framework unavailable")
	}
	res, err := ec.Deps.Connectors.PostDiscord(ec.Context, title, message)
	if err != nil {
		return nil, fmt.Errorf("discord post: %w", err)
	}
	ec.Logger.Info("Discord message delivered (source=%v)", res["source"])
	return map[string]any{"delivered": true, "discord": res}, nil
}

// helper shared with mitre lookup below
func mitreFor(technique string) map[string]any {
	t := strings.ToUpper(strings.TrimSpace(technique))
	if m, ok := mitreTechniquesMap[t]; ok {
		return m
	}
	return nil
}
