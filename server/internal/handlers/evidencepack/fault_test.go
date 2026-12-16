package evidencepack_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/accessreview"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
	"github.com/fclairamb/solidping/server/internal/handlers/evidencepack"
	"github.com/fclairamb/solidping/server/internal/uptimereport"
)

var errInjected = errors.New("injected database failure")

// faultyDB delegates to a real database and fails the calls it is told to.
type faultyDB struct {
	db.Service

	fail map[string]bool
}

func (f *faultyDB) check(name string) error {
	if f.fail[name] {
		return errInjected
	}

	return nil
}

func (f *faultyDB) ListIncidents(
	ctx context.Context, filter *models.ListIncidentsFilter,
) ([]*models.Incident, int64, error) {
	if err := f.check("ListIncidents"); err != nil {
		return nil, 0, err
	}

	return f.Service.ListIncidents(ctx, filter)
}

func (f *faultyDB) ListChecks(
	ctx context.Context, orgUID string, filter *models.ListChecksFilter,
) ([]*models.Check, int64, error) {
	if err := f.check("ListChecks"); err != nil {
		return nil, 0, err
	}

	return f.Service.ListChecks(ctx, orgUID, filter)
}

func (f *faultyDB) ListCheckVersions(ctx context.Context, checkUID string, limit int) ([]*models.CheckVersion, error) {
	if err := f.check("ListCheckVersions"); err != nil {
		return nil, err
	}

	return f.Service.ListCheckVersions(ctx, checkUID, limit)
}

func (f *faultyDB) ListMaintenanceWindows(
	ctx context.Context, orgUID string, filter models.ListMaintenanceWindowsFilter,
) ([]*models.MaintenanceWindow, error) {
	if err := f.check("ListMaintenanceWindows"); err != nil {
		return nil, err
	}

	return f.Service.ListMaintenanceWindows(ctx, orgUID, filter)
}

func (f *faultyDB) ListEvents(ctx context.Context, filter *models.ListEventsFilter) ([]*models.Event, error) {
	if filter.IncidentUID != nil {
		if err := f.check("ListIncidentEvents"); err != nil {
			return nil, err
		}
	}

	if err := f.check("ListEvents"); err != nil {
		return nil, err
	}

	return f.Service.ListEvents(ctx, filter)
}

func (f *faultyDB) GetLabelsForCheck(ctx context.Context, checkUID string) ([]*models.Label, error) {
	if err := f.check("GetLabelsForCheck"); err != nil {
		return nil, err
	}

	return f.Service.GetLabelsForCheck(ctx, checkUID)
}

func (f *faultyDB) ListCheckConnectionsWithSettings(
	ctx context.Context, checkUID string,
) ([]*models.CheckConnection, error) {
	if err := f.check("ListCheckConnections"); err != nil {
		return nil, err
	}

	return f.Service.ListCheckConnectionsWithSettings(ctx, checkUID)
}

func (f *faultyDB) ListMembersByOrg(ctx context.Context, orgUID string) ([]*models.OrganizationMember, error) {
	if err := f.check("ListMembersByOrg"); err != nil {
		return nil, err
	}

	return f.Service.ListMembersByOrg(ctx, orgUID)
}

func (f *faultyDB) ListCheckVersionsForPeriod(
	ctx context.Context, orgUID string, from, until time.Time,
) ([]*models.CheckVersion, error) {
	if err := f.check("ListCheckVersionsForPeriod"); err != nil {
		return nil, err
	}

	return f.Service.ListCheckVersionsForPeriod(ctx, orgUID, from, until)
}

// TestEveryStepReportsItsDatabaseFailure: a failing read ends the pack with an
// error (the handler then aborts the response), whichever file it belonged to.
func TestEveryStepReportsItsDatabaseFailure(t *testing.T) {
	t.Parallel()

	base := newEnv(t)
	ctx := t.Context()
	now := time.Now().UTC()

	check := models.NewCheck(base.org.UID, "api", "http")
	require.NoError(t, base.db.CreateCheck(ctx, check))

	incident := models.NewIncident(base.org.UID, check.UID, now.Add(-time.Hour), "down")
	require.NoError(t, base.db.CreateIncident(ctx, incident))

	params, err := evidencepack.ParseParams(
		now.AddDate(0, 0, -2).Format(time.DateOnly), now.AddDate(0, 0, 1).Format(time.DateOnly), "", now.Add(time.Hour))
	require.NoError(t, err)

	for _, failing := range []string{
		"ListIncidents", "ListChecks", "ListCheckVersions", "ListMaintenanceWindows", "ListIncidentEvents",
		"ListEvents", "GetLabelsForCheck", "ListCheckConnections", "ListMembersByOrg",
	} {
		faulty := &faultyDB{Service: base.db, fail: map[string]bool{}}

		svc := evidencepack.NewService(faulty, events.NewService(faulty), accessreview.NewService(faulty),
			uptimereport.NewBuilder(faulty, &config.Config{}, nil))

		pack, prepErr := svc.Prepare(ctx, base.org.Slug, params, base.admin)
		require.NoError(t, prepErr, failing)

		faulty.fail[failing] = true

		var out bytes.Buffer

		require.ErrorIs(t, svc.Write(ctx, &out, pack), errInjected, failing)
	}

	// The availability report itself fails before the first byte.
	faulty := &faultyDB{Service: base.db, fail: map[string]bool{"ListChecks": true}}
	svc := evidencepack.NewService(faulty, events.NewService(faulty), accessreview.NewService(faulty),
		uptimereport.NewBuilder(faulty, &config.Config{}, nil))

	_, err = svc.Prepare(ctx, base.org.Slug, params, base.admin)
	require.ErrorIs(t, err, errInjected)

	// So does the monitoring coverage, which the README sums up.
	faulty = &faultyDB{Service: base.db, fail: map[string]bool{"ListCheckVersionsForPeriod": true}}
	svc = evidencepack.NewService(faulty, events.NewService(faulty), accessreview.NewService(faulty),
		uptimereport.NewBuilder(faulty, &config.Config{}, nil))

	_, err = svc.Prepare(ctx, base.org.Slug, params, base.admin)
	require.ErrorIs(t, err, errInjected)
}

func (f *faultyDB) ListOrgTokensByType(
	ctx context.Context, orgUID string, tokenTypes []models.TokenType,
) ([]*models.UserToken, error) {
	if err := f.check("ListOrgTokensByType"); err != nil {
		return nil, err
	}

	return f.Service.ListOrgTokensByType(ctx, orgUID, tokenTypes)
}

// TestEvidenceAPIReportsItsDatabaseFailure: each evidence endpoint returns the
// failure of a read, and an unknown organization (spec 2026-12-16-33).
func TestEvidenceAPIReportsItsDatabaseFailure(t *testing.T) {
	t.Parallel()

	base := newEnv(t)
	ctx := t.Context()
	now := time.Now().UTC()

	check := models.NewCheck(base.org.UID, "api", "http")
	require.NoError(t, base.db.CreateCheck(ctx, check))

	params, err := evidencepack.ParseParams(
		now.AddDate(0, 0, -2).Format(time.DateOnly), now.AddDate(0, 0, 1).Format(time.DateOnly), "", now.Add(time.Hour))
	require.NoError(t, err)

	calls := map[string]func(svc *evidencepack.Service, slug string) error{
		"index": func(svc *evidencepack.Service, slug string) error {
			_, callErr := svc.Index(ctx, slug)

			return callErr
		},
		"inventory": func(svc *evidencepack.Service, slug string) error {
			_, callErr := svc.Inventory(ctx, slug)

			return callErr
		},
		"incidents": func(svc *evidencepack.Service, slug string) error {
			_, callErr := svc.Incidents(ctx, slug, params, "", 10)

			return callErr
		},
		"changes": func(svc *evidencepack.Service, slug string) error {
			_, callErr := svc.Changes(ctx, slug, params)

			return callErr
		},
		"availability": func(svc *evidencepack.Service, slug string) error {
			_, callErr := svc.Availability(ctx, slug, params)

			return callErr
		},
		"tokens": func(svc *evidencepack.Service, slug string) error {
			_, callErr := svc.Tokens(ctx, slug)

			return callErr
		},
	}

	for name, call := range calls {
		require.ErrorIs(t, call(base.svc, "no-such-org"), evidencepack.ErrOrganizationNotFound, name)
		require.NoError(t, call(base.svc, base.org.Slug), name)
	}

	for name, failing := range map[string]string{
		"inventory":           "ListChecks",
		"inventory coverage":  "ListCheckVersionsForPeriod",
		"incidents":           "ListIncidents",
		"changes":             "ListChecks",
		"changes versions":    "ListCheckVersions",
		"changes maintenance": "ListMaintenanceWindows",
		"availability":        "ListChecks",
		"tokens":              "ListOrgTokensByType",
	} {
		faulty := &faultyDB{Service: base.db, fail: map[string]bool{failing: true}}
		svc := evidencepack.NewService(faulty, events.NewService(faulty), accessreview.NewService(faulty),
			uptimereport.NewBuilder(faulty, &config.Config{}, nil))

		endpoint, _, _ := strings.Cut(name, " ")
		require.ErrorIs(t, calls[endpoint](svc, base.org.Slug), errInjected, name)
	}
}

// TestEvidenceIndexUsesTheBaseURL: with a base URL, the index links are absolute.
func TestEvidenceIndexUsesTheBaseURL(t *testing.T) {
	t.Parallel()

	base := newEnv(t)
	cfg := &config.Config{}
	cfg.Server.BaseURL = "https://solidping.acme.example/"

	svc := evidencepack.NewService(base.db, events.NewService(base.db), accessreview.NewService(base.db),
		uptimereport.NewBuilder(base.db, cfg, nil)).WithConfig(cfg)

	index, err := svc.Index(t.Context(), base.org.Slug)
	require.NoError(t, err)
	require.Equal(t, "https://solidping.acme.example/api/v1/orgs/"+base.org.Slug+"/evidence/inventory",
		index.Resources[0].URL)
}
