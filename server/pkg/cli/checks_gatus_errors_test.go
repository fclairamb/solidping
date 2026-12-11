package cli

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRenderGatusExportErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	_, err := renderGatusExport([]byte(`not json`))
	r.ErrorContains(err, "parse export document")

	_, err = renderGatusExport([]byte(`{"version": 2, "checks": [{"slug": "b", "type": "browser", "config": {}}]}`))
	r.ErrorContains(err, "convert to gatus")
}

func TestRenderGatusExportWarnings(t *testing.T) {
	t.Parallel()

	out, err := renderGatusExport([]byte(`{"version": 2, "checks": [
		{"slug": "b", "type": "browser", "config": {}},
		{"slug": "p", "type": "icmp", "config": {"host": "gw"}}]}`))
	require.NoError(t, err)
	require.Contains(t, string(out), `"b": skipped: browser checks have no Gatus equivalent`)
}
