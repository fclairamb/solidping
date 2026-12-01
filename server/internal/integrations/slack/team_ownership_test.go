package slack

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

var errBoom = errors.New("boom")

// failingDB makes selected db calls fail, everything else hits the real db.
type failingDB struct {
	db.Service

	failListChannels           bool
	failListChannelsByProperty bool
	failGetOrganization        bool
}

func (f *failingDB) ListChannels(
	ctx context.Context, filter *models.ListIntegrationsFilter,
) ([]*models.Integration, error) {
	if f.failListChannels {
		return nil, errBoom
	}

	return f.Service.ListChannels(ctx, filter)
}

func (f *failingDB) ListChannelsByProperty(
	ctx context.Context, connType, key, value string,
) ([]*models.Integration, error) {
	if f.failListChannelsByProperty {
		return nil, errBoom
	}

	return f.Service.ListChannelsByProperty(ctx, connType, key, value)
}

func (f *failingDB) GetOrganization(ctx context.Context, uid string) (*models.Organization, error) {
	if f.failGetOrganization {
		return nil, errBoom
	}

	return f.Service.GetOrganization(ctx, uid)
}

// seedTeamConnections creates a genuine connection, a forged one, one without
// team_id and one without any token.
func seedTeamConnections(
	ctx context.Context, t *testing.T, svc *Service,
) (*models.Integration, *models.Integration, *models.Integration) {
	t.Helper()

	orgs := make([]*models.Organization, 0, 4)

	for _, slug := range []string{"genuine", "forged", "notoken", "noteam"} {
		org := models.NewOrganization(slug, slug)
		require.NoError(t, svc.db.CreateOrganization(ctx, org))

		orgs = append(orgs, org)
	}

	now := time.Now().Add(-time.Hour)

	genuine := slackConnectionFixture(orgs[0].UID, now)
	forged := slackConnectionFixtureWithToken(orgs[1].UID, memberTeamID, authTestTokenPrefix+attackerTeamID, now)
	noToken := slackConnectionFixtureWithToken(orgs[2].UID, memberTeamID, "", now)
	noTeam := slackConnectionFixtureWithToken(orgs[3].UID, "", authTestTokenPrefix+attackerTeamID, now)

	for _, conn := range []*models.Integration{genuine, forged, noToken, noTeam} {
		require.NoError(t, svc.db.CreateChannel(ctx, conn))
	}

	return genuine, forged, noToken
}

func TestMismatchedTeamConnectionsSkipsUncheckable(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	_, forged, _ := seedTeamConnections(ctx, t, svc)

	mismatched, err := svc.MismatchedTeamConnections(ctx)
	r.NoError(err)
	r.Len(mismatched, 1, "only the forged connection is reported")
	r.Equal(forged.UID, mismatched[0].UID)
}

func TestMismatchedTeamConnectionsListError(t *testing.T) {
	t.Parallel()

	ctx, svc := setupInstallService(t, memberTeamID, nil)
	svc.db = &failingDB{Service: svc.db, failListChannels: true}

	_, err := svc.MismatchedTeamConnections(ctx)
	require.ErrorIs(t, err, errBoom)
}

func TestMismatchedTeamConnectionsCanceledContext(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	seedTeamConnections(ctx, t, svc)

	canceled, cancel := context.WithCancel(ctx)
	cancel()

	_, err := svc.MismatchedTeamConnections(canceled)
	r.ErrorIs(err, context.Canceled)
}

func TestConnectionHoldsTeam(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	genuine, forged, noToken := seedTeamConnections(ctx, t, svc)

	r.True(svc.connectionHoldsTeam(ctx, genuine, memberTeamID))
	r.False(svc.connectionHoldsTeam(ctx, forged, memberTeamID), "token belongs to another workspace")
	r.False(svc.connectionHoldsTeam(ctx, noToken, memberTeamID), "no token cannot attest anything")
}

func TestOldestConnectedOrgErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	seedTeamConnections(ctx, t, svc)

	realDB := svc.db

	svc.db = &failingDB{Service: realDB, failListChannelsByProperty: true}
	_, err := svc.oldestConnectedOrg(ctx, memberTeamID)
	r.ErrorIs(err, errBoom)

	svc.db = &failingDB{Service: realDB, failGetOrganization: true}
	_, err = svc.oldestConnectedOrg(ctx, memberTeamID)
	r.ErrorIs(err, errBoom)
}

// TestReportMismatchedTeamConnectionsLogs checks the sweep names the forged
// connection. It swaps the default logger, so it must not run in parallel.
func TestReportMismatchedTeamConnectionsLogs(t *testing.T) { //nolint:paralleltest // swaps slog default
	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	_, forged, _ := seedTeamConnections(ctx, t, svc)

	var buf bytes.Buffer

	previous := slog.Default()

	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	svc.ReportMismatchedTeamConnections(ctx)
	r.Contains(buf.String(), forged.UID)
	r.Contains(buf.String(), "does not match its token's workspace")

	buf.Reset()

	svc.db = &failingDB{Service: svc.db, failListChannels: true}
	svc.ReportMismatchedTeamConnections(ctx)
	r.Contains(buf.String(), "did not complete")
}
