package credentials

// Splitting and opening a user notification contact's secret part is one
// operation with one set of rules, exactly like an integration's settings
// (conn_settings.go). A web push subscription's keys.auth is the
// application-server secret that authenticates pushes to that endpoint, and a
// pushover_user value IS a bearer key: both used to live in
// user_contacts.value, which the envelope-encryption registry did not seal.
// These functions put the credential under the org data key and leave only a
// public hint in value.

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// ContactValueSealed reports whether a contact type stores a credential that
// is split out of Value into the sealed value_private column.
func ContactValueSealed(contactType string) bool {
	switch contactType {
	case models.UserContactTypeWebPush, models.UserContactTypePushover:
		return true
	default:
		return false
	}
}

// contactValueMask is what replaces the secret part of a contact value in the
// public column — the same ellipsis the notification package uses for masked
// credential URLs.
const contactValueMask = "…"

// contactValueHintLen is how many runes of a pushover user key the public hint
// shows. Distinct per key — first N runes plus an ellipsis — so the
// (user_uid, organization_uid, type, value) unique index still admits several
// pushover contacts per user, and the startup backfill never collapses two
// rows onto one. Few enough that guessing the rest from it is pointless.
const contactValueHintLen = 8

// MaskSecretContactValue renders the only part of a pushover user key any
// public column may carry: its first contactValueHintLen runes plus an
// ellipsis. A value shorter than the hint is masked whole.
func MaskSecretContactValue(value string) string {
	runes := []rune(value)
	if len(runes) <= contactValueHintLen {
		return contactValueMask
	}

	return string(runes[:contactValueHintLen]) + contactValueMask
}

// SplitContactValue splits a contact's request value into the public form
// stored in user_contacts.value and the private map sealed into
// value_private. hasSecret is false when there is nothing to seal: the value
// is then used as the public form unchanged (non-secret types, or a web push
// subscription without an auth key).
func SplitContactValue(contactType, value string) (public string, private map[string]any, hasSecret bool) {
	switch contactType {
	case models.UserContactTypeWebPush:
		// The subscription arrives as {endpoint, keys:{p256dh, auth}}. The
		// endpoint and p256dh are public (a dashboard "delete subscription"
		// join keys on the endpoint); auth is the secret.
		var sub struct {
			Endpoint string         `json:"endpoint"`
			Keys     map[string]any `json:"keys"`
		}
		if err := json.Unmarshal([]byte(value), &sub); err != nil {
			// Malformed JSON is not a secret leak: nothing to split, keep the
			// value public so the row is still inspectable and deletable.
			return value, nil, false
		}

		auth, ok := sub.Keys["auth"].(string)
		if !ok || auth == "" {
			return value, nil, false
		}

		// Re-marshal without keys.auth. Drop the whole keys object when auth
		// was its only entry, so p256dh-less subscriptions do not carry an
		// empty shell.
		publicKeys := make(map[string]any, len(sub.Keys))
		for k, v := range sub.Keys {
			if k != "auth" {
				publicKeys[k] = v
			}
		}

		publicSub := map[string]any{"endpoint": sub.Endpoint}
		if len(publicKeys) > 0 {
			publicSub["keys"] = publicKeys
		}

		pub, err := json.Marshal(publicSub)
		if err != nil {
			return value, nil, false
		}

		return string(pub), map[string]any{"auth": auth}, true

	case models.UserContactTypePushover:
		return MaskSecretContactValue(value), map[string]any{"value": value}, true

	default:
		return value, nil, false
	}
}

// MergeContactValue reassembles the full contact value from its public form
// and the opened private map. It is the inverse of SplitContactValue.
func MergeContactValue(contactType, public string, private map[string]any) (string, error) {
	switch contactType {
	case models.UserContactTypeWebPush:
		if auth, ok := private["auth"].(string); ok && auth != "" {
			var sub map[string]any
			if err := json.Unmarshal([]byte(public), &sub); err != nil {
				return "", fmt.Errorf("parse public web push subscription: %w", err)
			}

			keys, _ := sub["keys"].(map[string]any)
			if keys == nil {
				keys = map[string]any{}
			}
			keys["auth"] = auth
			sub["keys"] = keys

			full, err := json.Marshal(sub)
			if err != nil {
				return "", fmt.Errorf("marshal web push subscription: %w", err)
			}

			return string(full), nil
		}

		return public, nil

	case models.UserContactTypePushover:
		if value, ok := private["value"].(string); ok && value != "" {
			return value, nil
		}

		return public, nil

	default:
		return public, nil
	}
}

// SealContactValue splits a contact value and seals the secret part: an
// AES-GCM envelope under the org data key when a credentials service is
// enabled, a clearly-marked plaintext envelope otherwise (the documented
// no-master-key fallback — same policy as SealConnectionSettings).
// Returns the public form for value and the envelope for value_private
// (nil when there is nothing to seal).
func SealContactValue(
	ctx context.Context, creds Service, contactType, orgUID, value string,
) (string, *string, error) {
	public, private, hasSecret := SplitContactValue(contactType, value)
	if !hasSecret {
		return public, nil, nil
	}

	var envelope string
	var err error

	if creds != nil && creds.Enabled() {
		envelope, err = creds.EncryptForOrg(ctx, orgUID, private)
		if err != nil {
			return "", nil, fmt.Errorf("encrypt contact value: %w", err)
		}
	} else {
		envelope, err = SealPlaintext(private)
		if err != nil {
			return "", nil, fmt.Errorf("seal plaintext contact value: %w", err)
		}
	}

	return public, &envelope, nil
}

// OpenContactValue returns the full contact value, decrypting the sealed
// envelope of value_private when there is one. Mirrors OpenConnectionSettings:
//
//   - no private envelope → Value as-is (pre-fix rows keep working, no
//     migration required);
//   - a plaintext envelope → opened with no key at all;
//   - a sealed envelope → needs a usable credentials service, else
//     ErrEncryptionDisabled.
//
// The input row is never mutated.
func OpenContactValue(ctx context.Context, creds Service, contact *models.UserContact) (string, error) {
	if contact == nil {
		return "", nil
	}

	if contact.ValuePrivate == nil || *contact.ValuePrivate == "" {
		return contact.Value, nil
	}

	envelope := *contact.ValuePrivate

	if !RequiresKey(envelope) {
		private, err := OpenPlaintext(envelope)
		if err != nil {
			return "", fmt.Errorf("open plaintext contact value %s: %w", contact.UID, err)
		}

		return MergeContactValue(contact.Type, contact.Value, private)
	}

	// A nil service can open nothing, so it always fails here.
	if creds == nil || !creds.Enabled() {
		return "", fmt.Errorf("decrypt contact %s: %w", contact.UID, ErrEncryptionDisabled)
	}

	private, err := creds.DecryptForOrg(ctx, contact.OrganizationUID, envelope)
	if err != nil {
		return "", fmt.Errorf("decrypt contact %s: %w", contact.UID, err)
	}

	return MergeContactValue(contact.Type, contact.Value, private)
}
