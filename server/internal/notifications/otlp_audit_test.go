package notifications

import (
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

type otlpCapture struct {
	header  http.Header
	path    string
	request *collogspb.ExportLogsServiceRequest
}

// otlpServer answers every request with respond and records what it decoded.
func otlpServer(
	t *testing.T, respond func(w http.ResponseWriter, call int),
) (*httptest.Server, *[]otlpCapture) {
	t.Helper()

	var got []otlpCapture

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var reader io.Reader = req.Body

		if req.Header.Get("Content-Encoding") == "gzip" {
			gz, err := gzip.NewReader(req.Body)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)

				return
			}

			reader = gz
		}

		raw, _ := io.ReadAll(reader)

		var decoded collogspb.ExportLogsServiceRequest
		if err := proto.Unmarshal(raw, &decoded); err != nil {
			w.WriteHeader(http.StatusBadRequest)

			return
		}

		got = append(got, otlpCapture{header: req.Header.Clone(), path: req.URL.Path, request: &decoded})
		respond(w, len(got))
	}))
	t.Cleanup(srv.Close)

	return srv, &got
}

func otlpTarget(settings models.JSONMap) *auditstream.Target {
	return &auditstream.Target{
		Integration: &models.Integration{
			UID: "chan-otlp", OrganizationUID: "org-1", Type: models.ConnectionTypeOTLPLogs, Settings: settings,
		},
		Logger: slog.New(slog.DiscardHandler),
	}
}

func okResponse(w http.ResponseWriter, _ int) { w.WriteHeader(http.StatusOK) }

func protoResponse(t *testing.T, w http.ResponseWriter, resp *collogspb.ExportLogsServiceResponse) {
	t.Helper()

	raw, err := proto.Marshal(resp)
	require.NoError(t, err)

	w.Header().Set("Content-Type", contentTypeProtobuf)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func TestOTLPLogsAuditSinkExports(t *testing.T) {
	t.Parallel()

	for _, compression := range []string{"", OTLPCompressionGzip, OTLPCompressionNone} {
		t.Run("compression="+compression, func(t *testing.T) {
			t.Parallel()

			must := require.New(t)
			srv, got := otlpServer(t, okResponse)

			settings := models.JSONMap{
				"url":           srv.URL + "/otlp/v1/logs",
				"headers":       map[string]any{"X-Scope-OrgID": "acme", "Content-Type": "text/plain"},
				"secretHeaders": map[string]any{"Authorization": "Bearer s3cret", "User-Agent": "evil"},
				"serviceName":   "acme-audit",
			}
			if compression != "" {
				settings["compression"] = compression
			}

			events := []auditstream.WireEvent{auditWireEvent(), auditWireEvent()}
			events[1].UID = "second"

			accepted, err := OTLPLogsAuditSink{}.Deliver(t.Context(), otlpTarget(settings), events)
			must.NoError(err)
			must.Equal(2, accepted)
			must.Len(*got, 1)

			req := (*got)[0]
			must.Equal("/otlp/v1/logs", req.path, "the URL is used as is")
			must.Equal(contentTypeProtobuf, req.header.Get("Content-Type"))
			must.Equal("SolidPing/1.0", req.header.Get("User-Agent"))
			must.Equal("acme", req.header.Get("X-Scope-Orgid"))
			must.Equal("Bearer s3cret", req.header.Get("Authorization"))

			if compression == OTLPCompressionNone {
				must.Empty(req.header.Get("Content-Encoding"))
			} else {
				must.Equal("gzip", req.header.Get("Content-Encoding"))
			}

			records := req.request.GetResourceLogs()[0].GetScopeLogs()[0].GetLogRecords()
			must.Len(records, 2)
			must.Equal("solidping.audit.member.role_changed", records[0].GetEventName())
			must.Equal("acme-audit",
				req.request.GetResourceLogs()[0].GetResource().GetAttributes()[0].GetValue().GetStringValue())
		})
	}
}

func TestOTLPLogsAuditSinkMaxBatch(t *testing.T) {
	t.Parallel()
	require.Equal(t, 100, OTLPLogsAuditSink{}.MaxBatch())
}

func TestOTLPLogsAuditSinkPartialSuccess(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	srv, got := otlpServer(t, func(w http.ResponseWriter, call int) {
		resp := &collogspb.ExportLogsServiceResponse{}
		if call == 1 {
			resp.PartialSuccess = &collogspb.ExportLogsPartialSuccess{
				RejectedLogRecords: 1, ErrorMessage: "attribute too long",
			}
		}

		protoResponse(t, w, resp)
	})

	target := otlpTarget(models.JSONMap{"url": srv.URL + "/v1/logs"})
	events := []auditstream.WireEvent{auditWireEvent(), auditWireEvent()}

	accepted, err := OTLPLogsAuditSink{}.Deliver(t.Context(), target, events)
	must.Equal(0, accepted, "OTLP does not say which records were refused: nothing is accepted")
	must.ErrorIs(err, ErrOTLPRecordsRejected)
	must.Contains(err.Error(), "the receiver rejected 1 of 2 records: attribute too long")

	// The engine offers one event after a failure.
	accepted, err = OTLPLogsAuditSink{}.Deliver(t.Context(), target, events[:1])
	must.NoError(err)
	must.Equal(1, accepted)
	must.Len((*got)[1].request.GetResourceLogs()[0].GetScopeLogs()[0].GetLogRecords(), 1)
}

func TestOTLPLogsAuditSinkAcceptedBodies(t *testing.T) {
	t.Parallel()

	bodies := map[string]func(w http.ResponseWriter){
		"empty": func(w http.ResponseWriter) { w.WriteHeader(http.StatusOK) },
		"json": func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"partialSuccess":{"rejectedLogRecords":"3"}}`))
		},
		"not protobuf": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		},
		"message without rejection": func(w http.ResponseWriter) {
			raw, _ := proto.Marshal(&collogspb.ExportLogsServiceResponse{
				PartialSuccess: &collogspb.ExportLogsPartialSuccess{ErrorMessage: "attributes truncated"},
			})
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(raw)
		},
	}

	for name, respond := range bodies {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			srv, _ := otlpServer(t, func(w http.ResponseWriter, _ int) { respond(w) })

			accepted, err := OTLPLogsAuditSink{}.Deliver(t.Context(),
				otlpTarget(models.JSONMap{"url": srv.URL}), []auditstream.WireEvent{auditWireEvent()})
			require.NoError(t, err)
			require.Equal(t, 1, accepted)
		})
	}
}

func TestOTLPLogsAuditSinkFailures(t *testing.T) {
	t.Parallel()

	t.Run("503 with Retry-After", func(t *testing.T) {
		t.Parallel()

		must := require.New(t)
		srv, _ := otlpServer(t, func(w http.ResponseWriter, _ int) {
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("collector overloaded"))
		})

		accepted, err := OTLPLogsAuditSink{}.Deliver(t.Context(),
			otlpTarget(models.JSONMap{"url": srv.URL, "secretHeaders": map[string]any{"X-Api-Key": "s3cret"}}),
			[]auditstream.WireEvent{auditWireEvent()})
		must.Equal(0, accepted)

		var statusErr *jobdef.HTTPStatusError
		must.ErrorAs(err, &statusErr)
		must.Equal(http.StatusServiceUnavailable, statusErr.StatusCode)
		must.Equal(2*time.Minute, statusErr.RetryAfter)
		must.Contains(err.Error(), "collector overloaded")
		must.NotContains(err.Error(), "s3cret")
	})

	t.Run("transport error redacts the URL", func(t *testing.T) {
		t.Parallel()

		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL + "/v1/logs?token=s3cret"
		srv.Close()

		_, err := OTLPLogsAuditSink{}.Deliver(t.Context(), otlpTarget(models.JSONMap{"url": url}),
			[]auditstream.WireEvent{auditWireEvent()})
		require.Error(t, err)
		require.NotContains(t, err.Error(), "s3cret")
	})

	t.Run("egress guard refuses a private address", func(t *testing.T) {
		t.Parallel()

		srv, got := otlpServer(t, okResponse)
		target := otlpTarget(models.JSONMap{"url": srv.URL})
		target.Guard = egress.New(false)

		_, err := OTLPLogsAuditSink{}.Deliver(t.Context(), target, []auditstream.WireEvent{auditWireEvent()})
		require.ErrorIs(t, err, ErrSenderURLInvalid)
		require.Empty(t, *got)
	})

	t.Run("missing url", func(t *testing.T) {
		t.Parallel()

		_, err := OTLPLogsAuditSink{}.Deliver(t.Context(), otlpTarget(models.JSONMap{}),
			[]auditstream.WireEvent{auditWireEvent()})
		require.ErrorIs(t, err, ErrOTLPURLNotConfigured)
	})

	t.Run("bad url", func(t *testing.T) {
		t.Parallel()

		_, err := buildOTLPRequest(context.Background(), &otlpLogsSettings{URL: "http://a b\x7f"}, nil)
		require.Error(t, err)
	})
}

func TestOTLPHelpers(t *testing.T) {
	t.Parallel()

	require.True(t, IsReservedOTLPHeader(" content-LENGTH"))
	require.False(t, IsReservedOTLPHeader("Authorization"))
	require.True(t, IsValidOTLPCompression(""))
	require.True(t, IsValidOTLPCompression("none"))
	require.False(t, IsValidOTLPCompression("zstd"))

	sink, ok := AuditSinkFor(models.ConnectionTypeOTLPLogs)
	require.True(t, ok)
	require.IsType(t, OTLPLogsAuditSink{}, sink)
}

func TestOTLPLogsAuditSinkUnencodableEvent(t *testing.T) {
	t.Parallel()

	event := auditWireEvent()
	event.Payload = map[string]any{"bad": func() {}}

	_, err := OTLPLogsAuditSink{}.Deliver(t.Context(), otlpTarget(models.JSONMap{"url": "https://otel.acme.test/v1/logs"}),
		[]auditstream.WireEvent{event})
	require.Error(t, err)
}
