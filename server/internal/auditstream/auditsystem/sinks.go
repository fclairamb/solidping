package auditsystem

import (
	"context"
	"log/slog"
	"time"

	otellog "go.opentelemetry.io/otel/log"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/auditstream/otlp"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifications"
	"github.com/fclairamb/solidping/server/internal/version"
)

// otlpMaxBatch is the number of records emitted before one flush.
const otlpMaxBatch = 100

// LogProvider is the audit logger provider of otelsetup: a
// *sdklog.LoggerProvider whose ForceFlush returns the export error.
type LogProvider interface {
	Logger(name string, options ...otellog.LoggerOption) otellog.Logger
	ForceFlush(ctx context.Context) error
}

// Resolver resolves the sinks of the server-wide streams from the
// configuration. Its Resolve method is an auditstream.SystemSinkResolver.
type Resolver struct {
	Config *config.Config
	// AuditLogs is the audit logger provider; nil leaves the OTLP stream
	// waiting (this process has no exporter).
	AuditLogs LogProvider
	Logger    *slog.Logger
	// Now is the clock of the observed time; time.Now when nil.
	Now func() time.Time
}

// Resolve returns the sink and target of a server-wide sink, false when it
// is not configured in this process.
func (r *Resolver) Resolve(sink string) (auditstream.Sink, *auditstream.Target, bool) {
	if r == nil || r.Config == nil {
		return nil, nil, false
	}

	target := &auditstream.Target{Logger: r.Logger, BaseURL: r.Config.Server.BaseURL}

	switch sink {
	case models.SystemSinkOTLP:
		if !r.Config.OTel.Enabled || !r.Config.OTel.Audit.Enabled || r.AuditLogs == nil {
			return nil, nil, false
		}

		return &OTLPSink{
			Provider: r.AuditLogs,
			Logger: r.AuditLogs.Logger(otlp.ScopeName,
				otellog.WithInstrumentationVersion(version.Version)),
			Now: r.Now,
		}, target, true
	case models.SystemSinkSyslog:
		if r.Config.Audit.Syslog.Host == "" {
			return nil, nil, false
		}

		// The certificate files are read at each delivery: a renewed one is
		// used at the next dial, without a restart.
		settings, err := SyslogSettings(&r.Config.Audit.Syslog)
		if err != nil {
			return failingSink{err: err}, target, true
		}

		// The destination is operator configuration, like the SMTP server:
		// dialed directly, never through the egress guard.
		target.Integration = &models.Integration{
			UID: syslogIntegrationUIDName, Type: models.ConnectionTypeSyslog, Name: "server-wide syslog",
			Enabled: true, Settings: settings,
		}

		return notifications.SystemSyslogAuditSink(), target, true
	default:
		return nil, nil, false
	}
}

// OTLPSink emits audit events through the server's audit logger provider
// (spec 2026-12-16-07 §2), then flushes: the batch is accepted only when the
// export succeeded, so a collector outage keeps the cursor in place.
type OTLPSink struct {
	Provider LogProvider
	Logger   otellog.Logger
	Now      func() time.Time
}

// MaxBatch is the number of records of one export.
func (s *OTLPSink) MaxBatch() int { return otlpMaxBatch }

// Deliver emits the events and flushes them in one export.
func (s *OTLPSink) Deliver(
	ctx context.Context, _ *auditstream.Target, events []auditstream.WireEvent,
) (int, error) {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}

	observed := now()

	// Every event is mapped before any is emitted: a batch is emitted and
	// flushed whole, or not at all.
	descriptions := make([]*otlp.Description, 0, len(events))

	for i := range events {
		desc, err := otlp.Describe(&events[i])
		if err != nil {
			return 0, err
		}

		descriptions = append(descriptions, desc)
	}

	for _, desc := range descriptions {
		s.Logger.Emit(ctx, desc.LogRecord(observed))
	}

	if err := s.Provider.ForceFlush(ctx); err != nil {
		return 0, err
	}

	return len(events), nil
}

// failingSink reports a configuration that broke after the boot (a
// certificate file removed): the stream fails visibly, with the error.
type failingSink struct {
	err error
}

func (f failingSink) MaxBatch() int { return 1 }

func (f failingSink) Deliver(context.Context, *auditstream.Target, []auditstream.WireEvent) (int, error) {
	return 0, f.err
}
