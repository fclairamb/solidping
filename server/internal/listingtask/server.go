package listingtask

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// Reasons a listing was not started, as "Discover now" answers them.
const (
	ReasonListingActive   = "listing_active"
	ReasonNoCapableWorker = models.ListingErrorNoCapableWorker
	ReasonNotDue          = "not_due"
	ReasonDiscoveryOff    = "discovery_off"
)

// Errors of the server side.
var (
	// ErrDiscoveryOff means the check does not list what its target holds.
	ErrDiscoveryOff = errors.New("discovery is off for this check")
	// ErrUnknownRegion means the region named is not one the check runs in.
	ErrUnknownRegion = errors.New("the check does not run in this region")

	// ErrCheckQuotaReached means the organization may hold no more checks.
	ErrCheckQuotaReached = errors.New("the check quota of the organization is reached")

	errListingActive = errors.New("a listing is active")
)

// LiveAgents tells whether a private region has a live agent reporting every
// capability given (regions.Service).
type LiveAgents interface {
	HasLiveAgentWith(ctx context.Context, orgUID, region string, capabilities ...string) (bool, error)
}

// Promoter turns a listed row into a check without a person, on the path of a
// promotion by hand. It returns an error wrapping ErrCheckQuotaReached when the
// organization may hold no more checks.
type Promoter interface {
	PromoteAutomatically(ctx context.Context, source *models.Check, row *models.DiscoveredCheck) error
}

// QuotaFunc returns the daily address quota of an organization's LAN
// listings, nil for none (entitlements).
type QuotaFunc func(ctx context.Context, orgUID string) (*int, error)

// Deps are what the server side of the kind needs.
type Deps struct {
	DB    db.Service
	Tasks *workertasks.Service
	// Agents decides whether a private region can list. Nil: always.
	Agents LiveAgents
	// Credentials opens the config_private envelope for an in-process worker.
	Credentials credentials.Service
	// Sink records the findings. Nil: discovery.NewSink().
	Sink *discovery.Sink
	// Updater reconciles the promoted checks when the sink has none (spec
	// 2026-12-19-03): the checks service.
	Updater discovery.CheckUpdater
	// Promoter creates the checks of a source with autoCreate on (spec
	// 2026-12-22-01): the discovery service. Nil: they are only suggested.
	Promoter Promoter
	// Quota is the daily address quota of LAN listings (spec 2026-12-19-05).
	// Nil: none.
	Quota QuotaFunc
}

// Server is the server side of the check_discovery kind.
type Server struct {
	deps   Deps
	logger *slog.Logger
}

//nolint:gochecknoglobals // the registered server AfterResult reaches, set at startup
var current atomic.Pointer[Server]

// Register registers the kind on deps.Tasks and returns its server side. The
// last server registered is the one AfterResult uses.
//
//nolint:gocritic // called once per process at startup; Deps is a value on purpose
func Register(deps Deps) *Server {
	if deps.Sink == nil {
		deps.Sink = discovery.NewSink()
	}

	if deps.Sink.Updater == nil {
		deps.Sink.Updater = deps.Updater
	}

	srv := &Server{deps: deps, logger: slog.Default().With("component", "listing_task")}

	deps.Tasks.RegisterKind(workertasks.TaskKind{
		Name:         Kind,
		PrepareClaim: srv.prepareClaim,
		AcceptStep:   srv.acceptStep,
		Complete:     srv.complete,
		Fail:         srv.fail,
		End:          srv.end,
	})

	current.Store(srv)

	return srv
}

// AfterResult starts a listing when one is due, after a result was saved
// (both result paths call it). Best-effort, like baselinecapture.Capture: its
// error is logged and never fails the result. A result that is not up, or a
// check without discovery, costs nothing: no query.
func AfterResult(ctx context.Context, job *models.CheckJob, workerUID string, status int) {
	if status != int(models.ResultStatusUp) {
		return
	}

	settings := settingsOf(job)
	if !settings.Enabled || settings.Manual() {
		// A manual check lists only on "Discover now" (spec 2026-12-19-05).
		return
	}

	srv := current.Load()
	if srv == nil {
		return
	}

	if _, _, err := srv.start(ctx, job.OrganizationUID, job.CheckUID, job.Type, jobRegionOf(job.Region), workerUID,
		settings.Period, false); err != nil {
		srv.logger.WarnContext(ctx, "Failed to start a listing", "check_uid", job.CheckUID, "error", err)
	}
}

// settingsOf reads the discovery settings of a job, from its stored config
// when the worker merged secrets over it.
func settingsOf(job *models.CheckJob) checkerdef.DiscoverySettings {
	config := map[string]any(job.Config)
	if job.StoredConfig != nil {
		config = job.StoredConfig
	}

	settings, err := checkerdef.DiscoverySettingsFrom(config)
	if err != nil {
		return checkerdef.DiscoverySettings{}
	}

	return settings
}

func jobRegionOf(region *string) string {
	if region == nil {
		return ""
	}

	return *region
}

// RunOutcome is what "Discover now" did in one region.
type RunOutcome struct {
	Region  string `json:"region"`
	Started bool   `json:"started"`
	Reason  string `json:"reason,omitempty"`
}

// RunNow starts a listing in every region of the check, or in the one named,
// whatever the period. The task records manual, so it counts no miss.
func (s *Server) RunNow(ctx context.Context, check *models.Check, region string) ([]RunOutcome, error) {
	settings, err := checkerdef.DiscoverySettingsFrom(check.Config)
	if err != nil || !settings.Enabled {
		return nil, ErrDiscoveryOff
	}

	regions := StateRegions(check)

	if region != "" {
		found := false

		for _, candidate := range regions {
			found = found || candidate == region
		}

		if !found {
			return nil, ErrUnknownRegion
		}

		regions = []string{region}
	}

	out := make([]RunOutcome, 0, len(regions))

	for _, jobRegion := range regions {
		started, reason, startErr := s.start(ctx, check.OrganizationUID, check.UID, check.Type, jobRegion, "",
			settings.Period, true)
		if startErr != nil {
			return nil, startErr
		}

		out = append(out, RunOutcome{Region: jobRegion, Started: started, Reason: reason})
	}

	return out, nil
}

// start creates the listing task of a check in a region when one is due (or
// on demand when manual). It reads the state row first: a listing that is not
// due writes nothing.
func (s *Server) start(
	ctx context.Context, orgUID, checkUID, checkType, jobRegion, workerUID string, period time.Duration, manual bool,
) (bool, string, error) {
	idb := s.deps.DB.DB()
	now := time.Now().UTC()
	threshold := now.Add(-period)

	state := new(models.CheckDiscoveryState)

	err := idb.NewSelect().Model(state).
		Where("check_uid = ?", checkUID).
		Where("region = ?", jobRegion).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ReasonDiscoveryOff, nil
	}

	if err != nil {
		return false, "", fmt.Errorf("load listing state: %w", err)
	}

	if !manual && state.LastStartedAt != nil && state.LastStartedAt.After(threshold) {
		return false, ReasonNotDue, nil
	}

	if strings.HasPrefix(jobRegion, "@") && s.deps.Agents != nil {
		live, liveErr := s.deps.Agents.HasLiveAgentWith(ctx, orgUID, jobRegion, requiredCapabilities(checkType)...)
		if liveErr != nil {
			return false, "", fmt.Errorf("look for a capable agent: %w", liveErr)
		}

		if !live {
			// The stamp stays: tried again one period later, and the state
			// says why (spec 2026-12-19-02, open question 1).
			_, updateErr := idb.NewUpdate().Model((*models.CheckDiscoveryState)(nil)).
				Set("last_started_at = ?", now).
				Set("error = ?", models.ListingErrorNoCapableWorker).
				Set("updated_at = ?", now).
				Where("uid = ?", state.UID).
				Exec(ctx)
			if updateErr != nil {
				return false, "", fmt.Errorf("record no capable worker: %w", updateErr)
			}

			return false, ReasonNoCapableWorker, nil
		}
	}

	taskRegion, err := s.taskRegion(ctx, jobRegion, workerUID)
	if err != nil {
		return false, "", err
	}

	return s.createTask(ctx, state, orgUID, checkUID, jobRegion, taskRegion, threshold, now, manual)
}

// createTask stamps the state and creates the task in one transaction: when
// a listing is still active, nothing is written.
func (s *Server) createTask(
	ctx context.Context, state *models.CheckDiscoveryState,
	orgUID, checkUID, jobRegion, taskRegion string, threshold, now time.Time, manual bool,
) (bool, string, error) {
	var (
		reason string
		task   *models.WorkerTask
	)

	err := s.deps.DB.DB().RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// A new attempt starts: the error of the last one is cleared.
		update := tx.NewUpdate().Model((*models.CheckDiscoveryState)(nil)).
			Set("last_started_at = ?", now).
			Set("error = NULL").
			Set("updated_at = ?", now).
			Where("uid = ?", state.UID)

		if !manual {
			update = update.WhereGroup(" AND ", func(q *bun.UpdateQuery) *bun.UpdateQuery {
				return q.Where("last_started_at IS NULL").WhereOr("last_started_at <= ?", threshold)
			})
		}

		res, err := update.Exec(ctx)
		if err != nil {
			return fmt.Errorf("stamp listing state: %w", err)
		}

		if n, _ := res.RowsAffected(); n == 0 {
			reason = ReasonNotDue

			return nil
		}

		task = models.NewWorkerTask(orgUID, Kind, taskRegion)
		task.CheckUID = &checkUID
		task.Payload = models.JSONMap{payloadJobRegion: jobRegion, payloadManual: manual}

		created, err := s.deps.Tasks.CreateIfNone(ctx, tx, task)
		if err != nil {
			return err
		}

		if !created {
			return errListingActive
		}

		return nil
	})

	switch {
	case errors.Is(err, errListingActive):
		return false, ReasonListingActive, nil
	case err != nil:
		return false, "", err
	case reason != "":
		return false, reason, nil
	default:
		// Committed: a worker woken now sees the task.
		s.deps.Tasks.AnnounceCreated(ctx, task)

		return true, "", nil
	}
}

// taskRegion is the exact region of the workers that may claim the listing:
// a private region itself; the region of the worker that ran the check;
// otherwise the region of a cloud worker the job's region covers.
func (s *Server) taskRegion(ctx context.Context, jobRegion, workerUID string) (string, error) {
	if strings.HasPrefix(jobRegion, "@") {
		return jobRegion, nil
	}

	idb := s.deps.DB.DB()

	if workerUID != "" {
		var region sql.NullString

		err := idb.NewSelect().TableExpr("workers").Column("region").
			Where("uid = ?", workerUID).Scan(ctx, &region)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("load worker region: %w", err)
		}

		if region.Valid && !strings.HasPrefix(region.String, "@") {
			return region.String, nil
		}
	}

	var regions []string

	err := idb.NewSelect().TableExpr("workers").Column("region").
		Where("region IS NOT NULL").
		Where("region NOT LIKE ?", "@%").
		Where("region LIKE ?", jobRegion+"%").
		OrderExpr("last_active_at DESC").
		Limit(1).
		Scan(ctx, &regions)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("find a worker region: %w", err)
	}

	if len(regions) == 1 {
		return regions[0], nil
	}

	return jobRegion, nil
}

// load returns the task's check and its job of the listing's region, nil
// when gone (deleted, disabled, discovery off).
func (s *Server) load(ctx context.Context, task *models.WorkerTask) (*models.Check, *models.CheckJob, error) {
	check, err := s.source(ctx, task)
	if err != nil || check == nil {
		return nil, nil, err
	}

	settings, settingsErr := checkerdef.DiscoverySettingsFrom(check.Config)
	if !check.Enabled || settingsErr != nil || !settings.Enabled {
		return nil, nil, nil //nolint:nilerr // unreadable settings mean discovery is off: the source is gone
	}

	job := new(models.CheckJob)
	query := s.deps.DB.DB().NewSelect().Model(job).Where("check_uid = ?", check.UID)

	if region := taskJobRegion(task); region != "" {
		query = query.Where("region = ?", region)
	} else {
		query = query.Where("region IS NULL")
	}

	err = query.Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return check, nil, nil
	}

	if err != nil {
		return nil, nil, fmt.Errorf("load listing job: %w", err)
	}

	job.Check = check

	return check, job, nil
}

// source returns the task's check, nil when it is gone.
func (s *Server) source(ctx context.Context, task *models.WorkerTask) (*models.Check, error) {
	if task.CheckUID == nil {
		return nil, nil //nolint:nilnil // nil means gone
	}

	check, err := s.deps.DB.GetCheck(ctx, task.OrganizationUID, *task.CheckUID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && check == nil) {
		return nil, nil //nolint:nilnil // nil means gone
	}

	if err != nil {
		return nil, fmt.Errorf("load listing check: %w", err)
	}

	return check, nil
}

// taskJobRegion is the region of the job a listing runs for, empty for none.
func taskJobRegion(task *models.WorkerTask) string {
	value, _ := task.Payload[payloadJobRegion].(string)

	return value
}

func payloadBool(task *models.WorkerTask, key string) bool {
	value, _ := task.Payload[key].(bool)

	return value
}

// prepareClaim builds the input of a slice: the job as a check run receives
// it, its public config and its sealed envelope verbatim. An in-process worker
// also gets the `${param:}` overlay and the opened config_private envelope,
// which never leave the process. A deleted or disabled check, or one whose
// discovery is off, cancels the task.
func (s *Server) prepareClaim(
	ctx context.Context, task *models.WorkerTask, identity *workertasks.WorkerIdentity, state json.RawMessage,
) (*workertasks.Prepared, error) {
	_, job, err := s.load(ctx, task)
	if err != nil {
		return nil, err
	}

	if job == nil {
		return nil, workertasks.ErrCancelTask
	}

	input := Input{}
	budget := sliceBudgetOf(job.Type)

	if checkerdef.CheckType(job.Type) == checkerdef.CheckTypeLANScan {
		prepared, stop, lanErr := s.prepareLAN(ctx, task, identity, job, state)
		if lanErr != nil || prepared != nil {
			return prepared, lanErr
		}

		input.Stop = stop
	}

	if !identity.IsAgent {
		if _, mergeErr := checkjobsvc.MergeJobSecrets(ctx, s.deps.Credentials, job); mergeErr != nil {
			s.writeError(ctx, task, models.ListingErrorListFailed)

			return nil, workertasks.ErrCancelTask
		}

		overlay, overlayErr := checkjobsvc.ParamOverlay(ctx, s.deps.DB, task.OrganizationUID, job.Config)
		if overlayErr != nil {
			s.writeError(ctx, task, models.ListingErrorListFailed)

			return nil, workertasks.ErrCancelTask
		}

		input.ParamOverlay = overlay
	}

	input.Job = agents.ToAgentJob(job)

	raw, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("encode listing input: %w", err)
	}

	return &workertasks.Prepared{Input: raw, SliceBudget: budget, Final: input.Stop}, nil
}

// record validates and stores one page. A refused page returns
// codePayloadRejected and stores nothing.
func (s *Server) record(ctx context.Context, task *models.WorkerTask, page *Page) (string, error) {
	check, err := s.source(ctx, task)
	if err != nil {
		return "", err
	}

	if check == nil {
		return codeSourceGone, nil
	}

	outcome, err := s.deps.Sink.RecordFindings(ctx, s.deps.DB.DB(), check, taskJobRegion(task),
		page.Items)
	if errors.Is(err, discovery.ErrPageRejected) || errors.Is(err, discovery.ErrNoSuggester) {
		s.logger.WarnContext(ctx, "Listing page rejected", "task", task.UID, "error", err)
		s.rejectPage(ctx, task)

		return codePayloadRejected, nil
	}

	if err != nil {
		return "", err
	}

	if outcome.InventoryFull {
		s.writeError(ctx, task, models.ListingErrorInventoryFull)
	}

	return "", nil
}

// acceptStep records the page a non-final slice sends.
func (s *Server) acceptStep(
	ctx context.Context, task *models.WorkerTask, req workertasks.StepRequest,
) (string, error) {
	page, ok := decodePage(req.Output)
	if !ok {
		s.rejectPage(ctx, task)

		return codePayloadRejected, nil
	}

	return s.record(ctx, task, page)
}

// decodePage decodes a page, false when it is not one.
func decodePage(raw json.RawMessage) (*Page, bool) {
	if len(raw) == 0 {
		return nil, false
	}

	page := new(Page)
	if err := json.Unmarshal(raw, page); err != nil {
		return nil, false
	}

	return page, true
}

// complete records the last page, then closes the listing: a complete
// listing that was not asked by hand counts one miss on every row it did not
// see, and the state records it.
func (s *Server) complete(ctx context.Context, task *models.WorkerTask, body json.RawMessage) (string, error) {
	page, ok := decodePage(body)
	if !ok {
		s.rejectPage(ctx, task)

		return codePayloadRejected, nil
	}

	state, err := s.state(ctx, task)
	if err != nil {
		return "", err
	}

	check, err := s.source(ctx, task)
	if err != nil {
		return "", err
	}

	if check == nil {
		return codeSourceGone, nil
	}

	hash := ""
	if task.SliceCount == 0 {
		hash = discovery.PageHash(check, page.Items, page.IncludesStopped)
	}

	code, err := s.recordLast(ctx, task, page, state, hash)
	if err != nil || code != "" {
		return code, err
	}

	return "", s.closeListing(ctx, task, check, state, page, hash)
}

// closeListing closes a listing whose pages are all recorded: the misses, the
// checks to pause, resume and create, then the state.
func (s *Server) closeListing(
	ctx context.Context, task *models.WorkerTask, check *models.Check, state *models.CheckDiscoveryState,
	page *Page, hash string,
) error {
	region := taskJobRegion(task)
	idb := s.deps.DB.DB()
	settings, _ := checkerdef.DiscoverySettingsFrom(check.Config)
	counted := !page.Partial && !payloadBool(task, payloadManual)

	if !counted {
		// It did not count what it missed: an identical listing after it must
		// not mark those rows as seen.
		hash = ""
	}

	if counted {
		if _, missErr := discovery.CountMisses(ctx, idb, check.UID, region, task.CreatedAt,
			settings.EffectiveGoneAfter(checkerdef.CheckType(check.Type))); missErr != nil {
			return missErr
		}
	}

	if followErr := s.deps.Sink.FollowPresence(ctx, idb, check, region, task.CreatedAt,
		page.IncludesStopped && !page.Partial); followErr != nil {
		return followErr
	}

	if !page.Partial {
		if createErr := s.autoCreate(ctx, task, check, &settings); createErr != nil {
			return createErr
		}
	}

	warning := ""
	if settings.AutoCreates() && !page.IncludesStopped {
		warning = models.ListingErrorAgentOutdated
	}

	count, err := discovery.CountSeen(ctx, idb, check.UID, region, task.CreatedAt)
	if err != nil {
		return err
	}

	return s.closeState(ctx, state, &listingOutcome{
		count: count, complete: !page.Partial, hash: hash, warning: warning,
	})
}

// autoCreate creates the checks of the rows a complete listing holds, when the
// settings of the source ask for it. It stops at the check quota of the
// organization, which the next listing tries again. Any other error is kept on
// its row and does not stop the others.
func (s *Server) autoCreate(
	ctx context.Context, task *models.WorkerTask, check *models.Check, settings *checkerdef.DiscoverySettings,
) error {
	// Several regions are refused on save. Automatic placement may still have
	// added one since: each container would get its checks twice.
	if s.deps.Promoter == nil || !settings.AutoCreates() || len(StateRegions(check)) != 1 {
		return nil
	}

	idb := s.deps.DB.DB()

	rows, err := discovery.AutoCreatable(ctx, idb, check.UID, taskJobRegion(task), settings.AutoCreate, task.CreatedAt)
	if err != nil {
		return err
	}

	for _, row := range rows {
		createErr := s.deps.Promoter.PromoteAutomatically(ctx, check, row)
		if createErr == nil {
			continue
		}

		if ctx.Err() != nil {
			return ctx.Err()
		}

		if errors.Is(createErr, ErrCheckQuotaReached) {
			s.writeError(ctx, task, models.ListingErrorCheckQuotaReached)

			return nil
		}

		// The error is kept on the row, not logged: it can quote the config of
		// the check (CodeQL go/clear-text-logging).
		s.logger.WarnContext(ctx, "Failed to create a check from a listing, the row holds the error",
			"check_uid", check.UID, "row", row.UID)

		if storeErr := discovery.StoreCreationError(ctx, idb, row, createErr); storeErr != nil {
			return storeErr
		}
	}

	return nil
}

// listingOutcome is what closes a listing the server recorded.
type listingOutcome struct {
	count    int
	complete bool
	hash     string
	// warning is stored as the error when nothing worse was.
	warning string
}

// recordLast records the last page, or, for a one-page listing identical to
// the last one with nothing missing, only marks the rows as seen.
func (s *Server) recordLast(
	ctx context.Context, task *models.WorkerTask, page *Page, state *models.CheckDiscoveryState, hash string,
) (string, error) {
	if hash != "" && state != nil && state.ListingHash != nil && *state.ListingHash == hash {
		missing, err := discovery.HasMissing(ctx, s.deps.DB.DB(), *task.CheckUID, taskJobRegion(task))
		if err != nil {
			return "", err
		}

		if !missing {
			return "", discovery.TouchListed(ctx, s.deps.DB.DB(), *task.CheckUID, taskJobRegion(task))
		}
	}

	return s.record(ctx, task, page)
}

// state loads the listing state of the task, nil when discovery was turned
// off since.
func (s *Server) state(ctx context.Context, task *models.WorkerTask) (*models.CheckDiscoveryState, error) {
	state := new(models.CheckDiscoveryState)

	err := s.deps.DB.DB().NewSelect().Model(state).
		Where("check_uid = ?", *task.CheckUID).
		Where("region = ?", taskJobRegion(task)).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // nil means discovery was turned off
	}

	if err != nil {
		return nil, fmt.Errorf("load listing state: %w", err)
	}

	return state, nil
}

// closeState records a listing the server recorded.
func (s *Server) closeState(
	ctx context.Context, state *models.CheckDiscoveryState, outcome *listingOutcome,
) error {
	if state == nil {
		return nil
	}

	now := time.Now().UTC()

	update := s.deps.DB.DB().NewUpdate().Model((*models.CheckDiscoveryState)(nil)).
		Set("last_succeeded_at = ?", now).
		Set("item_count = ?", outcome.count).
		Set("complete = ?", outcome.complete).
		Set("updated_at = ?", now).
		Where("uid = ?", state.UID)

	if outcome.hash != "" {
		update = update.Set("listing_hash = ?", outcome.hash)
	} else {
		update = update.Set("listing_hash = NULL")
	}

	// What this listing wrote about a part it did not record stays. Anything
	// else went well, but for the warning.
	var warning any
	if outcome.warning != "" {
		warning = outcome.warning
	}

	update = update.Set("error = CASE WHEN error IN (?, ?, ?) THEN error ELSE ? END",
		models.ListingErrorInventoryFull, models.ListingErrorQuotaExceeded, models.ListingErrorCheckQuotaReached,
		warning)

	if _, err := update.Exec(ctx); err != nil {
		return fmt.Errorf("record listing state: %w", err)
	}

	return nil
}

// fail records a listing that failed for good.
func (s *Server) fail(ctx context.Context, task *models.WorkerTask, errorCode string) error {
	return s.updateState(ctx, task, func(q *bun.UpdateQuery) *bun.UpdateQuery {
		return q.Set("error = ?", errorCode).Set("complete = ?", false)
	})
}

// rejectPage records a refused page: the listing is not complete.
func (s *Server) rejectPage(ctx context.Context, task *models.WorkerTask) {
	if err := s.fail(ctx, task, models.ListingErrorPayloadRejected); err != nil {
		s.logger.WarnContext(ctx, "Failed to record a rejected listing page", "task", task.UID, "error", err)
	}
}

// writeError records why a listing recorded nothing or only a part.
// Best-effort: it is logged.
func (s *Server) writeError(ctx context.Context, task *models.WorkerTask, code string) {
	if err := s.updateState(ctx, task, func(q *bun.UpdateQuery) *bun.UpdateQuery {
		return q.Set("error = ?", code)
	}); err != nil {
		s.logger.WarnContext(ctx, "Failed to record a listing error", "task", task.UID, "error", err)
	}
}

func (s *Server) updateState(
	ctx context.Context, task *models.WorkerTask, set func(*bun.UpdateQuery) *bun.UpdateQuery,
) error {
	if task.CheckUID == nil {
		return nil
	}

	query := s.deps.DB.DB().NewUpdate().Model((*models.CheckDiscoveryState)(nil)).
		Set("updated_at = ?", time.Now().UTC()).
		Where("check_uid = ?", *task.CheckUID).
		Where("region = ?", taskJobRegion(task))

	if _, err := set(query).Exec(ctx); err != nil {
		return fmt.Errorf("update listing state: %w", err)
	}

	return nil
}

// end deletes the finished task row (A12): nothing purges worker_tasks, and
// the state row is the record.
func (s *Server) end(ctx context.Context, task *models.WorkerTask) {
	if _, err := s.deps.DB.DB().NewDelete().Model((*models.WorkerTask)(nil)).
		Where("uid = ?", task.UID).
		Exec(ctx); err != nil {
		s.logger.WarnContext(ctx, "Failed to delete a finished listing task", "task", task.UID, "error", err)
	}
}
