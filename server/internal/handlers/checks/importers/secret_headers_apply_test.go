package importers_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestConvertEndpointSealsImportedSecretHeaders checks the apply half of
// GHSA-jccr-gw48-wq9m §2: a credential header from an import document is
// split out of the public config exactly like a hand-written manifest's
// secretHeaders, and the import response never echoes its value.
func TestConvertEndpointSealsImportedSecretHeaders(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	const doc = `endpoints:
  - name: private-api
    url: https://acme.example/api
    interval: 1m
    headers:
      Authorization: Bearer imported-s3cr3t
      Accept: application/json
    conditions:
      - "[STATUS] == 200"
`

	harness := newConvertHarness(t, "")
	rec := harness.post(t, "gatus", false, []byte(doc))
	r.NotContains(rec.Body.String(), "imported-s3cr3t", "the import response must not echo a secret header")

	result := decodeConvert(t, rec)
	r.Equal(1, result.Created)

	check, err := harness.dbSvc.GetCheckByUidOrSlug(t.Context(), harness.org.UID, "private-api")
	r.NoError(err)
	r.NotContains(check.Config, "secretHeaders", "the secret header must not stay in the public config")
	r.Equal(map[string]any{"Accept": "application/json"}, check.Config["headers"])
	// The private side is the same envelope a hand-written manifest gets
	// (plaintext here only because the harness runs without an encryption key).
	r.NotNil(check.ConfigPrivate)
	r.Contains(*check.ConfigPrivate, "imported-s3cr3t")
	r.NotNil(check.ConfigPrivateKeys)
	r.Contains(*check.ConfigPrivateKeys, "secretHeaders")
}
