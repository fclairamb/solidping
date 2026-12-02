package checks_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

// A client-sealed blob must match its recipients' key kind (issue #1177
// part C).

// TestBrowserSealedKindRefusals: a classic blob for a hybrid recipient is
// invalid, and recipients of both kinds cannot take one blob.
func TestBrowserSealedKindRefusals(t *testing.T) {
	t.Parallel()

	t.Run("classic blob for hybrid recipients", func(t *testing.T) {
		t.Parallel()

		svc, _, org, keys := setupBrowserSealing(t, sqliteSealingEnv)

		_, classic, err := credentials.GenerateClassicKeypairForLegacyServer()
		require.NoError(t, err)

		sealed := clientSeal(t, map[string]any{"basicAuth": "alice:hunter2"}, classic)
		sealed.Fingerprints = []string{credentials.RecipientFingerprint(keys.X25519Recipient)}

		_, err = svc.CreateCheck(t.Context(), org.Slug, sealedCheckRequest("classic-blob", sealed, sealTestRegion))
		require.ErrorIs(t, err, checks.ErrSealedSecretsInvalid)
	})

	t.Run("recipients of both kinds", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		svc, dbSvc, org, keys := setupBrowserSealing(t, sqliteSealingEnv)

		// @dc2 holds an agent with a classic key only.
		_, classic, err := credentials.GenerateClassicKeypairForLegacyServer()
		r.NoError(err)

		legacy := models.NewAgent(org.UID, "@dc2", "legacy", "ed-legacy", classic, "fp-legacy")
		_, err = dbSvc.DB().NewInsert().Model(legacy).Exec(t.Context())
		r.NoError(err)

		// Two stanzas, listed under the two recipients' fingerprints.
		other, err := agentcrypto.GenerateAgentKeys()
		r.NoError(err)

		sealed := clientSeal(t, map[string]any{"basicAuth": "alice:hunter2"},
			keys.X25519Recipient, other.X25519Recipient)
		sealed.Fingerprints = []string{
			credentials.RecipientFingerprint(keys.X25519Recipient), credentials.RecipientFingerprint(classic),
		}

		_, err = svc.CreateCheck(t.Context(), org.Slug, sealedCheckRequest("mixed-kinds", sealed, sealTestRegion, "@dc2"))
		r.ErrorIs(err, credentials.ErrMixedRecipientKinds)
	})
}
