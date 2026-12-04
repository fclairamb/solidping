package usage

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/version"
)

// app_settings keys of the usage ping.
const (
	KeyInstallUID      = "usage.install_uid"
	KeyEnrolledAt      = "usage.enrolled_at"
	KeyFirstInstalled  = "usage.first_installed_at"
	KeyFirstVersion    = "usage.first_version"
	KeyLastSentAt      = "usage.last_sent_at"
	KeyLastStatus      = "usage.last_status"
	preexistingOrgAge  = time.Hour
	identityTimeFormat = time.RFC3339
)

// Identity is the permanent identity of an install.
type Identity struct {
	InstallUID       string
	EnrolledAt       time.Time
	FirstInstalledAt time.Time
	FirstVersion     string
}

func identityKeys() []string {
	return []string{KeyInstallUID, KeyEnrolledAt, KeyFirstInstalled, KeyFirstVersion}
}

// EnsureIdentity creates the identity when absent and returns the stored one.
// Safe when several nodes boot together: the insert keeps the first writer's
// values and every caller reads them back.
func EnsureIdentity(ctx context.Context, svc db.Service, now time.Time) (*Identity, error) {
	existing, err := svc.GetAppSettings(ctx, identityKeys())
	if err != nil {
		return nil, fmt.Errorf("read usage identity: %w", err)
	}

	if existing[KeyInstallUID] == "" {
		fresh, buildErr := newIdentityValues(ctx, svc, now)
		if buildErr != nil {
			return nil, buildErr
		}

		if err = svc.CreateAppSettingsIfAbsent(ctx, fresh); err != nil {
			return nil, fmt.Errorf("create usage identity: %w", err)
		}
	}

	return ReadIdentity(ctx, svc)
}

func newIdentityValues(ctx context.Context, svc db.Service, now time.Time) (map[string]string, error) {
	firstInstalled := now
	firstVersion := version.Get().Version

	counts, err := svc.GetUsageCounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("read usage counts: %w", err)
	}

	if oldest := counts.OldestOrgCreatedAt; oldest != nil && now.Sub(*oldest) > preexistingOrgAge {
		// An install that predates this feature: its first version is unknown.
		firstInstalled = *oldest
		firstVersion = ""
	}

	return map[string]string{
		KeyInstallUID:     uuid.NewString(),
		KeyEnrolledAt:     now.UTC().Format(identityTimeFormat),
		KeyFirstInstalled: firstInstalled.UTC().Format(identityTimeFormat),
		KeyFirstVersion:   firstVersion,
	}, nil
}

// ReadIdentity returns the stored identity, or nil when none exists yet. It
// never writes.
func ReadIdentity(ctx context.Context, svc db.Service) (*Identity, error) {
	values, err := svc.GetAppSettings(ctx, identityKeys())
	if err != nil {
		return nil, fmt.Errorf("read usage identity: %w", err)
	}

	if values[KeyInstallUID] == "" {
		return nil, nil //nolint:nilnil // nil means "no identity yet"
	}

	identity := &Identity{InstallUID: values[KeyInstallUID], FirstVersion: values[KeyFirstVersion]}
	identity.EnrolledAt, _ = time.Parse(identityTimeFormat, values[KeyEnrolledAt])
	identity.FirstInstalledAt, _ = time.Parse(identityTimeFormat, values[KeyFirstInstalled])

	return identity, nil
}
