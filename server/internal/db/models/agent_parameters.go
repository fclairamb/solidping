package models

// AgentParameters are the connection parameters an agent set with the
// set-parameter frame (agents.ParamMaxIdleSeconds, spec 2026-12-10-02). They
// live in one JSON column (agents.parameters, copied to the agent's worker
// row in workers.parameters) so that a new parameter needs no migration. A
// typed struct rather than a free map: every parameter is validated before it
// is stored, and nothing unknown is.
type AgentParameters struct {
	// MaxIdleSeconds is the longest silence the agent wants on its
	// connection. Nil: none, the legacy keepalive. Liveness follows it
	// (regions.LivenessWindow).
	MaxIdleSeconds *int `json:"maxIdleSeconds,omitempty"`
}

// IdleSeconds is the stored idle window, nil when none (nil-safe).
func (p *AgentParameters) IdleSeconds() *int {
	if p == nil {
		return nil
	}

	return p.MaxIdleSeconds
}

// IsEmpty reports whether no parameter is set (nil-safe): the column is then
// stored as NULL.
func (p *AgentParameters) IsEmpty() bool {
	return p == nil || p.MaxIdleSeconds == nil
}

// MaxIdleSeconds is the agent's idle window, nil when none.
func (a *Agent) MaxIdleSeconds() *int {
	return a.Parameters.IdleSeconds()
}

// MaxIdleSeconds is the idle window of an agent's worker row, nil when none
// (and for every worker that is not an agent).
func (w *Worker) MaxIdleSeconds() *int {
	return w.Parameters.IdleSeconds()
}
