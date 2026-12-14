package agentregistry

import "context"

// Warm runs one warm-up pass, for the tests.
func (r *Registry) Warm(ctx context.Context) { r.warm(ctx) }

// MarkPulled records a pull, as if an agent had pulled from this process.
func (r *Registry) MarkPulled() { r.pulled.Store(true) }
