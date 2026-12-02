package agentws

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestSealingFingerprintsOf: an agent with no sealing key reports none; one
// with a key reports its fingerprint.
func TestSealingFingerprintsOf(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.Nil(sealingFingerprintsOf(&models.Agent{}))

	_, recipient, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	fps := sealingFingerprintsOf(&models.Agent{SealingPublicKey: recipient})
	r.NotNil(fps)
	r.Equal(credentials.RecipientFingerprint(recipient), fps.Current)
	r.Empty(fps.Next)
	r.Empty(fps.Previous)
}
