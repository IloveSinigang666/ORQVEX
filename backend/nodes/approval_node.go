package nodes

import "fmt"

// approvalGate is a marker node - the engine intercepts it before execution
// (engine.PauseForApproval) and parks the execution until an authorized
// analyst decides. If it ever executes directly, it errors loudly rather
// than silently continuing a consequential action.
type approvalGate struct{}

func (n *approvalGate) Execute(ec *ExecContext) (map[string]any, error) {
	return nil, fmt.Errorf("approval gate must be handled by the engine, not executed directly")
}
