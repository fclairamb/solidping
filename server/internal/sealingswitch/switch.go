// Package sealingswitch moves the per-agent private regions from classic
// (X25519) to hybrid (post-quantum) sealing keys (issue #1177 part C).
//
// In a classic region, an agent's hybrid key waits in next_sealing_public_key.
// The first one opens a window (sealing.RegionWindow). The region switches
// when every active agent holds a hybrid key, or, once the window is
// sealing.SwitchWindow old, when at least one converted agent exists (it holds
// a classic key of the region and a hybrid key: it can re-wrap the blobs).
// The switch makes every next key current, leaves the agents without a hybrid
// key out of sync, and starts the re-wrap of the region's blobs on the
// converted agents.
package sealingswitch

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/dblock"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/regions"
	"github.com/fclairamb/solidping/server/internal/sealing"
)

// Rewrapper starts the re-wraps after a switch. Implemented by
// rewraptask.Server.
type Rewrapper interface {
	// RewrapAfterRotation re-wraps the blobs listing an agent's old key on it.
	RewrapAfterRotation(ctx context.Context, orgUID, agentUID, oldFingerprint string) error
	// RewrapRegion re-wraps the region's blobs not sealed to its current keys.
	RewrapRegion(ctx context.Context, orgUID, region string) error
}

// auditTargetRegion and auditTargetAgent are the event target types.
const (
	auditTargetRegion = "private_region"
	auditTargetAgent  = "agent"
)

// Payload keys of the switch events.
const (
	payloadRegion    = "region"
	payloadSwitched  = "switched"
	payloadOutOfSync = "out_of_sync"
	payloadReason    = "reason"
)

// Switch reasons.
const (
	// ReasonAllConverted: every active agent held a hybrid key.
	ReasonAllConverted = "all_converted"
	// ReasonWindowElapsed: the window was over and one agent had converted.
	ReasonWindowElapsed = "window_elapsed"
)

// Service evaluates and runs the switch.
type Service struct {
	db      db.Service
	rewrap  Rewrapper
	jobs    jobsvc.Service
	baseURL string
	logger  *slog.Logger

	// Window is sealing.SwitchWindow; tests shorten it.
	Window time.Duration
	// Now is the clock; tests move it.
	Now func() time.Time

	locks sync.Map // org+region -> *sync.Mutex
	wg    sync.WaitGroup
}

// New builds the switch service. rewrap and jobs may be nil (no re-wrap, no
// email).
func New(dbService db.Service, rewrap Rewrapper, jobs jobsvc.Service, baseURL string) *Service {
	return &Service{
		db:      dbService,
		rewrap:  rewrap,
		jobs:    jobs,
		baseURL: baseURL,
		logger:  slog.Default().With("component", "sealing_switch"),
		Window:  sealing.SwitchWindow,
		Now:     time.Now,
	}
}

// Outcome is what Evaluate did.
type Outcome struct {
	// Switched reports a switch.
	Switched bool
	// Reason is ReasonAllConverted or ReasonWindowElapsed.
	Reason string
	// Converted are the agents whose next key became current, with the
	// fingerprint of the classic key they replaced.
	Converted map[string]string
	// OutOfSync are the active agents left without a hybrid key.
	OutOfSync []string
}

// decision is the switch condition of a region.
type decision struct {
	switchNow bool
	reason    string
}

// decide evaluates the switch condition on the region's active agents.
func decide(agents []*models.Agent, window *sealing.RegionWindow, now time.Time, length time.Duration) decision {
	hasNext := false
	allHybrid := true
	converted := false

	for _, agent := range agents {
		if agent.NextSealingKey() != "" {
			hasNext = true
		}

		if agent.NeedsHybridSealingKey() {
			allHybrid = false
		}

		if models.IsClassicSealingKey(agent.SealingPublicKey) && models.IsHybridSealingKey(agent.NextSealingKey()) {
			converted = true
		}
	}

	if !hasNext {
		return decision{}
	}

	if allHybrid {
		return decision{switchNow: true, reason: ReasonAllConverted}
	}

	if window != nil && !now.Before(window.StartedAt.Add(length)) && converted {
		return decision{switchNow: true, reason: ReasonWindowElapsed}
	}

	return decision{}
}

// regionLock serializes the evaluations of one region in this process; the
// advisory lock taken in the transaction serializes them across replicas.
func (s *Service) regionLock(orgUID, region string) *sync.Mutex {
	lock, _ := s.locks.LoadOrStore(orgUID+"\x00"+region, &sync.Mutex{})

	mu, _ := lock.(*sync.Mutex)

	return mu
}

// Evaluate opens the window of a classic per-agent region that has a waiting
// hybrid key, closes the window of a region that is no longer classic, and
// switches the region when the condition holds. Shared regions have no
// window: their key is replaced by the user.
func (s *Service) Evaluate(ctx context.Context, orgUID, region string) (*Outcome, error) {
	if orgUID == "" || !regions.IsPrivateRegion(region) {
		return &Outcome{}, nil
	}

	keys, err := sealing.RegionKeys(ctx, s.db, orgUID)
	if err != nil {
		return nil, err
	}

	if _, shared := keys[region]; shared {
		return &Outcome{}, sealing.CloseRegionWindow(ctx, s.db, orgUID, region)
	}

	mu := s.regionLock(orgUID, region)
	mu.Lock()
	defer mu.Unlock()

	windows, err := sealing.RegionWindows(ctx, s.db, orgUID)
	if err != nil {
		return nil, err
	}

	var window *sealing.RegionWindow
	if found, open := windows[region]; open {
		window = &found
	}

	outcome := &Outcome{}

	err = s.db.DB().RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if lockErr := lockRegion(ctx, tx, orgUID, region); lockErr != nil {
			return lockErr
		}

		agents, listErr := activeAgents(ctx, tx, orgUID, region)
		if listErr != nil {
			return listErr
		}

		if sealing.PerAgentRegionKind(agents) != credentials.KindClassic {
			// Not (or no longer) classic: a hybrid region keeps no next key.
			return s.promoteStragglers(ctx, tx, agents, outcome)
		}

		dec := decide(agents, window, s.Now(), s.Window)
		if !dec.switchNow {
			return nil
		}

		outcome.Reason = dec.reason

		return s.switchRegion(ctx, tx, orgUID, region, agents, outcome)
	})
	if err != nil {
		return nil, err
	}

	return outcome, s.afterEvaluate(ctx, orgUID, region, window, outcome)
}

// afterEvaluate updates the window and starts the re-wraps and the email of
// a switch, after the transaction committed.
func (s *Service) afterEvaluate(
	ctx context.Context, orgUID, region string, window *sealing.RegionWindow, outcome *Outcome,
) error {
	if err := s.updateWindow(ctx, orgUID, region, window); err != nil {
		return err
	}

	if !outcome.Switched {
		return nil
	}

	s.logger.InfoContext(ctx, "Private region switched to hybrid sealing keys",
		"org", orgUID, "region", region, "reason", outcome.Reason,
		"converted", len(outcome.Converted), "out_of_sync", len(outcome.OutOfSync))

	s.startRewraps(ctx, orgUID, outcome)

	if len(outcome.OutOfSync) > 0 {
		s.sendOutOfSyncEmail(ctx, orgUID, region, outcome)
	}

	return nil
}

// updateWindow closes the window of a region that is no longer classic, and
// opens one for a classic region with a waiting hybrid key.
func (s *Service) updateWindow(ctx context.Context, orgUID, region string, window *sealing.RegionWindow) error {
	classic, err := sealing.IsClassicPerAgentRegion(ctx, s.db, orgUID, region)
	if err != nil {
		return err
	}

	if !classic {
		return sealing.CloseRegionWindow(ctx, s.db, orgUID, region)
	}

	if window != nil {
		return nil
	}

	waiting, err := s.hasWaitingKey(ctx, orgUID, region)
	if err != nil || !waiting {
		return err
	}

	if _, err := sealing.OpenRegionWindow(ctx, s.db, orgUID, region, s.Now()); err != nil {
		return err
	}

	s.logger.InfoContext(ctx, "Hybrid sealing key switch window opened", "org", orgUID, "region", region)

	return nil
}

// hasWaitingKey reports whether an active agent of the region has a next key.
func (s *Service) hasWaitingKey(ctx context.Context, orgUID, region string) (bool, error) {
	agents, err := s.db.ListActiveAgentsByRegion(ctx, orgUID, region)
	if err != nil {
		return false, fmt.Errorf("list active agents for %s: %w", region, err)
	}

	for _, agent := range agents {
		if agent.NextSealingKey() != "" {
			return true, nil
		}
	}

	return false, nil
}

// startRewraps re-wraps the region's blobs on each converted agent, then the
// ones still stale on any agent. Detached and best effort: the region's
// re-wrap action covers a failure.
func (s *Service) startRewraps(ctx context.Context, orgUID string, outcome *Outcome) {
	if s.rewrap == nil {
		return
	}

	s.wg.Add(1)

	go func() {
		defer s.wg.Done()

		rewrapCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rewrapTimeout)
		defer cancel()

		for agentUID, oldFingerprint := range outcome.Converted {
			if oldFingerprint == "" {
				continue
			}

			if err := s.rewrap.RewrapAfterRotation(rewrapCtx, orgUID, agentUID, oldFingerprint); err != nil {
				s.logger.WarnContext(rewrapCtx, "Could not start the re-wrap after a region switch",
					"agent", agentUID, "error", err)
			}
		}
	}()
}

// Wait waits for the detached re-wraps (tests, shutdown).
func (s *Service) Wait() {
	s.wg.Wait()
}

// rewrapTimeout bounds the creation of a switch's re-wrap tasks.
const rewrapTimeout = time.Minute

// lockRegion takes the region's transaction advisory lock on Postgres.
func lockRegion(ctx context.Context, tx bun.Tx, orgUID, region string) error {
	if _, isPostgres := tx.Dialect().(*pgdialect.Dialect); !isPostgres {
		return nil
	}

	if _, err := tx.NewRaw("SELECT pg_advisory_xact_lock(?, hashtext(?))",
		dblock.ClassSealingRegionSwitch, orgUID+"/"+region).Exec(ctx); err != nil {
		return fmt.Errorf("lock region %s: %w", region, err)
	}

	return nil
}

// activeAgents lists the region's active agents in the transaction.
func activeAgents(ctx context.Context, tx bun.Tx, orgUID, region string) ([]*models.Agent, error) {
	var agents []*models.Agent

	if err := tx.NewSelect().
		Model(&agents).
		Where("organization_uid = ?", orgUID).
		Where("region = ?", region).
		Where("status = ?", models.AgentStatusActive).
		Where("deleted_at IS NULL").
		Order("enrolled_at ASC").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("list active agents for %s: %w", region, err)
	}

	return agents, nil
}

// promoteStragglers makes a next key current in a region that is not
// classic (its classic agents left): nothing waits for a switch there.
func (s *Service) promoteStragglers(
	ctx context.Context, tx bun.Tx, agents []*models.Agent, outcome *Outcome,
) error {
	for _, agent := range agents {
		next := agent.NextSealingKey()
		if next == "" {
			continue
		}

		if err := promoteNext(ctx, tx, agent, s.Now()); err != nil {
			return err
		}

		if outcome.Converted == nil {
			outcome.Converted = map[string]string{}
		}

		outcome.Converted[agent.UID] = fingerprintOrEmpty(agent.SealingPublicKey)
	}

	return nil
}

// switchRegion runs the switch in the transaction.
func (s *Service) switchRegion(
	ctx context.Context, tx bun.Tx, orgUID, region string, agents []*models.Agent, outcome *Outcome,
) error {
	now := s.Now().UTC()
	outcome.Converted = map[string]string{}

	var switchedFPs, outOfSyncNames []string

	for _, agent := range agents {
		if next := agent.NextSealingKey(); next != "" {
			if err := promoteNext(ctx, tx, agent, now); err != nil {
				return err
			}

			outcome.Converted[agent.UID] = fingerprintOrEmpty(agent.SealingPublicKey)
			switchedFPs = append(switchedFPs, agent.Name)

			continue
		}

		if !agent.Can(models.CapabilityStoredCredentials) || models.IsHybridSealingKey(agent.SealingPublicKey) {
			continue
		}

		if err := leaveOutOfSync(ctx, tx, agent, now); err != nil {
			return err
		}

		outcome.OutOfSync = append(outcome.OutOfSync, agent.UID)
		outOfSyncNames = append(outOfSyncNames, agent.Name)

		event := audit.NewEvent(ctx, orgUID, models.EventTypeAgentOutOfSync,
			audit.Target{Type: auditTargetAgent, UID: agent.UID, Name: agent.Name},
			models.JSONMap{payloadRegion: region})
		if _, err := tx.NewInsert().Model(event).Exec(ctx); err != nil {
			return fmt.Errorf("record agent out of sync event: %w", err)
		}
	}

	event := audit.NewEvent(ctx, orgUID, models.EventTypePrivateRegionSealingSwitched,
		audit.Target{Type: auditTargetRegion, UID: region, Name: strings.TrimPrefix(region, "@")},
		models.JSONMap{
			payloadRegion:    region,
			payloadSwitched:  switchedFPs,
			payloadOutOfSync: outOfSyncNames,
			payloadReason:    outcome.Reason,
		})
	if _, err := tx.NewInsert().Model(event).Exec(ctx); err != nil {
		return fmt.Errorf("record region switch event: %w", err)
	}

	outcome.Switched = true

	return nil
}

// promoteNext makes the agent's next key current: previous := current,
// current := next, next := null. Conditioned on the row still holding next.
func promoteNext(ctx context.Context, tx bun.Tx, agent *models.Agent, now time.Time) error {
	query := tx.NewUpdate().
		Model((*models.Agent)(nil)).
		Set("sealing_public_key = next_sealing_public_key").
		Set("next_sealing_public_key = NULL").
		Set("updated_at = ?", now).
		Where("uid = ?", agent.UID).
		Where("next_sealing_public_key = ?", agent.NextSealingKey())

	if agent.SealingPublicKey != "" {
		query = query.Set("previous_sealing_public_key = sealing_public_key")
	}

	if _, err := query.Exec(ctx); err != nil {
		return fmt.Errorf("promote next sealing key: %w", err)
	}

	return nil
}

// leaveOutOfSync moves an agent's classic key to previous: it keeps running
// the blobs that list it, and gets no new ones.
func leaveOutOfSync(ctx context.Context, tx bun.Tx, agent *models.Agent, now time.Time) error {
	query := tx.NewUpdate().
		Model((*models.Agent)(nil)).
		Set("sealing_public_key = ''").
		Set("updated_at = ?", now).
		Where("uid = ?", agent.UID).
		Where("sealing_public_key = ?", agent.SealingPublicKey)

	// A previous key still re-wrapping wins: the blobs listing it are older.
	if agent.PreviousSealingPublicKey == nil {
		query = query.Set("previous_sealing_public_key = sealing_public_key")
	}

	if _, err := query.Exec(ctx); err != nil {
		return fmt.Errorf("leave agent out of sync: %w", err)
	}

	return nil
}

// fingerprintOrEmpty is the fingerprint of a key, "" for no key.
func fingerprintOrEmpty(recipient string) string {
	if recipient == "" {
		return ""
	}

	return credentials.RecipientFingerprint(recipient)
}

// EvaluateRegion is Evaluate for callers that only need the error
// (agentws.RegionSwitcher, the agents admin service).
func (s *Service) EvaluateRegion(ctx context.Context, orgUID, region string) error {
	_, err := s.Evaluate(ctx, orgUID, region)

	return err
}

// RewrapRegion re-wraps the region's blobs not sealed to its current keys.
func (s *Service) RewrapRegion(ctx context.Context, orgUID, region string) error {
	if s.rewrap == nil {
		return nil
	}

	return s.rewrap.RewrapRegion(ctx, orgUID, region)
}
