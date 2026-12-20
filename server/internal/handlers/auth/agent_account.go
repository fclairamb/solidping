package auth

import (
	"fmt"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// AI agent accounts (spec 2026-12-11-12). The service-account user of an AI
// agent integration holds scoped tokens created from the integration page and
// nothing else: every path that signs a person in refuses it, so it never
// gets a session, a password reset or an invitation.

// ErrAgentAccount refuses to sign in the user of an AI agent. It wraps
// ErrInvalidCredentials so every login path answers as for a wrong password.
var ErrAgentAccount = fmt.Errorf("%w: an AI agent account cannot sign in", ErrInvalidCredentials)

// refuseAgentAccount returns ErrAgentAccount for the user of an AI agent.
func refuseAgentAccount(user *models.User) error {
	if user.IsAgent() {
		return ErrAgentAccount
	}

	return nil
}
