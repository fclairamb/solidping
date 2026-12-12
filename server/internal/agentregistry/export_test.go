package agentregistry

import "context"

// Warm runs one warm-up pass, for the tests.
func (r *Registry) Warm(ctx context.Context) { r.warm(ctx) }
