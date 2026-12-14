package checks_test

import (
	"context"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

// Reference rules of listening through a broker check (spec 2026-12-13-07).

func createBrokerCheck(ctx context.Context, t *testing.T, svc *checks.Service, org *models.Organization,
	slug string, share bool,
) checks.CheckResponse {
	t.Helper()

	config := map[string]any{"host": "broker.acme.com"}
	if share {
		config[checkerdef.ShareConnectionConfigKey] = true
	}

	created, err := svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
		Name: slug, Slug: slug, Type: string(checkerdef.CheckTypeMQTT), Config: config,
	})
	require.NoError(t, err)

	return created
}

func listenReq(slug, brokerUID, topic string) checks.CreateCheckRequest {
	return checks.CreateCheckRequest{
		Name: slug, Slug: slug, Type: string(checkerdef.CheckTypeMQTTListen),
		Config: map[string]any{checkerdef.BrokerCheckUIDConfigKey: brokerUID, "topic": topic},
	}
}

func requireConfigError(t *testing.T, err error, parameter, contains string) {
	t.Helper()

	require.Error(t, err)

	cfgErr := checkerdef.IsConfigError(err)
	require.NotNil(t, cfgErr, "a config error, got: %v", err)
	require.Equal(t, parameter, cfgErr.Parameter)
	require.Contains(t, cfgErr.Message, contains)
}

func TestListenCheckReference(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, dbSvc, org := setupTunnelChecksService(t)
	ctx := t.Context()

	broker := createBrokerCheck(ctx, t, svc, org, "plant-broker", true)
	plain := createBrokerCheck(ctx, t, svc, org, "plain-mqtt", false)

	web, err := svc.CreateCheck(ctx, org.Slug, httpCheckReq())
	r.NoError(err)

	otherOrg := models.NewOrganization("broker-other-org", "Other")
	r.NoError(dbSvc.CreateOrganization(ctx, otherOrg))
	foreign := createBrokerCheck(ctx, t, svc, otherOrg, "their-broker", true)

	// The reference a listening check is allowed to make.
	created, err := svc.CreateCheck(ctx, org.Slug, listenReq("line-1", broker.UID, "plant/line1/#"))
	r.NoError(err)
	r.Equal(string(checkerdef.CheckTypeMQTTListen), *created.Type)
	r.Equal(broker.UID, created.Config[checkerdef.BrokerCheckUIDConfigKey])

	tests := []struct {
		name     string
		broker   string
		contains string
	}{
		{name: "a check that does not exist", broker: missingCheckUID, contains: "does not exist"},
		{name: "a check of another organization", broker: foreign.UID, contains: "does not exist"},
		{name: "a check of another type", broker: web.UID, contains: "only an mqtt check"},
		{name: "an mqtt check that does not share", broker: plain.UID, contains: "shareConnection"},
	}

	for i, tt := range tests {
		_, createErr := svc.CreateCheck(ctx, org.Slug,
			listenReq("refused-"+strconv.Itoa(i), tt.broker, "plant/line9/#"))
		require.Error(t, createErr, tt.name)
		requireConfigError(t, createErr, checkerdef.BrokerCheckUIDConfigKey, tt.contains)
	}

	// The same gate on PATCH.
	patch := map[string]any{checkerdef.BrokerCheckUIDConfigKey: plain.UID, "topic": "plant/line1/#"}
	_, err = svc.UpdateCheck(ctx, org.Slug, created.UID, &checks.UpdateCheckRequest{Config: &patch})
	requireConfigError(t, err, checkerdef.BrokerCheckUIDConfigKey, "shareConnection")

	// An mqtt check does not listen through another one.
	_, err = svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
		Name: "chained", Slug: "chained", Type: string(checkerdef.CheckTypeMQTT),
		Config: map[string]any{"host": "broker.acme.com", checkerdef.BrokerCheckUIDConfigKey: broker.UID},
	})
	requireConfigError(t, err, checkerdef.BrokerCheckUIDConfigKey, "cannot listen through another check")
}

func TestBrokerCheckInUse(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, _, org := setupTunnelChecksService(t)
	ctx := t.Context()

	broker := createBrokerCheck(ctx, t, svc, org, "plant-broker", true)
	free := createBrokerCheck(ctx, t, svc, org, "free-broker", true)

	listener, err := svc.CreateCheck(ctx, org.Slug, listenReq("line-1", broker.UID, "plant/line1/#"))
	r.NoError(err)

	// Turning the option off would leave line-1 with nobody listening.
	off := map[string]any{"host": "broker.acme.com", checkerdef.ShareConnectionConfigKey: false}
	_, err = svc.UpdateCheck(ctx, org.Slug, broker.UID, &checks.UpdateCheckRequest{Config: &off})
	requireConfigError(t, err, checkerdef.ShareConnectionConfigKey, "line-1")

	// So would deleting it, one by one or in bulk.
	err = svc.DeleteCheck(ctx, org.Slug, broker.UID)
	r.ErrorIs(err, checks.ErrBrokerCheckInUse)
	r.Contains(err.Error(), "line-1")

	bulk, err := svc.BulkDeleteChecks(ctx, org.Slug,
		&checks.BulkDeleteChecksRequest{CheckUIDs: []string{broker.UID, free.UID}})
	r.NoError(err)
	r.Equal([]string{free.UID}, bulk.Deleted, "a broker check nobody listens through is deleted")
	r.Equal(checks.BulkDeleteSkipBrokerInUse, bulkDeleteSkips(bulk)[broker.UID])

	// Once the listening check is gone, both are allowed.
	r.NoError(svc.DeleteCheck(ctx, org.Slug, listener.UID))

	_, err = svc.UpdateCheck(ctx, org.Slug, broker.UID, &checks.UpdateCheckRequest{Config: &off})
	r.NoError(err)
	r.NoError(svc.DeleteCheck(ctx, org.Slug, broker.UID))
}

func TestBrokerCheckNotOnPrivateLocations(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, _, org := setupTunnelChecksService(t)
	ctx := t.Context()

	shared := map[string]any{"host": "broker.acme.com", checkerdef.ShareConnectionConfigKey: true}

	_, err := svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
		Name: "onsite", Slug: "onsite", Type: string(checkerdef.CheckTypeMQTT),
		Regions: []string{parisRegion, cloudRegion}, Config: shared,
	})
	requireConfigError(t, err, checkerdef.ShareConnectionConfigKey, "private location")

	// Positive control: the same check without the option is accepted there,
	// and so is the option in a cloud region.
	_, err = svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
		Name: "onsite", Slug: "onsite", Type: string(checkerdef.CheckTypeMQTT),
		Regions: []string{parisRegion, cloudRegion}, Config: map[string]any{"host": "broker.acme.com"},
	})
	r.NoError(err)

	cloud, err := svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
		Name: "cloud", Slug: "cloud", Type: string(checkerdef.CheckTypeMQTT),
		Regions: []string{cloudRegion}, Config: shared,
	})
	r.NoError(err)

	// Moving a broker check to a private location is refused too.
	moved := []string{parisRegion, cloudRegion}
	_, err = svc.UpdateCheck(ctx, org.Slug, cloud.UID, &checks.UpdateCheckRequest{Regions: &moved})
	requireConfigError(t, err, checkerdef.ShareConnectionConfigKey, "private location")
}

func TestBrokerCheckListenerCap(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, dbSvc, org := setupTunnelChecksService(t)
	ctx := t.Context()

	broker := createBrokerCheck(ctx, t, svc, org, "plant-broker", true)

	for i := range checkerdef.MaxBrokerListeners - 1 {
		check := models.NewCheck(org.UID, "bulk-"+strconv.Itoa(i), string(checkerdef.CheckTypeMQTTListen))
		check.Config = models.JSONMap{checkerdef.BrokerCheckUIDConfigKey: broker.UID, "topic": "plant/bulk"}
		r.NoError(dbSvc.CreateCheck(ctx, check))
	}

	last, err := svc.CreateCheck(ctx, org.Slug, listenReq("last-one", broker.UID, "plant/last"))
	r.NoError(err, "the 200th listening check is accepted")

	_, err = svc.CreateCheck(ctx, org.Slug, listenReq("one-too-many", broker.UID, "plant/more"))
	requireConfigError(t, err, checkerdef.BrokerCheckUIDConfigKey, "already has 200 checks")

	// An edit of one of the 200 does not count itself.
	patch := map[string]any{checkerdef.BrokerCheckUIDConfigKey: broker.UID, "topic": "plant/renamed"}
	_, err = svc.UpdateCheck(ctx, org.Slug, last.UID, &checks.UpdateCheckRequest{Config: &patch})
	r.NoError(err)
}

func TestListenPeriodWarning(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, _, org := setupTunnelChecksService(t)
	ctx := t.Context()

	broker := createBrokerCheck(ctx, t, svc, org, "plant-broker", true)
	r.Equal("00:01:00", *broker.Period, "the test assumes a broker check every minute")

	warningCodes := func(period string) []string {
		resp, err := svc.ValidateCheck(ctx, org.Slug, &checks.ValidateCheckRequest{
			Type: string(checkerdef.CheckTypeMQTTListen), Slug: "line-1", Period: period,
			Config: map[string]any{checkerdef.BrokerCheckUIDConfigKey: broker.UID, "topic": "plant/line1/#"},
		})
		r.NoError(err)
		r.True(resp.Valid, "a warning never blocks: %v", resp.Fields)

		codes := make([]string, 0, len(resp.Warnings))
		for _, warning := range resp.Warnings {
			codes = append(codes, warning.Code)
		}

		return codes
	}

	r.Contains(warningCodes("00:02:00"), checks.CodeListenPeriodTight)
	r.NotContains(warningCodes("00:03:00"), checks.CodeListenPeriodTight)
	r.NotContains(warningCodes("00:15:00"), checks.CodeListenPeriodTight)
}
