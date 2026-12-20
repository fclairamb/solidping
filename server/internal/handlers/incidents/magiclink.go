package incidents

// Magic-link ack tokens. The crypto lives in the leaf package
// `incidentlinks` so both this handler and the email sender can use it
// without forming an import cycle. This file just re-exports the bits the
// handler needs under the existing names — keeping the handler's call sites
// unchanged.

import (
	"context"

	"github.com/fclairamb/solidping/server/internal/incidentlinks"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// Re-exported sentinels — the handler matches on these to render the right
// HTML page.
var (
	// ErrAckTokenMalformed mirrors incidentlinks.ErrMalformed.
	ErrAckTokenMalformed = incidentlinks.ErrMalformed
	// ErrAckTokenSignature mirrors incidentlinks.ErrSignature.
	ErrAckTokenSignature = incidentlinks.ErrSignature
	// ErrAckTokenExpired mirrors incidentlinks.ErrExpired.
	ErrAckTokenExpired = incidentlinks.ErrExpired
	// ErrAckTokenIncidentMismatch mirrors incidentlinks.ErrIncidentMismatch.
	ErrAckTokenIncidentMismatch = incidentlinks.ErrIncidentMismatch
	// ErrAckTokenPurposeMismatch mirrors incidentlinks.ErrPurposeMismatch —
	// returned when a well-formed, correctly-signed token is presented here
	// but its purpose segment isn't "ack" (e.g. an unsubscribe token).
	ErrAckTokenPurposeMismatch = incidentlinks.ErrPurposeMismatch
)

// AckTokenPayload re-exports the verified payload type.
type AckTokenPayload = incidentlinks.AckTokenPayload

// VerifyAckToken delegates to incidentlinks.VerifyAckLink.
func VerifyAckToken(
	ctx context.Context, keys signingkeys.Source, expectedIncidentUID, token string,
) (*AckTokenPayload, error) {
	return incidentlinks.VerifyAckLink(ctx, keys, expectedIncidentUID, token)
}
