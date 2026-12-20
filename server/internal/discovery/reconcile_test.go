package discovery_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

// reconcileFixture is a docker source listing one container, with the real
// checks service as the updater of the sink (spec 2026-12-19-03).
type reconcileFixture struct {
	t      *testing.T
	dbSvc  db.Service
	svc    *checks.Service
	org    *models.Organization
	source *models.Check
	sink   *discovery.Sink
}

func newReconcileFixture(t *testing.T) *reconcileFixture {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	dbSvc := newSQLite(t)

	org := models.NewOrganization("acme-reconcile", "acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	creds, err := credentials.NewService(nil, nil)
	r.NoError(err)

	svc := checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), creds, nil)

	created, err := svc.CreateCheck(checks.WithDiscoveryEditor(ctx, true), org.Slug, checks.CreateCheckRequest{
		Type: "docker", Slug: "docker-host",
		Config: map[string]any{
			"host": "tcp://10.0.0.9:2375", "containerName": "acme-host", "discovery": map[string]any{},
		},
	})
	r.NoError(err)

	source, err := dbSvc.GetCheck(ctx, org.UID, created.UID)
	r.NoError(err)

	sink := discovery.NewSink()
	sink.Updater = svc

	return &reconcileFixture{t: t, dbSvc: dbSvc, svc: svc, org: org, source: source, sink: sink}
}

// list records a listing holding one container, whatever its name.
func (f *reconcileFixture) list(name string) {
	f.t.Helper()

	_, err := f.sink.RecordFindings(f.t.Context(), f.dbSvc.DB(), f.source, "", []checkerdef.Finding{{
		Key: "c1", Label: name, Facts: map[string]any{"name": name},
	}})
	require.NoError(f.t, err)
}

// row is the row of the docker check of the container.
func (f *reconcileFixture) row() *models.DiscoveredCheck {
	f.t.Helper()

	row := new(models.DiscoveredCheck)
	require.NoError(f.t, f.dbSvc.DB().NewSelect().Model(row).
		Where("source_check_uid = ?", f.source.UID).
		Where("item_key = ?", discovery.ItemKeyDocker).
		Scan(f.t.Context()))

	return row
}

// promote creates the check of the row the way promotion does, with an
// optional name override, and stores what it applied.
func (f *reconcileFixture) promote(nameOverride string, labels map[string]string) *models.Check {
	f.t.Helper()

	r := require.New(f.t)
	ctx := f.t.Context()
	row := f.row()

	config := map[string]any{}
	r.NoError(json.Unmarshal(row.Config, &config))

	name := row.Name
	if nameOverride != "" {
		name = nameOverride
	}

	created, err := f.svc.CreateCheck(ctx, f.org.Slug, checks.CreateCheckRequest{
		Type: row.Type, Name: name, Slug: row.Slug, Config: config, Labels: labels,
	})
	r.NoError(err)

	r.NoError(f.dbSvc.CreateCheckDependency(ctx, models.NewCheckDependency(
		f.org.UID, f.source.UID, created.UID, models.CheckDependencyKindHard, nil)))

	applied, err := json.Marshal(map[string]any{
		"name": row.Name, "config": map[string]any{"containerName": config["containerName"]},
	})
	r.NoError(err)

	_, err = f.dbSvc.DB().NewUpdate().TableExpr("discovered_checks").
		Set("promoted_to_check_uid = ?", created.UID).
		Set("applied = ?", string(applied)).
		Where("uid = ?", row.UID).
		Exec(ctx)
	r.NoError(err)

	return f.check(created.UID)
}

func (f *reconcileFixture) check(uid string) *models.Check {
	f.t.Helper()

	check, err := f.dbSvc.GetCheck(f.t.Context(), f.org.UID, uid)
	require.NoError(f.t, err)

	return check
}

func (f *reconcileFixture) versions(uid string) []*models.CheckVersion {
	f.t.Helper()

	versions, err := f.dbSvc.ListCheckVersions(f.t.Context(), uid, 100)
	require.NoError(f.t, err)

	return versions
}

// untouched is what reconciliation never changes on a check.
type untouched struct {
	Slug, Type, Period string
	Regions            []string
	Labels             map[string]string
	Parents            []string
}

func (f *reconcileFixture) untouched(uid string) untouched {
	f.t.Helper()

	ctx := f.t.Context()
	check := f.check(uid)

	labels, err := f.dbSvc.GetLabelsForCheck(ctx, uid)
	require.NoError(f.t, err)

	labelMap := map[string]string{}
	for _, label := range labels {
		labelMap[label.Key] = label.Value
	}

	var parents []string
	require.NoError(f.t, f.dbSvc.DB().NewSelect().TableExpr("check_dependencies").Column("parent_check_uid").
		Where("child_check_uid = ?", uid).Scan(ctx, &parents))

	return untouched{
		Slug: *check.Slug, Type: check.Type, Period: fmt.Sprint(check.Period), Regions: check.Regions,
		Labels: labelMap, Parents: parents,
	}
}

// A rename at the source: same row, same check, new name and containerName in
// one system version with the discovery reason; nothing else moves. Listed
// again unchanged, nothing is written.
func TestReconcileRenameAtSource(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newReconcileFixture(t)

	f.list("acme-web")
	rowUID := f.row().UID
	check := f.promote("", nil)
	before := f.untouched(check.UID)
	versionsBefore := len(f.versions(check.UID))

	f.list("acme-api")

	row := f.row()
	r.Equal(rowUID, row.UID)
	r.Nil(row.ReconcileError)

	after := f.check(check.UID)
	r.Equal(row.Name, *after.Name)
	r.Contains(*after.Name, "acme-api")
	r.Equal("acme-api", after.Config["containerName"])
	r.Equal("tcp://10.0.0.9:2375", after.Config["host"])
	r.Equal(before, f.untouched(check.UID), "slug, type, period, regions, labels and edges are kept")

	r.Equal(row.Name, row.Applied["name"])
	r.Equal("acme-api", appliedContainer(t, row))

	versions := f.versions(check.UID)
	r.Len(versions, versionsBefore+1, "one version for both fields")
	r.Equal(models.CheckVersionOriginSystem, versions[0].Origin)
	r.NotNil(versions[0].Reason)
	r.True(strings.HasPrefix(*versions[0].Reason, "discovery: "), *versions[0].Reason)
	r.Contains(*versions[0].Reason, "name, config.containerName")

	// Nothing changed: no version, no updated_at.
	f.list("acme-api")
	r.Len(f.versions(check.UID), versionsBefore+1)
	r.Equal(after.UpdatedAt, f.check(check.UID).UpdatedAt)
}

// A hand edit is kept for good while another owned field is still updated.
func TestReconcileKeepsAHandEdit(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	f := newReconcileFixture(t)

	f.list("acme-web")
	check := f.promote("", nil)
	appliedName := f.row().Applied["name"]

	hand := "acme front"
	_, err := f.svc.UpdateCheck(ctx, f.org.Slug, check.UID, &checks.UpdateCheckRequest{Name: &hand})
	r.NoError(err)

	f.list("acme-api")

	after := f.check(check.UID)
	r.Equal(hand, *after.Name)
	r.Equal("acme-api", after.Config["containerName"])
	r.Equal(appliedName, f.row().Applied["name"], "A is kept for the hand-edited field")

	r.Equal([]string{"name"}, discovery.HandEdited(after, []string{"name", "config.containerName"},
		f.row().Applied, f.svc.NormalizeConfig))

	f.list("acme-db")
	r.Equal(hand, *f.check(check.UID).Name)
	r.Equal("acme-db", f.check(check.UID).Config["containerName"])

	// Every owned field changed by hand: nothing left to write.
	_, err = f.svc.UpdateCheck(ctx, f.org.Slug, check.UID, &checks.UpdateCheckRequest{
		Config: &map[string]any{"host": "tcp://10.0.0.9:2375", "containerName": "acme-hand"},
	})
	r.NoError(err)

	versions := len(f.versions(check.UID))

	f.list("acme-cache")
	r.Len(f.versions(check.UID), versions)
	r.Equal("acme-hand", f.check(check.UID).Config["containerName"])
}

// A name overridden at promotion is a hand edit from the first day.
func TestReconcileNameOverriddenAtPromotion(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newReconcileFixture(t)

	f.list("acme-web")
	check := f.promote("acme custom", nil)

	f.list("acme-api")

	after := f.check(check.UID)
	r.Equal("acme custom", *after.Name)
	r.Equal("acme-api", after.Config["containerName"])
}

// Restoring the version before a discovery change is a hand edit: the next
// listing keeps the restored value.
func TestReconcileRestoredVersionIsKept(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	f := newReconcileFixture(t)

	f.list("acme-web")
	check := f.promote("", nil)
	original := *check.Name
	previous := f.versions(check.UID)[0].Version

	f.list("acme-api")
	r.Equal("acme-api", f.check(check.UID).Config["containerName"])

	_, err := f.svc.RestoreCheckVersion(ctx, f.org.Slug, check.UID, previous)
	r.NoError(err)

	f.list("acme-api")

	after := f.check(check.UID)
	r.Equal(original, *after.Name)
	r.Equal("acme-web", after.Config["containerName"])
}

// A check under config-as-code is never updated, and its row says managed.
func TestReconcileLeavesAManagedCheck(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newReconcileFixture(t)

	f.list("acme-web")
	check := f.promote("", map[string]string{checks.ManagedLabelKey: "acme"})
	versions := len(f.versions(check.UID))

	f.list("acme-api")

	after := f.check(check.UID)
	r.Equal(*check.Name, *after.Name)
	r.Equal("acme-web", after.Config["containerName"])
	r.Len(f.versions(check.UID), versions)

	row := f.row()
	r.NotNil(row.ReconcileError)
	r.Equal(discovery.ReconcileErrorManaged, *row.ReconcileError)
	r.Equal("acme-web", appliedContainer(t, row))
}

var errRefused = errors.New("refused")

// appliedContainer is the containerName discovery applied on a row.
func appliedContainer(t *testing.T, row *models.DiscoveredCheck) any {
	t.Helper()

	config, ok := row.Applied["config"].(map[string]any)
	require.True(t, ok)

	return config["containerName"]
}

// fakeUpdater refuses updates until told otherwise, and counts the calls.
type fakeUpdater struct {
	refuse error
	calls  int
}

func (u *fakeUpdater) NormalizeConfig(_ string, config map[string]any) map[string]any {
	return config
}

func (u *fakeUpdater) UpdateFromDiscovery(
	context.Context, *models.Check, *string, map[string]any, string,
) error {
	u.calls++

	return u.refuse
}

// A refused update keeps the check, records the error, and is retried only
// when the source value changes again. A later success clears the error.
func TestReconcileRefusedUpdate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newReconcileFixture(t)

	f.list("acme-web")
	check := f.promote("", nil)

	updater := &fakeUpdater{refuse: fmt.Errorf("%w: %s", errRefused, strings.Repeat("é", 600))}
	f.sink.Updater = updater

	f.list("acme-api")
	r.Equal(1, updater.calls)

	row := f.row()
	r.NotNil(row.ReconcileError)
	r.Len([]rune(*row.ReconcileError), 500)
	r.Equal("acme-web", appliedContainer(t, row))
	r.Equal("acme-web", f.check(check.UID).Config["containerName"])

	f.list("acme-api")
	r.Equal(1, updater.calls, "not retried while the source value is the same")

	updater.refuse = nil
	f.list("acme-db")
	r.Equal(2, updater.calls)

	row = f.row()
	r.Nil(row.ReconcileError)
	r.Equal("acme-db", appliedContainer(t, row))
}

// A row that still points to a missing check is skipped, and a sink without
// updater reconciles nothing.
func TestReconcileSkipsAMissingCheck(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	f := newReconcileFixture(t)

	f.list("acme-web")
	check := f.promote("", nil)

	updater := &fakeUpdater{}
	f.sink.Updater = updater

	_, err := f.dbSvc.DB().NewUpdate().TableExpr("checks").Set("deleted_at = ?", time.Now()).
		Where("uid = ?", check.UID).Exec(ctx)
	r.NoError(err)

	f.list("acme-api")
	r.Zero(updater.calls)
	r.Nil(f.row().ReconcileError)

	f.sink.Updater = nil
	f.list("acme-db")
	r.Equal("acme-web", appliedContainer(t, f.row()))
}

// Turning discovery off clears the reconcile errors with the gone flags.
func TestReleaseSourceClearsTheReconcileError(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	f := newReconcileFixture(t)

	f.list("acme-web")
	f.promote("", map[string]string{checks.ManagedLabelKey: "acme"})
	f.list("acme-api")
	r.NotNil(f.row().ReconcileError)

	r.NoError(discovery.ReleaseSource(ctx, f.dbSvc.DB(), f.source.UID))
	r.Nil(f.row().ReconcileError)
}

// The in-memory comparison: numbers compare by value, an absent field only
// equals an absent field, and a row without applied values is left alone.
func TestHandEditedComparison(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	name := "acme"
	check := &models.Check{Name: &name, Type: "tcp", Config: models.JSONMap{"port": 8080}}
	owned := []string{"name", "config.port", "config.host"}

	r.Empty(discovery.HandEdited(check, owned,
		map[string]any{"name": "acme", "config": map[string]any{"port": float64(8080)}},
		func(_ string, config map[string]any) map[string]any { return config }))

	r.Equal([]string{"config.port", "config.host"}, discovery.HandEdited(check, owned,
		map[string]any{"name": "acme", "config": map[string]any{"port": 8081, "host": "acme.local"}},
		func(_ string, config map[string]any) map[string]any { return config }))

	r.Equal([]string{"name"}, discovery.HandEdited(check, []string{"name"}, map[string]any{"config": map[string]any{}},
		func(_ string, config map[string]any) map[string]any { return config }))

	r.Nil(discovery.HandEdited(check, owned, nil, nil))
}
