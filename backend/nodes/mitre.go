package nodes

import "fmt"

// mitreTechniquesMap mirrors the local ATT&CK bundle (real reference data).
var mitreTechniquesMap = map[string]map[string]any{
	"T1110": {"name": "Brute Force", "tactic": "Credential Access", "reference": "https://attack.mitre.org/techniques/T1110/"},
	"T1071": {"name": "Application Layer Protocol", "tactic": "Command and Control", "reference": "https://attack.mitre.org/techniques/T1071/"},
	"T1566": {"name": "Phishing", "tactic": "Initial Access", "reference": "https://attack.mitre.org/techniques/T1566/"},
	"T1053": {"name": "Scheduled Task/Job", "tactic": "Execution, Persistence", "reference": "https://attack.mitre.org/techniques/T1053/"},
	"T1078": {"name": "Valid Accounts", "tactic": "Defense Evasion, Persistence", "reference": "https://attack.mitre.org/techniques/T1078/"},
	"T1490": {"name": "Inhibit System Recovery", "tactic": "Impact", "reference": "https://attack.mitre.org/techniques/T1490/"},
	"T1204": {"name": "User Execution", "tactic": "Execution", "reference": "https://attack.mitre.org/techniques/T1204/"},
	"T1059": {"name": "Command and Scripting Interpreter", "tactic": "Execution", "reference": "https://attack.mitre.org/techniques/T1059/"},
	"T1486": {"name": "Data Encrypted for Impact", "tactic": "Impact", "reference": "https://attack.mitre.org/techniques/T1486/"},
	"T1567": {"name": "Exfiltration Over Web Service", "tactic": "Exfiltration", "reference": "https://attack.mitre.org/techniques/T1567/"},
	"T1136": {"name": "Create Account", "tactic": "Persistence", "reference": "https://attack.mitre.org/techniques/T1136/"},
	"T1021": {"name": "Remote Services", "tactic": "Lateral Movement", "reference": "https://attack.mitre.org/techniques/T1021/"},
}

type intelMitre struct{}

func (n *intelMitre) Execute(ec *ExecContext) (map[string]any, error) {
	technique := cfgStr(ec.Config, "technique")
	if technique == "" {
		return nil, fmt.Errorf("technique required")
	}
	m := mitreFor(technique)
	if m == nil {
		ec.Logger.Warn("technique %s not in local bundle", technique)
		return map[string]any{"technique": technique, "name": "unknown technique", "tactic": "unknown"}, nil
	}
	ec.Logger.Info("MITRE %s: %s (%s)", technique, m["name"], m["tactic"])
	out := map[string]any{"technique": technique}
	for k, v := range m {
		out[k] = v
	}
	return out, nil
}

func init() {
	// The MITRE node is registered with the other intel nodes; declared here
	// to keep the reference data beside its consumer.
}
