package discovery_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	disc "github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/handlers/discovery"
	"github.com/fclairamb/solidping/server/internal/listingtask"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// autoFixture is a server with its listings, wired as in production: the
// checks service updates, the discovery service creates (spec 2026-12-22-01).
// A test hands it the containers a docker source lists.
type autoFixture struct {
	t         *testing.T
	db        db.Service
	org       *models.Organization
	checks    *checks.Service
	discovery *discovery.Service
	listings  *listingtask.Server
	tasks     *workertasks.Service
}

func newAutoFixture(t *testing.T, maxChecks *int) *autoFixture {
	t.Helper()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return newAutoFixtureOn(t, dbSvc, maxChecks)
}

func newAutoFixtureOn(t *testing.T, dbSvc db.Service, maxChecks *int) *autoFixture {
	t.Helper()

	r := require.New(t)

	creds, err := credentials.NewService(nil, nil)
	r.NoError(err)

	org := models.NewOrganization("acme-"+strings.ToLower(uuid.NewString()[:8]), "Acme")
	r.NoError(dbSvc.CreateOrganization(t.Context(), org))

	limits := entitlements.Entitlements{}
	limits.Limits.MaxChecks = maxChecks

	f := &autoFixture{t: t, db: dbSvc, org: org, tasks: workertasks.NewService(dbSvc.DB())}
	f.checks = checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), creds,
		entitlements.NewService(dbSvc, limits, time.Hour))
	f.discovery = discovery.NewService(dbSvc.DB(), dbSvc, f.checks)
	f.listings = listingtask.Register(listingtask.Deps{
		DB: dbSvc, Tasks: f.tasks, Updater: f.checks, Promoter: f.discovery,
	})
	f.discovery.SetListings(f.listings)

	return f
}

// source creates a docker check that lists, with these discovery settings.
func (f *autoFixture) source(slug, host string, settings map[string]any) *models.Check {
	f.t.Helper()

	created, err := f.checks.CreateCheck(checks.WithDiscoveryEditor(f.t.Context(), true), f.org.Slug,
		checks.CreateCheckRequest{
			Name: slug, Slug: slug, Type: "docker",
			Config: map[string]any{"host": host, "containerName": "acme-main", "discovery": settings},
		})
	require.NoError(f.t, err)

	return f.check(created.UID)
}

func (f *autoFixture) check(uid string) *models.Check {
	f.t.Helper()

	check, err := f.db.GetCheck(f.t.Context(), f.org.UID, uid)
	require.NoError(f.t, err)

	return check
}

func (f *autoFixture) setDiscovery(check *models.Check, settings map[string]any) {
	f.t.Helper()

	config := map[string]any{"discovery": settings, "containerName": "acme-main"}
	if host, ok := f.check(check.UID).Config["host"]; ok {
		config["host"] = host
	}

	_, err := f.checks.UpdateCheck(checks.WithDiscoveryEditor(f.t.Context(), true), f.org.Slug, check.UID,
		&checks.UpdateCheckRequest{Config: &config})
	require.NoError(f.t, err)
}

type listing struct {
	items    []checkerdef.Finding
	manual   bool
	partial  bool
	oldAgent bool
}

// list runs one periodic listing of these containers to its end.
func (f *autoFixture) list(source *models.Check, items ...checkerdef.Finding) {
	f.t.Helper()
	f.run(source, listing{items: items})
}

func (f *autoFixture) run(source *models.Check, what listing) {
	f.t.Helper()

	r := require.New(f.t)
	ctx := f.t.Context()

	_, err := f.listings.RunNow(ctx, f.check(source.UID), "")
	r.NoError(err)

	task := new(models.WorkerTask)
	r.NoError(f.db.DB().NewSelect().Model(task).Where("check_uid = ?", source.UID).Scan(ctx))

	if !what.manual {
		task.Payload["manual"] = false
		_, err = f.db.DB().NewUpdate().Model(task).Column("payload").WherePK().Exec(ctx)
		r.NoError(err)
	}

	worker := &workertasks.WorkerIdentity{
		UID: uuid.NewString(), Kinds: []string{listingtask.Kind}, Region: task.Region,
	}

	claim, err := f.tasks.Claim(ctx, worker)
	r.NoError(err)
	r.NotNil(claim)

	body, err := json.Marshal(listingtask.Page{
		Items: what.items, Partial: what.partial, IncludesStopped: !what.oldAgent,
	})
	r.NoError(err)
	r.NoError(f.tasks.Finish(ctx, claim.UID, worker.UID, body))
}

// ctr is a running container with one published port and these labels.
func ctr(name string, labels map[string]any) checkerdef.Finding {
	return checkerdef.Finding{Key: "name:" + name, Label: name, Facts: map[string]any{
		"name": name, "image": "acme/" + name, "state": "running", "labels": labels,
		"ports": []any{map[string]any{"private": 80, "public": 8080, "protocol": "tcp", "ip": "0.0.0.0"}},
	}}
}

// stopped is the same container once it exited: Docker reports no port.
func stopped(finding checkerdef.Finding) checkerdef.Finding {
	facts := map[string]any{}
	for key, value := range finding.Facts {
		facts[key] = value
	}

	facts["state"], facts["ports"] = "exited", []any{}
	finding.Facts = facts

	return finding
}

func auto() map[string]any { return map[string]any{"solidping.auto": "true"} }

// rows returns every live row of a source, by group and item.
func (f *autoFixture) rows(source *models.Check) map[string]*models.DiscoveredCheck {
	f.t.Helper()

	var rows []*models.DiscoveredCheck

	require.NoError(f.t, f.db.DB().NewSelect().Model(&rows).
		Where("source_check_uid = ?", source.UID).Scan(f.t.Context()))

	out := map[string]*models.DiscoveredCheck{}
	for _, row := range rows {
		out[row.GroupKey+"/"+row.ItemKey] = row
	}

	return out
}

// createdKeys returns the keys of the rows whose check a listing created.
func (f *autoFixture) createdKeys(source *models.Check) []string {
	f.t.Helper()

	keys := []string{}

	for key, row := range f.rows(source) {
		if disc.CreatedAutomatically(row) {
			keys = append(keys, key)
		}
	}

	return keys
}

// promoted returns the check of a row.
func (f *autoFixture) promoted(source *models.Check, key string) *models.Check {
	f.t.Helper()

	row := f.rows(source)[key]
	require.NotNil(f.t, row, key)
	require.NotNil(f.t, row.PromotedToCheckUID, key)

	return f.check(*row.PromotedToCheckUID)
}

func (f *autoFixture) stateError(source *models.Check) string {
	f.t.Helper()

	state := new(models.CheckDiscoveryState)
	require.NoError(f.t, f.db.DB().NewSelect().Model(state).Where("check_uid = ?", source.UID).Scan(f.t.Context()))

	if state.Error == nil {
		return ""
	}

	return *state.Error
}

func (f *autoFixture) checkCount() int {
	f.t.Helper()

	count, err := f.db.DB().NewSelect().Model((*models.Check)(nil)).
		Where("organization_uid = ?", f.org.UID).Where("deleted_at IS NULL").Count(f.t.Context())
	require.NoError(f.t, err)

	return count
}

//nolint:paralleltest // one listing server per process
func TestAutoCreate_SQLite(t *testing.T) {
	runAutoCreate(t, newAutoFixture(t, nil).db)
}

// runAutoCreate is the life of a check created automatically, for the database
// layers: created, paused, resumed.
func runAutoCreate(t *testing.T, dbSvc db.Service) {
	t.Helper()

	r := require.New(t)
	f := newAutoFixtureOn(t, dbSvc, nil)
	source := f.source("docker-host", tcpHost, map[string]any{"autoCreate": "all", "goneAfter": 1})
	web := ctr("web", nil)

	f.list(source, web)
	r.Empty(f.createdKeys(source))

	f.list(source, web)
	r.Len(f.createdKeys(source), 2)

	f.list(source, stopped(web))
	r.True(f.promoted(source, "name:web/docker").Enabled)

	f.list(source)
	r.False(f.promoted(source, "name:web/docker").Enabled)

	f.run(source, listing{items: []checkerdef.Finding{web}, oldAgent: true})
	r.True(f.promoted(source, "name:web/docker").Enabled)
	r.Equal(models.ListingErrorAgentOutdated, f.stateError(source))

	// An interrupted promotion: the row is new again, its check exists.
	row := f.rows(source)["name:web/docker"]
	before := *row.PromotedToCheckUID
	_, err := f.db.DB().NewUpdate().Model((*models.DiscoveredCheck)(nil)).
		Set("promoted_to_check_uid = NULL").Set("applied = NULL").Where("uid = ?", row.UID).Exec(t.Context())
	r.NoError(err)

	f.list(source, web)
	r.Equal(before, f.promoted(source, "name:web/docker").UID)
	r.Equal(3, f.checkCount())
}

const tcpHost = "tcp://10.0.0.5:2375"

// Modes, and in the "all" mode a container that asked for nothing must be
// listed twice.
//
//nolint:paralleltest // one listing server per process
func TestAutoCreateModes(t *testing.T) {
	r := require.New(t)
	f := newAutoFixture(t, nil)

	containers := []checkerdef.Finding{
		ctr("tagged", auto()), ctr("plain", nil), ctr("hidden", map[string]any{"solidping.enable": "false"}),
	}
	tagged := []string{"name:tagged/docker", "name:tagged/port:8080/tcp"}
	both := append([]string{"name:plain/docker", "name:plain/port:8080/tcp"}, tagged...)

	want := map[string][2][]string{
		"off":     {{}, {}},
		"labeled": {tagged, tagged},
		"all":     {tagged, both},
	}

	for mode, expected := range want {
		source := f.source("src-"+mode, tcpHost, map[string]any{"autoCreate": mode})

		for i := range expected {
			f.list(source, containers...)
			r.ElementsMatch(expected[i], f.createdKeys(source), "%s, listing %d", mode, i+1)

			for key := range f.rows(source) {
				r.NotContains(key, "hidden", mode)
			}
		}

		r.Len(f.rows(source), 4, mode)
		r.Empty(f.stateError(source))
	}
}

// What a check created automatically is: its region, labels, dependency,
// group, period, status rule, history and event.
//
//nolint:paralleltest // one listing server per process
func TestAutoCreatedCheck(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	f := newAutoFixture(t, nil)

	group := models.NewCheckGroup(f.org.UID, "Docker", "docker")
	r.NoError(f.db.CreateCheckGroup(ctx, group))

	source := f.source("docker-host", tcpHost, map[string]any{"autoCreate": "labeled"})
	_, err := f.checks.UpdateCheck(ctx, f.org.Slug, source.UID, &checks.UpdateCheckRequest{CheckGroupUID: &group.UID})
	r.NoError(err)

	f.list(source, ctr("web", map[string]any{"solidping.auto": "true", "solidping.period": "10m"}))

	row := f.rows(source)["name:web/port:8080/tcp"]
	check := f.promoted(source, "name:web/port:8080/tcp")

	r.Equal("http", check.Type)
	r.Equal("http://10.0.0.5:8080", check.Config["url"])
	r.Equal([]any{"2XX", "3XX", "4XX"}, check.Config["expected_status_codes"])
	r.Equal(10*time.Minute, time.Duration(check.Period))
	r.Equal(group.UID, *check.CheckGroupUID)
	r.True(check.Enabled)
	r.Equal(true, row.Applied["enabled"])

	labels, err := f.db.GetLabelsForCheck(ctx, check.UID)
	r.NoError(err)

	values := map[string]string{}
	for _, label := range labels {
		values[label.Key] = label.Value
	}

	r.Equal(map[string]string{
		"auto-discovery": "true", "discovery-source": source.UID, "discovery-item": row.UID,
	}, values)

	edge, err := f.db.FindCheckDependencyEdge(ctx, source.UID, check.UID)
	r.NoError(err)
	r.Equal(models.CheckDependencyKindHard, edge.Kind)

	reason := "discovery: created from docker-host"

	version := new(models.CheckVersion)
	r.NoError(f.db.DB().NewSelect().Model(version).Where("check_uid = ?", check.UID).
		Where("version = 1").Scan(ctx))
	r.Equal(models.CheckVersionOriginSystem, version.Origin)
	r.Equal(reason, *version.Reason)

	event := new(models.Event)
	r.NoError(f.db.DB().NewSelect().Model(event).Where("check_uid = ?", check.UID).
		Where("event_type = ?", models.EventTypeCheckCreated).Scan(ctx))
	r.Equal(models.ActorTypeSystem, event.ActorType)
	r.Equal(reason, event.Payload["reason"])

	// A clone is not the check of the row.
	clone, err := f.checks.CloneCheck(ctx, f.org.Slug, check.UID, &checks.CloneCheckRequest{})
	r.NoError(err)
	r.Contains(clone.Labels, "discovery-source")
	r.NotContains(clone.Labels, "discovery-item")
}

// The setting turned on while the listing stays the same (fact 3), and a
// manual listing counts.
//
//nolint:paralleltest // one listing server per process
func TestAutoCreateTurnedOnWithAnUnchangedListing(t *testing.T) {
	r := require.New(t)
	f := newAutoFixture(t, nil)
	source := f.source("docker-host", tcpHost, map[string]any{})

	f.list(source, ctr("web", nil))
	f.list(source, ctr("web", nil))
	r.Empty(f.createdKeys(source))

	f.setDiscovery(source, map[string]any{"autoCreate": "all"})
	f.run(source, listing{items: []checkerdef.Finding{ctr("web", nil)}, partial: true})
	r.Empty(f.createdKeys(source), "a partial listing creates nothing")

	f.run(source, listing{items: []checkerdef.Finding{ctr("web", nil)}, manual: true})
	r.Len(f.createdKeys(source), 2)

	// The API says which rows were created automatically.
	fixture := &discoveryFixture{svc: f.discovery, dbSvc: f.db, org: f.org}
	rec := fixture.doAdminRequest(t, fixture.newRouter(t), http.MethodGet,
		"/api/v1/orgs/"+f.org.Slug+"/discovery/checks?sourceCheckUid="+source.UID, nil)
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.Equal(2, strings.Count(rec.Body.String(), `"automatic":true`))
}

// Labels: two explicit checks, a changed URL updates the same check, another
// type is refused with a reason, malformed labels are only reported.
//
//nolint:paralleltest // one listing server per process
func TestAutoCreateExplicitLabels(t *testing.T) {
	r := require.New(t)
	f := newAutoFixture(t, nil)
	source := f.source("docker-host", "", map[string]any{"autoCreate": "labeled"})

	labels := map[string]any{
		"solidping.check.home": "http://web:8080/healthz", "solidping.check.db": "tcp://db:5432",
		"solidping.check.BAD": "http://web", "solidping.check.ftp": "ftp://web/x", "solidping.check.none": "web",
	}
	f.list(source, ctr("web", labels))
	r.ElementsMatch([]string{"name:web/docker", "name:web/label:home", "name:web/label:db"}, f.createdKeys(source))
	r.Contains(string(f.rows(source)["name:web/docker"].Metadata), "unsupported_scheme")

	home := f.promoted(source, "name:web/label:home")
	r.Equal("http://web:8080/healthz", home.Config["url"])
	r.NotContains(home.Config, "expected_status_codes")

	f.list(source, ctr("web", map[string]any{
		"solidping.check.home": "https://web/", "solidping.check.db": "http://db:5432",
	}))

	r.Equal(home.UID, f.promoted(source, "name:web/label:home").UID)
	r.Equal("https://web/", f.check(home.UID).Config["url"])

	row := f.rows(source)["name:web/label:db"]
	r.Contains(*row.ReconcileError, "now asks for a http check")
	r.Equal("tcp", f.check(*row.PromotedToCheckUID).Type)
}

// Stopped: nothing is gone. Removed: the check is paused, and resumed when the
// container comes back.
//
//nolint:paralleltest // one listing server per process
func TestStoppedThenRemoved(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	f := newAutoFixture(t, nil)
	source := f.source("docker-host", tcpHost, map[string]any{"autoCreate": "labeled", "goneAfter": 2})
	web, other := ctr("web", auto()), ctr("other", auto())
	key := "name:web/port:8080/tcp"

	f.list(source, web, other)

	for range 4 {
		f.list(source, stopped(web), other)
	}

	row := f.rows(source)[key]
	r.Nil(row.GoneAt)
	r.Zero(row.MissedListings)
	r.True(f.promoted(source, key).Enabled, "a stopped container is not a removed one")
	r.Contains(string(row.Metadata), `"state":"exited"`)

	f.list(source, other)
	r.True(f.promoted(source, key).Enabled, "one miss")

	f.list(source, other)
	r.NotNil(f.rows(source)[key].GoneAt)
	check := f.promoted(source, key)
	r.False(check.Enabled)
	r.Equal(false, f.rows(source)[key].Applied["enabled"])

	version := new(models.CheckVersion)
	r.NoError(f.db.DB().NewSelect().Model(version).Where("check_uid = ?", check.UID).
		Order("version DESC").Limit(1).Scan(ctx))
	r.Equal("discovery: container removed", *version.Reason)

	// Turning autoCreate off keeps following the checks it created.
	f.setDiscovery(source, map[string]any{"goneAfter": 2})
	f.list(source, web, other)
	r.True(f.check(check.UID).Enabled, "back")
	r.Equal(true, f.rows(source)[key].Applied["enabled"])

	f.list(source, other)
	f.list(source, other)
	r.False(f.check(check.UID).Enabled)
}

// A one-off container that ended creates nothing, even listed twice.
//
//nolint:paralleltest // one listing server per process
func TestStoppedContainerCreatesNothing(t *testing.T) {
	r := require.New(t)
	f := newAutoFixture(t, nil)
	source := f.source("docker-host", tcpHost, map[string]any{"autoCreate": "all"})
	job := ctr("job", nil)

	f.list(source, job, stopped(ctr("old", auto())))
	r.Len(f.rows(source), 2, "no row for a container first seen stopped")

	f.list(source, stopped(job))
	r.Empty(f.createdKeys(source))

	f.list(source, job)
	r.Len(f.createdKeys(source), 2, "it runs again")

	// Between two restarts Docker reports no port: nothing is missed.
	restarting := stopped(job)
	restarting.Facts["state"] = "restarting"

	for range 3 {
		f.list(source, restarting)
	}

	r.True(f.promoted(source, "name:job/port:8080/tcp").Enabled)
	r.Nil(f.rows(source)["name:job/port:8080/tcp"].GoneAt)
}

// A listing from an agent that does not list the stopped containers flags and
// never pauses, and the state says why. The next one with them pauses.
//
//nolint:paralleltest // one listing server per process
func TestOldAgentNeverPauses(t *testing.T) {
	r := require.New(t)
	f := newAutoFixture(t, nil)
	source := f.source("docker-host", tcpHost, map[string]any{"autoCreate": "labeled", "goneAfter": 1})

	f.run(source, listing{items: []checkerdef.Finding{ctr("web", auto())}, oldAgent: true})
	r.Equal(models.ListingErrorAgentOutdated, f.stateError(source))

	f.run(source, listing{oldAgent: true})
	r.NotNil(f.rows(source)["name:web/docker"].GoneAt)
	r.True(f.promoted(source, "name:web/docker").Enabled)

	f.list(source)
	r.False(f.promoted(source, "name:web/docker").Enabled, "positive control")
	r.Empty(f.stateError(source))
}

// A manual listing without the container does not hide its removal from the
// identical periodic listing after it.
//
//nolint:paralleltest // one listing server per process
func TestManualListingDoesNotHideARemoval(t *testing.T) {
	r := require.New(t)
	f := newAutoFixture(t, nil)
	source := f.source("docker-host", tcpHost, map[string]any{"goneAfter": 1})

	f.list(source, ctr("web", nil))
	f.run(source, listing{manual: true})
	r.Len(f.rows(source), 2)

	f.list(source)
	r.Empty(f.rows(source))
}

// A person who enabled or paused the check wins for good, a check promoted by
// hand is never paused, and one under config-as-code is never touched.
//
//nolint:paralleltest // one listing server per process
func TestAPersonWins(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	f := newAutoFixture(t, nil)
	source := f.source("docker-host", "", map[string]any{"autoCreate": "labeled", "goneAfter": 1})
	enabled := ctr("enabled", auto())
	paused := ctr("paused", auto())
	managed := ctr("managed", auto())
	byHand := ctr("byhand", nil)
	all := []checkerdef.Finding{enabled, paused, managed, byHand}

	set := func(check *models.Check, value bool) {
		_, err := f.checks.UpdateCheck(ctx, f.org.Slug, check.UID, &checks.UpdateCheckRequest{Enabled: &value})
		r.NoError(err)
	}

	f.list(source, all...)

	created, err := f.discovery.PromoteChecks(ctx, f.org.UID, f.org.Slug, discovery.PromoteRequest{
		UIDs: []string{f.rows(source)["name:byhand/docker"].UID},
	})
	r.NoError(err)
	r.Len(created, 1)
	r.Contains(created[0].Labels, "discovery-item")
	r.False(disc.CreatedAutomatically(f.rows(source)["name:byhand/docker"]))

	managedCheck := f.promoted(source, "name:managed/docker")
	manifest := map[string]string{checks.ManagedLabelKey: "acme"}
	_, err = f.checks.UpdateCheck(ctx, f.org.Slug, managedCheck.UID, &checks.UpdateCheckRequest{Labels: &manifest})
	r.NoError(err)

	pausedCheck := f.promoted(source, "name:paused/docker")
	set(pausedCheck, false)

	f.list(source)

	enabledCheck := f.promoted(source, "name:enabled/docker")
	r.False(enabledCheck.Enabled)
	r.True(f.check(created[0].UID).Enabled, "promoted by hand: flagged, not paused")
	r.NotNil(f.rows(source)["name:byhand/docker"].GoneAt)
	r.True(f.check(managedCheck.UID).Enabled)
	r.Equal(disc.ReconcileErrorManaged, *f.rows(source)["name:managed/docker"].ReconcileError)

	set(enabledCheck, true)
	f.list(source)
	r.True(f.check(enabledCheck.UID).Enabled, "still gone, not paused again")

	f.list(source, all...)
	r.False(f.check(pausedCheck.UID).Enabled, "paused by hand, not resumed")

	// Even once it holds again the value discovery stored.
	set(pausedCheck, true)
	f.list(source, all...)
	f.list(source)
	r.True(f.check(enabledCheck.UID).Enabled)
	r.True(f.check(pausedCheck.UID).Enabled)
}

// A socket host without an address creates only the docker check, and setting
// the address creates the port check at once: the listing is not taken as
// unchanged.
//
//nolint:paralleltest // one listing server per process
func TestAutoCreateAddress(t *testing.T) {
	r := require.New(t)
	f := newAutoFixture(t, nil)
	source := f.source("docker-host", "", map[string]any{"autoCreate": "labeled"})

	f.list(source, ctr("web", auto()))
	r.Equal([]string{"name:web/docker"}, f.createdKeys(source))
	r.Len(f.rows(source), 2, "the port check stays a suggestion")

	f.setDiscovery(source, map[string]any{"autoCreate": "labeled", "address": "192.168.1.10"})
	f.list(source, ctr("web", auto()))
	r.Equal("http://192.168.1.10:8080", f.promoted(source, "name:web/port:8080/tcp").Config["url"])
}

// A failure between the creation of the check and the marking of its row: the
// next listing adopts the check.
//
//nolint:paralleltest // one listing server per process
func TestInterruptedCreationIsAdopted(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	f := newAutoFixture(t, nil)
	source := f.source("docker-host", "", map[string]any{"autoCreate": "labeled"})

	_, err := f.db.DB().ExecContext(ctx, `CREATE TRIGGER no_mark BEFORE UPDATE OF promoted_to_check_uid
		ON discovered_checks WHEN NEW.promoted_to_check_uid IS NOT NULL
		BEGIN SELECT RAISE(ABORT, 'interrupted'); END`)
	r.NoError(err)

	f.list(source, ctr("web", auto()))
	r.Equal(2, f.checkCount(), "the check exists")
	r.Empty(f.createdKeys(source), "its row is not marked")

	_, err = f.db.DB().ExecContext(ctx, `DROP TRIGGER no_mark`)
	r.NoError(err)

	f.list(source, ctr("web", auto()))
	r.Equal(2, f.checkCount(), "adopted, not created twice")
	r.Equal([]string{"name:web/docker"}, f.createdKeys(source))

	check := f.promoted(source, "name:web/docker")
	r.Equal(map[string]any{"containerName": "web"}, f.rows(source)["name:web/docker"].Applied["config"])

	edges, err := f.db.DB().NewSelect().Model((*models.CheckDependency)(nil)).
		Where("child_check_uid = ?", check.UID).Count(ctx)
	r.NoError(err)
	r.Equal(1, edges)
}

// Two hosts with a container of the same name.
//
//nolint:paralleltest // one listing server per process
func TestSlugConflictBetweenTwoHosts(t *testing.T) {
	r := require.New(t)
	f := newAutoFixture(t, nil)
	name := "a-container-with-a-name-long-enough-to-fill-the-slug-of-its-check"

	first := f.source("host-one", "tcp://10.0.0.1:2375", map[string]any{"autoCreate": "labeled"})
	second := f.source("host-two", "tcp://10.0.0.2:2375", map[string]any{"autoCreate": "labeled"})

	f.list(first, ctr("web", auto()), ctr(name, auto()))
	f.list(second, ctr("web", auto()), ctr(name, auto()))

	r.Len(f.createdKeys(first), 4)
	r.Len(f.createdKeys(second), 4)
	r.Equal("docker-web", *f.promoted(first, "name:web/docker").Slug)

	row := f.rows(second)["name:web/docker"]
	r.Equal("docker-web-"+row.UID[:8], *f.promoted(second, "name:web/docker").Slug)
	r.LessOrEqual(len(*f.promoted(second, "name:"+name+"/docker").Slug), 50)
}

// The quota in the middle of a listing: the created checks stay, the others
// remain suggestions, the state says why and clears once there is room.
//
//nolint:paralleltest // one listing server per process
func TestAutoCreateQuota(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	limit := 3
	f := newAutoFixture(t, &limit)
	source := f.source("docker-host", "", map[string]any{"autoCreate": "labeled"})

	containers := make([]checkerdef.Finding, 0, 3)
	for i := range 3 {
		containers = append(containers, ctr(fmt.Sprintf("web%d", i), auto()))
	}

	f.list(source, containers...)
	r.Len(f.createdKeys(source), 2)
	r.Equal(models.ListingErrorCheckQuotaReached, f.stateError(source))
	r.Equal(models.DiscoveredStateNew, f.rows(source)["name:web2/docker"].State())
	r.Nil(f.rows(source)["name:web2/docker"].ReconcileError)

	r.NoError(f.checks.DeleteCheck(ctx, f.org.Slug, f.promoted(source, "name:web0/docker").UID))

	f.list(source, containers...)
	r.ElementsMatch([]string{"name:web1/docker", "name:web2/docker"}, f.createdKeys(source))
	r.Empty(f.stateError(source))

	// The check deleted by hand is not created again.
	r.Equal(models.DiscoveredStateDismissed, f.rows(source)["name:web0/docker"].State())
}

// An error on one row is kept on it, does not stop the others, and clears once
// its check is created.
//
//nolint:paralleltest // one listing server per process
func TestAutoCreateErrorStaysOnItsRow(t *testing.T) {
	r := require.New(t)
	f := newAutoFixture(t, nil)
	source := f.source("docker-host", "", map[string]any{"autoCreate": "labeled"})
	bad := ctr("bad", map[string]any{"solidping.auto": "true", "solidping.period": "1ms"})

	for range 2 {
		f.list(source, bad, ctr("good", auto()))
		r.Equal([]string{"name:good/docker"}, f.createdKeys(source))
		r.Contains(*f.rows(source)["name:bad/docker"].ReconcileError, "period")
	}

	f.list(source, ctr("bad", auto()), ctr("good", auto()))
	r.Len(f.createdKeys(source), 2)
	r.Nil(f.rows(source)["name:bad/docker"].ReconcileError)
}

// The errors of the promotion of a row, each before anything is written.
//
//nolint:paralleltest // one listing server per process
func TestPromoteAutomaticallyErrors(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	f := newAutoFixture(t, nil)
	source := f.source("docker-host", "", map[string]any{})

	f.list(source, ctr("web", nil))
	row := f.rows(source)["name:web/docker"]
	row.Region = "@nowhere"
	r.ErrorIs(f.discovery.PromoteAutomatically(ctx, source, row), discovery.ErrRegionUnavailable)

	row.Region = ""
	missing := "00000000-0000-0000-0000-000000000000"
	row.SourceCheckUID = &missing
	r.ErrorContains(f.discovery.PromoteAutomatically(ctx, source, row), "dependency")

	r.NoError(f.db.Close())
	r.ErrorContains(f.discovery.PromoteAutomatically(ctx, source, row), "organization")
}
