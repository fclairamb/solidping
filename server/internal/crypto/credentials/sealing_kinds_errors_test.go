package credentials_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"testing"

	"filippo.io/age"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

// customStanza wraps the file key under a stanza type no supported kind uses.
type customStanza struct{}

func (customStanza) Wrap(fileKey []byte) ([]*age.Stanza, error) {
	return []*age.Stanza{{Type: "acme", Args: []string{"x"}, Body: fileKey}}, nil
}

// encryptTo returns the base64 age file of a small payload sealed to recipients.
func encryptTo(t *testing.T, recipients ...age.Recipient) string {
	t.Helper()
	r := require.New(t)

	var buf bytes.Buffer

	writer, err := age.Encrypt(&buf, recipients...)
	r.NoError(err)
	_, err = writer.Write([]byte(`{"a":"b"}`))
	r.NoError(err)
	r.NoError(writer.Close())

	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

// withCT returns envelope with its ciphertext replaced.
func withCT(t *testing.T, envelope, ct string) string {
	t.Helper()

	var raw map[string]any
	require.NoError(t, json.Unmarshal([]byte(envelope), &raw))
	raw["ct"] = ct

	out, err := json.Marshal(raw)
	require.NoError(t, err)

	return string(out)
}

func TestRecipientsKindErrors(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	_, hybrid, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	_, classic, err := credentials.GenerateClassicKeypairForLegacyServer()
	r.NoError(err)

	tests := []struct {
		name       string
		recipients []string
		want       credentials.Kind
		wantErr    error
	}{
		{name: "hybrid", recipients: []string{hybrid}, want: credentials.KindHybrid},
		{name: "classic", recipients: []string{classic}, want: credentials.KindClassic},
		{name: "empty", recipients: nil, wantErr: credentials.ErrNoRecipients},
		{name: "invalid", recipients: []string{hybrid, "age1zzz"}, wantErr: credentials.ErrInvalidRecipient},
		{name: "mixed", recipients: []string{hybrid, classic}, wantErr: credentials.ErrMixedRecipientKinds},
	}

	for _, tt := range tests {
		kind, kindErr := credentials.RecipientsKind(tt.recipients)
		if tt.wantErr != nil {
			r.ErrorIs(kindErr, tt.wantErr, tt.name)

			continue
		}

		r.NoError(kindErr, tt.name)
		r.Equal(tt.want, kind, tt.name)
	}

	r.ErrorIs(credentials.ValidateHybridRecipient("age1zzz"), credentials.ErrInvalidRecipient)
}

func TestIdentityParsingErrors(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	_, err := credentials.IdentityKind("AGE-SECRET-KEY-1QQQ")
	r.ErrorIs(err, credentials.ErrInvalidIdentity, "a malformed classic identity")

	identity, recipient, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	envelope, err := credentials.SealForRecipients([]string{recipient}, map[string]any{"password": "s3cret"})
	r.NoError(err)

	_, err = credentials.UnsealWithIdentities(envelope, identity, "AGE-SECRET-KEY-PQ-1X")
	r.ErrorIs(err, credentials.ErrInvalidIdentity)

	kind, err := credentials.SealedKind(envelope)
	r.NoError(err)
	r.Equal(credentials.KindHybrid, kind)

	_, err = credentials.SealedKind("not an envelope")
	r.ErrorIs(err, credentials.ErrNotSealedEnvelope)
}

// TestUnsealRefusesABadCiphertextHeader: an envelope whose ciphertext is not
// an age file, or whose stanzas are of no supported kind, is refused before
// any decryption.
func TestUnsealRefusesABadCiphertextHeader(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	identity, recipient, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	envelope, err := credentials.SealForRecipients([]string{recipient}, map[string]any{"password": "s3cret"})
	r.NoError(err)

	notAge := withCT(t, envelope, base64.StdEncoding.EncodeToString([]byte("not an age file")))
	_, err = credentials.UnsealWithIdentities(notAge, identity)
	r.ErrorIs(err, credentials.ErrSealedCiphertextHeader)

	unknown := withCT(t, envelope, encryptTo(t, customStanza{}))
	_, err = credentials.UnsealWithIdentities(unknown, identity)
	r.ErrorIs(err, credentials.ErrSealedCiphertextHeader)
}

func TestCiphertextKindErrors(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	_, hybrid, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	hybridRec, err := age.ParseHybridRecipient(hybrid)
	r.NoError(err)

	kind, err := credentials.CiphertextKind(encryptTo(t, hybridRec))
	r.NoError(err)
	r.Equal(credentials.KindHybrid, kind)

	tests := []struct {
		name    string
		ct      string
		wantErr error
	}{
		{name: "not base64", ct: "!!!", wantErr: credentials.ErrSealedCiphertextEncoding},
		{
			name:    "one byte over the limit",
			ct:      base64.StdEncoding.EncodeToString(make([]byte, credentials.MaxSealedCiphertextBytes+1)),
			wantErr: credentials.ErrSealedCiphertextTooLarge,
		},
		{
			name:    "not an age file",
			ct:      base64.StdEncoding.EncodeToString([]byte("not an age file")),
			wantErr: credentials.ErrSealedCiphertextHeader,
		},
		{name: "unknown stanza", ct: encryptTo(t, customStanza{}), wantErr: credentials.ErrSealedCiphertextHeader},
	}

	for _, tt := range tests {
		_, kindErr := credentials.CiphertextKind(tt.ct)
		r.ErrorIs(kindErr, tt.wantErr, tt.name)
	}
}
