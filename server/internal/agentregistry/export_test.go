package agentregistry

import (
	"context"
	"time"
)

// Warm runs one warm-up pass, for the tests.
func (r *Registry) Warm(ctx context.Context) { r.warm(ctx) }

// MarkPulled records a pull, as if an agent had pulled from this process.
func (r *Registry) MarkPulled() { r.lastPull.Store(time.Now().UnixNano()) }

// SweepOrphans runs the orphaned-blob sweep, for the tests.
func (r *Registry) SweepOrphans(ctx context.Context) { r.sweepOrphans(ctx) }
