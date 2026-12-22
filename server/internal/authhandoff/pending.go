package authhandoff

import (
	"context"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/db"
)

// PendingTTL is how long a mobile app sign-in waits for the user to confirm it.
const PendingTTL = 5 * time.Minute

// pendingKeyPrefix keeps pending sign-ins apart from handoff codes: it is part
// of what is hashed into the row key and of what the payload key is derived
// from, so neither kind of secret opens the other kind of row.
const pendingKeyPrefix = "app-sign-in:"

// Pending is a mobile app sign-in whose provider login succeeded and that the
// user has not confirmed yet. It is stored like a handoff code (sealed, single
// use), under a secret that only the browser that did the login holds.
type Pending struct {
	Session *Session `json:"session"`
	// RedirectURI is the app's registered redirect, where the answer goes.
	RedirectURI string `json:"redirectUri"`
	// RefreshExpiresAt is the lifetime the session's refresh token gets back
	// once the user confirms. Until then the token expires with the entry.
	RefreshExpiresAt *time.Time `json:"refreshExpiresAt,omitempty"`
}

// IssuePending stores pending until expiresAt and returns its secret. The
// secret belongs in an HttpOnly cookie, never in a URL: PendingID is what may
// be shown.
func IssuePending(
	ctx context.Context, dbService db.Service, pending *Pending, expiresAt time.Time,
) (string, error) {
	secret, err := newCode()
	if err != nil {
		return "", err
	}

	if err := store(ctx, dbService, pendingKeyPrefix+secret, pending.Session, pending, expiresAt); err != nil {
		return "", err
	}

	return secret, nil
}

// PendingID is the public identifier of the entry secret opens.
func PendingID(secret string) string {
	return HashCode(pendingKeyPrefix + secret)
}

// PeekPending returns the entry secret opens and leaves it in place. An
// unusable secret yields ErrInvalidCode, like Redeem.
func PeekPending(ctx context.Context, dbService db.Service, secret string) (*Pending, error) {
	return loadPending(ctx, secret, dbService.GetAuthHandoffCode)
}

// RedeemPending consumes the entry secret opens and returns it. An unusable
// secret yields ErrInvalidCode, like Redeem.
func RedeemPending(ctx context.Context, dbService db.Service, secret string) (*Pending, error) {
	return loadPending(ctx, secret, dbService.ConsumeAuthHandoffCode)
}

func loadPending(ctx context.Context, secret string, read rowReader) (*Pending, error) {
	if secret == "" || len(secret) > maxCodeLen {
		return nil, ErrInvalidCode
	}

	var pending Pending

	userUID, err := load(ctx, pendingKeyPrefix+secret, read, &pending)
	if err != nil {
		return nil, err
	}

	if pending.Session == nil || pending.Session.UserUID != userUID || !pending.Session.validTokens() {
		return nil, ErrInvalidCode
	}

	return &pending, nil
}

// isPendingKey reports whether a caller-supplied code would address a pending
// sign-in's row. No handoff code looks like that.
func isPendingKey(code string) bool {
	return strings.HasPrefix(code, pendingKeyPrefix)
}
