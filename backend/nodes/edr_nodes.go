// Aegis EDR containment nodes. They route through the aegis-edr connector:
// fixture mode is deterministic (demos/tests), live mode proposes the action
// on the EDR's own API — the EDR console still approves every action, so a
// playbook can never silently contain an endpoint.
package nodes

import "fmt"

func registerEDR(r *Registry) {
	r.Register(Definition{
		Type: "edr.isolate_host", Label: "EDR isolate host", Category: CategoryResponse,
		Desc: "Propose network containment on the Aegis EDR (approved in the EDR console)",
		Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "host", Label: "Hostname (expression)", Type: "expression", Required: true, Default: "{{ alert.asset.hostname }}"},
			{Key: "reason", Label: "Reason", Type: "textarea", Required: true, Default: "Containment per SOAR playbook"},
		},
		New: func() Node { return &edrIsolate{} },
	})
	r.Register(Definition{
		Type: "edr.lift_isolation", Label: "EDR lift isolation", Category: CategoryResponse,
		Desc: "Lift network containment on the Aegis EDR",
		Inputs: 1, Outputs: 1,
		Fields: []FieldDef{
			{Key: "host", Label: "Hostname (expression)", Type: "expression", Required: true, Default: "{{ alert.asset.hostname }}"},
		},
		New: func() Node { return &edrLift{} },
	})
}

type edrIsolate struct{}

func (n *edrIsolate) Execute(ec *ExecContext) (map[string]any, error) {
	host := cfgStr(ec.Config, "host")
	reason := cfgStr(ec.Config, "reason")
	if host == "" {
		return nil, fmt.Errorf("host required")
	}
	if ec.Deps == nil || ec.Deps.Connectors == nil {
		return nil, fmt.Errorf("integration framework unavailable")
	}
	res, err := ec.Deps.Connectors.EDRIsolate(ec.Context, host, reason)
	if err != nil {
		return nil, fmt.Errorf("edr isolate: %w", err)
	}
	ec.Logger.Info("EDR containment proposed for %s (status=%v, source=%v)", host, res["status"], res["source"])
	return map[string]any{"edr": res}, nil
}

type edrLift struct{}

func (n *edrLift) Execute(ec *ExecContext) (map[string]any, error) {
	host := cfgStr(ec.Config, "host")
	if host == "" {
		return nil, fmt.Errorf("host required")
	}
	if ec.Deps == nil || ec.Deps.Connectors == nil {
		return nil, fmt.Errorf("integration framework unavailable")
	}
	res, err := ec.Deps.Connectors.EDRLiftIsolation(ec.Context, host)
	if err != nil {
		return nil, fmt.Errorf("edr lift: %w", err)
	}
	ec.Logger.Info("EDR isolation lifted for %s (status=%v)", host, res["status"])
	return map[string]any{"edr": res}, nil
}
