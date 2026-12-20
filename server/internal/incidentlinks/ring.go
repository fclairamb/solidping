package incidentlinks

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// The ring-aware API (spec 2026-12-20-02). A link is signed with the active key
// of the ring and carries its kid (`<kid>~<token>`); it is verified with the key
// it names only. A link without a kid predates the ring and is verified with the
// legacy key. The functions above take the raw secret and stay the primitives.

// StatusSubscriberTokenTTL is how long a status-page subscriber's unsubscribe
// link works. Every mail sent to the subscriber carries a fresh one, so an
// active subscriber always holds a valid link.
const StatusSubscriberTokenTTL = 365 * 24 * time.Hour

// spsubExpiringFields is the field count of an expiring spsub token:
// spsub|page|sub|exp.
const spsubExpiringFields = 4

func signLink(ctx context.Context, src signingkeys.Source, sign func(secret []byte) string) (string, error) {
	token, err := signingkeys.SignLink(ctx, src, sign)
	if err != nil {
		return "", fmt.Errorf("sign link: %w", err)
	}

	return token, nil
}

// openLink resolves the key of a token. An unknown or expired key is reported
// as ErrSignature, like any other token the server did not sign.
func openLink(ctx context.Context, src signingkeys.Source, token string) ([]byte, string, error) {
	key, bare, err := signingkeys.OpenLink(ctx, src, token)
	if err != nil {
		if errors.Is(err, signingkeys.ErrUnknownKey) {
			return nil, "", ErrSignature
		}

		return nil, "", fmt.Errorf("open link: %w", err)
	}

	return key.Secret, bare, nil
}

// SignAckLink is Sign with the ring's active key.
func SignAckLink(
	ctx context.Context, src signingkeys.Source, incidentUID, recipientEmail string, exp time.Time,
) (string, error) {
	return signLink(ctx, src, func(secret []byte) string { return Sign(secret, incidentUID, recipientEmail, exp) })
}

// AckLinkURL is AckURL with the ring's active key; "" when no key is available.
func AckLinkURL(
	ctx context.Context, src signingkeys.Source, baseURL, orgSlug, incidentUID, recipientEmail string, exp time.Time,
) string {
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" || orgSlug == "" || incidentUID == "" || recipientEmail == "" {
		return ""
	}

	token, err := SignAckLink(ctx, src, incidentUID, recipientEmail, exp)
	if err != nil {
		return ""
	}

	return baseURL + "/api/v1/orgs/" + orgSlug + "/incidents/" + incidentUID + "/ack?token=" + token
}

// VerifyAckLink is Verify with the key the token names.
func VerifyAckLink(
	ctx context.Context, src signingkeys.Source, expectedIncidentUID, token string,
) (*AckTokenPayload, error) {
	secret, bare, err := openLink(ctx, src, token)
	if err != nil {
		return nil, err
	}

	return Verify(secret, expectedIncidentUID, bare)
}

// SignUnsubscribeLink is SignUnsubscribe with the ring's active key.
func SignUnsubscribeLink(
	ctx context.Context, src signingkeys.Source, orgSlug, email, checkUID string, exp time.Time,
) (string, error) {
	return signLink(ctx, src, func(secret []byte) string { return SignUnsubscribe(secret, orgSlug, email, checkUID, exp) })
}

// VerifyUnsubscribeLink is VerifyUnsubscribe with the key the token names.
func VerifyUnsubscribeLink(
	ctx context.Context, src signingkeys.Source, token string,
) (*UnsubscribeTokenPayload, error) {
	secret, bare, err := openLink(ctx, src, token)
	if err != nil {
		return nil, err
	}

	return VerifyUnsubscribe(secret, bare)
}

// SignMattermostActionLink is SignMattermostAction with the ring's active key.
func SignMattermostActionLink(
	ctx context.Context, src signingkeys.Source, orgUID, incidentUID, integrationUID, action string, exp time.Time,
) (string, error) {
	return signLink(ctx, src, func(secret []byte) string {
		return SignMattermostAction(secret, orgUID, incidentUID, integrationUID, action, exp)
	})
}

// VerifyMattermostActionLink is VerifyMattermostAction with the key the token names.
func VerifyMattermostActionLink(
	ctx context.Context, src signingkeys.Source, token string,
) (*MattermostActionTokenPayload, error) {
	secret, bare, err := openLink(ctx, src, token)
	if err != nil {
		return nil, err
	}

	return VerifyMattermostAction(secret, bare)
}

// SignStatusSubscriberLink builds the unsubscribe link token of a status-page
// subscriber with the ring's active key. Unlike the pre-ring token it expires
// (StatusSubscriberTokenTTL): payload = `spsub|<page>|<sub>|<unix-exp>`.
func SignStatusSubscriberLink(
	ctx context.Context, src signingkeys.Source, pageUID, subUID string, exp time.Time,
) (string, error) {
	return signLink(ctx, src, func(secret []byte) string {
		payload := PurposeStatusSubscriberUnsubscribe + "|" + pageUID + "|" + subUID + "|" +
			strconv.FormatInt(exp.Unix(), 10)

		return sign(secret, payload)
	})
}

// VerifyStatusSubscriberLink verifies a status-page subscriber link: the
// expiring shape, or the pre-ring shape with no expiry (verified with the legacy
// key, which itself expires). It returns the page and subscriber UIDs, which are
// trustworthy even with ErrExpired: the signature was checked, so the caller can
// offer the subscriber a fresh link.
func VerifyStatusSubscriberLink(ctx context.Context, src signingkeys.Source, token string) (string, string, error) {
	secret, bare, err := openLink(ctx, src, token)
	if err != nil {
		return "", "", err
	}

	fields, err := verifyExt(secret, bare, PurposeStatusSubscriberUnsubscribe, spsubExpiringFields, true)
	if errors.Is(err, ErrMalformed) {
		fields, err = verifyExt(secret, bare, PurposeStatusSubscriberUnsubscribe, 3, false)
	}

	if len(fields) < 3 {
		return "", "", err
	}

	return fields[1], fields[2], err
}
