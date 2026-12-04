package usage_test

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/usage"
)

//nolint:paralleltest // sets the process-wide version
func TestEnsureIdentityFreshInstall(t *testing.T) {
	setVersion(t, "1.2.3")

	svc := newDB(t)
	require.NoError(t, svc.CreateOrganization(t.Context(), models.NewOrganization("acme", "Acme")))

	now := time.Now()
	identity, err := usage.EnsureIdentity(t.Context(), svc, now)
	require.NoError(t, err)
	require.NotEmpty(t, identity.InstallUID)
	require.Equal(t, "1.2.3", identity.FirstVersion)
	require.WithinDuration(t, now, identity.EnrolledAt, 2*time.Second)
	require.WithinDuration(t, now, identity.FirstInstalledAt, 2*time.Second)

	again, err := usage.EnsureIdentity(t.Context(), svc, now.Add(48*time.Hour))
	require.NoError(t, err)
	require.Equal(t, identity, again)
}

//nolint:paralleltest // sets the process-wide version
func TestEnsureIdentityConcurrent(t *testing.T) {
	setVersion(t, "1.2.3")

	svc := newDB(t)
	uids := make([]string, 8)

	var wg sync.WaitGroup

	for i := range uids {
		wg.Add(1)

		go func() {
			defer wg.Done()

			identity, err := usage.EnsureIdentity(t.Context(), svc, time.Now())
			if err == nil {
				uids[i] = identity.InstallUID
			}
		}()
	}

	wg.Wait()

	require.NotEmpty(t, uids[0])

	for _, uid := range uids {
		require.Equal(t, uids[0], uid)
	}
}

//nolint:paralleltest // sets the process-wide version
func TestEnsureIdentityPreexistingInstall(t *testing.T) {
	setVersion(t, "1.2.3")

	svc := newDB(t)
	org := models.NewOrganization("acme", "Acme")
	org.CreatedAt = time.Now().Add(-30 * 24 * time.Hour)
	require.NoError(t, svc.CreateOrganization(t.Context(), org))

	identity, err := usage.EnsureIdentity(t.Context(), svc, time.Now())
	require.NoError(t, err)
	require.Empty(t, identity.FirstVersion)
	require.WithinDuration(t, org.CreatedAt, identity.FirstInstalledAt, 2*time.Second)
}

func TestReadIdentityAbsent(t *testing.T) {
	t.Parallel()

	identity, err := usage.ReadIdentity(t.Context(), newDB(t))
	require.NoError(t, err)
	require.Nil(t, identity)
}
