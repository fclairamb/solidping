package checks_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

// A URL pasted as the host is stored as the host alone: every run would
// otherwise fail to resolve "https://...".
func TestPastedURLIsStoredAsHost(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, dbSvc, org := setupDiscoveryService(t)

	created, err := svc.CreateCheck(t.Context(), org.Slug, checks.CreateCheckRequest{
		Type: "ssl", Config: map[string]any{"host": "https://www.acme.com:8443/login"},
	})
	r.NoError(err)
	r.Equal("www.acme.com", created.Config["host"])
	r.EqualValues(8443, created.Config["port"])

	patch := map[string]any{"host": "https://status.acme.com/"}
	_, err = svc.UpdateCheck(t.Context(), org.Slug, created.UID, &checks.UpdateCheckRequest{Config: &patch})
	r.NoError(err)

	stored, err := dbSvc.GetCheckByUidOrSlug(t.Context(), org.UID, created.UID)
	r.NoError(err)
	r.Equal("status.acme.com", stored.Config["host"])

	// A URL without a host is refused, on update as on create.
	bad := map[string]any{"host": "https://"}
	_, err = svc.UpdateCheck(t.Context(), org.Slug, created.UID, &checks.UpdateCheckRequest{Config: &bad})

	var cfgErr *checkerdef.ConfigError

	r.ErrorAs(err, &cfgErr)
	r.Equal("host", cfgErr.Parameter)
}

func TestBareResolverIsStoredWithPort(t *testing.T) {
	t.Parallel()

	svc, _, org := setupDiscoveryService(t)

	for _, req := range []checks.CreateCheckRequest{
		{Type: "dns", Config: map[string]any{"host": "acme.com", "nameserver": "2001:db8::1"}},
		{Type: "dnsbl", Config: map[string]any{"target": "mail.acme.com", "nameserver": "2001:db8::1"}},
	} {
		created, err := svc.CreateCheck(t.Context(), org.Slug, req)
		require.NoError(t, err)
		require.Equal(t, "[2001:db8::1]:53", created.Config["nameserver"])
	}
}
