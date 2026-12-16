package auditsystem_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/auditstream/auditsystem"
	"github.com/fclairamb/solidping/server/internal/auditstream/otlp"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
	"github.com/fclairamb/solidping/server/internal/otelsetup"
)

// receiver is a fake OTLP collector: it keeps every request and can be down.
type receiver struct {
	mu       sync.Mutex
	requests []*collogspb.ExportLogsServiceRequest
	down     atomic.Bool
}

func (r *receiver) add(req *collogspb.ExportLogsServiceRequest) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.requests = append(r.requests, req)
}

// records returns the records of the given scope, in arrival order.
func (r *receiver) records(scope string) []*logspb.LogRecord {
	r.mu.Lock()
	defer r.mu.Unlock()

	var out []*logspb.LogRecord

	for _, req := range r.requests {
		for _, resource := range req.GetResourceLogs() {
			for _, scoped := range resource.GetScopeLogs() {
				if scoped.GetScope().GetName() == scope {
					out = append(out, scoped.GetLogRecords()...)
				}
			}
		}
	}

	return out
}

func (r *receiver) serviceNames() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	var out []string

	for _, req := range r.requests {
		for _, resource := range req.GetResourceLogs() {
			for _, attr := range resource.GetResource().GetAttributes() {
				if attr.GetKey() == "service.name" {
					out = append(out, attr.GetValue().GetStringValue())
				}
			}
		}
	}

	return out
}

// startHTTPReceiver serves POST /v1/logs; it returns the host:port.
func startHTTPReceiver(t *testing.T) (*receiver, string) {
	t.Helper()

	rcv := &receiver{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if rcv.down.Load() || req.URL.Path != "/v1/logs" {
			w.WriteHeader(http.StatusServiceUnavailable)

			return
		}

		body, err := io.ReadAll(req.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)

			return
		}

		decoded := &collogspb.ExportLogsServiceRequest{}
		if err := proto.Unmarshal(body, decoded); err != nil {
			w.WriteHeader(http.StatusBadRequest)

			return
		}

		rcv.add(decoded)

		raw, _ := proto.Marshal(&collogspb.ExportLogsServiceResponse{})
		w.Header().Set("Content-Type", "application/x-protobuf")
		_, _ = w.Write(raw)
	}))
	t.Cleanup(server.Close)

	return rcv, strings.TrimPrefix(server.URL, "http://")
}

type grpcLogs struct {
	collogspb.UnimplementedLogsServiceServer

	rcv *receiver
}

func (g *grpcLogs) Export(
	_ context.Context, req *collogspb.ExportLogsServiceRequest,
) (*collogspb.ExportLogsServiceResponse, error) {
	if g.rcv.down.Load() {
		return nil, status.Error(codes.Unavailable, "collector down")
	}

	g.rcv.add(req)

	return &collogspb.ExportLogsServiceResponse{}, nil
}

// startGRPCReceiver serves the OTLP logs service; it returns the host:port.
func startGRPCReceiver(t *testing.T) (*receiver, string) {
	t.Helper()

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	rcv := &receiver{}
	server := grpc.NewServer()
	collogspb.RegisterLogsServiceServer(server, &grpcLogs{rcv: rcv})

	go func() { _ = server.Serve(listener) }()

	t.Cleanup(server.Stop)

	return rcv, listener.Addr().String()
}

// startProvider starts the server's OpenTelemetry setup against endpoint.
func startProvider(t *testing.T, protocol, endpoint string, logs bool) (*otelsetup.Provider, *config.Config) {
	t.Helper()

	cfg := &config.Config{}
	cfg.OTel = config.OTelConfig{
		Enabled: true, Endpoint: endpoint, Protocol: protocol, Insecure: true, Logs: logs,
		Audit: config.OTelAuditConfig{Enabled: true},
	}

	provider := otelsetup.NewProvider(cfg.OTel)
	_, err := provider.Start(t.Context())
	require.NoError(t, err)
	require.NotNil(t, provider.AuditLoggerProvider())

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()

		provider.Shutdown(ctx)
	})

	return provider, cfg
}

// richEvent carries every attribute of the mapping.
func richEvent(uid string, at time.Time) auditstream.WireEvent {
	actor, name, mail := "user-1", "Alice Martin", "alice@acme.com"
	ip, agent, incident, check := "203.0.113.7", "curl/8.0 \xff", "inc-1", "chk-1"

	evt := auditstream.WireEvent{
		Category:     "auth",
		Organization: auditstream.WireOrganization{UID: "org-1", Slug: "acme"},
	}
	evt.UID = uid
	evt.EventType = string(models.EventTypeAuthLoginFailed)
	evt.ActorType = string(models.ActorTypeUser)
	evt.ActorUID, evt.ActorName, evt.ActorEmail = &actor, &name, &mail
	evt.SourceIP, evt.UserAgent = &ip, &agent
	evt.IncidentUID, evt.CheckUID = &incident, &check
	evt.CreatedAt = at
	evt.Payload = map[string]any{
		"target_type": "member", "target_uid": "mem-1", "target_name": "Bob",
		"changed_fields": []any{"role", "email"}, "count": float64(3),
	}

	return evt
}

// TestOTLPSinkCarriesThePart4Mapping: through the real exporter, over HTTP
// and gRPC, each record equals the protobuf mapping of the per-organization
// sink attribute by attribute, under the solidping.audit scope and the
// server's resource.
//
//nolint:paralleltest // Start sets the global OTel providers
func TestOTLPSinkCarriesThePart4Mapping(t *testing.T) {
	for _, protocol := range []string{"http", "grpc"} {
		t.Run(protocol, func(t *testing.T) {
			rcv, endpoint := startHTTPReceiver(t)
			if protocol == "grpc" {
				rcv, endpoint = startGRPCReceiver(t)
			}

			provider, cfg := startProvider(t, protocol, endpoint, false)
			observed := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
			resolver := &auditsystem.Resolver{
				Config: cfg, AuditLogs: provider.AuditLoggerProvider(), Now: func() time.Time { return observed },
			}

			sink, target, ok := resolver.Resolve(models.SystemSinkOTLP)
			require.True(t, ok)

			created := time.Date(2026, 12, 16, 8, 0, 0, 123456789, time.UTC)
			batch := []auditstream.WireEvent{richEvent("evt-1", created), richEvent("evt-2", created.Add(time.Second))}

			accepted, err := sink.Deliver(t.Context(), target, batch)
			require.NoError(t, err)
			require.Equal(t, 2, accepted)

			got := rcv.records(otlp.ScopeName)
			require.Len(t, got, 2)
			require.Contains(t, rcv.serviceNames(), "solidping")

			for i := range batch {
				want, err := otlp.Record(&batch[i], observed)
				require.NoError(t, err)

				require.Equal(t, want.GetEventName(), got[i].GetEventName())
				require.Equal(t, want.GetTimeUnixNano(), got[i].GetTimeUnixNano())
				require.Equal(t, want.GetObservedTimeUnixNano(), got[i].GetObservedTimeUnixNano())
				require.Equal(t, want.GetSeverityNumber(), got[i].GetSeverityNumber())
				require.Equal(t, want.GetSeverityText(), got[i].GetSeverityText())
				require.True(t, proto.Equal(want.GetBody(), got[i].GetBody()), "body")
				require.Len(t, got[i].GetAttributes(), len(want.GetAttributes()))

				for j, attr := range want.GetAttributes() {
					require.Equal(t, attr.GetKey(), got[i].GetAttributes()[j].GetKey())
					require.True(t, proto.Equal(attr.GetValue(), got[i].GetAttributes()[j].GetValue()),
						"attribute %s: want %v, got %v", attr.GetKey(), attr.GetValue(), got[i].GetAttributes()[j].GetValue())
				}
			}
		})
	}
}

// TestOTLPAuditIsIndependentOfApplicationLogs: audit on with SP_OTEL_LOGS
// off exports audit records and no application log; the positive control
// (SP_OTEL_LOGS on) shows application logs do arrive when asked for.
//
//nolint:paralleltest // Start sets the global OTel providers
func TestOTLPAuditIsIndependentOfApplicationLogs(t *testing.T) {
	for _, logs := range []bool{false, true} {
		rcv, endpoint := startHTTPReceiver(t)

		cfg := config.OTelConfig{
			Enabled: true, Endpoint: endpoint, Protocol: "http", Insecure: true, Logs: logs,
			Audit: config.OTelAuditConfig{Enabled: true},
		}
		provider := otelsetup.NewProvider(cfg)
		appLogs, err := provider.Start(t.Context())
		require.NoError(t, err)

		// main.go bridges slog only to the provider Start returns.
		if appLogs != nil {
			slog.New(otelslog.NewHandler("solidping", otelslog.WithLoggerProvider(appLogs))).
				InfoContext(t.Context(), "an application log line")
			require.NoError(t, appLogs.ForceFlush(t.Context()))
		}

		sink := &auditsystem.OTLPSink{
			Provider: provider.AuditLoggerProvider(),
			Logger:   provider.AuditLoggerProvider().Logger(otlp.ScopeName),
		}
		_, err = sink.Deliver(t.Context(), nil, []auditstream.WireEvent{richEvent("evt-1", time.Now())})
		require.NoError(t, err)

		require.Len(t, rcv.records(otlp.ScopeName), 1, "logs=%v", logs)

		if logs {
			require.Len(t, rcv.records("solidping"), 1, "positive control: application logs arrive")
		} else {
			require.Nil(t, appLogs)
			require.Empty(t, rcv.records("solidping"), "no application log without SP_OTEL_LOGS")
		}

		provider.Shutdown(t.Context())
	}
}

// TestOTLPStreamKeepsItsCursorWhileTheCollectorIsDown drives the engine with
// the real sink: collector down, the cursor does not move; collector back,
// every event arrives, in order.
//
//nolint:paralleltest // Start sets the global OTel providers
func TestOTLPStreamKeepsItsCursorWhileTheCollectorIsDown(t *testing.T) {
	ctx := t.Context()
	must := require.New(t)

	rcv, endpoint := startHTTPReceiver(t)
	provider, cfg := startProvider(t, "http", endpoint, false)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	must.NoError(err)
	must.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("acme", "Acme")
	must.NoError(dbSvc.CreateOrganization(ctx, org))

	base := time.Now().Add(-time.Hour).UTC().Truncate(time.Millisecond)
	specs, err := auditsystem.Specs(cfg)
	must.NoError(err)
	must.NoError(auditstream.ReconcileSystemStreams(ctx, dbSvc, specs, base, nil))

	stream, err := dbSvc.GetAuditStreamBySystemSink(ctx, models.SystemSinkOTLP)
	must.NoError(err)

	uids := make([]string, 0, 3)

	for i := range 3 {
		evt := models.NewEvent(org.UID, models.EventTypeMemberJoined, models.ActorTypeSystem)
		evt.CreatedAt = base.Add(time.Duration(i+1) * time.Second)
		must.NoError(dbSvc.CreateEvent(ctx, evt))

		uids = append(uids, evt.UID)
	}

	now := base.Add(30 * time.Minute)
	engine := &auditstream.Engine{
		DB: dbSvc, Renderer: events.NewService(dbSvc), Config: cfg,
		SystemSinks: (&auditsystem.Resolver{Config: cfg, AuditLogs: provider.AuditLoggerProvider()}).Resolve,
		Now:         func() time.Time { return now },
		Jitter:      func(d time.Duration) time.Duration { return d },
	}

	rcv.down.Store(true)
	must.NoError(engine.Run(ctx, stream.UID))

	failed, err := dbSvc.GetAuditStream(ctx, stream.UID)
	must.NoError(err)
	must.Empty(failed.CursorUID, "the cursor does not move while the collector is down")
	must.Equal(1, failed.ConsecutiveFailures)
	must.NotNil(failed.LastError)

	rcv.down.Store(false)

	now = now.Add(time.Hour)
	must.NoError(engine.Run(ctx, stream.UID))
	must.NoError(engine.Run(ctx, stream.UID))

	got := rcv.records(otlp.ScopeName)
	gotUIDs := make([]string, 0, len(got))

	for _, record := range got {
		for _, attr := range record.GetAttributes() {
			if attr.GetKey() == otlp.AttrEventUID {
				gotUIDs = append(gotUIDs, attr.GetValue().GetStringValue())
			}
		}
	}

	must.Equal(uids, gotUIDs, "nothing is missing, nothing is doubled")

	delivered, err := dbSvc.GetAuditStream(ctx, stream.UID)
	must.NoError(err)
	must.Equal(uids[2], delivered.CursorUID)
	must.Zero(delivered.ConsecutiveFailures)
}
