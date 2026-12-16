//go:build slowtests

// This file is behind the `slowtests` build tag because it starts a real
// OpenTelemetry Collector through Docker (testcontainers). Excluded from
// `make test` and from both per-PR CI jobs; runs in the nightly `slowtests`
// workflow or via `make test-slow`. See wiki/testing/test-layers.md.

package notifications

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// liveCollectorImage is the contrib distribution (it has the file exporter).
// Overridable so the nightly workflow can pin a mirror.
func liveCollectorImage() string {
	if v := os.Getenv("TEST_OTEL_COLLECTOR_IMAGE"); v != "" {
		return v
	}

	return "otel/opentelemetry-collector-contrib:0.115.1"
}

const liveCollectorConfig = `receivers:
  otlp:
    protocols:
      http:
        endpoint: 0.0.0.0:4318
exporters:
  file:
    path: /etc/otelcol-contrib/audit.json
service:
  pipelines:
    logs:
      receivers: [otlp]
      exporters: [file]
`

// TestLiveOTLPCollectorReceivesAuditBatch exports a batch to a real
// Collector, which writes it with its file exporter; the event uids are read
// back from that file.
//
//nolint:paralleltest // testcontainer lifecycle
func TestLiveOTLPCollectorReceivesAuditBatch(t *testing.T) {
	must := require.New(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)

	ctr, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        liveCollectorImage(),
			Cmd:          []string{"--config=/etc/otelcol-contrib/config.yaml"},
			ExposedPorts: []string{"4318/tcp"},
			Files: []testcontainers.ContainerFile{{
				Reader:            strings.NewReader(liveCollectorConfig),
				ContainerFilePath: "/etc/otelcol-contrib/config.yaml",
				FileMode:          0o644,
			}, {
				// The image has no writable directory: the exporter appends
				// to a file created writable for its non-root user.
				Reader:            strings.NewReader(""),
				ContainerFilePath: "/etc/otelcol-contrib/audit.json",
				FileMode:          0o666,
			}},
			WaitingFor: wait.ForLog("Everything is ready").WithStartupTimeout(3 * time.Minute),
		},
		Started: true,
	})
	if err != nil {
		t.Skipf("collector container unavailable (no Docker or image not pulled): %v", err)
	}
	t.Cleanup(func() { _ = ctr.Terminate(context.Background()) })

	endpoint, err := ctr.PortEndpoint(ctx, "4318/tcp", "http")
	must.NoError(err)

	first, second := auditWireEvent(), auditWireEvent()
	first.UID = "live-otlp-uid-1"
	second.UID = "live-otlp-uid-2"

	target := otlpTarget(models.JSONMap{"url": endpoint + "/v1/logs"})

	accepted, err := OTLPLogsAuditSink{}.Deliver(ctx, target, []auditstream.WireEvent{first, second})
	must.NoError(err)
	must.Equal(2, accepted)

	// The file exporter flushes asynchronously.
	var written string

	must.Eventually(func() bool {
		reader, readErr := ctr.CopyFileFromContainer(ctx, "/etc/otelcol-contrib/audit.json")
		if readErr != nil {
			return false
		}
		defer func() { _ = reader.Close() }()

		raw, _ := io.ReadAll(reader)
		written = string(raw)

		return strings.Contains(written, "live-otlp-uid-2")
	}, time.Minute, time.Second)

	must.Contains(written, "live-otlp-uid-1")
	// event_name is not checked: a Collector older than the OTLP proto that
	// added it drops the field.
	must.Contains(written, "solidping.event.uid")
	must.Contains(written, "solidping-audit")
}
