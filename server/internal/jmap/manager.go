package jmap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// SystemParameterKey is the key under which the inbox config lives in the
// `system_parameters` table.
const SystemParameterKey = "email.inbox"

// Bounds on the crash-recovery re-scan of the Processed mailbox (spec
// 2026-08-22-01). Claim-by-archive moves a message out of the inbox before it
// is processed, so a consumer that dies in between takes that email's signal
// with it; the re-scan is what gets it back. Both bounds exist so the repair
// stays O(1) in mailbox size: a window narrow enough that anything older is
// certainly not an in-flight claim, and a hard count so a burst inside the
// window still cannot turn one reconnect into a full-mailbox fetch.
const (
	rescanWindow = 24 * time.Hour
	rescanLimit  = 50
)

// Manager validation errors.
var (
	ErrSessionURLRequired    = errors.New("jmap: sessionUrl is required")
	ErrAddressDomainRequired = errors.New("jmap: addressDomain is required")
	ErrConfigNotFound        = errors.New("jmap: email.inbox system parameter not configured")
)

// Outcome describes how a Handler decided to dispose of an email.
type Outcome int

const (
	// OutcomeIgnored leaves the email in the inbox; the next handler is tried.
	// If every handler ignores it, the cleanup loop eventually moves it to
	// Trash after FailedRetentionDays.
	OutcomeIgnored Outcome = iota
	// OutcomeProcessed moves the email to the Processed mailbox.
	OutcomeProcessed
	// OutcomeRejected also moves the email to Processed but signals the
	// handler decided this email is permanently invalid (no retry).
	OutcomeRejected
)

// Origin tells a handler how an email reached it. It exists because the two
// paths have OPPOSITE safe failure modes when a handler's own duplicate check
// cannot be completed (spec 2026-08-22-01).
type Origin int

const (
	// OriginInbox is a fresh message this process just claimed out of the
	// inbox. Layers 1 and 2 already make a duplicate unlikely here, so a
	// handler that cannot verify uniqueness should record ANYWAY — losing a
	// live signal is the worse outcome.
	OriginInbox Origin = iota
	// OriginRescan is a replay from the Processed mailbox during crash
	// recovery. Every message on this path may already have been recorded, and
	// the path repeats on every reconnect, so a handler that cannot verify
	// uniqueness must record NOTHING — failing open here turns the repair pass
	// into a duplicate generator, which is exactly what this spec is about.
	OriginRescan
)

// String makes the origin readable in structured logs, where it is the field
// that explains why a handler did or did not record a given email.
func (o Origin) String() string {
	if o == OriginRescan {
		return "rescan"
	}

	return "inbox"
}

// Mailboxes carries the IDs the manager resolved at startup so handlers can
// classify emails relative to them if needed.
type Mailboxes struct {
	Inbox     *Mailbox
	Processed *Mailbox
	Trash     *Mailbox // best effort; may be nil if the server has no trash role
}

// Handler turns an inbox email into a SolidPing-meaningful action. The first
// non-OutcomeIgnored handler wins.
type Handler interface {
	// ClaimsEmail reports whether this handler would act on the email. It MUST
	// be free of side effects and cheap: the manager calls it on every inbox
	// message, before anything is processed, to decide which ones to claim by
	// moving them to Processed (spec 2026-08-22-01, layer 1).
	//
	// It exists because the claim has to happen before HandleEmail runs, and
	// claiming indiscriminately would drag every unrelated message (spam,
	// bounces, a human's reply) out of the inbox and onto the wrong retention
	// clock. A handler that returns false for an email must return
	// OutcomeIgnored for it too; the reverse is allowed — a handler may claim
	// an email and then reject it.
	ClaimsEmail(email Email) bool
	// HandleEmail acts on the email. origin says which path it arrived on;
	// see Origin for why that changes how a handler should behave when its own
	// duplicate check fails.
	HandleEmail(ctx context.Context, mailboxes *Mailboxes, email Email, origin Origin) (Outcome, error)
}

// Status summarizes the current connection health, suitable for the admin
// status endpoint.
type Status struct {
	Enabled       bool       `json:"enabled"`
	Connected     bool       `json:"connected"`
	Mode          string     `json:"mode,omitempty"` // "push" | "poll" | ""
	LastSyncedAt  *time.Time `json:"lastSyncedAt,omitempty"`
	LastError     string     `json:"lastError,omitempty"`
	AddressDomain string     `json:"addressDomain,omitempty"`
	AccountID     string     `json:"accountId,omitempty"`
}

// Manager is the long-running JMAP inbox supervisor. Handlers are registered
// before Run is called (typically from app/server.go wiring).
type Manager struct {
	db db.Service

	mu        sync.RWMutex
	handlers  []Handler
	connected bool
	cfg       *Config
	client    *Client
	mboxes    *Mailboxes

	statusMu     sync.RWMutex
	lastSyncedAt time.Time
	lastError    string
	mode         string
	syncTrigger  chan struct{}
}

// setMode records whether the supervisor is currently running in push or poll
// mode. Called from runEventSource and runPolling.
func (m *Manager) setMode(mode string) {
	m.statusMu.Lock()
	defer m.statusMu.Unlock()

	m.mode = mode
}

// NewManager builds a Manager. The dbService is used to read the system
// parameter on each connect cycle.
func NewManager(dbService db.Service) *Manager {
	return &Manager{
		db:          dbService,
		syncTrigger: make(chan struct{}, 1),
	}
}

// RegisterHandler adds h to the chain. Must be called before Run.
func (m *Manager) RegisterHandler(h Handler) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.handlers = append(m.handlers, h)
}

// DownloadBlob fetches a blob of the currently connected account. It fails with
// ErrNoSession while the manager has no connection.
func (m *Manager) DownloadBlob(ctx context.Context, blobID string) ([]byte, error) {
	m.mu.RLock()
	client := m.client
	m.mu.RUnlock()

	if client == nil {
		return nil, ErrNoSession
	}

	return client.DownloadBlob(ctx, client.AccountID(), blobID)
}

// GetStatus returns a snapshot of the manager's current state.
func (m *Manager) GetStatus() Status {
	m.mu.RLock()
	connected := m.connected
	cfg := m.cfg
	client := m.client
	m.mu.RUnlock()

	m.statusMu.RLock()
	last := m.lastSyncedAt
	lastErr := m.lastError
	mode := m.mode
	m.statusMu.RUnlock()

	status := Status{
		Connected: connected,
		Mode:      mode,
	}

	if !connected {
		status.Mode = ""
	}

	if cfg != nil {
		status.Enabled = cfg.Enabled
		status.AddressDomain = cfg.AddressDomain
	}

	if client != nil {
		status.AccountID = client.AccountID()
	}

	if !last.IsZero() {
		t := last
		status.LastSyncedAt = &t
	}

	if lastErr != "" {
		status.LastError = lastErr
	}

	return status
}

// TriggerSync wakes the supervisor for an immediate sync. Returns nil even if
// the manager isn't connected — the trigger is queued and acted on once a
// connection is up. The channel is buffered to depth 1, so concurrent calls
// coalesce.
func (m *Manager) TriggerSync(_ context.Context) error {
	select {
	case m.syncTrigger <- struct{}{}:
	default:
	}

	return nil
}

// TestConnection tries to discover the JMAP session and resolve the inbox /
// processed mailboxes using cfg, without disturbing the running supervisor.
// If cfg is nil, the stored configuration is loaded from system_parameters.
func (m *Manager) TestConnection(ctx context.Context, cfg *Config) (*Mailboxes, error) {
	if cfg == nil {
		stored, err := m.loadConfig(ctx)
		if err != nil {
			return nil, err
		}

		cfg = stored
	}

	cfg.ApplyDefaults()

	if err := validateConfig(cfg); err != nil {
		return nil, err
	}

	client := NewClient(cfg)
	if _, err := client.DiscoverSession(ctx); err != nil {
		return nil, fmt.Errorf("test: discover session: %w", err)
	}

	return resolveMailboxes(ctx, client, cfg)
}

// Run is the supervisor goroutine. It blocks until ctx is canceled.
func (m *Manager) Run(ctx context.Context) error {
	logger := slog.Default().With("component", "jmap.Manager")

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		client, mboxes, cfg, retryAfter := m.connect(ctx, logger)
		if cfg != nil && client != nil && mboxes != nil {
			m.setConfig(cfg, client, mboxes)
			m.setConnected(true)
			logger.InfoContext(ctx, "JMAP session discovered",
				"accountId", client.AccountID(), "inbox", mboxes.Inbox.ID)

			if client.EventSourceURL() != "" {
				m.runEventSource(ctx, client, mboxes, cfg, logger)
			} else {
				m.runPolling(ctx, client, mboxes, cfg, logger)
			}

			m.setConnected(false)
			m.setMode("")
			logger.InfoContext(ctx, "JMAP supervisor cycle ended; will reconnect")

			continue
		}

		if !sleepOrDone(ctx, retryAfter) {
			return ctx.Err()
		}
	}
}

// connect performs one full setup cycle (load config → discover → resolve
// mailboxes). On any failure it returns the duration the caller should sleep
// before retrying, with all out parameters nil. On success all out parameters
// are non-nil.
func (m *Manager) connect(
	ctx context.Context, logger *slog.Logger,
) (*Client, *Mailboxes, *Config, time.Duration) {
	cfg, err := m.loadConfig(ctx)
	if err != nil {
		m.recordError(err)
		logger.WarnContext(ctx, "JMAP config load failed", "error", err)

		return nil, nil, nil, 60 * time.Second
	}

	if cfg == nil || !cfg.Enabled {
		m.setConfig(cfg, nil, nil)

		return nil, nil, nil, 60 * time.Second
	}

	cfg.ApplyDefaults()
	if vErr := validateConfig(cfg); vErr != nil {
		m.recordError(vErr)
		logger.WarnContext(ctx, "JMAP config invalid", "error", vErr)

		return nil, nil, nil, 60 * time.Second
	}

	client := NewClient(cfg)
	if _, dErr := client.DiscoverSession(ctx); dErr != nil {
		m.recordError(dErr)
		logger.WarnContext(ctx, "JMAP discovery failed", "error", dErr)

		return nil, nil, nil, 30 * time.Second
	}

	mboxes, mErr := resolveMailboxes(ctx, client, cfg)
	if mErr != nil {
		m.recordError(mErr)
		logger.WarnContext(ctx, "JMAP mailbox resolution failed", "error", mErr)

		return nil, nil, nil, 30 * time.Second
	}

	return client, mboxes, cfg, 0
}

// runEventSource listens on the SSE channel and triggers a sync each time the
// Email state actually changes. The shared syncLoop also runs a fallback
// ticker so a silently-dropped SSE stream doesn't strand the inbox.
func (m *Manager) runEventSource(
	ctx context.Context, client *Client, mboxes *Mailboxes, cfg *Config, logger *slog.Logger,
) {
	logger.InfoContext(ctx, "starting JMAP EventSource listener",
		"fallbackPollSeconds", cfg.PollIntervalSeconds)

	m.setMode("push")
	m.recoverStrandedClaims(ctx, client, mboxes, logger)

	if err := m.syncEmails(ctx, client, mboxes, cfg); err != nil {
		m.recordError(err)
	}

	lastEmailState := ""

	go func() {
		_ = client.ListenEventSourceWithReconnect(ctx, "Email", func(event EventSourceEvent) error {
			emailState, ok := extractEmailState(event, client.AccountID())
			if !ok || emailState == lastEmailState {
				return nil
			}

			lastEmailState = emailState

			select {
			case m.syncTrigger <- struct{}{}:
			default:
			}

			return nil
		})
	}()

	m.syncLoop(ctx, client, mboxes, cfg, logger)
}

// runPolling does an initial sync and then enters the shared sync loop. Used
// when the JMAP server doesn't advertise an EventSource URL.
func (m *Manager) runPolling(
	ctx context.Context, client *Client, mboxes *Mailboxes, cfg *Config, logger *slog.Logger,
) {
	logger.InfoContext(ctx, "starting JMAP polling", "intervalSeconds", cfg.PollIntervalSeconds)

	m.setMode("poll")
	m.recoverStrandedClaims(ctx, client, mboxes, logger)

	if err := m.syncEmails(ctx, client, mboxes, cfg); err != nil {
		m.recordError(err)
	}

	m.syncLoop(ctx, client, mboxes, cfg, logger)
}

// recoverStrandedClaims runs the bounded Processed re-scan once per connect
// cycle (startup and every reconnect), before the first sync. A failure here
// is logged and swallowed: it is a repair pass, and a mailbox that will not
// answer the re-scan query must not stop the supervisor from serving new mail.
func (m *Manager) recoverStrandedClaims(
	ctx context.Context, client *Client, mboxes *Mailboxes, logger *slog.Logger,
) {
	if err := m.rescanProcessed(ctx, client, mboxes); err != nil {
		logger.WarnContext(ctx, "JMAP processed re-scan failed", "error", err)
	}
}

// syncLoop runs the steady-state ticker, the cleanup ticker, and the
// SSE-driven trigger. Used by both runEventSource and runPolling so the
// fallback ticker is always active.
func (m *Manager) syncLoop(
	ctx context.Context, client *Client, mboxes *Mailboxes, cfg *Config, logger *slog.Logger,
) {
	syncTicker := time.NewTicker(time.Duration(cfg.PollIntervalSeconds) * time.Second)
	defer syncTicker.Stop()

	cleanupTicker := time.NewTicker(time.Hour)
	defer cleanupTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-syncTicker.C:
			if err := m.syncEmails(ctx, client, mboxes, cfg); err != nil {
				m.recordError(err)
				logger.WarnContext(ctx, "JMAP sync error", "error", err)
			}
		case <-m.syncTrigger:
			if err := m.syncEmails(ctx, client, mboxes, cfg); err != nil {
				m.recordError(err)
				logger.WarnContext(ctx, "JMAP sync error", "error", err)
			}
		case <-cleanupTicker.C:
			if err := m.cleanupOldEmails(ctx, client, mboxes, cfg); err != nil {
				logger.WarnContext(ctx, "JMAP cleanup error", "error", err)
			}
		}
	}
}

// syncEmails drains the inbox in three phases — select, claim, process — so
// that N replicas polling the same mailbox produce at most one result per
// email (spec 2026-08-22-01, layer 1).
//
// The old ordering was process-then-archive: every consumer that saw a message
// before someone's move landed recorded it, and when all the movers failed the
// message stayed in the inbox and was replayed on the next poll. The move is
// now the claim instead: it happens FIRST, and a consumer processes only the
// ids the server reports as `updated`. `notUpdated` means someone else got
// there first — an expected outcome, logged at debug, not the WARN it used to
// raise.
//
// Selecting first (via Handler.ClaimsEmail) keeps the claim narrow: only mail
// a handler would actually act on is moved, so unrelated messages stay in the
// inbox on the failed-retention clock exactly as before.
func (m *Manager) syncEmails(
	ctx context.Context, client *Client, mboxes *Mailboxes, cfg *Config,
) error {
	ids, err := client.EmailQuery(ctx, client.AccountID(), EmailQueryFilter{InMailbox: mboxes.Inbox.ID})
	if err != nil {
		return fmt.Errorf("inbox query: %w", err)
	}

	if len(ids) == 0 {
		m.recordSyncTime(time.Now())

		return nil
	}

	emails, err := client.EmailGet(ctx, client.AccountID(), ids, nil)
	if err != nil {
		return fmt.Errorf("inbox get: %w", err)
	}

	handlers := m.cloneHandlers()

	// Phase 1 — select. Pure predicate, no side effects, no ordering hazard.
	candidates, byID := selectClaimable(handlers, emails)
	if len(candidates) == 0 {
		m.recordSyncTime(time.Now())

		return nil
	}

	// Phase 2 — claim. One Email/set for the whole batch; the reply says which
	// ids are ours.
	claim, err := client.EmailSetMailboxPartial(
		ctx, client.AccountID(), candidates, mboxes.Inbox.ID, mboxes.Processed.ID,
	)
	if err != nil {
		return fmt.Errorf("claim: %w", err)
	}

	for _, lost := range claim.NotUpdated {
		slog.DebugContext(ctx, "JMAP claim lost to another consumer", "messageId", lost)
	}

	// Phase 3 — process, only what we actually moved.
	for _, id := range claim.Updated {
		email, ok := byID[id]
		if !ok {
			continue
		}

		if m.dispatch(ctx, handlers, mboxes, email, OriginInbox) {
			continue
		}

		// Claimed but not acted on (a handler errored, or the predicate was
		// looser than the handler). Put it back so the next sync retries it
		// rather than leaving it stranded in Processed with no result.
		m.releaseClaim(ctx, client, mboxes, id)
	}

	_ = cfg // currently unused inside this function but reserved for retention/labeling decisions

	m.recordSyncTime(time.Now())

	return nil
}

// selectClaimable returns the ids a handler would act on, plus a lookup of the
// corresponding emails. Order follows the query so the claim batch is stable.
func selectClaimable(handlers []Handler, emails []Email) ([]string, map[string]Email) {
	candidates := make([]string, 0, len(emails))
	byID := make(map[string]Email, len(emails))

	for i := range emails {
		email := emails[i]
		if !anyClaims(handlers, email) {
			continue
		}

		candidates = append(candidates, email.ID)
		byID[email.ID] = email
	}

	return candidates, byID
}

// dispatch runs the handler chain over one email and reports whether any
// handler took ownership of it (processed or rejected). Errors are logged and
// the chain continues, exactly as before the claim rework.
//
//nolint:gocritic // Handler interface passes Email by value
func (m *Manager) dispatch(
	ctx context.Context, handlers []Handler, mboxes *Mailboxes, email Email, origin Origin,
) bool {
	for _, h := range handlers {
		outcome, hErr := h.HandleEmail(ctx, mboxes, email, origin)
		if hErr != nil {
			slog.WarnContext(ctx, "JMAP handler error",
				"messageId", email.ID, "error", hErr)

			continue
		}

		if outcome == OutcomeIgnored {
			continue
		}

		return true
	}

	return false
}

// releaseClaim moves an email back to the inbox after a claim that did not
// result in any handler taking it. Best effort: if the release itself fails
// the message sits in Processed, and the startup re-scan is the safety net.
func (m *Manager) releaseClaim(ctx context.Context, client *Client, mboxes *Mailboxes, id string) {
	if err := client.EmailSetMailbox(
		ctx, client.AccountID(), []string{id}, mboxes.Processed.ID, mboxes.Inbox.ID,
	); err != nil {
		slog.WarnContext(ctx, "JMAP claim release failed", "messageId", id, "error", err)

		return
	}

	slog.DebugContext(ctx, "JMAP claim released back to inbox", "messageId", id)
}

// rescanProcessed re-runs the handler chain over the newest messages already
// sitting in the Processed mailbox, recovering emails whose claimer moved them
// and then died before recording the result (spec 2026-08-22-01, layer 1
// crash-safety).
//
// It moves nothing and is bounded twice over — at most rescanLimit messages,
// and only those received within rescanWindow — so its cost does not grow with
// the mailbox. Replaying already-recorded messages is harmless only because
// the handler's insert is idempotent on Message-ID (layer 3); without that
// backstop this function would be a duplicate generator, not a repair.
func (m *Manager) rescanProcessed(
	ctx context.Context, client *Client, mboxes *Mailboxes,
) error {
	handlers := m.cloneHandlers()
	if len(handlers) == 0 {
		return nil
	}

	ids, err := client.EmailQuery(ctx, client.AccountID(), EmailQueryFilter{
		InMailbox: mboxes.Processed.ID,
		After:     time.Now().Add(-rescanWindow).UTC().Format(time.RFC3339),
		Limit:     rescanLimit,
	})
	if err != nil {
		return fmt.Errorf("processed query: %w", err)
	}

	if len(ids) == 0 {
		return nil
	}

	// Belt and braces: a server that ignores the `limit` argument must not be
	// able to turn the re-scan into a full-mailbox fetch.
	if len(ids) > rescanLimit {
		ids = ids[:rescanLimit]
	}

	emails, err := client.EmailGet(ctx, client.AccountID(), ids, nil)
	if err != nil {
		return fmt.Errorf("processed get: %w", err)
	}

	cutoff := time.Now().Add(-rescanWindow)

	for i := range emails {
		email := emails[i]
		if email.ReceivedAt.Before(cutoff) {
			continue
		}

		if !anyClaims(handlers, email) {
			continue
		}

		m.dispatch(ctx, handlers, mboxes, email, OriginRescan)
	}

	return nil
}

//nolint:gocritic // Handler interface passes Email by value
func anyClaims(handlers []Handler, email Email) bool {
	for _, h := range handlers {
		if h.ClaimsEmail(email) {
			return true
		}
	}

	return false
}

// cleanupOldEmails moves expired emails to Trash and destroys old Trash items.
func (m *Manager) cleanupOldEmails(
	ctx context.Context, client *Client, mboxes *Mailboxes, cfg *Config,
) error {
	if mboxes.Trash == nil {
		return nil
	}

	now := time.Now().UTC()
	processedCutoff := now.Add(-time.Duration(cfg.ProcessedRetentionDays) * 24 * time.Hour).Format(time.RFC3339)
	failedCutoff := now.Add(-time.Duration(cfg.FailedRetentionDays) * 24 * time.Hour).Format(time.RFC3339)
	trashCutoff := now.Add(-7 * 24 * time.Hour).Format(time.RFC3339)

	if err := m.moveOld(ctx, client, mboxes.Processed.ID, mboxes.Trash.ID, processedCutoff); err != nil {
		return fmt.Errorf("processed cleanup: %w", err)
	}

	if err := m.moveOld(ctx, client, mboxes.Inbox.ID, mboxes.Trash.ID, failedCutoff); err != nil {
		return fmt.Errorf("inbox cleanup: %w", err)
	}

	return m.destroyOld(ctx, client, mboxes.Trash.ID, trashCutoff)
}

func (m *Manager) destroyOld(ctx context.Context, client *Client, mailboxID, before string) error {
	ids, err := client.EmailQuery(ctx, client.AccountID(), EmailQueryFilter{
		InMailbox: mailboxID,
		Before:    before,
	})
	if err != nil {
		return fmt.Errorf("trash query: %w", err)
	}

	if len(ids) == 0 {
		return nil
	}

	if err := client.EmailDestroy(ctx, client.AccountID(), ids); err != nil {
		return fmt.Errorf("trash destroy: %w", err)
	}

	return nil
}

func (m *Manager) moveOld(ctx context.Context, client *Client, fromMailboxID, toMailboxID, before string) error {
	ids, err := client.EmailQuery(ctx, client.AccountID(), EmailQueryFilter{
		InMailbox: fromMailboxID,
		Before:    before,
	})
	if err != nil {
		return err
	}

	if len(ids) == 0 {
		return nil
	}

	return client.EmailSetMailbox(ctx, client.AccountID(), ids, fromMailboxID, toMailboxID)
}

// loadConfig reads the stored email.inbox system parameter. If the parameter
// is missing, returns (nil, nil) so the supervisor loop can idle gracefully —
// missing config is not an error condition for the long-running manager.
//
//nolint:nilnil // missing-config is a valid steady state; sentinel would force callers to check both
func (m *Manager) loadConfig(ctx context.Context) (*Config, error) {
	param, err := m.db.GetSystemParameter(ctx, SystemParameterKey)
	if err != nil {
		return nil, err
	}

	if param == nil {
		return nil, nil
	}

	return JSONMapToConfig(param.Value)
}

func (m *Manager) setConfig(cfg *Config, client *Client, mboxes *Mailboxes) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.cfg = cfg
	m.client = client
	m.mboxes = mboxes
}

func (m *Manager) setConnected(v bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.connected = v
}

func (m *Manager) recordError(err error) {
	m.statusMu.Lock()
	defer m.statusMu.Unlock()

	m.lastError = err.Error()
}

func (m *Manager) recordSyncTime(at time.Time) {
	m.statusMu.Lock()
	defer m.statusMu.Unlock()

	m.lastSyncedAt = at
	m.lastError = ""
}

func (m *Manager) cloneHandlers() []Handler {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]Handler, len(m.handlers))
	copy(out, m.handlers)

	return out
}

// validateConfig checks the required fields. It does not validate URL syntax
// — the JMAP discovery step will surface those errors.
func validateConfig(cfg *Config) error {
	if cfg.SessionURL == "" {
		return ErrSessionURLRequired
	}

	if cfg.AddressDomain == "" {
		return ErrAddressDomainRequired
	}

	return nil
}

// resolveMailboxes resolves the Inbox / Processed (creating if missing) and
// best-effort Trash mailboxes. Trash failure is non-fatal — the cleanup loop
// just skips its work in that case.
func resolveMailboxes(ctx context.Context, client *Client, cfg *Config) (*Mailboxes, error) {
	inbox, err := findInbox(ctx, client, cfg.MailboxName)
	if err != nil {
		return nil, fmt.Errorf("inbox lookup: %w", err)
	}

	processed, err := client.FindOrCreateMailbox(ctx, client.AccountID(), cfg.ProcessedMailboxName)
	if err != nil {
		return nil, fmt.Errorf("processed lookup: %w", err)
	}

	mboxes := &Mailboxes{Inbox: inbox, Processed: processed}

	trash, err := client.FindMailboxByRole(ctx, client.AccountID(), MailboxRoleTrash)
	if err == nil {
		mboxes.Trash = trash
	}

	return mboxes, nil
}

// findInbox resolves the inbox by its configured name. When that name is the
// default one and no mailbox carries it (a server that localizes or renames
// the inbox), it falls back to the mailbox with the standard inbox role. An
// explicitly configured name never falls back: it names a specific mailbox.
func findInbox(ctx context.Context, client *Client, name string) (*Mailbox, error) {
	inbox, err := client.FindMailboxByName(ctx, client.AccountID(), name)
	if err == nil || name != DefaultMailboxName || !errors.Is(err, ErrMailboxNotFound) {
		return inbox, err
	}

	byRole, roleErr := client.FindMailboxByRole(ctx, client.AccountID(), MailboxRoleInbox)
	if roleErr != nil {
		return nil, err
	}

	return byRole, nil
}

// extractEmailState parses an EventSource event and returns the new Email
// state for accountID, or "", false if the event is not a usable state
// change (wrong type, JSON parse error, no Email field for this account).
func extractEmailState(event EventSourceEvent, accountID string) (string, bool) {
	if event.Type != "state" {
		return "", false
	}

	var change StateChange
	if err := json.Unmarshal([]byte(event.Data), &change); err != nil {
		return "", false
	}

	states, ok := change.Changed[accountID]
	if !ok {
		return "", false
	}

	emailState, ok := states["Email"]

	return emailState, ok
}

// sleepOrDone returns false if ctx was canceled before d elapsed.
func sleepOrDone(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// JSONMapToConfig is a helper for the system handler service: it takes the
// JSONMap a system parameter holds and returns a parsed Config. Used by the
// admin TestConnection endpoint when the operator passes credentials in the
// request body before persisting them.
//
// System parameters are stored as `{"value": <payload>}`, so the inner
// "value" entry is unwrapped before decoding.
func JSONMapToConfig(in models.JSONMap) (*Config, error) {
	payload := any(in)
	if inner, ok := in["value"]; ok {
		payload = inner
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal jsonmap: %w", err)
	}

	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse jsonmap: %w", err)
	}

	return &cfg, nil
}
