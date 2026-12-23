package sealingswitch_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/regions"
	"github.com/fclairamb/solidping/server/internal/sealing"
	"github.com/fclairamb/solidping/server/internal/sealingswitch"
)

var errInjected = errors.New("injected failure")

// faultyStore is a db.Service that fails chosen calls. A threshold n > 0
// fails the n-th call of that method (counted since the last arm) and every
// later one.
type faultyStore struct {
	db.Service

	mu    sync.Mutex
	rawDB *bun.DB

	paramFrom  map[string]int
	paramCalls map[string]int
	setParam   map[string]bool

	activeFrom, activeCalls       int
	allAgentsFrom, allAgentsCalls int
	failWorkers                   bool
	failGetOrg                    bool
	failMembers                   bool
}

func newFaultyStore(t *testing.T) *faultyStore {
	t.Helper()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return &faultyStore{Service: dbSvc}
}

// arm sets the faults and resets the call counters.
func (f *faultyStore) arm(set func(*faultyStore)) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.paramFrom, f.paramCalls, f.setParam = map[string]int{}, map[string]int{}, map[string]bool{}
	f.activeCalls, f.allAgentsCalls = 0, 0
	set(f)
}

func reached(calls *int, from int) bool {
	*calls++

	return from > 0 && *calls >= from
}

func (f *faultyStore) DB() *bun.DB {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.rawDB != nil {
		return f.rawDB
	}

	return f.Service.DB()
}

func (f *faultyStore) GetOrgParameter(ctx context.Context, orgUID, key string) (*models.Parameter, error) {
	f.mu.Lock()

	fail := false

	if f.paramFrom != nil {
		calls := f.paramCalls[key]
		fail = reached(&calls, f.paramFrom[key])
		f.paramCalls[key] = calls
	}

	f.mu.Unlock()

	if fail {
		return nil, errInjected
	}

	return f.Service.GetOrgParameter(ctx, orgUID, key)
}

func (f *faultyStore) SetOrgParameter(ctx context.Context, orgUID, key string, value any, secret bool) error {
	f.mu.Lock()
	fail := f.setParam[key]
	f.mu.Unlock()

	if fail {
		return errInjected
	}

	return f.Service.SetOrgParameter(ctx, orgUID, key, value, secret)
}

func (f *faultyStore) ListActiveAgentsByRegion(ctx context.Context, orgUID, region string) ([]*models.Agent, error) {
	f.mu.Lock()
	fail := reached(&f.activeCalls, f.activeFrom)
	f.mu.Unlock()

	if fail {
		return nil, errInjected
	}

	return f.Service.ListActiveAgentsByRegion(ctx, orgUID, region)
}

func (f *faultyStore) ListAllAgents(ctx context.Context) ([]*models.Agent, error) {
	f.mu.Lock()
	fail := reached(&f.allAgentsCalls, f.allAgentsFrom)
	f.mu.Unlock()

	if fail {
		return nil, errInjected
	}

	return f.Service.ListAllAgents(ctx)
}

func (f *faultyStore) ListWorkers(ctx context.Context) ([]*models.Worker, error) {
	f.mu.Lock()
	fail := f.failWorkers
	f.mu.Unlock()

	if fail {
		return nil, errInjected
	}

	return f.Service.ListWorkers(ctx)
}

func (f *faultyStore) GetOrganization(ctx context.Context, uid string) (*models.Organization, error) {
	f.mu.Lock()
	fail := f.failGetOrg
	f.mu.Unlock()

	if fail {
		return nil, errInjected
	}

	return f.Service.GetOrganization(ctx, uid)
}

func (f *faultyStore) ListMembersByOrg(ctx context.Context, orgUID string) ([]*models.OrganizationMember, error) {
	f.mu.Lock()
	fail := f.failMembers
	f.mu.Unlock()

	if fail {
		return nil, errInjected
	}

	return f.Service.ListMembersByOrg(ctx, orgUID)
}

// faultyEnv is an env whose service goes through a faultyStore; e.db stays
// the real store so the assertions read the truth.
type faultyEnv struct {
	*env

	store *faultyStore
}

func newFaultyEnv(t *testing.T) *faultyEnv {
	t.Helper()

	store := newFaultyStore(t)
	e := newEnvOn(t, store, "acme")
	e.db = store.Service

	return &faultyEnv{env: e, store: store}
}

// schemalessDB is an in-memory SQLite database without any table.
func schemalessDB(t *testing.T) *bun.DB {
	t.Helper()

	raw, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	t.Cleanup(func() { _ = raw.Close() })

	return raw.DB()
}

// failOn installs a SQLite trigger aborting the matching statements.
func (e *env) failOn(name, event, table, when string) {
	e.t.Helper()

	_, err := e.db.DB().ExecContext(e.t.Context(),
		"CREATE TRIGGER "+name+" BEFORE "+event+" ON "+table+" WHEN "+when+
			" BEGIN SELECT RAISE(ABORT, 'injected failure'); END")
	require.NoError(e.t, err)
}

// shareRegion gives the region a shared key: it is no longer per agent.
func (e *env) shareRegion(recipient string) {
	e.t.Helper()

	ctx := e.t.Context()

	key, err := sealing.NewRegionKey(recipient, e.clock())
	require.NoError(e.t, err)
	require.NoError(e.t, sealing.SetRegionKeys(ctx, e.db, e.org.UID, map[string]sealing.RegionKey{region: key}))
	require.NoError(e.t, e.db.SetOrgParameter(ctx, e.org.UID, regions.ParamCustomRegions,
		[]regions.RegionDefinition{{Slug: "dc1", Name: "DC1"}}, false))
}

// addAgentIn inserts an active agent of another region.
func (e *env) addAgentIn(regionSlug, name, current string) *models.Agent {
	e.t.Helper()

	agent := models.NewAgent(e.org.UID, regionSlug, name, "ed-"+name, current, "fp-"+name)
	_, err := e.db.DB().NewInsert().Model(agent).Exec(e.t.Context())
	require.NoError(e.t, err)

	return agent
}

func (e *env) classicNotice() *sealing.ClassicNotice {
	e.t.Helper()

	notice, err := sealing.GetClassicNotice(e.t.Context(), e.db, e.org.UID)
	require.NoError(e.t, err)

	return notice
}

// errRewrapper fails every re-wrap.
type errRewrapper struct {
	mu    sync.Mutex
	calls int
}

func (f *errRewrapper) RewrapAfterRotation(context.Context, string, string, string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls++

	return errInjected
}

func (f *errRewrapper) RewrapRegion(context.Context, string, string) error {
	return errInjected
}

// failingJobs is a jobsvc.Service whose CreateJob always fails.
type failingJobs struct {
	jobsvc.Service
}

func (failingJobs) CreateJob(
	context.Context, string, string, json.RawMessage, *jobsvc.JobOptions,
) (*models.Job, error) {
	return nil, errInjected
}

// TestEvaluateOutOfScope: no org, a public region and a shared-key region
// are never switched; the shared one loses its window.
func TestEvaluateOutOfScope(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)
	ctx := t.Context()

	for _, args := range [][2]string{{"", region}, {e.org.UID, "eu-west-1"}} {
		outcome, err := e.svc.Evaluate(ctx, args[0], args[1])
		r.NoError(err)
		r.False(outcome.Switched)
	}

	e.addAgent("a", classicKey(t), hybridKey(t))
	e.addAgent("b", classicKey(t), "")
	r.False(e.evaluate().Switched)
	r.NotNil(e.window())

	e.shareRegion(classicKey(t))

	outcome := e.evaluate()
	r.False(outcome.Switched)
	r.Empty(outcome.Converted)
	r.Nil(e.window(), "a shared-key region has no window")
}

// TestEvaluateStoreFailures: every store failure of an evaluation is
// returned, and nothing switches.
func TestEvaluateStoreFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		arm  func(*testing.T, *faultyStore)
	}{
		{name: "region keys unreadable", arm: func(_ *testing.T, f *faultyStore) {
			f.paramFrom[sealing.ParamKeyRegionKeys] = 1
		}},
		{name: "windows unreadable", arm: func(_ *testing.T, f *faultyStore) {
			f.paramFrom[sealing.ParamKeyRegionWindows] = 1
		}},
		{name: "agents unreadable in the transaction", arm: func(t *testing.T, f *faultyStore) {
			t.Helper()
			f.rawDB = schemalessDB(t)
		}},
		{name: "region keys unreadable after the transaction", arm: func(_ *testing.T, f *faultyStore) {
			f.paramFrom[sealing.ParamKeyRegionKeys] = 2
		}},
		{name: "waiting keys unreadable", arm: func(_ *testing.T, f *faultyStore) {
			f.activeFrom = 2
		}},
		{name: "window not stored", arm: func(_ *testing.T, f *faultyStore) {
			f.setParam[sealing.ParamKeyRegionWindows] = true
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			e := newFaultyEnv(t)

			e.addAgent("a", classicKey(t), hybridKey(t))
			e.addAgent("b", classicKey(t), "")

			e.store.arm(func(f *faultyStore) { tc.arm(t, f) })

			_, err := e.svc.Evaluate(t.Context(), e.org.UID, region)
			r.Error(err)
			r.Nil(e.window(), "no window opened")
			r.Empty(e.events(models.EventTypePrivateRegionSealingSwitched))
		})
	}
}

// TestSwitchWriteFailures: a write failing inside the switch transaction
// rolls the whole switch back.
func TestSwitchWriteFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		elapse bool
		event  string
		table  string
		when   string
	}{
		{
			name:  "next key not promoted",
			event: "UPDATE", table: "agents",
			when: "OLD.next_sealing_public_key IS NOT NULL AND NEW.next_sealing_public_key IS NULL",
		},
		{
			name: "agent not left out of sync", elapse: true,
			event: "UPDATE", table: "agents", when: "NEW.sealing_public_key = ''",
		},
		{
			name: "out of sync event not recorded", elapse: true,
			event: "INSERT", table: "events", when: "NEW.event_type = 'agent.out_of_sync'",
		},
		{
			name:  "switch event not recorded",
			event: "INSERT", table: "events", when: "NEW.event_type = 'private_region.sealing_switched'",
		},
	}

	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			e := newEnv(t)

			classicA, classicB := classicKey(t), classicKey(t)
			a := e.addAgent("a", classicA, hybridKey(t))

			next := ""
			if !tc.elapse {
				next = hybridKey(t)
			}

			e.addAgent("b", classicB, next)

			if tc.elapse {
				// The first evaluation opens the window; the switch comes after it.
				r.False(e.evaluate().Switched)
				e.advance(31 * 24 * time.Hour)
			}

			e.failOn("fail_"+string(rune('a'+i)), tc.event, tc.table, tc.when)

			_, err := e.svc.Evaluate(t.Context(), e.org.UID, region)
			r.Error(err)
			r.Contains(err.Error(), "injected failure")
			r.Equal(classicA, e.row(a.UID).SealingPublicKey, "the switch rolled back")
			r.Empty(e.events(models.EventTypePrivateRegionSealingSwitched))
		})
	}
}

// TestPromoteStragglers: in a region that is no longer classic, a waiting
// hybrid key becomes current at once; a failure to promote is returned.
func TestPromoteStragglers(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	e := newEnv(t)
	hybridA, hybridB := hybridKey(t), hybridKey(t)
	e.addAgent("a", hybridA, "")
	b := e.addAgent("b", "", hybridB)

	outcome := e.evaluate()
	r.False(outcome.Switched)
	r.Equal(map[string]string{b.UID: ""}, outcome.Converted)
	r.Equal(hybridB, e.row(b.UID).SealingPublicKey)
	r.Nil(e.row(b.UID).NextSealingPublicKey)
	r.ElementsMatch([]string{hybridA, hybridB}, recipientsOfRegion(t, e))

	failing := newEnv(t)
	failing.addAgent("a", hybridKey(t), "")
	c := failing.addAgent("c", "", hybridKey(t))
	failing.failOn("fail_promote", "UPDATE", "agents", "NEW.next_sealing_public_key IS NULL")

	_, err := failing.svc.Evaluate(t.Context(), failing.org.UID, region)
	r.Error(err)
	r.Empty(failing.row(c.UID).SealingPublicKey)
}

// TestSwitchWithNewcomerAndHybridAgent: an agent already hybrid stays as it
// is, a newcomer with no classic key becomes current without a re-wrap.
func TestSwitchWithNewcomerAndHybridAgent(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)

	classicA, hybridA, hybridB, hybridC := classicKey(t), hybridKey(t), hybridKey(t), hybridKey(t)
	a := e.addAgent("a", classicA, hybridA)
	b := e.addAgent("b", hybridB, "")
	c := e.addAgent("c", "", hybridC)
	// A board that does not hold stored credentials is not waited for.
	board := e.addAgent("board", "", "")
	require.NoError(t, db.SetAgentDescription(t.Context(), e.db.DB(), board, &models.AgentDescription{
		Software: "esp32-agent", CheckTypes: []string{}, Capabilities: []string{models.CapabilityIPv4},
	}))

	outcome := e.evaluate()
	r.True(outcome.Switched)
	r.Equal(sealingswitch.ReasonAllConverted, outcome.Reason)
	r.Len(outcome.Converted, 2)
	r.Empty(outcome.Converted[c.UID], "the newcomer replaced no key")
	r.NotContains(outcome.Converted, b.UID)
	r.Empty(outcome.OutOfSync)

	r.Equal(hybridB, e.row(b.UID).SealingPublicKey)
	r.Nil(e.row(c.UID).PreviousSealingPublicKey)
	r.Len(e.rewrap.calls(), 1, "only the converted agent re-wraps")
	r.Contains(e.rewrap.calls()[0], a.UID)
}

// TestRewrapFailuresAreLogged: a re-wrap that cannot start does not undo the
// switch; RewrapRegion delegates, or does nothing without a re-wrapper.
func TestRewrapFailuresAreLogged(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)
	ctx := t.Context()

	rewrap := &errRewrapper{}
	e.svc = sealingswitch.New(e.db, rewrap, nil, "")
	e.svc.Now = e.clock

	e.addAgent("a", classicKey(t), hybridKey(t))
	b := e.addAgent("b", classicKey(t), "")

	r.False(e.evaluate().Switched)
	e.advance(31 * 24 * time.Hour)

	outcome := e.evaluate()
	r.True(outcome.Switched)
	r.Equal([]string{b.UID}, outcome.OutOfSync)
	r.Equal(1, rewrap.calls)
	r.Empty(e.emails(), "no job service, no email")

	r.ErrorIs(e.svc.RewrapRegion(ctx, e.org.UID, region), errInjected)

	r.NoError(sealingswitch.New(e.db, nil, nil, "").RewrapRegion(ctx, e.org.UID, region))

	r.NoError(newEnv(t).svc.RewrapRegion(ctx, e.org.UID, region))

	recorded := newEnv(t)
	r.NoError(recorded.svc.RewrapRegion(ctx, recorded.org.UID, region))
	r.NoError(recorded.svc.EvaluateRegion(ctx, recorded.org.UID, region))
	r.Equal([]string{region}, recorded.rewrap.regions)
}

// TestOutOfSyncEmailFailures: the switch succeeds whatever happens to its
// email; the email goes to the admins with a usable address only.
func TestOutOfSyncEmailFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		arm        func(*faultyStore)
		failJobs   bool
		wantEmails int
	}{
		{name: "sent", arm: func(*faultyStore) {}, wantEmails: 1},
		{name: "agents unreadable", arm: func(f *faultyStore) { f.activeFrom = 2 }},
		{name: "organization unreadable", arm: func(f *faultyStore) { f.failGetOrg = true }},
		{name: "members unreadable", arm: func(f *faultyStore) { f.failMembers = true }},
		{name: "job not created", arm: func(*faultyStore) {}, failJobs: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			e := newFaultyEnv(t)
			ctx := t.Context()

			for _, member := range []struct {
				address string
				role    models.MemberRole
			}{{"not an address", models.MemberRoleAdmin}, {"bob@acme.test", models.MemberRoleViewer}} {
				user := models.NewUser(member.address)
				r.NoError(e.db.CreateUser(ctx, user))
				r.NoError(e.db.CreateOrganizationMember(ctx, models.NewOrganizationMember(e.org.UID, user.UID, member.role)))
			}

			if tc.failJobs {
				events := jobsvc.NewService(e.db.DB(), e.db, nil, nil)
				e.svc = sealingswitch.New(e.store, e.rewrap, failingJobs{Service: events}, "")
				e.svc.Now = e.clock
			}

			e.addAgent("a", classicKey(t), hybridKey(t))
			b := e.addAgent("b", classicKey(t), "")

			r.False(e.evaluate().Switched)
			e.advance(31 * 24 * time.Hour)

			e.store.arm(tc.arm)

			outcome := e.evaluate()
			r.True(outcome.Switched)
			r.Equal([]string{b.UID}, outcome.OutOfSync)
			r.Len(e.windowEmails(), tc.wantEmails)
		})
	}
}

// TestSweepFailures: a failing listing fails the sweep; a failing org is
// logged and skipped, and what came after its failure is not done.
func TestSweepFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		arm        func(*testing.T, *faultyStore)
		wantErr    bool
		wantNotice bool
	}{
		{name: "agents unlisted", arm: func(_ *testing.T, f *faultyStore) { f.allAgentsFrom = 1 }, wantErr: true},
		{name: "workers unlisted", arm: func(_ *testing.T, f *faultyStore) { f.failWorkers = true }, wantErr: true},
		{name: "agents unlisted for capabilities", arm: func(_ *testing.T, f *faultyStore) {
			f.allAgentsFrom = 2
		}, wantErr: true},
		{name: "windows unreadable", arm: func(_ *testing.T, f *faultyStore) {
			f.paramFrom[sealing.ParamKeyRegionWindows] = 1
		}},
		{name: "evaluation failed", arm: func(t *testing.T, f *faultyStore) {
			t.Helper()
			f.rawDB = schemalessDB(t)
		}},
		{name: "windows unreadable for the emails", arm: func(_ *testing.T, f *faultyStore) {
			f.paramFrom[sealing.ParamKeyRegionWindows] = 3
		}},
		{name: "region keys unreadable for the notice", arm: func(_ *testing.T, f *faultyStore) {
			f.paramFrom[sealing.ParamKeyRegionKeys] = 3
		}},
		{name: "notice unreadable", arm: func(_ *testing.T, f *faultyStore) {
			f.paramFrom[sealing.ParamKeyClassicNoticeSent] = 1
		}},
		{name: "no fault", arm: func(*testing.T, *faultyStore) {}, wantNotice: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			e := newFaultyEnv(t)

			// A classic agent that cannot convert: the notice clock starts.
			e.addAgent("readonly", classicKey(t), "")

			e.store.arm(func(f *faultyStore) { tc.arm(t, f) })

			err := e.svc.Sweep(t.Context())
			if tc.wantErr {
				r.ErrorIs(err, errInjected)
			} else {
				r.NoError(err)
			}

			r.Equal(tc.wantNotice, e.classicNotice() != nil)
		})
	}
}

// TestSweepWindowEmailAgentsUnreadable: a window email whose agents cannot
// be listed is not sent and not counted.
func TestSweepWindowEmailAgentsUnreadable(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newFaultyEnv(t)
	ctx := t.Context()

	e.addAgent("a", classicKey(t), hybridKey(t))
	e.addAgent("b", classicKey(t), "")

	r.NoError(e.svc.Sweep(ctx))
	r.NotNil(e.window())

	e.advance(25 * time.Hour)
	e.store.arm(func(f *faultyStore) { f.activeFrom = 2 })

	r.NoError(e.svc.Sweep(ctx))
	r.Empty(e.windowEmails())
	r.Zero(e.window().EmailsSent)
}

// TestClassicNoticeForASharedClassicKey: a classic shared region key alone
// triggers the notice; system and revoked agents are not swept.
func TestClassicNoticeForASharedClassicKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)
	ctx := t.Context()

	e.addAgentIn("@other", "hybrid", hybridKey(t))

	// Hybrid keys only: nothing to notice.
	r.NoError(e.svc.Sweep(ctx))
	r.Nil(e.classicNotice())

	e.shareRegion(classicKey(t))

	revoked := e.addAgentIn("@other", "revoked", classicKey(t))
	r.NoError(e.db.RevokeAgent(ctx, e.org.UID, revoked.UID))

	system := models.NewSystemAgent("eu-west-1", "fly-1", "ed-s", classicKey(t), "fp-s")
	_, err := e.db.DB().NewInsert().Model(system).Exec(ctx)
	r.NoError(err)

	r.NoError(e.svc.Sweep(ctx))
	r.NotNil(e.classicNotice())
	r.Empty(e.emails())

	e.advance(25 * time.Hour)
	r.NoError(e.svc.Sweep(ctx))
	r.Equal([]string{sealingswitch.VariantClassicNotice}, e.emails())
	r.False(e.classicNotice().SentAt.IsZero())
}
