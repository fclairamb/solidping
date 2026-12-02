package credentials_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

func TestKeyKind(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	hybridID, hybrid, err := credentials.GenerateSealingKeypair()
	r.NoError(err)
	r.True(strings.HasPrefix(hybrid, "age1pq1"))
	r.True(strings.HasPrefix(hybridID, "AGE-SECRET-KEY-PQ-1"))

	classicID, classic, err := credentials.GenerateClassicKeypairForLegacyServer()
	r.NoError(err)

	kind, err := credentials.KeyKind(hybrid)
	r.NoError(err)
	r.Equal(credentials.KindHybrid, kind)

	kind, err = credentials.KeyKind(classic)
	r.NoError(err)
	r.Equal(credentials.KindClassic, kind)

	kind, err = credentials.IdentityKind(hybridID)
	r.NoError(err)
	r.Equal(credentials.KindHybrid, kind)

	kind, err = credentials.IdentityKind(classicID)
	r.NoError(err)
	r.Equal(credentials.KindClassic, kind)

	// A prefix match alone never validates.
	for _, bad := range []string{"age1pq1", "age1pq1qqqq", hybrid[:len(hybrid)-1], "age1zzz", "", "AGE-SECRET-KEY-PQ-1X"} {
		_, badErr := credentials.KeyKind(bad)
		r.ErrorIs(badErr, credentials.ErrInvalidRecipient, bad)
	}

	_, err = credentials.IdentityKind("AGE-SECRET-KEY-PQ-1QQQ")
	r.ErrorIs(err, credentials.ErrInvalidIdentity)

	r.NoError(credentials.ValidateHybridRecipient(hybrid))
	r.ErrorIs(credentials.ValidateHybridRecipient(classic), credentials.ErrClassicKey)

	strength, err := credentials.SealingKeyStrength(hybrid)
	r.NoError(err)
	r.Equal(credentials.SealingKeyHybrid, strength)

	strength, err = credentials.SealingKeyStrength(classic)
	r.NoError(err)
	r.Equal(credentials.SealingKeyClassic, strength)

	recipient, err := credentials.RecipientOf(classicID)
	r.NoError(err)
	r.Equal(classic, recipient)
}

func TestSealForRecipientsKinds(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	hybridID, hybrid, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	_, hybrid2, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	classicID, classic, err := credentials.GenerateClassicKeypairForLegacyServer()
	r.NoError(err)

	_, err = credentials.SealForRecipients([]string{hybrid, classic}, map[string]any{"a": "b"})
	r.ErrorIs(err, credentials.ErrMixedRecipientKinds)

	_, err = credentials.RecipientsKind([]string{classic, hybrid})
	r.ErrorIs(err, credentials.ErrMixedRecipientKinds)

	hybridEnv, err := credentials.SealForRecipients([]string{hybrid, hybrid2}, map[string]any{"a": "b"})
	r.NoError(err)
	r.Contains(hybridEnv, `"alg":"age-mlkem768x25519"`)

	kind, err := credentials.SealedKind(hybridEnv)
	r.NoError(err)
	r.Equal(credentials.KindHybrid, kind)

	got, err := credentials.UnsealWithIdentities(hybridEnv, classicID, hybridID)
	r.NoError(err)
	r.Equal("b", got["a"])

	// Classic keys still seal and open (existing blobs, older agents).
	classicEnv, err := credentials.SealForRecipients([]string{classic}, map[string]any{"a": "c"})
	r.NoError(err)
	r.Contains(classicEnv, `"alg":"age-x25519"`)

	got, err = credentials.UnsealWithIdentity(classicID, classicEnv)
	r.NoError(err)
	r.Equal("c", got["a"])

	// An envelope whose alg does not match its stanzas is refused.
	var env map[string]any
	r.NoError(json.Unmarshal([]byte(hybridEnv), &env))
	env["alg"] = "age-x25519"
	forged, err := json.Marshal(env)
	r.NoError(err)

	_, err = credentials.UnsealWithIdentity(hybridID, string(forged))
	r.ErrorIs(err, credentials.ErrSealedAlgMismatch)

	// An unknown alg is not a sealed envelope.
	env["alg"] = "age-other"
	forged, err = json.Marshal(env)
	r.NoError(err)
	r.False(credentials.IsSealedEnvelope(string(forged)))

	// A re-wrap to hybrid keys moves the alg.
	fps, ct, err := credentials.SealForClient([]string{hybrid}, map[string]any{"a": "d"})
	r.NoError(err)

	rewrapped, err := credentials.RewrapSealedEnvelope(classicEnv, credentials.KindHybrid, fps, ct)
	r.NoError(err)

	kind, err = credentials.SealedKind(rewrapped)
	r.NoError(err)
	r.Equal(credentials.KindHybrid, kind)
}

// TestSealForRecipientsTooLarge: past 64 KiB (about 40 hybrid agent keys), a
// per-agent region must use a shared region key.
func TestSealForRecipientsTooLarge(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	recipients := make([]string, 0, 48)

	for range 48 {
		_, recipient, err := credentials.GenerateSealingKeypair()
		r.NoError(err)

		recipients = append(recipients, recipient)
	}

	_, err := credentials.SealForRecipients(recipients, map[string]any{"a": "b"})
	r.ErrorIs(err, credentials.ErrSealedTooLargeForRecipients)
	r.Contains(err.Error(), "shared region key")
}

// TestNoClassicKeyGeneration: no non-test file generates a classic X25519
// key, except the legacy-server fallback of a new agent (issue #1177 part C).
func TestNoClassicKeyGeneration(t *testing.T) {
	t.Parallel()

	root := "../../.."
	allowed := filepath.Join("internal", "crypto", "credentials", "sealing.go")

	var offenders []string

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}

		count := strings.Count(string(raw), "age.GenerateX25519Identity(")
		rel, _ := filepath.Rel(root, path)

		if rel == allowed {
			count-- // GenerateClassicKeypairForLegacyServer
		}

		if count > 0 {
			offenders = append(offenders, rel)
		}

		return nil
	})
	require.NoError(t, err)
	require.Empty(t, offenders, "only GenerateClassicKeypairForLegacyServer may generate a classic key")
}

// wrapOnly hides WrapWithLabels, the only way to make age seal to a hybrid
// and a classic key at once: what a hostile client could send.
type wrapOnly struct{ recipient age.Recipient }

func (w wrapOnly) Wrap(fileKey []byte) ([]*age.Stanza, error) {
	return w.recipient.Wrap(fileKey)
}

// TestValidateSealedCiphertextRefusesMixedStanzas: a client-sealed file
// mixing classic and hybrid stanzas is refused whatever the kind asked.
func TestValidateSealedCiphertextRefusesMixedStanzas(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	_, hybrid, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	_, classic, err := credentials.GenerateClassicKeypairForLegacyServer()
	r.NoError(err)

	hybridRec, err := age.ParseHybridRecipient(hybrid)
	r.NoError(err)

	//nolint:staticcheck // a classic key, on purpose
	classicRec, err := age.ParseX25519Recipient(classic)
	r.NoError(err)

	var buf bytes.Buffer

	writer, err := age.Encrypt(&buf, wrapOnly{hybridRec}, classicRec)
	r.NoError(err)
	_, err = writer.Write([]byte(`{"a":"b"}`))
	r.NoError(err)
	r.NoError(writer.Close())

	ct := base64.StdEncoding.EncodeToString(buf.Bytes())

	for _, kind := range []credentials.Kind{credentials.KindClassic, credentials.KindHybrid} {
		r.ErrorIs(credentials.ValidateSealedCiphertext(ct, kind, 2), credentials.ErrSealedCiphertextHeader, kind)
	}

	_, err = credentials.CiphertextKind(ct)
	r.ErrorIs(err, credentials.ErrSealedCiphertextHeader)
}
