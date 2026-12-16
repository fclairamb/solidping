package otelsetup

import (
	"context"
	"fmt"
	"sync"
	"time"

	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
)

// auditExportTimeout bounds one export of the audit records: the delivery
// job has its own budget, and the engine retries with its backoff.
const auditExportTimeout = 30 * time.Second

// AuditLoggerProvider returns the logger provider of the server-wide audit
// stream (spec 2026-12-16-07 §2), nil when otel.audit.enabled is off. It is
// never attached to slog.
func (p *Provider) AuditLoggerProvider() *sdklog.LoggerProvider {
	return p.auditProvider
}

// initAuditLogger builds the second logger provider: same endpoint,
// protocol, insecure setting and resource as the rest of SP_OTEL_*, its own
// exporter. The exporter does not retry: a failed export returns its error
// from ForceFlush, and the audit stream engine retries with its backoff.
func (p *Provider) initAuditLogger(ctx context.Context, res *resource.Resource) error {
	var (
		exp sdklog.Exporter
		err error
	)

	switch p.cfg.Protocol {
	case protocolHTTP:
		opts := []otlploghttp.Option{
			otlploghttp.WithEndpoint(p.cfg.Endpoint),
			otlploghttp.WithRetry(otlploghttp.RetryConfig{Enabled: false}),
			otlploghttp.WithTimeout(auditExportTimeout),
		}
		if p.cfg.Insecure {
			opts = append(opts, otlploghttp.WithInsecure())
		}

		exp, err = otlploghttp.New(ctx, opts...)
	default: // grpc
		opts := []otlploggrpc.Option{
			otlploggrpc.WithEndpoint(p.cfg.Endpoint),
			otlploggrpc.WithRetry(otlploggrpc.RetryConfig{Enabled: false}),
			otlploggrpc.WithTimeout(auditExportTimeout),
		}
		if p.cfg.Insecure {
			opts = append(opts, otlploggrpc.WithInsecure())
		}

		exp, err = otlploggrpc.New(ctx, opts...)
	}

	if err != nil {
		return fmt.Errorf("otel audit logs: %w", err)
	}

	p.auditProvider = NewAuditLoggerProvider(exp, res)

	return nil
}

// NewAuditLoggerProvider builds an audit logger provider on an exporter.
// Its processor exports only on ForceFlush and returns the export error.
func NewAuditLoggerProvider(exp sdklog.Exporter, res *resource.Resource) *sdklog.LoggerProvider {
	return sdklog.NewLoggerProvider(
		sdklog.WithProcessor(&flushProcessor{exporter: exp}),
		sdklog.WithResource(res),
	)
}

// flushProcessor holds the emitted records until ForceFlush, which exports
// them in one call and returns the exporter's error.
//
// The SDK's BatchProcessor cannot carry an at-least-once stream: it also
// exports on its own timer, and the error of such an export goes to the
// global error handler, not to the caller. A batch exported that way while
// the collector is down would be lost while ForceFlush, finding the queue
// empty, reports success and lets the cursor move. Here nothing is exported
// outside ForceFlush, so its error is the fate of every record emitted since
// the previous flush.
type flushProcessor struct {
	mu       sync.Mutex
	exporter sdklog.Exporter
	pending  []sdklog.Record
}

func (f *flushProcessor) Enabled(context.Context, sdklog.EnabledParameters) bool { return true }

// OnEmit keeps a copy of the record until the next ForceFlush.
func (f *flushProcessor) OnEmit(_ context.Context, record *sdklog.Record) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.pending = append(f.pending, record.Clone())

	return nil
}

// ForceFlush exports the pending records. They are dropped either way: on an
// error the caller keeps its cursor and emits them again.
func (f *flushProcessor) ForceFlush(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if len(f.pending) == 0 {
		return nil
	}

	records := f.pending
	f.pending = nil

	if err := f.exporter.Export(ctx, records); err != nil {
		return fmt.Errorf("exporting %d audit records: %w", len(records), err)
	}

	return nil
}

func (f *flushProcessor) Shutdown(ctx context.Context) error {
	f.mu.Lock()
	f.pending = nil
	f.mu.Unlock()

	return f.exporter.Shutdown(ctx)
}
