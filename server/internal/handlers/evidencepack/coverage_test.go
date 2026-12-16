package evidencepack

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/monitoringcoverage"
)

var errClosed = errors.New("closed")

type closedWriter struct{}

func (closedWriter) Write([]byte) (int, error) { return 0, errClosed }

// TestWriteCoverageCSV: the header, a neutralized formula cell, and a failing
// destination reported.
func TestWriteCoverageCSV(t *testing.T) {
	t.Parallel()

	report := &monitoringcoverage.Report{
		Checks: []monitoringcoverage.CheckRouting{{
			CheckUID: "c1", Name: "=SUM(A1)", Type: "http", Routing: monitoringcoverage.RoutingNone,
			Reason: monitoringcoverage.ReasonNoPolicy, Channels: []string{},
		}},
	}

	var out bytes.Buffer
	require.NoError(t, WriteCoverageCSV(&out, report))
	require.Contains(t, out.String(), "kind,subject_uid,subject_name,status,detail,from,to,seconds,actor\n")
	require.NotContains(t, out.String(), ",=SUM")

	require.ErrorIs(t, WriteCoverageCSV(closedWriter{}, report), errClosed)
}
