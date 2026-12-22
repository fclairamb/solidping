package sealingswitch_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/defaults"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/sealing"
	"github.com/fclairamb/solidping/server/internal/sealingswitch"
)

const region = "@dc1"

// fakeRewrapper records the re-wraps a switch starts.
type fakeRewrapper struct {
	mu      sync.Mutex
	rotated []string
	regions []string
}

func (f *fakeRewrapper) RewrapAfterRotation(_ context.Context, _, agentUID, oldFingerprint string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.rotated = append(f.rotated, agentUID+"/"+oldFingerprint)

	return nil
}

func (f *fakeRewrapper) RewrapRegion(_ context.Context, _, regionSlug string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.regions = append(f.regions, regionSlug)

	return nil
}

func (f *fakeRewrapper) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]string(nil), f.rotated...)
}

type env struct {
	t      *testing.T
	db     db.Service
	org    *models.Organization
	svc    *sealingswitch.Service
	rewrap *fakeRewrapper
	now    time.Time
	mu     sync.Mutex
}

func newEnv(t *testing.T) *env {
	t.Helper()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return newEnvOn(t, dbSvc, "acme")
}

func newEnvOn(t *testing.T, dbSvc db.Service, orgSlug string) *env {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	org := models.NewOrganization(orgSlug, "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	user := models.NewUser("admin@" + orgSlug + ".test")
	r.NoError(dbSvc.CreateUser(ctx, user))
	r.NoError(dbSvc.CreateOrganizationMember(ctx, models.NewOrganizationMember(org.UID, user.UID, models.MemberRoleAdmin)))

	events := notifier.NewLocalEventNotifier()
	t.Cleanup(func() { _ = events.Close() })

	jobs := jobsvc.NewService(dbSvc.DB(), dbSvc, events, nil)

	e := &env{t: t, db: dbSvc, org: org, rewrap: &fakeRewrapper{}, now: time.Now().UTC()}
	e.svc = sealingswitch.New(dbSvc, e.rewrap, jobs, "https://solidping.acme.test")
	e.svc.Now = e.clock

	return e
}

func (e *env) clock() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()

	return e.now
}

func (e *env) advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.now = e.now.Add(d)
}

func classicKey(t *testing.T) string {
	t.Helper()

	_, recipient, err := credentials.GenerateClassicKeypairForLegacyServer()
	require.NoError(t, err)

	return recipient
}

func hybridKey(t *testing.T) string {
	t.Helper()

	_, recipient, err := credentials.GenerateSealingKeypair()
	require.NoError(t, err)

	return recipient
}

// addAgent inserts an active agent of the region with these keys.
func (e *env) addAgent(name, current, next string) *models.Agent {
	e.t.Helper()

	agent := models.NewAgent(e.org.UID, region, name, "ed-"+name, current, "fp-"+name)
	if next != "" {
		agent.NextSealingPublicKey = &next
	}

	_, err := e.db.DB().NewInsert().Model(agent).Exec(e.t.Context())
	require.NoError(e.t, err)

	return agent
}

func (e *env) row(uid string) *models.Agent {
	e.t.Helper()

	agent, err := e.db.GetAgent(e.t.Context(), uid)
	require.NoError(e.t, err)

	return agent
}

func (e *env) evaluate() *sealingswitch.Outcome {
	e.t.Helper()

	outcome, err := e.svc.Evaluate(e.t.Context(), e.org.UID, region)
	require.NoError(e.t, err)
	e.svc.Wait()

	return outcome
}

func (e *env) events(eventType models.EventType) []*models.Event {
	e.t.Helper()

	events, err := e.db.ListEvents(e.t.Context(), &models.ListEventsFilter{
		OrganizationUID: e.org.UID, EventTypes: []models.EventType{eventType},
	})
	require.NoError(e.t, err)

	return events
}

func (e *env) window() *sealing.RegionWindow {
	e.t.Helper()

	windows, err := sealing.RegionWindows(e.t.Context(), e.db, e.org.UID)
	require.NoError(e.t, err)

	if window, ok := windows[region]; ok {
		return &window
	}

	return nil
}

// emails returns the variant of every queued sealing key email.
func (e *env) emails() []string {
	e.t.Helper()

	var jobs []*models.Job
	require.NoError(e.t, e.db.DB().NewSelect().Model(&jobs).Where("type = ?", "email").Scan(e.t.Context()))

	var out []string

	for _, job := range jobs {
		var cfg struct {
			Template     string         `json:"template"`
			TemplateData map[string]any `json:"templateData"`
		}
		raw, err := json.Marshal(job.Config)
		require.NoError(e.t, err)
		require.NoError(e.t, json.Unmarshal(raw, &cfg))

		if cfg.Template == "agents-sealing-keys.html" {
			variant, _ := cfg.TemplateData["Variant"].(string)
			out = append(out, variant)
		}
	}

	return out
}

// windowEmails is emails without the once-per-org classic notice.
func (e *env) windowEmails() []string {
	e.t.Helper()

	var out []string

	for _, variant := range e.emails() {
		if variant != sealingswitch.VariantClassicNotice {
			out = append(out, variant)
		}
	}

	return out
}

func recipientsOfRegion(t *testing.T, e *env) []string {
	t.Helper()

	recipients, err := sealing.RecipientsForRegions(t.Context(), e.db, e.org.UID, []string{region})
	require.NoError(t, err)

	return sealing.RecipientKeys(recipients)
}

// TestSwitchWhenEveryAgentConverted: the last classic agent getting a hybrid
// key switches the region at once; the converted agents re-wrap.
func TestSwitchWhenEveryAgentConverted(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)

	classicA, classicB := classicKey(t), classicKey(t)
	hybridA, hybridB := hybridKey(t), hybridKey(t)

	a := e.addAgent("a", classicA, hybridA)
	b := e.addAgent("b", classicB, "")

	// Classic region: blobs go to classic keys only, the window opens.
	r.ElementsMatch([]string{classicA, classicB}, recipientsOfRegion(t, e))
	r.False(e.evaluate().Switched)
	r.NotNil(e.window(), "the first hybrid key opens the window")

	_, err := e.db.DB().NewUpdate().Model((*models.Agent)(nil)).
		Set("next_sealing_public_key = ?", hybridB).Where("uid = ?", b.UID).Exec(t.Context())
	r.NoError(err)

	outcome := e.evaluate()
	r.True(outcome.Switched)
	r.Equal(sealingswitch.ReasonAllConverted, outcome.Reason)
	r.Empty(outcome.OutOfSync)

	rowA := e.row(a.UID)
	r.Equal(hybridA, rowA.SealingPublicKey)
	r.NotNil(rowA.PreviousSealingPublicKey)
	r.Equal(classicA, *rowA.PreviousSealingPublicKey)
	r.Nil(rowA.NextSealingPublicKey)

	r.ElementsMatch([]string{hybridA, hybridB}, recipientsOfRegion(t, e))
	r.Nil(e.window(), "the switch closes the window")
	r.Len(e.events(models.EventTypePrivateRegionSealingSwitched), 1)
	r.ElementsMatch([]string{
		a.UID + "/" + credentials.RecipientFingerprint(classicA),
		b.UID + "/" + credentials.RecipientFingerprint(classicB),
	}, e.rewrap.calls())

	// A second evaluation does nothing.
	r.False(e.evaluate().Switched)
	r.Len(e.events(models.EventTypePrivateRegionSealingSwitched), 1)
}

// TestSwitchAfterTheWindowWithAnAgentOutOfSync: 30 days after the window
// opened, one converted agent is enough; the other is out of sync.
func TestSwitchAfterTheWindowWithAnAgentOutOfSync(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)

	classicA, classicB, hybridA := classicKey(t), classicKey(t), hybridKey(t)
	a := e.addAgent("a", classicA, hybridA)
	b := e.addAgent("b", classicB, "")

	r.False(e.evaluate().Switched)

	e.advance(29 * 24 * time.Hour)
	r.False(e.evaluate().Switched, "the window is not over")

	e.advance(24 * time.Hour)

	outcome := e.evaluate()
	r.True(outcome.Switched)
	r.Equal(sealingswitch.ReasonWindowElapsed, outcome.Reason)
	r.Equal([]string{b.UID}, outcome.OutOfSync)

	rowB := e.row(b.UID)
	r.Empty(rowB.SealingPublicKey, "an out-of-sync agent gets no new blob")
	r.NotNil(rowB.PreviousSealingPublicKey)
	r.Equal(classicB, *rowB.PreviousSealingPublicKey, "it keeps running the blobs that list its key")

	r.Equal([]string{hybridA}, recipientsOfRegion(t, e))
	r.Equal(hybridA, e.row(a.UID).SealingPublicKey)
	r.Len(e.events(models.EventTypeAgentOutOfSync), 1)
	r.Contains(e.emails(), sealingswitch.VariantOutOfSync)
}

// TestNoSwitchWithoutAConvertedAgent: a new agent waiting with a hybrid key
// is not a converted agent: it holds no classic key of the region, so it
// cannot re-wrap the blobs. The window stays open.
func TestNoSwitchWithoutAConvertedAgent(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)

	classicA := classicKey(t)
	hybridNew := hybridKey(t)

	e.addAgent("a", classicA, "")
	newcomer := e.addAgent("new", "", hybridNew)

	r.False(e.evaluate().Switched)
	r.NotNil(e.window())

	// The new agent waits: no blob is sealed to its key yet.
	r.Equal([]string{classicA}, recipientsOfRegion(t, e))
	r.Equal(hybridNew, e.row(newcomer.UID).HybridSealingKey())

	e.advance(31 * 24 * time.Hour)
	r.False(e.evaluate().Switched)
	r.NotNil(e.window(), "the window stays open")
}

// TestAgentRemovalTriggersTheSwitch: revoking the last classic agent without
// a hybrid key lets every remaining agent switch.
func TestAgentRemovalTriggersTheSwitch(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)

	a := e.addAgent("a", classicKey(t), hybridKey(t))
	b := e.addAgent("b", classicKey(t), "")

	r.False(e.evaluate().Switched)

	r.NoError(e.db.RevokeAgent(t.Context(), e.org.UID, b.UID))

	outcome := e.evaluate()
	r.True(outcome.Switched)
	r.Empty(outcome.OutOfSync)
	r.True(models.IsHybridSealingKey(e.row(a.UID).SealingPublicKey))
}

// TestConcurrentTriggersSwitchOnce: two evaluations at the same time switch
// the region once.
func TestConcurrentTriggersSwitchOnce(t *testing.T) {
	t.Parallel()

	runConcurrentTriggersSwitchOnce(t, newEnv(t))
}

func runConcurrentTriggersSwitchOnce(t *testing.T, e *env) {
	t.Helper()

	r := require.New(t)

	e.addAgent("a", classicKey(t), hybridKey(t))
	e.addAgent("b", classicKey(t), hybridKey(t))

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		switched int
	)

	for range 4 {
		wg.Go(func() {
			outcome, err := e.svc.Evaluate(t.Context(), e.org.UID, region)
			if err != nil {
				return
			}

			mu.Lock()
			defer mu.Unlock()

			if outcome.Switched {
				switched++
			}
		})
	}

	wg.Wait()
	e.svc.Wait()

	r.Equal(1, switched)
	r.Len(e.events(models.EventTypePrivateRegionSealingSwitched), 1)
}

// TestLateAgentAfterTheSwitch: an out-of-sync agent that registers a hybrid
// key gets it current at once (no window), and new blobs list it.
func TestLateAgentAfterTheSwitch(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)

	hybridA := hybridKey(t)
	e.addAgent("a", classicKey(t), hybridA)
	b := e.addAgent("b", classicKey(t), "")

	e.evaluate()
	e.advance(31 * 24 * time.Hour)
	r.True(e.evaluate().Switched)

	late := hybridKey(t)
	_, err := e.db.DB().NewUpdate().Model((*models.Agent)(nil)).
		Set("sealing_public_key = ?", late).Where("uid = ?", b.UID).Exec(t.Context())
	r.NoError(err)

	r.False(e.evaluate().Switched)
	r.Nil(e.window(), "a hybrid region has no window")
	r.ElementsMatch([]string{hybridA, late}, recipientsOfRegion(t, e))
}

// TestWindowEmailsAreSentOnce: the first email 24 h after the window opened,
// the second 7 days before the switch date, each once.
func TestWindowEmailsAreSentOnce(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)
	ctx := t.Context()

	e.addAgent("a", classicKey(t), hybridKey(t))
	e.addAgent("b", classicKey(t), "")

	r.NoError(e.svc.Sweep(ctx))
	r.Empty(e.windowEmails(), "no email before 24 h")

	e.advance(25 * time.Hour)
	r.NoError(e.svc.Sweep(ctx))
	r.NoError(e.svc.Sweep(ctx))
	r.Equal([]string{sealingswitch.VariantWindowOpen}, e.windowEmails())

	e.advance(23 * 24 * time.Hour)
	r.NoError(e.svc.Sweep(ctx))
	r.NoError(e.svc.Sweep(ctx))
	r.Equal([]string{sealingswitch.VariantWindowOpen, sealingswitch.VariantWindowClosing}, e.windowEmails())
	r.Equal(2, e.window().EmailsSent)

	e.advance(7 * 24 * time.Hour)
	r.NoError(e.svc.Sweep(ctx))
	e.svc.Wait()
	r.ElementsMatch([]string{
		sealingswitch.VariantWindowOpen, sealingswitch.VariantWindowClosing, sealingswitch.VariantOutOfSync,
	}, e.windowEmails(), "the switch mails the out-of-sync agent once")
}

// TestClassicNoticeIsSentOncePerOrg: 24 h after the server first saw an
// agent with a classic key that cannot convert on its own.
func TestClassicNoticeIsSentOncePerOrg(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)
	ctx := t.Context()

	e.addAgent("readonly", classicKey(t), "")

	// A second admin, on the default address, gets no job (issue #1726).
	seed := models.NewUser(defaults.Email)
	r.NoError(e.db.CreateUser(ctx, seed))
	r.NoError(e.db.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(e.org.UID, seed.UID, models.MemberRoleAdmin)))

	r.NoError(e.svc.Sweep(ctx))
	r.Empty(e.emails())

	notice, err := sealing.GetClassicNotice(ctx, e.db, e.org.UID)
	r.NoError(err)
	r.NotNil(notice)

	e.advance(25 * time.Hour)
	r.NoError(e.svc.Sweep(ctx))
	e.advance(25 * time.Hour)
	r.NoError(e.svc.Sweep(ctx))

	r.Equal([]string{sealingswitch.VariantClassicNotice}, e.emails())
}
