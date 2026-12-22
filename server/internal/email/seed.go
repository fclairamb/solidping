package email

import (
	"context"
	"errors"
	"log/slog"
	"net/mail"
	"strings"
	"sync/atomic"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/defaults"
)

// ErrSeedAddress is returned when every recipient is the published seed
// address (defaults.Email): its mailbox belongs to the SolidPing project, not
// to the operator of a self-hosted instance. It is an error, never a silent
// drop, so that no caller records the mail as delivered.
var ErrSeedAddress = errors.New(
	"the default admin address " + defaults.Email + " receives no email: change it to receive emails")

// seedAddressWarning is the log line of every email withheld from the seed.
const seedAddressWarning = "Email not sent to the default admin address: change it to receive emails"

// seedAddressAllowed is true on a SaaS deployment only, where the project
// operates the instance and owns the mailbox. Unset, the seed is blocked.
//
//nolint:gochecknoglobals // process-wide by design, set once at startup
var seedAddressAllowed atomic.Bool

// SetDeploymentMode records the deployment mode (config.Config.Deployment.Mode)
// for IsBlockedSeedAddress. Called once at startup.
func SetDeploymentMode(mode string) {
	seedAddressAllowed.Store(mode == config.DeploymentModeSaaS)
}

// IsBlockedSeedAddress reports whether address is the seeded admin address,
// which receives no email outside a SaaS deployment.
func IsBlockedSeedAddress(address string) bool {
	return !seedAddressAllowed.Load() && isSeedAddress(address)
}

// isSeedAddress compares the parsed address, so "Admin <ADMIN@solidping.io>"
// matches too.
func isSeedAddress(address string) bool {
	parsed, err := mail.ParseAddress(strings.TrimSpace(address))

	return err == nil && strings.EqualFold(parsed.Address, defaults.Email)
}

// CanReceive reports whether an email may be queued for address: it parses and
// is not the blocked seed. The reason of a refusal is logged with attrs, except
// for an empty address (an account without one). Every producer of email jobs
// calls it, so no job is created for an address that cannot be served.
func CanReceive(ctx context.Context, logger *slog.Logger, address string, attrs ...any) bool {
	if strings.TrimSpace(address) == "" {
		return false
	}

	if !ValidAddress(address) {
		logger.With(attrs...).WarnContext(ctx, "Email skipped: invalid recipient address",
			"recipient", RedactAddress(address))

		return false
	}

	if IsBlockedSeedAddress(address) {
		logger.With(attrs...).WarnContext(ctx, seedAddressWarning)

		return false
	}

	return true
}

// WithoutSeedAddress returns addresses without the blocked seed, and whether
// it was there. The input is never modified.
func WithoutSeedAddress(addresses []string) ([]string, bool) {
	kept := make([]string, 0, len(addresses))

	for _, address := range addresses {
		if !IsBlockedSeedAddress(address) {
			kept = append(kept, address)
		}
	}

	return kept, len(kept) != len(addresses)
}

// withoutSeedRecipients returns msg without the blocked seed in To, CC and
// BCC: msg itself when it is not there, a copy otherwise. ErrSeedAddress means
// that no To is left.
func withoutSeedRecipients(ctx context.Context, logger *slog.Logger, msg *Message) (*Message, error) {
	toAddrs, inTo := WithoutSeedAddress(msg.Recipients.To)
	ccAddrs, inCC := WithoutSeedAddress(msg.Recipients.CC)
	bccAddrs, inBCC := WithoutSeedAddress(msg.Recipients.BCC)

	if !inTo && !inCC && !inBCC {
		return msg, nil
	}

	logger.WarnContext(ctx, seedAddressWarning, "subject", msg.Subject)

	if len(toAddrs) == 0 {
		return nil, ErrSeedAddress
	}

	filtered := *msg
	filtered.Recipients.To = toAddrs
	filtered.Recipients.CC = ccAddrs
	filtered.Recipients.BCC = bccAddrs

	return &filtered, nil
}
