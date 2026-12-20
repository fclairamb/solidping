package checks_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

// promotedFixture is a docker source that listed one container, the check
// promoted from it, and a check that was not promoted (spec 2026-12-19-03).
type promotedFixture struct {
	t        *testing.T
	svc      *checks.Service
	dbSvc    db.Service
	org      *models.Organization
	source   *models.Check
	sink     *discovery.Sink
	promoted string
	plain    string
	router   *httpx.Router
}

func newPromotedFixture(t *testing.T) *promotedFixture {
	t.Helper()

	svc, dbSvc, org := setupDiscoveryService(t)

	return newPromotedFixtureOn(t, svc, dbSvc, org)
}

func newPromotedFixtureOn(
	t *testing.T, svc *checks.Service, dbSvc db.Service, org *models.Organization,
) *promotedFixture {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	created, err := svc.CreateCheck(
		checks.WithDiscoveryEditor(ctx, true), org.Slug, listingDockerReq("docker-host", map[string]any{}))
	r.NoError(err)

	source, err := dbSvc.GetCheck(ctx, org.UID, created.UID)
	r.NoError(err)

	sink := discovery.NewSink()
	sink.Updater = svc

	f := &promotedFixture{t: t, svc: svc, dbSvc: dbSvc, org: org, source: source, sink: sink}
	f.list()

	row := f.row()

	promoted, err := svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
		Type: "docker", Name: row.Name, Slug: "acme-promoted",
		Config: map[string]any{"containerName": "acme-db", "host": "tcp://10.0.0.5:2375"},
	})
	r.NoError(err)

	applied, err := json.Marshal(map[string]any{"name": row.Name, "config": map[string]any{"containerName": "acme-db"}})
	r.NoError(err)

	_, err = dbSvc.DB().NewUpdate().TableExpr("discovered_checks").
		Set("promoted_to_check_uid = ?", promoted.UID).
		Set("applied = ?", string(applied)).
		Where("uid = ?", row.UID).Exec(ctx)
	r.NoError(err)

	plain, err := svc.CreateCheck(ctx, org.Slug, listingDockerReq("acme-plain", nil))
	r.NoError(err)

	handler := checks.NewHandler(svc, &config.Config{})
	router := httpx.New()
	group := router.NewGroup("/api/v1/orgs/:org/checks")
	group.GET("", handler.ListChecks)
	group.GET("/:checkUid", handler.GetCheck)

	f.promoted, f.plain, f.router = promoted.UID, plain.UID, router

	return f
}

// list records a listing that holds the container acme-db.
func (f *promotedFixture) list() {
	f.t.Helper()

	_, err := f.sink.RecordFindings(f.t.Context(), f.dbSvc.DB(), f.source, "", []checkerdef.Finding{{
		Key: "c1", Label: "acme-db", Facts: map[string]any{"name": "acme-db"},
	}})
	require.NoError(f.t, err)
}

// miss closes a complete listing that did not hold it, gone after 2 misses.
func (f *promotedFixture) miss() {
	f.t.Helper()

	_, err := discovery.CountMisses(f.t.Context(), f.dbSvc.DB(), f.source.UID, "", time.Now().Add(time.Hour), 2)
	require.NoError(f.t, err)
}

func (f *promotedFixture) row() *models.DiscoveredCheck {
	f.t.Helper()

	row := new(models.DiscoveredCheck)
	require.NoError(f.t, f.dbSvc.DB().NewSelect().Model(row).
		Where("source_check_uid = ?", f.source.UID).
		Where("item_key = ?", discovery.ItemKeyDocker).
		Scan(f.t.Context()))

	return row
}

func (f *promotedFixture) get(path string) (int, []byte) {
	f.t.Helper()

	req := httptest.NewRequestWithContext(
		f.t.Context(), http.MethodGet, "/api/v1/orgs/"+f.org.Slug+"/checks"+path, http.NoBody)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	return rec.Code, rec.Body.Bytes()
}

func (f *promotedFixture) check(uid string) checks.CheckResponse {
	f.t.Helper()

	code, body := f.get("/" + uid)
	require.Equal(f.t, http.StatusOK, code, string(body))

	var resp checks.CheckResponse
	require.NoError(f.t, json.Unmarshal(body, &resp))

	return resp
}

func (f *promotedFixture) listChecks(query string) map[string]checks.CheckResponse {
	f.t.Helper()

	code, body := f.get(query)
	require.Equal(f.t, http.StatusOK, code, string(body))

	var resp checks.ListChecksResponse
	require.NoError(f.t, json.Unmarshal(body, &resp))

	out := map[string]checks.CheckResponse{}
	for _, item := range resp.Data {
		out[item.UID] = item
	}

	return out
}

// The discovery object: on the single-check route for a promoted check, on
// the list with with=discovery only, never on a check not promoted.
func TestCheckDiscoveryObject(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newPromotedFixture(t)

	disc := f.check(f.promoted).Discovery
	r.NotNil(disc)
	r.Equal(f.source.UID, disc.SourceCheckUID)
	r.Empty(disc.SourceRegion)
	r.Equal(models.DiscoveryRelationDepends, disc.Relation)
	r.NotNil(disc.LastSeenAt)
	r.Nil(disc.MissingSince)
	r.Nil(disc.GoneAt)
	r.Nil(disc.ReconcileError)
	r.Equal([]string{}, disc.HandEdited)

	_, raw := f.get("/" + f.promoted)
	r.Contains(string(raw), `"handEdited":[]`)
	r.Contains(string(raw), `"goneAt":null`)

	r.Nil(f.check(f.plain).Discovery)

	// A check promoted from a scan has no source: no discovery object.
	scanned := models.NewDiscoveredCheck(f.org.UID, "", models.DiscoverySourceLAN, "10.0.0.7", "10.0.0.7",
		"acme scan", "acme-scan", "docker", nil, nil, "")
	scanned.PromotedToCheckUID = &f.plain
	_, err := f.dbSvc.DB().NewInsert().Model(scanned).Exec(t.Context())
	r.NoError(err)
	r.Nil(f.check(f.plain).Discovery)

	_, raw = f.get("/" + f.plain)
	r.NotContains(string(raw), `"discovery"`)

	all := f.listChecks("")
	r.Nil(all[f.promoted].Discovery)

	with := f.listChecks("?with=discovery")
	r.NotNil(with[f.promoted].Discovery)
	r.Nil(with[f.plain].Discovery)
	r.Nil(with[f.source.UID].Discovery)

	// A hand edit shows in handEdited.
	hand := "acme hand"
	_, err = f.svc.UpdateCheck(t.Context(), f.org.Slug, f.promoted, &checks.UpdateCheckRequest{Name: &hand})
	r.NoError(err)
	r.Equal([]string{"name"}, f.check(f.promoted).Discovery.HandEdited)

	// The rows of a deleted source go, and the object with them.
	r.NoError(discovery.DeleteSource(t.Context(), f.dbSvc.DB(), f.source.UID))
	r.Nil(f.check(f.promoted).Discovery)
}

// Gone from source: flagged at goneAfter misses, not one before, cleared when
// listed again; the check runs the whole time.
func TestCheckGoneFromSource(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newPromotedFixture(t)

	r.Empty(f.listChecks("?goneFromSource=true&with=discovery"))

	f.miss()

	disc := f.check(f.promoted).Discovery
	r.NotNil(disc.MissingSince)
	r.Nil(disc.GoneAt)
	r.Empty(f.listChecks("?goneFromSource=true"))

	f.miss()

	r.NotNil(f.check(f.promoted).Discovery.GoneAt)

	gone := f.listChecks("?goneFromSource=true&with=discovery")
	r.Len(gone, 1)
	r.NotNil(gone[f.promoted].Discovery.GoneAt)
	r.Len(f.listChecks("?goneFromSource=false"), 3)

	promoted, err := f.dbSvc.GetCheck(t.Context(), f.org.UID, f.promoted)
	r.NoError(err)
	r.True(promoted.Enabled, "a check gone from its source keeps running")

	f.list()

	disc = f.check(f.promoted).Discovery
	r.Nil(disc.GoneAt)
	r.Nil(disc.MissingSince)
	r.Empty(f.listChecks("?goneFromSource=true"))

	code, _ := f.get("?goneFromSource=maybe")
	r.Equal(http.StatusBadRequest, code)
}
