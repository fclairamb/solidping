package auditstream

import (
	"context"
	"log/slog"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
)

// Sink sends events of one stream, in order. accepted is how many leading
// events the receiver took; err is what stopped the batch (nil when all went).
type Sink interface {
	Deliver(ctx context.Context, target *Target, events []WireEvent) (accepted int, err error)
	MaxBatch() int // 1 for the webhook
}

// SinkResolver returns the sink of a connection type, false when the type
// cannot stream. notifications.AuditSinkFor is the production resolver.
type SinkResolver func(connType models.ConnectionType) (Sink, bool)

// Target is what a sink sends to: the integration with its settings
// decrypted, the egress guard and a logger.
type Target struct {
	Integration *models.Integration
	Guard       *egress.Guard
	Logger      *slog.Logger
	// UpdateChannel persists the integration when the sink changes its
	// settings (a webhook signing secret generated on first use). May be nil.
	UpdateChannel func(ctx context.Context, channel *models.Integration) error
	// BaseURL is the server's public base URL (server.base_url): the syslog
	// sink names the sending host after it. May be empty.
	BaseURL string
}
