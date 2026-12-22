package listingtask

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checksleep"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// runLifecycle is the life of the rows of a listing (spec 2026-12-19-02,
// Tests): pages, misses counted only by complete listings, gone and removal
// at goneAfter, dismissed rows that stay, finished tasks that go.
func runLifecycle(t *testing.T, dbSvc db.Service) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, dbSvc, "acme-life", nil, nil)
	worker := cloudWorker("worker-life")
	check := h.sleepCheck("things", 450)
	job := h.job(check, "")

	// A down result creates nothing; an up one creates one task; a second up
	// result inside the period creates none and writes nothing.
	AfterResult(ctx, job, worker.UID, int(models.ResultStatusDown))
	r.Zero(h.taskCount(check))
	r.Nil(h.state(check, "").LastStartedAt)

	AfterResult(ctx, job, worker.UID, int(models.ResultStatusUp))
	r.Equal(1, h.taskCount(check))

	stamped := h.state(check, "")
	r.NotNil(stamped.LastStartedAt)

	AfterResult(ctx, job, worker.UID, int(models.ResultStatusUp))
	r.Equal(1, h.taskCount(check))
	r.Equal(stamped.UpdatedAt.UnixNano(), h.state(check, "").UpdatedAt.UnixNano())

	r.Equal(3, h.drive(worker))
	r.Zero(h.taskCount(check), "a finished listing task does not stay")

	rows := h.rows(check, "")
	r.Len(rows, 450)
	r.Equal("thing-0001", rows[0].GroupKey)
	r.Equal(models.DiscoveryRelationDepends, *rows[0].Relation)
	r.Equal(models.DiscoverySource(checkerdef.CheckTypeSleep), rows[0].Source)

	state := h.state(check, "")
	r.True(*state.Complete)
	r.Equal(450, *state.ItemCount)
	r.NotNil(state.LastSucceededAt)
	r.Nil(state.Error)

	// Promote one thing, dismiss another, then the target holds 400.
	_, err := dbSvc.DB().NewUpdate().Model((*models.DiscoveredCheck)(nil)).
		Set("promoted_to_check_uid = ?", check.UID).
		Where("source_check_uid = ?", check.UID).Where("group_key = ?", "thing-0450").Exec(ctx)
	r.NoError(err)
	_, err = dbSvc.DB().NewUpdate().Model((*models.DiscoveredCheck)(nil)).
		Set("dismissed_at = ?", past()).
		Where("source_check_uid = ?", check.UID).Where("group_key = ?", "thing-0449").Exec(ctx)
	r.NoError(err)

	h.setConfig(check, models.JSONMap{"discoverCount": 400, "discovery": map[string]any{}})

	// One miss flags nothing and removes nothing.
	h.listUp(check, worker)
	r.Len(h.rows(check, ""), 450)
	r.Equal(1, h.row(check, "thing-0401").MissedListings)
	r.NotNil(h.row(check, "thing-0401").MissingSince)
	r.Nil(h.row(check, "thing-0450").GoneAt)
	r.Zero(h.row(check, "thing-0400").MissedListings)
	r.Equal(400, *h.state(check, "").ItemCount)

	// The second miss (goneAfter 2) removes the suggestion, flags the
	// promoted thing gone, keeps the dismissed one.
	h.listUp(check, worker)
	r.Len(h.rows(check, ""), 402)
	r.NotNil(h.row(check, "thing-0450").GoneAt)
	r.Equal(models.DiscoveredStateGone, h.row(check, "thing-0450").State())
	r.Nil(h.row(check, "thing-0449").DeletedAt)
	r.Equal(models.DiscoveredStateDismissed, h.row(check, "thing-0449").State())
	r.NotNil(h.row(check, "thing-0401").DeletedAt)

	// Seen again, a thing starts from 0.
	h.setConfig(check, models.JSONMap{"discoverCount": 450, "discovery": map[string]any{}})
	h.listUp(check, worker)
	r.Zero(h.row(check, "thing-0450").MissedListings)
	r.Nil(h.row(check, "thing-0450").GoneAt)
	r.NotNil(h.row(check, "thing-0449").DismissedAt, "a dismissed thing stays dismissed")
	r.Len(h.rows(check, ""), 450)
}

//nolint:paralleltest // AfterResult reaches the last server registered
func TestLifecycle(t *testing.T) {
	runLifecycle(t, newSQLite(t))
}

// A listing that failed, or whose page was refused, counts no miss.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestRefusedPageCountsNoMiss(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, newSQLite(t), "acme-refused", nil, nil)
	worker := cloudWorker("worker-refused")
	check := h.sleepCheck("things", 450)

	h.listUp(check, worker)
	r.Len(h.rows(check, ""), 450)

	// The target now holds 300, and its second page is a duplicate key: every
	// attempt of that slice is refused.
	h.setConfig(check, models.JSONMap{"discoverCount": 300, "discovery": map[string]any{}})
	h.exec.getChecker = func(checkerdef.CheckType) (checkerdef.Checker, bool) {
		return &duplicatingChecker{}, true
	}

	h.makeDue(check)
	AfterResult(ctx, h.job(check, ""), worker.UID, int(models.ResultStatusUp))
	h.drive(worker)

	r.Zero(h.taskCount(check))
	r.Len(h.rows(check, ""), 450)

	for _, row := range h.rows(check, "") {
		r.Zero(row.MissedListings, row.GroupKey)
	}

	state := h.state(check, "")
	r.Equal(models.ListingErrorPayloadRejected, *state.Error)
	r.False(*state.Complete)

	// A listing whose checker fails counts no miss either.
	h.exec.getChecker = func(checkerdef.CheckType) (checkerdef.Checker, bool) {
		return &failingChecker{}, true
	}

	h.listUp(check, worker)
	r.Zero(h.row(check, "thing-0400").MissedListings)
	r.Equal(codeListFailed, *h.state(check, "").Error)
}

// Thousands: 5,000 things in 25 pages.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestThousands(t *testing.T) {
	r := require.New(t)
	h := newHarness(t, newSQLite(t), "acme-thousands", nil, nil)
	check := h.sleepCheck("things", 5000)

	worker := cloudWorker("worker-thousands")
	r.Equal(25, h.listUp(check, worker))
	r.Len(h.rows(check, ""), 5000)
	r.Equal(5000, *h.state(check, "").ItemCount)

	// The target now holds 4,000, and one page in the middle is refused at
	// every attempt: the listing ends incomplete and flags nothing gone.
	h.setConfig(check, models.JSONMap{"discoverCount": 4000, "discovery": map[string]any{}})

	refusing := &refusingPageChecker{cursor: "2000"}
	h.exec.getChecker = func(checkerdef.CheckType) (checkerdef.Checker, bool) { return refusing, true }

	h.listUp(check, worker)
	r.Equal(workertasks.MaxAttempts, refusing.refused, "the refused page is tried at every attempt")
	r.Zero(h.taskCount(check))
	r.Len(h.rows(check, ""), 5000)

	for _, row := range h.rows(check, "") {
		r.Zero(row.MissedListings, row.GroupKey)
		r.Nil(row.MissingSince, row.GroupKey)
		r.Nil(row.GoneAt, row.GroupKey)
	}

	state := h.state(check, "")
	r.Equal(models.ListingErrorPayloadRejected, *state.Error)
	r.False(*state.Complete)
	r.Equal(5000, *state.ItemCount, "the count of the last complete listing stays")
}

// refusingPageChecker lists the things of a sleep check, except the page
// after cursor, which carries a duplicate key and is refused.
type refusingPageChecker struct {
	checksleep.SleepChecker
	cursor  string
	refused int
}

func (c *refusingPageChecker) Discover(
	ctx context.Context, config checkerdef.Config, cursor string,
) (*checkerdef.Findings, error) {
	if cursor == c.cursor {
		c.refused++

		return &checkerdef.Findings{Items: []checkerdef.Finding{{Key: "dup"}, {Key: "dup"}}, Next: "x"}, nil
	}

	return c.SleepChecker.Discover(ctx, config, cursor)
}

// Discover now runs whatever the period, refuses a second listing while one
// runs, counts no miss and refreshes last_seen_at.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestRunNow(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, newSQLite(t), "acme-now", nil, nil)
	worker := cloudWorker("worker-now")
	check := h.sleepCheck("things", 3)

	h.listUp(check, worker)
	seen := h.row(check, "thing-0003").LastSeenAt

	h.setConfig(check, models.JSONMap{"discoverCount": 2, "discovery": map[string]any{}})

	out, err := h.srv.RunNow(ctx, check, "")
	r.NoError(err)
	r.Equal([]RunOutcome{{Region: "", Started: true}}, out)

	out, err = h.srv.RunNow(ctx, check, "")
	r.NoError(err)
	r.Equal([]RunOutcome{{Region: "", Reason: ReasonListingActive}}, out)
	r.Equal(1, h.taskCount(check))

	h.drive(worker)
	r.Zero(h.row(check, "thing-0003").MissedListings, "discover now counts no miss")
	r.Nil(h.row(check, "thing-0003").DeletedAt)
	r.True(h.row(check, "thing-0001").LastSeenAt.After(*seen))

	_, err = h.srv.RunNow(ctx, check, "@nowhere")
	r.ErrorIs(err, ErrUnknownRegion)

	off := models.NewCheck(h.org.UID, "off", string(checkerdef.CheckTypeSleep))
	_, err = h.srv.RunNow(ctx, off, "")
	r.ErrorIs(err, ErrDiscoveryOff)

	// A check whose discovery was turned off has no state: nothing starts.
	h.setConfig(check, models.JSONMap{"discoverCount": 2})
	r.NoError(SyncStates(ctx, h.db.DB(), check))

	started, reason, err := h.srv.start(ctx, h.org.UID, check.UID, check.Type, "", "", 0, true)
	r.NoError(err)
	r.False(started)
	r.Equal(ReasonDiscoveryOff, reason)
}

// The identical one-page listing only refreshes what it saw.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestIdenticalListing(t *testing.T) {
	r := require.New(t)
	h := newHarness(t, newSQLite(t), "acme-same", nil, nil)
	worker := cloudWorker("worker-same")
	check := h.sleepCheck("things", 3)

	h.listUp(check, worker)
	hash := h.state(check, "").ListingHash
	r.NotNil(hash)
	first := h.row(check, "thing-0001").LastSeenAt

	h.listUp(check, worker)
	r.Equal(*hash, *h.state(check, "").ListingHash)
	r.True(h.row(check, "thing-0001").LastSeenAt.After(*first))

	// One thing missing, then back: the hash is the same as two listings ago
	// but a row is missing, so the page is recorded.
	h.setConfig(check, models.JSONMap{"discoverCount": 2, "discovery": map[string]any{}})
	h.listUp(check, worker)
	r.Equal(1, h.row(check, "thing-0003").MissedListings)

	h.setConfig(check, models.JSONMap{"discoverCount": 3, "discovery": map[string]any{}})
	h.listUp(check, worker)
	r.Zero(h.row(check, "thing-0003").MissedListings)
}

// A rename at the source keeps the rows.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestRenameKeepsRows(t *testing.T) {
	r := require.New(t)
	h := newHarness(t, newSQLite(t), "acme-rename", nil, nil)
	worker := cloudWorker("worker-rename")
	check := h.sleepCheck("things", 2)

	h.listUp(check, worker)
	uid := h.row(check, "thing-0001").UID

	h.setConfig(check, models.JSONMap{
		"discoverCount": 2, "discoverLabelSuffix": " (renamed)", "discovery": map[string]any{},
	})
	h.listUp(check, worker)

	rows := h.rows(check, "")
	r.Len(rows, 2)
	r.Equal(uid, rows[0].UID)
	r.Equal("thing-0001 (renamed)", rows[0].GroupLabel)
}

// The inventory cap stops new rows and says so.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestInventoryFull(t *testing.T) {
	r := require.New(t)
	h := newHarness(t, newSQLite(t), "acme-full", nil, &discovery.Sink{InventoryCap: 5})
	check := h.sleepCheck("things", 8)

	h.listUp(check, cloudWorker("worker-full"))
	r.Len(h.rows(check, ""), 5)
	r.Equal(models.ListingErrorInventoryFull, *h.state(check, "").Error)
}

// A private region lists from its agent; with no capable agent, no task is
// created and the state says why.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestPrivateRegion(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	sqliteDB := newSQLite(t)

	h := newHarness(t, sqliteDB, "acme-private", liveAgents{}, nil)
	check := h.sleepCheck("things", 3, "@dc1")
	job := h.job(check, "@dc1")

	AfterResult(ctx, job, "agent-1", int(models.ResultStatusUp))
	r.Zero(h.taskCount(check))

	state := h.state(check, "@dc1")
	r.Equal(models.ListingErrorNoCapableWorker, *state.Error)
	r.NotNil(state.LastStartedAt)

	out, err := h.srv.RunNow(ctx, check, "@dc1")
	r.NoError(err)
	r.Equal(ReasonNoCapableWorker, out[0].Reason)

	h.srv.deps.Agents = liveAgents{err: errListing}
	_, err = h.srv.RunNow(ctx, check, "@dc1")
	r.Error(err)

	h.srv.deps.Agents = liveAgents{live: true}
	out, err = h.srv.RunNow(ctx, check, "@dc1")
	r.NoError(err)
	r.True(out[0].Started)

	agent := &workertasks.WorkerIdentity{
		UID: "agent-1", Region: "@dc1", OrgUID: h.org.UID, IsAgent: true, Kinds: []string{Kind},
	}
	r.Equal(1, h.drive(agent))

	rows := h.rows(check, "@dc1")
	r.Len(rows, 3)
	r.Nil(h.state(check, "@dc1").Error)
}

// Both paths: the in-process client and an agent give the same rows.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestBothPathsGiveTheSameRows(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, newSQLite(t), "acme-paths", liveAgents{live: true}, nil)

	cloud := h.sleepCheck("cloud", 250)
	h.listUp(cloud, cloudWorker("worker-paths"))

	private := h.sleepCheck("private", 250, "@dc1")
	_, err := h.srv.RunNow(ctx, private, "")
	r.NoError(err)
	h.drive(&workertasks.WorkerIdentity{
		UID: "agent-paths", Region: "@dc1", OrgUID: h.org.UID, IsAgent: true, Kinds: []string{Kind},
	})

	shape := func(rows []*models.DiscoveredCheck) []string {
		out := make([]string, 0, len(rows))
		for _, row := range rows {
			out = append(out, fmt.Sprintf("%s|%s|%s|%s|%s", row.GroupKey, row.ItemKey, row.Type, row.Name, *row.Relation))
		}

		return out
	}

	r.Equal(shape(h.rows(cloud, "")), shape(h.rows(private, "@dc1")))
	r.Len(h.rows(cloud, ""), 250)
}

// Two regions list at the same time, each on its own rows; a cloud listing
// goes to the region of the worker that ran the check.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestTwoRegions(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, newSQLite(t), "acme-regions", nil, nil)
	check := h.sleepCheck("things", 2, "eu", "us")

	worker := models.NewWorker("eu-1", "eu-1")
	region := "eu-west"
	worker.Region = &region
	_, err := h.db.DB().NewInsert().Model(worker).Exec(ctx)
	r.NoError(err)

	AfterResult(ctx, h.job(check, "eu"), worker.UID, int(models.ResultStatusUp))
	AfterResult(ctx, h.job(check, "us"), "", int(models.ResultStatusUp))
	r.Equal(2, h.taskCount(check))

	var regions []string
	r.NoError(h.db.DB().NewSelect().Model((*models.WorkerTask)(nil)).Column("region").
		Where("check_uid = ?", check.UID).Order("region ASC").Scan(ctx, &regions))
	r.Equal([]string{"eu-west", "us"}, regions)

	h.drive(&workertasks.WorkerIdentity{UID: worker.UID, Region: "eu-west", Kinds: []string{Kind}})
	h.drive(&workertasks.WorkerIdentity{UID: "us-1", Region: "us", Kinds: []string{Kind}})

	r.Len(h.rows(check, "eu"), 2)
	r.Len(h.rows(check, "us"), 2)

	// A worker of no known region: the latest cloud worker the job region
	// covers.
	got, err := h.srv.taskRegion(ctx, "eu", "unknown-worker")
	r.NoError(err)
	r.Equal("eu-west", got)
}

// A check deleted, disabled or turned off cancels its listing at claim.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestClaimCancelsAGoneSource(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, newSQLite(t), "acme-gone", nil, nil)
	worker := cloudWorker("worker-gone")
	check := h.sleepCheck("things", 2)

	_, err := h.srv.RunNow(ctx, check, "")
	r.NoError(err)

	_, err = h.db.DB().NewUpdate().Model((*models.Check)(nil)).Set("enabled = ?", false).
		Where("uid = ?", check.UID).Exec(ctx)
	r.NoError(err)

	r.Zero(h.drive(worker))
	r.Empty(h.rows(check, ""))

	// Deleted between two pages: the page is refused, nothing more stored.
	other := h.sleepCheck("other", 450)
	_, err = h.srv.RunNow(ctx, other, "")
	r.NoError(err)

	claim, err := h.tasks.Claim(ctx, worker)
	r.NoError(err)
	r.NoError(h.exec.Run(ctx, claim, &serviceReporter{svc: h.tasks, uid: claim.UID, worker: worker.UID}))
	r.NoError(h.db.DeleteCheck(ctx, other.UID))

	h.drive(worker)
	r.Len(h.rows(other, ""), 200)
}

// A bad page fails its slice with payload_rejected and stores nothing.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestBadPage(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, newSQLite(t), "acme-bad", nil, nil)
	worker := cloudWorker("worker-bad")
	check := h.sleepCheck("things", 2)

	pages := map[string]string{
		"duplicate": `{"items":[{"key":"a"},{"key":"a"}]}`,
		"malformed": `"not a page"`,
		"oversized": oversizedPage(),
		"empty":     ``,
	}

	for name, body := range pages {
		_, err := h.srv.RunNow(ctx, check, "")
		r.NoError(err, name)

		claim, err := h.tasks.Claim(ctx, worker)
		r.NoError(err, name)
		r.NotNil(claim, name)

		err = h.tasks.Step(ctx, claim.UID, worker.UID, workertasks.StepRequest{
			State: json.RawMessage(`{"cursor":"1"}`), Output: json.RawMessage(body),
		})
		r.ErrorIs(err, workertasks.ErrStepRejected, name)

		task, err := h.tasks.Get(ctx, claim.UID)
		r.NoError(err, name)
		r.Zero(task.SliceCount, name)
		r.Equal(models.ListingErrorPayloadRejected, *h.state(check, "").Error, name)
		r.Empty(h.rows(check, ""), name)

		_, err = h.tasks.Cancel(ctx, workertasks.CancelFilter{CheckUID: check.UID, Kind: Kind})
		r.NoError(err, name)
		_, err = h.db.DB().NewDelete().Model((*models.WorkerTask)(nil)).Where("uid = ?", claim.UID).Exec(ctx)
		r.NoError(err, name)
	}

	// A refused last page fails the listing.
	_, err := h.srv.RunNow(ctx, check, "")
	r.NoError(err)

	claim, err := h.tasks.Claim(ctx, worker)
	r.NoError(err)
	r.NoError(h.tasks.Finish(ctx, claim.UID, worker.UID, json.RawMessage(`"nope"`)))
	r.Equal(models.ListingErrorPayloadRejected, *h.state(check, "").Error)
	r.Empty(h.rows(check, ""))
}

func oversizedPage() string {
	items := make([]checkerdef.Finding, checkerdef.MaxFindingsPerPage+1)
	for i := range items {
		items[i] = checkerdef.Finding{Key: fmt.Sprintf("k%d", i)}
	}

	raw, err := json.Marshal(Page{Items: items})
	if err != nil {
		panic(err)
	}

	return string(raw)
}

// Turning discovery off cancels the listing and releases the rows.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestOffLifecycle(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, newSQLite(t), "acme-off", nil, nil)
	check := h.sleepCheck("things", 2)

	h.listUp(check, cloudWorker("worker-off"))
	r.Len(h.rows(check, ""), 2)

	_, err := h.srv.RunNow(ctx, check, "")
	r.NoError(err)

	r.NoError(OffLifecycle(ctx, h.db.DB(), h.tasks, check.UID))
	r.Empty(h.rows(check, ""))

	active, err := h.db.DB().NewSelect().Model((*models.WorkerTask)(nil)).
		Where("check_uid = ?", check.UID).
		Where("status IN (?)", bun.List([]models.WorkerTaskStatus{
			models.WorkerTaskStatusPending, models.WorkerTaskStatusClaimed,
		})).Count(ctx)
	r.NoError(err)
	r.Zero(active)

	r.NoError(OffLifecycle(ctx, h.db.DB(), nil, check.UID))
}

// The states follow the check: one per region while it lists, none
// otherwise.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestSyncStates(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, newSQLite(t), "acme-sync", nil, nil)
	check := h.sleepCheck("things", 2, "eu", "us")

	count := func() int {
		n, err := h.db.DB().NewSelect().Model((*models.CheckDiscoveryState)(nil)).
			Where("check_uid = ?", check.UID).Count(ctx)
		r.NoError(err)

		return n
	}

	r.Equal(2, count())

	check.Regions = []string{"eu"}
	r.NoError(SyncStates(ctx, h.db.DB(), check))
	r.Equal(1, count())
	r.Equal([]string{"eu"}, StateRegions(check))

	check.Enabled = false
	r.False(Listing(check))
	r.NoError(SyncStates(ctx, h.db.DB(), check))
	r.Zero(count())

	check.Regions = nil
	r.Equal([]string{""}, StateRegions(check))
	r.False(Listing(nil))
	r.True(DiscoveryOn(map[string]any{"discovery": map[string]any{}}))
	r.False(DiscoveryOn(map[string]any{"discovery": "yes"}))
	r.False(DiscoveryOn(nil))
}

// Without a registered server, or for a check without discovery, an up
// result runs no query.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestAfterResultWithoutDiscovery(t *testing.T) {
	job := models.NewCheckJob("org", "check", 0)
	job.Config = models.JSONMap{}

	// A check without discovery: AfterResult returns before any query, so
	// a closed database is never reached.
	closed := newSQLite(t)
	newHarness(t, closed, "acme-closed", nil, nil)
	require.NoError(t, closed.Close())

	AfterResult(t.Context(), job, "", int(models.ResultStatusUp))

	job.StoredConfig = models.JSONMap{"discovery": "bad"}
	require.False(t, settingsOf(job).Enabled)

	// With discovery, the failure of the closed database is only logged.
	job.StoredConfig = models.JSONMap{"discovery": map[string]any{}}
	AfterResult(t.Context(), job, "", int(models.ResultStatusUp))

	current.Store(nil)
	AfterResult(t.Context(), job, "", int(models.ResultStatusUp))
}

// failingCanceler fails every cancel.
type failingCanceler struct{}

func (failingCanceler) Cancel(context.Context, workertasks.CancelFilter) (int, error) {
	return 0, errListing
}

// A database error surfaces from every hook, and best-effort writes only log
// it.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestDatabaseErrors(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, newSQLite(t), "acme-errors", nil, nil)
	check := h.sleepCheck("things", 2)
	uid := check.UID

	task := models.NewWorkerTask(h.org.UID, Kind, "")
	task.CheckUID = &uid
	task.Payload = models.JSONMap{payloadJobRegion: ""}

	r.ErrorIs(OffLifecycle(ctx, h.db.DB(), failingCanceler{}, uid), errListing)

	r.NoError(h.db.Close())

	_, _, err := h.srv.start(ctx, h.org.UID, uid, "sleep", "", "", time.Minute, false)
	r.Error(err)

	_, err = h.srv.taskRegion(ctx, "eu", "worker")
	r.Error(err)

	_, err = h.srv.prepareClaim(ctx, task, cloudWorker("w"), nil)
	r.Error(err)

	_, err = h.srv.acceptStep(ctx, task, workertasks.StepRequest{Output: json.RawMessage(`{"items":[]}`)})
	r.Error(err)

	_, err = h.srv.complete(ctx, task, json.RawMessage(`{"items":[]}`))
	r.Error(err)

	r.Error(h.srv.fail(ctx, task, codeListFailed))
	h.srv.rejectPage(ctx, task)
	h.srv.writeError(ctx, task, codeListFailed)
	h.srv.end(ctx, task)

	r.Error(SyncStates(ctx, h.db.DB(), check))
	check.Enabled = false
	r.Error(SyncStates(ctx, h.db.DB(), check))
	r.Error(OffLifecycle(ctx, h.db.DB(), nil, uid))

	r.Error(h.srv.closeState(ctx, &models.CheckDiscoveryState{UID: "x"}, &listingOutcome{complete: true}))
	r.NoError(h.srv.closeState(ctx, nil, nil))

	// A task without a check: nothing to record.
	r.NoError(h.srv.updateState(ctx, models.NewWorkerTask(h.org.UID, Kind, ""), nil))
	src, err := h.srv.source(ctx, models.NewWorkerTask(h.org.UID, Kind, ""))
	r.NoError(err)
	r.Nil(src)
}

// A page accepted twice (the lease lost in between) gives the same rows, and
// a listing never blocks the other task of its check.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestPageAcceptedTwiceAndOtherTasks(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, newSQLite(t), "acme-twice", nil, nil)
	check := h.sleepCheck("things", 3)

	_, err := h.srv.RunNow(ctx, check, "")
	r.NoError(err)

	task := new(models.WorkerTask)
	r.NoError(h.db.DB().NewSelect().Model(task).Where("check_uid = ?", check.UID).Scan(ctx))

	page := json.RawMessage(`{"items":[{"key":"thing-0001","facts":{"name":"thing-0001"}}]}`)

	for range 2 {
		code, acceptErr := h.srv.acceptStep(ctx, task, workertasks.StepRequest{Output: page})
		r.NoError(acceptErr)
		r.Empty(code)
	}

	r.Len(h.rows(check, ""), 1)

	// The one-active-task rule of the other kinds still holds beside a listing.
	other := func() bool {
		crawl := models.NewWorkerTask(h.org.UID, "crawl", "")
		crawl.CheckUID = &check.UID

		created, createErr := h.tasks.CreateIfNone(ctx, h.db.DB(), crawl)
		r.NoError(createErr)

		return created
	}

	r.True(other())
	r.False(other())
	r.Equal(1, h.taskCount(check))
}

// TestCheckRunsUntouched: a check that lists keeps the scheduling of its runs
// (spec 2026-12-19-02, Tests): its job row, schedule, lane and cost, is the
// same after a listing as before, and the same as for a check that does not
// list. The listing is a task of its own, never part of the run.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestCheckRunsUntouched(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, newSQLite(t), "acme-runs", nil, nil)
	worker := cloudWorker("worker-runs")

	listing := h.sleepCheck("lists", 3)
	plain := h.sleepCheck("plain", 3)
	h.setConfig(plain, models.JSONMap{"discoverCount": 3})

	snapshot := func(check *models.Check) models.CheckJob {
		job := h.job(check, "")
		job.Config = nil
		job.UpdatedAt = time.Time{}

		return *job
	}

	beforeListing, beforePlain := snapshot(listing), snapshot(plain)

	AfterResult(ctx, h.job(listing, ""), worker.UID, int(models.ResultStatusUp))
	AfterResult(ctx, h.job(plain, ""), worker.UID, int(models.ResultStatusUp))
	r.Equal(1, h.drive(worker))
	r.Len(h.rows(listing, ""), 3)
	r.Empty(h.rows(plain, ""))

	afterListing, afterPlain := snapshot(listing), snapshot(plain)
	r.Equal(beforeListing, afterListing)
	r.Equal(beforePlain, afterPlain)
	r.Equal(afterPlain.Lane, afterListing.Lane)
	r.Equal(afterPlain.Period, afterListing.Period)
}
