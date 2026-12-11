package cli

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRenderGatusExportV2 feeds the export wire format the server returns
// (v2: a defaults block, `disabled` instead of `enabled`) to the Gatus export.
func TestRenderGatusExportV2(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	out, err := renderGatusExport([]byte(`{
		"version": 2,
		"organization": "acme",
		"secrets": "stripped",
		"defaults": {"period": "2m"},
		"checks": [
			{"name": "API", "slug": "api", "type": "http", "config": {"url": "https://acme.com", "expected_status": 200}},
			{"name": "DB", "slug": "db", "type": "tcp", "disabled": true, "period": "30s",
			 "config": {"host": "db.acme.com", "port": 5432}}
		]
	}`))
	r.NoError(err)

	text := string(out)
	r.Contains(text, `from the SolidPing organization "acme"`)
	r.Contains(text, "url: https://acme.com\n    interval: 2m\n")
	r.Contains(text, "'[STATUS] == 200'")
	r.Contains(text, "enabled: false\n    url: tcp://db.acme.com:5432\n    interval: 30s\n")
}
