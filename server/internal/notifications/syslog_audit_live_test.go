//go:build slowtests

// This file is behind the `slowtests` build tag because it starts a real
// syslog-ng through Docker (testcontainers). Excluded from `make test` and
// from both per-PR CI jobs; runs in the nightly `slowtests` workflow or via
// `make test-slow`. See wiki/testing/test-layers.md.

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

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// liveSyslogImage is overridable so the nightly workflow can pin a mirror.
func liveSyslogImage() string {
	if v := os.Getenv("TEST_SYSLOG_NG_IMAGE"); v != "" {
		return v
	}

	return "balabit/syslog-ng:4.10.2"
}

// The syslog() source takes RFC 5424 with octet-counted framing over TCP;
// the destination writes each MSG (the JSON event) on its own line.
const liveSyslogConfig = `@version: 4.10
source s_net { syslog(transport("tcp") port(601)); };
destination d_file { file("/var/log/solidping-audit.jsonl" template("${PROGRAM} ${MSGID} ${MSG}\n")); };
log { source(s_net); destination(d_file); };
`

// TestLiveSyslogNGReceivesAuditBatch writes a batch to a real syslog-ng over
// plain TCP; the event uids are read back from the file it writes.
//
//nolint:paralleltest // testcontainer lifecycle
func TestLiveSyslogNGReceivesAuditBatch(t *testing.T) {
	must := require.New(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)

	ctr, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        liveSyslogImage(),
			ExposedPorts: []string{"601/tcp"},
			Files: []testcontainers.ContainerFile{{
				Reader:            strings.NewReader(liveSyslogConfig),
				ContainerFilePath: "/etc/syslog-ng/syslog-ng.conf",
				FileMode:          0o644,
			}},
			WaitingFor: wait.ForListeningPort("601/tcp").WithStartupTimeout(3 * time.Minute),
		},
		Started: true,
	})
	if err != nil {
		t.Skipf("syslog-ng container unavailable (no Docker or image not pulled): %v", err)
	}
	t.Cleanup(func() { _ = ctr.Terminate(context.Background()) })

	host, err := ctr.Host(ctx)
	must.NoError(err)
	port, err := ctr.MappedPort(ctx, "601/tcp")
	must.NoError(err)

	events := syslogEvents("live-syslog-uid-1", "live-syslog-uid-2")
	target := syslogTarget("chan-live", models.JSONMap{
		"host": host, "port": float64(port.Num()), "transport": "tcp",
	})

	accepted, err := SyslogAuditSink{}.Deliver(ctx, target, events)
	must.NoError(err)
	must.Equal(2, accepted)

	var written string

	must.Eventually(func() bool {
		reader, readErr := ctr.CopyFileFromContainer(ctx, "/var/log/solidping-audit.jsonl")
		if readErr != nil {
			return false
		}
		defer func() { _ = reader.Close() }()

		raw, _ := io.ReadAll(reader)
		written = string(raw)

		return strings.Contains(written, "live-syslog-uid-2")
	}, time.Minute, time.Second)

	must.Contains(written, "live-syslog-uid-1")
	must.Contains(written, `solidping member.role_changed {"uid":"live-syslog-uid-1"`)
}
