package discovery_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/discovery"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/listingtask"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// listingFixture is a docker check with discovery on, and one listed row in
// each state.
type listingFixture struct {
	*discoveryFixture

	router *httpx.Router
	source *models.Check
	rows   map[string]*models.DiscoveredCheck
}

func newListingFixture(t *testing.T) *listingFixture {
	t.Helper()

	return newListingFixtureOn(t, newDiscoveryFixture(t))
}

// newListingFixtureOn adds the source check and its rows to f.
func newListingFixtureOn(t *testing.T, f *discoveryFixture) *listingFixture {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	source := models.NewCheck(f.org.UID, "docker-host", "docker")
	source.Config = models.JSONMap{
		"host": "tcp://10.0.0.5:2375", "containerName": "acme-web", "discovery": map[string]any{},
	}
	r.NoError(f.dbSvc.CreateCheck(ctx, source))
	r.NoError(listingtask.SyncStates(ctx, f.dbSvc.DB(), source))

	promotedCheck := models.NewCheck(f.org.UID, "acme-api", "docker")
	r.NoError(f.dbSvc.CreateCheck(ctx, promotedCheck))

	now := time.Now()
	rows := map[string]*models.DiscoveredCheck{}

	for _, state := range []string{"new", "promoted", "dismissed", "gone"} {
		name := "acme-" + state
		config := json.RawMessage(`{"host":"tcp://10.0.0.5:2375","containerName":"` + name + `"}`)
		row := models.NewDiscoveredCheck(f.org.UID, "", models.DiscoverySourceContainer, "name:"+name, name,
			name, name, "docker", config, json.RawMessage(`{"owned":["name","config.containerName"]}`), "")
		row.SourceCheckUID = &source.UID
		row.ItemKey = "docker"

		relation := models.DiscoveryRelationDepends
		row.Relation = &relation

		switch state {
		case "promoted":
			row.PromotedToCheckUID = &promotedCheck.UID
		case "dismissed":
			row.DismissedAt = &now
		case "gone":
			row.PromotedToCheckUID = &promotedCheck.UID
			row.GoneAt = &now
		}

		_, err := f.dbSvc.DB().NewInsert().Model(row).Exec(ctx)
		r.NoError(err)

		rows[state] = row
	}

	router := f.newRouter(t)
	handler := discovery.NewHandler(f.svc, &config.Config{})
	handler.RegisterCheckRoutes(router.NewGroup("/api/v1/orgs/:org/checks"))

	return &listingFixture{discoveryFixture: f, router: router, source: source, rows: rows}
}

func (f *listingFixture) path(suffix string) string {
	return "/api/v1/orgs/" + f.org.Slug + suffix
}

type listedResponse struct {
	Data []struct {
		UID   string `json:"uid"`
		State string `json:"state"`
	} `json:"data"`
}

func TestListChecksOfASource(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newListingFixture(t)
	base := f.path("/discovery/checks?sourceCheckUid=" + f.source.UID)

	rec := f.doAdminRequest(t, f.router, http.MethodGet, base, nil)
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	var resp listedResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &resp))

	states := make([]string, 0, len(resp.Data))
	for _, row := range resp.Data {
		states = append(states, row.State)
	}

	r.ElementsMatch([]string{"new", "promoted", "gone"}, states, "a dismissed row stays hidden")

	rec = f.doAdminRequest(t, f.router, http.MethodGet, base+"&state=dismissed", nil)
	r.Equal(http.StatusOK, rec.Code)
	resp = listedResponse{}
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &resp))
	r.Len(resp.Data, 1)
	r.Equal(f.rows["dismissed"].UID, resp.Data[0].UID)

	rec = f.doAdminRequest(t, f.router, http.MethodGet, base+"&state=bogus", nil)
	r.Equal(http.StatusBadRequest, rec.Code)

	rec = f.doUserRequest(t, f.router, http.MethodGet, base)
	r.Equal(http.StatusForbidden, rec.Code)
}

// A dismissed row stays dismissed and comes back with restore.
func TestDismissAndRestore(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	f := newListingFixture(t)
	uid := f.rows["new"].UID

	rec := f.doAdminRequest(t, f.router, http.MethodDelete, f.path("/discovery/checks/"+uid), nil)
	r.Equal(http.StatusNoContent, rec.Code, rec.Body.String())

	stored := new(models.DiscoveredCheck)
	r.NoError(f.dbSvc.DB().NewSelect().Model(stored).Where("uid = ?", uid).Scan(ctx))
	r.Equal(models.DiscoveredStateDismissed, stored.State())

	rec = f.doUserRequest(t, f.router, http.MethodPost, f.path("/discovery/checks/"+uid+"/restore"))
	r.Equal(http.StatusForbidden, rec.Code)

	rec = f.doAdminRequest(t, f.router, http.MethodPost, f.path("/discovery/checks/"+uid+"/restore"), nil)
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"state":"new"`)

	rec = f.doAdminRequest(t, f.router, http.MethodPost, f.path("/discovery/checks/"+uid+"/restore"), nil)
	r.Equal(http.StatusConflict, rec.Code)

	rec = f.doAdminRequest(t, f.router, http.MethodPost, f.path("/discovery/checks/nope/restore"), nil)
	r.Equal(http.StatusNotFound, rec.Code)
}

func TestListSources(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newListingFixture(t)

	rec := f.doUserRequest(t, f.router, http.MethodGet, f.path("/discovery/sources"))
	r.Equal(http.StatusForbidden, rec.Code)

	for _, query := range []string{"", "?checkUid=" + f.source.UID} {
		rec = f.doAdminRequest(t, f.router, http.MethodGet, f.path("/discovery/sources"+query), nil)
		r.Equal(http.StatusOK, rec.Code, rec.Body.String())

		var resp struct {
			Data []discovery.Source `json:"data"`
		}
		r.NoError(json.Unmarshal(rec.Body.Bytes(), &resp))
		r.Len(resp.Data, 1)
		r.Equal(f.source.UID, resp.Data[0].Check.UID)
		r.Equal("periodic", resp.Data[0].Check.Schedule)
		r.Len(resp.Data[0].Regions, 1)
		r.Equal(map[string]int{"new": 1, "promoted": 1, "dismissed": 1, "gone": 1}, resp.Data[0].Regions[0].Counts)
	}
}

func TestRunListing(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newListingFixture(t)
	run := f.path("/checks/" + f.source.UID + "/discovery/run")

	rec := f.doUserRequest(t, f.router, http.MethodPost, run)
	r.Equal(http.StatusForbidden, rec.Code)

	// A server that does not serve listings.
	rec = f.doAdminRequest(t, f.router, http.MethodPost, run, nil)
	r.Equal(http.StatusInternalServerError, rec.Code)

	f.svc.SetListings(listingtask.Register(listingtask.Deps{
		DB: f.dbSvc, Tasks: workertasks.NewService(f.dbSvc.DB()),
	}))

	rec = f.doAdminRequest(t, f.router, http.MethodPost, run, nil)
	r.Equal(http.StatusAccepted, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"started":true`)

	rec = f.doAdminRequest(t, f.router, http.MethodPost, run, map[string]string{"region": "@nowhere"})
	r.Equal(http.StatusUnprocessableEntity, rec.Code)

	rec = f.doAdminRequest(t, f.router, http.MethodPost, f.path("/checks/nope/discovery/run"), nil)
	r.Equal(http.StatusNotFound, rec.Code)

	plain := models.NewCheck(f.org.UID, "plain", "docker")
	r.NoError(f.dbSvc.CreateCheck(t.Context(), plain))

	rec = f.doAdminRequest(t, f.router, http.MethodPost, f.path("/checks/"+plain.UID+"/discovery/run"), nil)
	r.Equal(http.StatusConflict, rec.Code)
}

// Promotion of a depends row creates the hard dependency; the override
// creates none; any other override is refused.
func TestPromoteRelation(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	f := newListingFixture(t)

	extra := *f.rows["new"]
	extra.UID = "11111111-1111-1111-1111-111111111111"
	extra.GroupKey, extra.Slug, extra.Name = "name:acme-other", "acme-other", "acme-other"
	extra.Config = json.RawMessage(`{"host":"tcp://10.0.0.5:2375","containerName":"acme-other"}`)
	_, err := f.dbSvc.DB().NewInsert().Model(&extra).Exec(ctx)
	r.NoError(err)

	promote := f.path("/discovery/checks/promote")

	rec := f.doAdminRequest(t, f.router, http.MethodPost, promote, map[string]any{
		"uids": []string{f.rows["new"].UID}, "relations": map[string]string{f.rows["new"].UID: "through"},
	})
	r.Equal(http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	rec = f.doAdminRequest(t, f.router, http.MethodPost, promote, map[string]any{
		"uids": []string{f.rows["new"].UID}, "relations": map[string]string{"stranger": "autonomous"},
	})
	r.Equal(http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	rec = f.doAdminRequest(t, f.router, http.MethodPost, promote, map[string]any{"uids": []string{f.rows["new"].UID}})
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())

	rec = f.doAdminRequest(t, f.router, http.MethodPost, promote, map[string]any{
		"uids": []string{extra.UID}, "relations": map[string]string{extra.UID: "autonomous"},
	})
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())

	var deps []*models.CheckDependency
	r.NoError(f.dbSvc.DB().NewSelect().Model(&deps).Where("parent_check_uid = ?", f.source.UID).Scan(ctx))
	r.Len(deps, 1)
	r.Equal(models.CheckDependencyKindHard, deps[0].Kind)

	promoted := new(models.DiscoveredCheck)
	r.NoError(f.dbSvc.DB().NewSelect().Model(promoted).Where("uid = ?", f.rows["new"].UID).Scan(ctx))
	r.NotNil(promoted.PromotedToCheckUID)
	r.Equal(*promoted.PromotedToCheckUID, deps[0].ChildCheckUID)
	r.Equal("acme-new", promoted.Applied["name"])

	other := new(models.DiscoveredCheck)
	r.NoError(f.dbSvc.DB().NewSelect().Model(other).Where("uid = ?", extra.UID).Scan(ctx))
	r.NotNil(other.PromotedToCheckUID, "promoted, without a dependency")
}

// A promoted depends check whose source is down (spec 2026-12-19-02, Tests):
// its incident rolls up under the incident of the source, and the down source
// starts no listing, so the row counts no miss and is not flagged gone.
func TestPromotedDependsRollsUpUnderADownSource(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	f := newListingFixture(t)

	_, err := f.svc.PromoteChecks(ctx, f.org.UID, f.org.Slug, discovery.PromoteRequest{
		UIDs: []string{f.rows["new"].UID},
	})
	r.NoError(err)

	row := new(models.DiscoveredCheck)
	r.NoError(f.dbSvc.DB().NewSelect().Model(row).Where("uid = ?", f.rows["new"].UID).Scan(ctx))
	r.NotNil(row.PromotedToCheckUID)

	// Incidents open on the first failure and the checks start up.
	_, err = f.dbSvc.DB().NewUpdate().Model((*models.Check)(nil)).
		Set("confirmation_period_seconds = 0").Set("recovery_period_seconds = 0").
		Set("status = ?", models.CheckStatusUp).
		Where("uid IN (?)", bun.List([]string{f.source.UID, *row.PromotedToCheckUID})).Exec(ctx)
	r.NoError(err)

	clk := clock.NewFake(time.Now())
	jobs := jobsvc.NewService(f.dbSvc.DB(), f.dbSvc, notifier.NewLocalEventNotifier(), nil)
	incidentsSvc := incidents.NewService(f.dbSvc, jobs, clk, nil)

	fail := func(checkUID string) *models.Incident {
		check, getErr := f.dbSvc.GetCheck(ctx, f.org.UID, checkUID)
		r.NoError(getErr)

		res := models.NewResult(f.org.UID, checkUID, models.ResultStatusDown, 12)
		res.PeriodStart = clk.Now()
		res.Output["error"] = "connection refused"
		r.NoError(f.dbSvc.CreateResult(ctx, res))
		r.NoError(incidentsSvc.ProcessCheckResult(ctx, check, res))

		// The listing hook of the worker sees the down result.
		job := new(models.CheckJob)
		r.NoError(f.dbSvc.DB().NewSelect().Model(job).Where("check_uid = ?", checkUID).Limit(1).Scan(ctx))
		listingtask.AfterResult(ctx, job, "worker-down", int(models.ResultStatusDown))

		incident, findErr := f.dbSvc.FindActiveIncidentByCheckUID(ctx, checkUID)
		r.NoError(findErr)
		r.NotNil(incident)

		return incident
	}

	sourceIncident := fail(f.source.UID)

	clk.Advance(time.Minute)

	childIncident := fail(*row.PromotedToCheckUID)
	r.NotNil(childIncident.CausedByIncidentUID, "the incident of the dependent rolls up")
	r.Equal(sourceIncident.UID, *childIncident.CausedByIncidentUID)
	r.True(childIncident.PagingSuppressed)

	// The source fails again: still no listing, no miss, nothing gone.
	clk.Advance(time.Minute)
	fail(f.source.UID)

	tasks, err := f.dbSvc.DB().NewSelect().Model((*models.WorkerTask)(nil)).
		Where("check_uid = ?", f.source.UID).Where("kind = ?", listingtask.Kind).Count(ctx)
	r.NoError(err)
	r.Zero(tasks, "a down source starts no listing")

	r.NoError(f.dbSvc.DB().NewSelect().Model(row).Where("uid = ?", f.rows["new"].UID).Scan(ctx))
	r.Zero(row.MissedListings)
	r.Nil(row.MissingSince)
	r.Nil(row.GoneAt)
}

// A name overridden at promotion is not what discovery applied: applied keeps
// the suggested name, so the override counts as a hand edit (spec
// 2026-12-19-03).
func TestPromoteWithANameOverrideAppliesTheSuggestedName(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	f := newListingFixture(t)

	created, err := f.svc.PromoteChecks(ctx, f.org.UID, f.org.Slug, discovery.PromoteRequest{
		UIDs: []string{f.rows["new"].UID}, Overrides: discovery.PromoteOverrides{Name: "acme custom"},
	})
	r.NoError(err)
	r.NotEmpty(created)

	row := new(models.DiscoveredCheck)
	r.NoError(f.dbSvc.DB().NewSelect().Model(row).Where("uid = ?", f.rows["new"].UID).Scan(ctx))
	r.Equal("acme-new", row.Applied["name"])

	check, err := f.dbSvc.GetCheck(ctx, f.org.UID, *row.PromotedToCheckUID)
	r.NoError(err)
	r.Equal("acme custom", *check.Name)
}

// A row a check listed from a cloud region promotes (spec 2026-12-19-04): the
// region names no private location to own, and the check runs from it. A row
// from a private region the org does not have is still refused.
func TestPromoteARowListedFromACloudRegion(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	f := newListingFixture(t)

	cloud := *f.rows["new"]
	cloud.UID = "22222222-2222-2222-2222-222222222222"
	cloud.GroupKey, cloud.Slug, cloud.Name = "name:acme-cloud", "acme-cloud", "acme-cloud"
	cloud.Config = json.RawMessage(`{"host":"tcp://10.0.0.5:2375","containerName":"acme-cloud"}`)
	cloud.Region = "default"
	_, err := f.dbSvc.DB().NewInsert().Model(&cloud).Exec(ctx)
	r.NoError(err)

	private := *f.rows["new"]
	private.UID = "33333333-3333-3333-3333-333333333333"
	private.GroupKey, private.Slug, private.Name = "name:acme-lab", "acme-lab", "acme-lab"
	private.Config = json.RawMessage(`{"host":"tcp://10.0.0.5:2375","containerName":"acme-lab"}`)
	private.Region = "@lab"
	_, err = f.dbSvc.DB().NewInsert().Model(&private).Exec(ctx)
	r.NoError(err)

	promote := f.path("/discovery/checks/promote")

	rec := f.doAdminRequest(t, f.router, http.MethodPost, promote, map[string]any{"uids": []string{private.UID}})
	r.Equal(http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	rec = f.doAdminRequest(t, f.router, http.MethodPost, promote, map[string]any{"uids": []string{cloud.UID}})
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())

	promoted := new(models.DiscoveredCheck)
	r.NoError(f.dbSvc.DB().NewSelect().Model(promoted).Where("uid = ?", cloud.UID).Scan(ctx))
	r.NotNil(promoted.PromotedToCheckUID)
}

// The rows of past scans stay listed apart from the rows of checks, and can
// still be promoted, after their job was ended by the v0.73.0 migration
// (spec 2026-12-19-05, D3).
func TestListChecksFromScans(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	f := newListingFixture(t)

	jobUID := f.newScanJob(t)
	_, err := f.dbSvc.DB().NewUpdate().TableExpr("jobs").Set("status = ?", "failed").
		Where("uid = ?", jobUID).Exec(ctx)
	r.NoError(err)

	scanRow := f.insertCheck(t, jobUID, "10.0.0.9", "scan-host-ping", "ping",
		models.DiscoverySourceLAN, json.RawMessage(`{"host":"10.0.0.9"}`))

	rec := f.doAdminRequest(t, f.router, http.MethodGet, f.path("/discovery/checks?fromScans=true"), nil)
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	var resp listedResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &resp))
	r.Len(resp.Data, 1, "only the row of the scan, none of the check's rows")
	r.Equal(scanRow, resp.Data[0].UID)

	// Positive control: without the filter the check's rows are listed too.
	rec = f.doAdminRequest(t, f.router, http.MethodGet, f.path("/discovery/checks"), nil)
	r.Equal(http.StatusOK, rec.Code)
	resp = listedResponse{}
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &resp))
	r.Greater(len(resp.Data), 1)

	rec = f.doAdminRequest(t, f.router, http.MethodPost, f.path("/discovery/checks/promote"),
		discovery.PromoteRequest{UIDs: []string{scanRow}})
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())
}
