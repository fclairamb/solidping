package incidentpublications

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspageassets"
	"github.com/fclairamb/solidping/server/internal/handlers/statusupdates"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/realtime"
	"github.com/fclairamb/solidping/server/internal/statuspagekiosk"
	"github.com/fclairamb/solidping/server/internal/statuspagelock"
	clockpkg "github.com/fclairamb/solidping/server/internal/utils/clock"
)

// Service errors.
var (
	// ErrOrganizationNotFound is returned when the organization does not exist.
	ErrOrganizationNotFound = errors.New("organization not found")
	// ErrStatusPageNotFound is returned when the status page does not exist in the org.
	ErrStatusPageNotFound = errors.New("status page not found")
	// ErrPublicationNotFound is returned when the publication does not exist.
	ErrPublicationNotFound = errors.New("incident publication not found")
	// ErrIncidentNotFound is returned when the referenced incident does not exist.
	ErrIncidentNotFound = errors.New("incident not found")
	// ErrTitleRequired is returned when the public title is empty.
	ErrTitleRequired = errors.New("title is required")
	// ErrTitleTooLong is returned when the public title exceeds the limit.
	ErrTitleTooLong = errors.New("title must be at most 200 characters")
	// ErrInvalidState is returned when the public state is not recognized.
	ErrInvalidState = errors.New("invalid publication state")
	// ErrInvalidSeverity is returned when the severity is not recognized.
	ErrInvalidSeverity = errors.New("invalid publication severity")
	// ErrInvalidKind is returned when an update kind is not recognized.
	ErrInvalidKind = errors.New("invalid status update kind")
	// ErrBodyRequired is returned when an update body is empty.
	ErrBodyRequired = errors.New("body is required")
	// ErrBodyTooLong is returned when an update body exceeds the limit.
	ErrBodyTooLong = errors.New("body must be at most 16384 characters")
	// ErrUpdateWriteFailed is returned when the narrative row could not be
	// persisted, so the caller cannot be told the update was posted.
	ErrUpdateWriteFailed = errors.New("failed to append publication update")
	// ErrAlreadyPublished is returned when the incident is already published on
	// that page. It is a CONFLICT, not a silent no-op: the caller asked for a
	// second public incident and there can only be one.
	ErrAlreadyPublished = errors.New("incident is already published on this status page")
)

const (
	maxTitleLen = 200
	maxBodyLen  = 16384
	// notifyWindow is the rolling window the per-publication subscriber storm
	// cap counts sends in.
	notifyWindow = time.Hour
	// notifyCapParameterKey is the org parameter overriding
	// models.DefaultPublicationNotifyCap.
	notifyCapParameterKey = "status_page.publication_notify_cap"
)

// Service owns the publication overlay: manual CRUD, the auto-publish
// pipeline, and the public projection consumed by the status page.
type Service struct {
	db    db.Service
	clock clockpkg.Clock
	// rt publishes the org-scoped live hint so an open status page refreshes
	// when a publication changes. Nil-safe.
	rt *realtime.Publisher
	// notifier fans auto-generated updates out to confirmed subscribers. It is
	// the SAME notifier the hand-written status-update path uses, so email
	// double-opt-in, per-incident scoping and the Atom feed need no new
	// delivery code. Optional: nil disables fan-out.
	notifier statusupdates.SubscriberNotifier
	// jobs delivers publication webhooks. Optional: nil records the event row
	// but sends nothing outbound.
	jobs jobsvc.Service
	// scheduler enqueues the debounce job. Optional: nil publishes inline,
	// which is what unit tests and a zero delay both want.
	scheduler PublishScheduler
	logger    *slog.Logger
	// pageMemo evicts the status page's memoized public view after a
	// publication write (spec 2026-09-22-09). Optional; nil means no memo.
	pageMemo PageMemoInvalidator
}

// PublishScheduler enqueues the debounced auto-publish job. It is an interface
// so this package does not import the job registry (which imports this
// package to run the job).
type PublishScheduler interface {
	// SchedulePublish asks for AutoPublish(incidentUID, statusPageUID) to be
	// run at `at`. Implementations must tolerate duplicates — the publication
	// itself is idempotent.
	SchedulePublish(ctx context.Context, orgUID, incidentUID, statusPageUID string, fireAt time.Time) error
}

// NewService builds the publication service. clk may be nil (real clock);
// rt may be nil (realtime disabled).
func NewService(dbService db.Service, clk clockpkg.Clock, rt *realtime.Publisher) *Service {
	if clk == nil {
		clk = clockpkg.Real{}
	}

	return &Service{db: dbService, clock: clk, rt: rt, logger: slog.Default()}
}

// SetSubscriberNotifier wires the subscriber fan-out. Optional.
func (s *Service) SetSubscriberNotifier(n statusupdates.SubscriberNotifier) {
	s.notifier = n
}

// SetScheduler wires the debounce-job scheduler. Optional — without it a
// delayed publication is performed inline at trigger time, which is wrong for
// production (it defeats the debounce) and is why server.go always wires one.
func (s *Service) SetScheduler(sched PublishScheduler) {
	s.scheduler = sched
}

// PageMemoInvalidator evicts a status page's memoized public view
// (spec 2026-09-22-09).
//
// A publication IS the part of a status page a reader came for during an
// incident, so this is the eviction that matters most: a banner that takes
// fifteen seconds to appear is fifteen seconds of a page claiming everything is
// fine. Injected rather than imported — the statuspages package reads
// publications through PublicIncidentProvider, so importing it back would be a
// cycle. Optional; nil disables eviction.
type PageMemoInvalidator interface {
	// Invalidate drops every memoized view of one page.
	Invalidate(pageUID string)
	// InvalidateOrg drops every memoized view in an organization, for a write
	// path that cannot name the page it changed.
	InvalidateOrg(orgUID string)
}

// SetPageMemoInvalidator wires the status-page view memo. Optional.
func (s *Service) SetPageMemoInvalidator(inv PageMemoInvalidator) {
	s.pageMemo = inv
}

// invalidatePageMemo evicts one page, if a memo is wired.
func (s *Service) invalidatePageMemo(pageUID string) {
	if s.pageMemo == nil || pageUID == "" {
		return
	}

	s.pageMemo.Invalidate(pageUID)
}

// The publication row writes, each paired with the eviction it owes.
//
// Paired in ONE call rather than left as two statements at every call site: a
// publication write that forgets to evict leaves the page's banner fifteen
// seconds behind the truth, and "remember the second line" is not a property
// eleven call sites keep. Reaching s.db directly for these writes is the mistake
// these helpers exist to make impossible.

// createPublicationRow inserts a publication and evicts the page.
func (s *Service) createPublicationRow(ctx context.Context, pub *models.IncidentPublication) error {
	if err := s.db.CreateIncidentPublication(ctx, pub); err != nil {
		return err
	}

	s.invalidatePageMemo(pub.StatusPageUID)

	return nil
}

// updatePublicationRow patches a publication and evicts the page.
func (s *Service) updatePublicationRow(
	ctx context.Context, pub *models.IncidentPublication, update *models.IncidentPublicationUpdate,
) error {
	if err := s.db.UpdateIncidentPublication(ctx, pub.UID, update); err != nil {
		return err
	}

	s.invalidatePageMemo(pub.StatusPageUID)

	return nil
}

// softDeletePublicationRow withdraws a publication and evicts the page.
func (s *Service) softDeletePublicationRow(ctx context.Context, pub *models.IncidentPublication) error {
	if err := s.db.SoftDeleteIncidentPublication(ctx, pub.UID); err != nil {
		return err
	}

	s.invalidatePageMemo(pub.StatusPageUID)

	return nil
}

// createPageStatusUpdate posts a status update onto the page's timeline and
// evicts the page.
func (s *Service) createPageStatusUpdate(
	ctx context.Context, pub *models.IncidentPublication, update *models.StatusUpdate,
) error {
	if err := s.db.CreateStatusUpdate(ctx, update); err != nil {
		return err
	}

	s.invalidatePageMemo(pub.StatusPageUID)

	return nil
}

// SetLogger overrides the default logger.
func (s *Service) SetLogger(l *slog.Logger) {
	if l != nil {
		s.logger = l
	}
}

// --- Wire types ---

// PublicationResponse is the operator-facing shape of a publication.
type PublicationResponse struct {
	UID           string  `json:"uid"`
	StatusPageUID string  `json:"statusPageUid"`
	IncidentUID   *string `json:"incidentUid,omitempty"`
	Title         string  `json:"title"`
	// TitleI18n is the recipe of a templated title, for rendering it in the
	// reader's language. Absent once a person retitled the publication.
	TitleI18n *models.LocalizedText `json:"titleI18n,omitempty"`
	// Translations is the title written by hand in other languages, keyed by
	// language code. Absent when there is none.
	Translations models.Translations `json:"translations,omitempty"`
	State        string              `json:"state"`
	Severity     *string             `json:"severity,omitempty"`
	AutoCreated  bool                `json:"autoCreated"`
	HumanTouched bool                `json:"humanTouched"`
	PublishedAt  time.Time           `json:"publishedAt"`
	ResolvedAt   *time.Time          `json:"resolvedAt,omitempty"`
	CreatedAt    time.Time           `json:"createdAt"`
	UpdatedAt    time.Time           `json:"updatedAt"`
	// Updates is the append-only narrative, oldest first. Populated on the
	// single-publication reads and on the public projection.
	Updates []PublicationUpdateResponse `json:"updates,omitempty"`
	// AffectedResources are the PUBLIC display names of the page resources this
	// publication covers. Derived from the page's own resources, so it can only
	// ever contain names the page already shows.
	AffectedResources []string `json:"affectedResources,omitempty"`
	// Components are the publication's affected components with their current
	// impact level (spec 2026-12-03-03), worst first.
	Components []ComponentImpactResponse `json:"components,omitempty"`
	// Stale means "this entry is still open on the public page while the
	// incident it tracks has recovered". It is the operator-facing name for the
	// exact state that let a publication outlive its incident for ten days
	// (spec 2026-09-02-05): the checks are green, dash0 shows nothing wrong,
	// and the public page still says something is broken.
	//
	// False for a resolved publication (nothing to fix) and for a free-form one
	// (it tracks no incident, so no incident can contradict it).
	Stale bool `json:"stale"`
}

// PublicationUpdateResponse is one narrative entry.
type PublicationUpdateResponse struct {
	UID          string `json:"uid"`
	Kind         string `json:"kind"`
	Title        string `json:"title"`
	BodyMarkdown string `json:"bodyMarkdown"`
	// TitleI18n / BodyI18n are the recipes of a machine-written update.
	TitleI18n *models.LocalizedText `json:"titleI18n,omitempty"`
	BodyI18n  *models.LocalizedText `json:"bodyI18n,omitempty"`
	// Translations is the update's hand-written text in other languages.
	Translations models.Translations `json:"translations,omitempty"`
	PublishedAt  time.Time           `json:"publishedAt"`
	// AuthorUID is nil for machine-generated updates.
	AuthorUID *string `json:"authorUid,omitempty"`
	// ComponentChanges are the impact changes this update made.
	ComponentChanges []ComponentChangeResponse `json:"componentChanges,omitempty"`
}

// CreatePublicationRequest is the manual-create payload.
type CreatePublicationRequest struct {
	Title    string  `json:"title"`
	State    *string `json:"state,omitempty"`
	Severity *string `json:"severity,omitempty"`
	// IncidentUID optionally binds the publication to an operational incident.
	IncidentUID *string `json:"incidentUid,omitempty"`
	// BodyMarkdown is the optional first narrative entry.
	BodyMarkdown *string `json:"bodyMarkdown,omitempty"`
	// Translations is the public title written by hand in other languages:
	// {"fr": {"title": "..."}}.
	Translations models.Translations `json:"translations,omitempty"`
	// Components are the affected components and their impact level. They
	// need no linked incident.
	Components []ComponentImpactRequest `json:"components,omitempty"`
}

// UpdatePublicationRequest patches a publication. Any field being present
// stamps human_touched_at.
type UpdatePublicationRequest struct {
	Title    *string `json:"title,omitempty"`
	State    *string `json:"state,omitempty"`
	Severity *string `json:"severity,omitempty"`
	// Translations replaces the whole map when present; null or {} clears it;
	// an absent key leaves it untouched.
	Translations models.TranslationsPatch `json:"translations,omitzero"`
	// Components changes the listed components' impact levels; `operational`
	// removes one. Unlisted components keep their level.
	Components []ComponentImpactRequest `json:"components,omitempty"`
}

// AppendUpdateRequest appends one narrative entry. Updates are append-only:
// there is deliberately no edit or delete endpoint for them.
type AppendUpdateRequest struct {
	Kind         string  `json:"kind"`
	Title        *string `json:"title,omitempty"`
	BodyMarkdown string  `json:"bodyMarkdown"`
	// Components changes impact levels with this update, in the same
	// transaction. With components, the body may be empty.
	Components []ComponentImpactRequest `json:"components,omitempty"`
}

// PublishIncidentRequest publishes an existing incident onto a page.
type PublishIncidentRequest struct {
	StatusPageUID string  `json:"statusPageUid"`
	Title         *string `json:"title,omitempty"`
	Severity      *string `json:"severity,omitempty"`
}

// ListOptions narrows a publication listing.
type ListOptions struct {
	State      string
	ActiveOnly bool
	// StaleOnly keeps only the publications whose linked incident has already
	// resolved — the ones an operator has to close by hand.
	StaleOnly bool
	Limit     int
	Offset    int
}

func toResponse(pub *models.IncidentPublication) PublicationResponse {
	return PublicationResponse{
		UID:           pub.UID,
		StatusPageUID: pub.StatusPageUID,
		IncidentUID:   pub.IncidentUID,
		Title:         pub.PublicTitle,
		TitleI18n:     pub.PublicTitleI18n,
		Translations:  pub.Translations,
		State:         string(pub.PublicState),
		Severity:      pub.Severity,
		AutoCreated:   pub.AutoCreated,
		HumanTouched:  pub.HumanTouchedAt != nil,
		PublishedAt:   pub.PublishedAt,
		ResolvedAt:    pub.ResolvedAt,
		CreatedAt:     pub.CreatedAt,
		UpdatedAt:     pub.UpdatedAt,
	}
}

// --- Validation ---

func validateTitle(title string) error {
	if strings.TrimSpace(title) == "" {
		return ErrTitleRequired
	}

	if len(title) > maxTitleLen {
		return ErrTitleTooLong
	}

	return nil
}

// validateTranslations checks a publication's hand-written title translations
// against the page's own language. A publication has no body to translate.
func validateTranslations(page *models.StatusPage, translations models.Translations) error {
	pageLanguage := ""
	if page.Language != nil {
		pageLanguage = *page.Language
	}

	return translations.Validate(models.TranslationRules{
		PageLanguage: pageLanguage,
		MaxTitle:     maxTitleLen,
	})
}

// validateCreate checks the title, severity and translations of a manual
// publication.
func validateCreate(page *models.StatusPage, req *CreatePublicationRequest) error {
	if err := validateTitle(req.Title); err != nil {
		return err
	}

	if err := validateSeverity(req.Severity); err != nil {
		return err
	}

	if createHasBody(req) {
		if err := validateBody(*req.BodyMarkdown); err != nil {
			return err
		}
	}

	return validateTranslations(page, req.Translations)
}

// createHasBody reports whether a create request carries its own text.
func createHasBody(req *CreatePublicationRequest) bool {
	return req.BodyMarkdown != nil && strings.TrimSpace(*req.BodyMarkdown) != ""
}

// applySeverityPatch validates a severity PATCH and applies it to the row patch
// and to the in-memory publication. An empty string clears the badge.
func applySeverityPatch(
	pub *models.IncidentPublication, update *models.IncidentPublicationUpdate, severity *string,
) error {
	if severity == nil {
		return nil
	}

	if err := validateSeverity(severity); err != nil {
		return err
	}

	if *severity == "" {
		update.ClearSeverity = true
		pub.Severity = nil
	} else {
		update.Severity = severity
		pub.Severity = severity
	}

	return nil
}

// applyTranslationsPatch applies the presence-aware translations field of a
// PATCH to the row patch and to the in-memory publication.
func applyTranslationsPatch(
	page *models.StatusPage, pub *models.IncidentPublication,
	update *models.IncidentPublicationUpdate, patch models.TranslationsPatch,
) error {
	if !patch.Set {
		return nil
	}

	if len(patch.Value) == 0 {
		update.ClearTranslations = true
		pub.Translations = nil

		return nil
	}

	if err := validateTranslations(page, patch.Value); err != nil {
		return err
	}

	update.Translations = patch.Value
	pub.Translations = patch.Value

	return nil
}

func validateSeverity(sev *string) error {
	if sev == nil || *sev == "" {
		return nil
	}

	if !models.PublicationSeverity(*sev).IsValid() {
		return ErrInvalidSeverity
	}

	return nil
}

func validateBody(body string) error {
	if strings.TrimSpace(body) == "" {
		return ErrBodyRequired
	}

	if len(body) > maxBodyLen {
		return ErrBodyTooLong
	}

	return nil
}

// --- Resolution helpers ---

func (s *Service) resolveOrg(ctx context.Context, orgSlug string) (*models.Organization, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	return org, nil
}

// resolvePage accepts a page UID or slug, exactly like the status-page
// endpoints do.
func (s *Service) resolvePage(
	ctx context.Context, orgUID, identifier string,
) (*models.StatusPage, error) {
	page, err := s.db.GetStatusPage(ctx, orgUID, identifier)
	if err == nil && page != nil {
		return page, nil
	}

	page, err = s.db.GetStatusPageBySlug(ctx, orgUID, identifier)
	if err != nil || page == nil {
		return nil, ErrStatusPageNotFound
	}

	return page, nil
}

func (s *Service) getPublication(
	ctx context.Context, orgUID, pageUID, uid string,
) (*models.IncidentPublication, error) {
	pub, err := s.db.GetIncidentPublication(ctx, orgUID, uid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrPublicationNotFound
		}

		return nil, err
	}

	if pageUID != "" && pub.StatusPageUID != pageUID {
		return nil, ErrPublicationNotFound
	}

	return pub, nil
}

// --- Manual CRUD ---

// maxPublicationPage is the largest page the DB layer will return, and the
// window `stale` filtering is evaluated over.
const maxPublicationPage = 200

// ListPublications returns the publications of one status page.
//
// `stale` is not a column, so it cannot be a SQL predicate without a join
// written twice (once per dialect) for a query that is never on a hot path.
// It is therefore evaluated in Go — which means the DB page has to be taken
// BEFORE the caller's limit/offset when the filter is on, or `?stale=true&
// limit=10` would return three rows while a fourth waited on the next page.
// So a stale listing reads the newest `maxPublicationPage` publications of the
// page, filters, and paginates the filtered result itself. That window is
// generous by two orders of magnitude for what it is used for: the stale set of
// a page that is not badly neglected is a handful of rows.
func (s *Service) ListPublications(
	ctx context.Context, orgSlug, pageIdentifier string, opts ListOptions,
) ([]PublicationResponse, error) {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	page, err := s.resolvePage(ctx, org.UID, pageIdentifier)
	if err != nil {
		return nil, err
	}

	filter := &models.ListIncidentPublicationsFilter{
		OrganizationUID: org.UID,
		StatusPageUID:   page.UID,
		State:           opts.State,
		ActiveOnly:      opts.ActiveOnly,
		Limit:           opts.Limit,
		Offset:          opts.Offset,
	}
	if opts.StaleOnly {
		filter.Limit = maxPublicationPage
		filter.Offset = 0
	}

	pubs, err := s.db.ListIncidentPublications(ctx, filter)
	if err != nil {
		return nil, err
	}

	out := make([]PublicationResponse, 0, len(pubs))

	for _, pub := range pubs {
		item := toResponse(pub)
		item.Stale = s.isStale(ctx, org.UID, pub)
		item.Components = s.currentComponents(ctx, pub)

		if opts.StaleOnly && !item.Stale {
			continue
		}

		out = append(out, item)
	}

	if opts.StaleOnly {
		out = paginate(out, opts.Offset, opts.Limit)
	}

	return out, nil
}

// paginate applies an offset/limit to an already-filtered slice. A limit of 0
// means "no limit", matching the DB layer's own convention.
func paginate(items []PublicationResponse, offset, limit int) []PublicationResponse {
	if offset > 0 {
		if offset >= len(items) {
			return []PublicationResponse{}
		}

		items = items[offset:]
	}

	if limit > 0 && limit < len(items) {
		items = items[:limit]
	}

	return items
}

// isStale reports whether an OPEN publication tracks an incident that has
// already resolved.
//
// Resolved by one GetIncident per linked publication rather than a SQL join:
// the listing is capped at 200 rows, the interesting call site asks for the
// active ones only (a handful), and a join would have to be written twice —
// once per dialect — for a query that is never on a hot path.
func (s *Service) isStale(ctx context.Context, orgUID string, pub *models.IncidentPublication) bool {
	if pub.IncidentUID == nil || pub.IsResolved() {
		return false
	}

	incident, err := s.db.GetIncident(ctx, orgUID, *pub.IncidentUID)
	if err != nil || incident == nil {
		// An incident we cannot read is not evidence that the entry is stale.
		// Claiming otherwise would put an alert in front of an operator with
		// nothing behind it.
		return false
	}

	if incident.State != models.IncidentStateResolved {
		return false
	}

	// A consolidated entry whose own incident recovered still speaks for the
	// members that are down.
	return !s.coversActiveSibling(ctx, incident, pub)
}

// GetPublication reads one publication with its narrative.
func (s *Service) GetPublication(
	ctx context.Context, orgSlug, pageIdentifier, uid string,
) (PublicationResponse, error) {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return PublicationResponse{}, err
	}

	page, err := s.resolvePage(ctx, org.UID, pageIdentifier)
	if err != nil {
		return PublicationResponse{}, err
	}

	pub, err := s.getPublication(ctx, org.UID, page.UID, uid)
	if err != nil {
		return PublicationResponse{}, err
	}

	resp := toResponse(pub)
	impacts := s.loadImpacts(ctx, pub)
	resp.Updates = s.loadUpdatesWith(ctx, org.UID, pub, impacts)
	resp.AffectedResources = mergeNames(s.affectedResourceNames(ctx, org.UID, pub), impacts.names())
	resp.Components = impacts.current(func(uid string) string { return s.userName(ctx, uid) })
	resp.Stale = s.isStale(ctx, org.UID, pub)

	return resp, nil
}

// requestedState resolves the optional `state` field of a create request,
// defaulting to the opening state.
func requestedState(req *CreatePublicationRequest) (models.PublicationState, error) {
	if req.State == nil || *req.State == "" {
		return models.PublicationStateInvestigating, nil
	}

	state := models.PublicationState(*req.State)
	if !state.IsValid() {
		return "", ErrInvalidState
	}

	return state, nil
}

// linkedIncident resolves the optional `incidentUid` of a create request and
// rejects a second publication of the same incident on the same page. Returns
// (nil, nil) for a free-form publication.
func (s *Service) linkedIncident(
	ctx context.Context, orgUID, pageUID string, incidentUID *string,
) (*models.Incident, error) {
	if incidentUID == nil || *incidentUID == "" {
		return nil, nil //nolint:nilnil // "no incident, no error" is the free-form case, not a failure.
	}

	incident, err := s.db.GetIncident(ctx, orgUID, *incidentUID)
	if err != nil || incident == nil {
		return nil, ErrIncidentNotFound
	}

	if existing, findErr := s.db.FindIncidentPublication(ctx, *incidentUID, pageUID); findErr == nil &&
		existing != nil {
		return nil, ErrAlreadyPublished
	}

	return incident, nil
}

// CreatePublication creates a hand-authored publication. It is always
// human-touched from birth: a person wrote it, so no automation may ever
// resolve or rewrite it behind their back.
//
// The one thing it does NOT let a caller do is open a public incident for an
// internal incident that has already resolved: an `incidentUid` pointing at a
// resolved incident yields a resolved publication, exactly like
// PublishIncident (spec 2026-09-02-05). Nothing would ever close it otherwise.
func (s *Service) CreatePublication(
	ctx context.Context, orgSlug, pageIdentifier, actorUID string, req *CreatePublicationRequest,
) (PublicationResponse, error) {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return PublicationResponse{}, err
	}

	page, err := s.resolvePage(ctx, org.UID, pageIdentifier)
	if err != nil {
		return PublicationResponse{}, err
	}

	if err = validateCreate(page, req); err != nil {
		return PublicationResponse{}, err
	}

	state, err := requestedState(req)
	if err != nil {
		return PublicationResponse{}, err
	}

	linked, err := s.linkedIncident(ctx, org.UID, page.UID, req.IncidentUID)
	if err != nil {
		return PublicationResponse{}, err
	}

	changes, err := s.validateComponents(ctx, org.UID, page.UID, req.Components)
	if err != nil {
		return PublicationResponse{}, err
	}

	hasBody := createHasBody(req)

	now := s.clock.Now()

	// A resolved incident yields a resolved entry whatever `state` asked for.
	// Deciding it BEFORE the row is written is what keeps the header and the
	// timeline in step: the caller's own body update is then posted as the
	// `resolved` narrative, rather than as an `investigating` note under a
	// header that says the opposite.
	retroactive := linked != nil && linked.State == models.IncidentStateResolved
	if retroactive {
		state = models.PublicationStateResolved
	}

	pub := newHandPublication(org.UID, page.UID, req, state, now)
	if retroactive {
		pub.ResolvedAt = incidentResolvedAt(linked, now)
	}

	if err := s.createPublicationRow(ctx, pub); err != nil {
		return PublicationResponse{}, err
	}

	if err := s.writeFirstUpdate(ctx, page, pub, req, actorUID, changes); err != nil {
		return PublicationResponse{}, err
	}

	s.emit(ctx, org.UID, models.EventTypeStatusPageIncidentPublished, pub, actorUID)

	if retroactive {
		s.closeRetroactiveCreate(ctx, page, pub, linked, actorUID, hasBody)
	}

	s.publishHint(ctx, org.UID)

	resp := toResponse(pub)
	resp.Components = s.currentComponents(ctx, pub)

	return resp, nil
}

// newHandPublication builds the row of a hand-authored publication.
func newHandPublication(
	orgUID, pageUID string, req *CreatePublicationRequest, state models.PublicationState, now time.Time,
) *models.IncidentPublication {
	pub := models.NewIncidentPublication(orgUID, pageUID, req.Title, now)
	pub.PublicState = state
	pub.Severity = req.Severity
	pub.HumanTouchedAt = &now
	pub.Translations = req.Translations

	if req.IncidentUID != nil && *req.IncidentUID != "" {
		pub.IncidentUID = req.IncidentUID
	}

	return pub
}

// writeFirstUpdate posts a created publication's own body, if any, with its
// component levels; without a body the levels are written alone. A failed
// level write fails the call. A born-resolved entry has nothing affected any more: its components are
// dropped rather than left open under a resolved header.
func (s *Service) writeFirstUpdate(
	ctx context.Context, page *models.StatusPage, pub *models.IncidentPublication,
	req *CreatePublicationRequest, actorUID string, changes []models.ImpactChange,
) error {
	var write *impactWrite
	if len(changes) > 0 && pub.PublicState != models.PublicationStateResolved {
		write = callerWrite(actorUID, changes)
	}

	if createHasBody(req) {
		written, _ := s.postPlainUpdateWithImpacts(
			ctx, page, pub, pub.PublicState.UpdateKind(), req.Title, *req.BodyMarkdown, &actorUID, write)
		if written == nil && !write.empty() {
			// The levels rode on the update that failed: the caller asked for
			// them, so the call fails rather than silently dropping them.
			return ErrUpdateWriteFailed
		}

		return nil
	}

	_, err := s.writeImpacts(ctx, pub, write, nil)

	return err
}

// closeRetroactiveCreate finishes a hand-authored publication that was born
// resolved because the incident it binds was already over.
//
// The templated `resolved` update is posted ONLY when the caller wrote nothing
// of their own: this is the hand-authored path, so an operator's own words are
// the narrative, and adding a machine-written close under them would say the
// same thing twice in two voices. The event fires either way — a webhook
// consumer must hear that a resolved public entry appeared regardless of who
// phrased it.
func (s *Service) closeRetroactiveCreate(
	ctx context.Context, page *models.StatusPage, pub *models.IncidentPublication,
	incident *models.Incident, actorUID string, hasBody bool,
) {
	if !hasBody {
		tpl := templatesFor(page.Language)

		name := s.affectedName(ctx, incident.OrganizationUID, page, incident)

		s.postUpdate(ctx, page, pub, models.StatusUpdateKindResolved,
			tpl.render(keyResolvedTitle, name), tpl.render(keyResolvedBody, name), &actorUID)
	}

	s.emit(ctx, incident.OrganizationUID, models.EventTypeStatusPageIncidentResolved, pub, actorUID)
}

// incidentResolvedAt is the incident's own resolution time, falling back to
// `now` for the (unexpected) resolved incident that carries no timestamp. A
// nil resolved_at here would make the publication read as still open on the
// public page, which is the exact bug this whole path exists to prevent.
func incidentResolvedAt(incident *models.Incident, now time.Time) *time.Time {
	if incident.ResolvedAt != nil {
		return incident.ResolvedAt
	}

	return &now
}

// UpdatePublication patches title / state / severity. ANY edit stamps
// human_touched_at — that stamp is the whole basis of the `if_untouched`
// auto-resolve policy, so it is set here and never anywhere in the automation.
func (s *Service) UpdatePublication(
	ctx context.Context, orgSlug, pageIdentifier, uid, actorUID string, req *UpdatePublicationRequest,
) (PublicationResponse, error) {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return PublicationResponse{}, err
	}

	page, err := s.resolvePage(ctx, org.UID, pageIdentifier)
	if err != nil {
		return PublicationResponse{}, err
	}

	pub, err := s.getPublication(ctx, org.UID, page.UID, uid)
	if err != nil {
		return PublicationResponse{}, err
	}

	now := s.clock.Now()
	update := &models.IncidentPublicationUpdate{HumanTouchedAt: &now}

	if req.Title != nil {
		if err = validateTitle(*req.Title); err != nil {
			return PublicationResponse{}, err
		}

		update.PublicTitle = req.Title
		pub.PublicTitle, pub.PublicTitleI18n = *req.Title, nil // a retitle drops the recipe
	}

	if err = applyTranslationsPatch(page, pub, update, req.Translations); err != nil {
		return PublicationResponse{}, err
	}

	if err = applySeverityPatch(pub, update, req.Severity); err != nil {
		return PublicationResponse{}, err
	}

	if err = applyStatePatch(pub, update, req.State, now); err != nil {
		return PublicationResponse{}, err
	}

	changes, err := s.validateComponents(ctx, org.UID, page.UID, req.Components)
	if err != nil {
		return PublicationResponse{}, err
	}

	transitions, err := s.patchPublication(ctx, page, pub, update, actorUID, changes)
	if err != nil {
		return PublicationResponse{}, err
	}

	pub.HumanTouchedAt = &now

	eventType := models.EventTypeStatusPageIncidentUpdated
	if pub.PublicState == models.PublicationStateResolved {
		eventType = models.EventTypeStatusPageIncidentResolved
	}

	s.emitWithChanges(ctx, org.UID, eventType, pub, actorUID,
		transitionChanges(transitions, s.pageResources(ctx, org.UID, page.UID)))
	s.publishHint(ctx, org.UID)

	resp := toResponse(pub)
	resp.Components = s.currentComponents(ctx, pub)

	return resp, nil
}

// patchPublication writes a PATCH: the row, and the component levels it
// changes, in one transaction. Resolving closes every open level, and those
// `→ operational` changes are threaded on a `resolved` timeline update
// written in the same transaction, only when there was a level to close.
func (s *Service) patchPublication(
	ctx context.Context, page *models.StatusPage, pub *models.IncidentPublication,
	update *models.IncidentPublicationUpdate, actorUID string, changes []models.ImpactChange,
) ([]models.ImpactTransition, error) {
	write := callerWrite(actorUID, changes)

	var timeline *models.StatusUpdate

	if pub.PublicState == models.PublicationStateResolved {
		write = callerWrite(actorUID, nil)
		write.closeAll = true
		write.updateOnlyIfChanged = true
		timeline = s.newPublicationStatusUpdate(page, pub, models.StatusUpdateKindResolved,
			renderedText{Value: pub.PublicTitle}, renderedText{}, &actorUID)
	}

	if write.empty() {
		return nil, s.updatePublicationRow(ctx, pub, update)
	}

	write.publication = update

	return s.writeImpacts(ctx, pub, write, timeline)
}

// AppendUpdate appends one narrative entry and fans it out to subscribers.
// Updates are append-only by design (matching the status_updates semantics the
// public timeline already has): a posted update is a promise, not a draft.
func (s *Service) AppendUpdate(
	ctx context.Context, orgSlug, pageIdentifier, uid, actorUID string, req *AppendUpdateRequest,
) (PublicationUpdateResponse, error) {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return PublicationUpdateResponse{}, err
	}

	page, err := s.resolvePage(ctx, org.UID, pageIdentifier)
	if err != nil {
		return PublicationUpdateResponse{}, err
	}

	pub, err := s.getPublication(ctx, org.UID, page.UID, uid)
	if err != nil {
		return PublicationUpdateResponse{}, err
	}

	return s.appendUpdate(ctx, org.UID, page, pub, actorUID, req)
}

// appendInput is a validated AppendUpdateRequest.
type appendInput struct {
	kind    models.StatusUpdateKind
	changes []models.ImpactChange
	title   string
	// standardResolve asks for the templated resolved message: the caller
	// resolves an open entry and wrote no text.
	standardResolve bool
}

// validateAppend checks an AppendUpdateRequest against the publication's page.
func (s *Service) validateAppend(
	ctx context.Context, orgUID string, page *models.StatusPage, pub *models.IncidentPublication,
	req *AppendUpdateRequest,
) (*appendInput, error) {
	input := &appendInput{kind: models.StatusUpdateKind(req.Kind), title: pub.PublicTitle}
	if !input.kind.IsValid() {
		return nil, ErrInvalidKind
	}

	changes, err := s.validateComponents(ctx, orgUID, page.UID, req.Components)
	if err != nil {
		return nil, err
	}

	input.changes = changes

	// Resolving an open entry without a message posts the standard one, in the
	// page's language.
	input.standardResolve = input.kind == models.StatusUpdateKindResolved &&
		strings.TrimSpace(req.BodyMarkdown) == "" && !pub.IsResolved()

	// An update that only changes impacts may have no text: the timeline
	// renders its changes.
	if !input.standardResolve && (len(changes) == 0 || req.BodyMarkdown != "") {
		if err := validateBody(req.BodyMarkdown); err != nil {
			return nil, err
		}
	}

	if req.Title != nil && *req.Title != "" {
		if err := validateTitle(*req.Title); err != nil {
			return nil, err
		}

		input.title = *req.Title
	}

	return input, nil
}

// appendUpdate is AppendUpdate once the org, page and publication are known.
func (s *Service) appendUpdate(
	ctx context.Context, orgUID string, page *models.StatusPage, pub *models.IncidentPublication,
	actorUID string, req *AppendUpdateRequest,
) (PublicationUpdateResponse, error) {
	input, err := s.validateAppend(ctx, orgUID, page, pub, req)
	if err != nil {
		return PublicationUpdateResponse{}, err
	}

	kind, changes, title := input.kind, input.changes, input.title

	now := s.clock.Now()
	stateUpdate := &models.IncidentPublicationUpdate{HumanTouchedAt: &now}

	// An update whose kind maps onto a publication state advances the state
	// too, so the header and the timeline can never disagree.
	if state := stateForKind(kind); state != "" {
		wasResolved := pub.PublicState == models.PublicationStateResolved && pub.ResolvedAt != nil
		stateUpdate.PublicState = &state
		pub.PublicState = state

		// Only the transition into resolved stamps resolvedAt: a note appended
		// to an already-resolved publication keeps the original resolution time.
		if state == models.PublicationStateResolved && !wasResolved {
			stateUpdate.ResolvedAt = &now
			pub.ResolvedAt = &now
		}
	}

	if err := s.updatePublicationRow(ctx, pub, stateUpdate); err != nil {
		return PublicationUpdateResponse{}, err
	}

	pub.HumanTouchedAt = &now

	// The update and its impact changes are one transaction. A resolving
	// update closes every open level and records those transitions.
	write := callerWrite(actorUID, changes)
	if pub.PublicState == models.PublicationStateResolved {
		write = callerWrite(actorUID, nil)
		write.closeAll = true
	}

	titleText, bodyText := renderedText{Value: title}, renderedText{Value: req.BodyMarkdown}
	if input.standardResolve {
		standardTitle, standardBody := s.standardResolveTexts(ctx, page, pub)
		bodyText = standardBody

		if req.Title == nil || *req.Title == "" {
			titleText = standardTitle
		}
	}

	written, componentChanges := s.postUpdateWithImpacts(
		ctx, page, pub, kind, titleText, bodyText, &actorUID, write)
	if written == nil {
		return PublicationUpdateResponse{}, ErrUpdateWriteFailed
	}

	eventType := models.EventTypeStatusPageIncidentUpdated
	if pub.PublicState == models.PublicationStateResolved {
		eventType = models.EventTypeStatusPageIncidentResolved
	}

	s.emitWithChanges(ctx, orgUID, eventType, pub, actorUID, componentChanges)
	s.publishHint(ctx, orgUID)

	return PublicationUpdateResponse{
		ComponentChanges: componentChanges,
		UID:              written.UID,
		Kind:             string(written.Kind),
		Title:            written.Title,
		BodyMarkdown:     written.BodyMarkdown,
		TitleI18n:        written.TitleI18n,
		BodyI18n:         written.BodyI18n,
		Translations:     written.Translations,
		PublishedAt:      written.PublishedAt,
		AuthorUID:        written.AuthorUID,
	}, nil
}

// standardResolveTexts is the message of a publication a person resolves
// without writing one. "X is operating normally again" is only claimed when
// the check behind the entry is up; otherwise (check still failing or gone, or
// a free-form entry) it only says that the incident is resolved.
func (s *Service) standardResolveTexts(
	ctx context.Context, page *models.StatusPage, pub *models.IncidentPublication,
) (renderedText, renderedText) {
	tpl := templatesFor(page.Language)

	if name := s.recoveredName(ctx, page, pub); name != "" {
		return tpl.render(keyResolvedTitle, name), tpl.render(keyResolvedBody, name)
	}

	return renderedText{Value: pub.PublicTitle, I18n: pub.PublicTitleI18n}, tpl.render(keyResolvedGenericBody, "")
}

// recoveredName is the public name of the component the publication is about,
// or "" when it cannot be named or is not known to be back up.
func (s *Service) recoveredName(
	ctx context.Context, page *models.StatusPage, pub *models.IncidentPublication,
) string {
	if pub.IncidentUID == nil {
		return ""
	}

	incident, err := s.db.GetIncident(ctx, pub.OrganizationUID, *pub.IncidentUID)
	if err != nil || incident == nil || incident.CheckUID == "" {
		return ""
	}

	check, err := s.db.GetCheck(ctx, pub.OrganizationUID, incident.CheckUID)
	if err != nil || check == nil || check.Status != models.CheckStatusUp ||
		s.coversActiveSibling(ctx, incident, pub) {
		return ""
	}

	return s.affectedName(ctx, pub.OrganizationUID, page, incident)
}

// applyStatePatch applies a PATCH's state to the publication. Only the
// transition into resolved stamps resolvedAt: re-asserting it on an
// already-resolved publication keeps the original time (#1145).
func applyStatePatch(
	pub *models.IncidentPublication, update *models.IncidentPublicationUpdate, raw *string, now time.Time,
) error {
	if raw == nil {
		return nil
	}

	state := models.PublicationState(*raw)
	if !state.IsValid() {
		return ErrInvalidState
	}

	wasResolved := pub.PublicState == models.PublicationStateResolved && pub.ResolvedAt != nil
	update.PublicState = &state
	pub.PublicState = state

	switch {
	case state == models.PublicationStateResolved && wasResolved:
	case state == models.PublicationStateResolved:
		update.ResolvedAt = &now
		pub.ResolvedAt = &now
	default:
		update.ClearResolvedAt = true
		pub.ResolvedAt = nil
	}

	return nil
}

// stateForKind maps an update kind onto the publication state it implies.
// `maintenance` and `info` are narrative-only and leave the state alone.
func stateForKind(kind models.StatusUpdateKind) models.PublicationState {
	switch kind {
	case models.StatusUpdateKindInvestigating:
		return models.PublicationStateInvestigating
	case models.StatusUpdateKindIdentified:
		return models.PublicationStateIdentified
	case models.StatusUpdateKindMonitoring:
		return models.PublicationStateMonitoring
	case models.StatusUpdateKindResolved:
		return models.PublicationStateResolved
	case models.StatusUpdateKindMaintenance, models.StatusUpdateKindInfo:
		return ""
	default:
		return ""
	}
}

// --- Incident-side publish / unpublish ---

// PublishIncident publishes an existing incident onto a status page by hand.
//
// Publishing an incident that has ALREADY resolved is a legitimate thing to do
// — the operator is writing the entry after the fact — but it must not reopen
// the page. Such a publication is born `resolved` (see resolveRetroactively),
// so the public timeline reads as a post-mortem entry rather than a live
// outage. Before that rule existed, a retroactive publish left an
// `investigating` entry on the page that nothing would ever close: the only
// auto-close trigger is OnIncidentResolved, which had already fired
// (spec 2026-09-02-05).
func (s *Service) PublishIncident(
	ctx context.Context, orgSlug, incidentUID, actorUID string, req *PublishIncidentRequest,
) (PublicationResponse, error) {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return PublicationResponse{}, err
	}

	incident, err := s.db.GetIncident(ctx, org.UID, incidentUID)
	if err != nil || incident == nil {
		return PublicationResponse{}, ErrIncidentNotFound
	}

	page, err := s.resolvePage(ctx, org.UID, req.StatusPageUID)
	if err != nil {
		return PublicationResponse{}, err
	}

	if err = validateSeverity(req.Severity); err != nil {
		return PublicationResponse{}, err
	}

	if existing, findErr := s.db.FindIncidentPublication(ctx, incident.UID, page.UID); findErr == nil &&
		existing != nil {
		return PublicationResponse{}, ErrAlreadyPublished
	}

	title, err := s.publishTitle(ctx, org.UID, page, incident, req)
	if err != nil {
		return PublicationResponse{}, err
	}

	now := s.clock.Now()
	pub := models.NewIncidentPublication(org.UID, page.UID, title.Value, now)
	pub.PublicTitleI18n = title.I18n
	pub.IncidentUID = &incident.UID
	pub.Severity = req.Severity
	// Deliberately NOT human-touched: linking an incident to a page is not
	// taking over the narrative. Editing the title/state/severity or appending
	// an update is, and those paths stamp it. Stamping here made `if_untouched`
	// behave exactly like `never` for every hand-published entry
	// (spec 2026-09-02-05).

	if err := s.createPublicationRow(ctx, pub); err != nil {
		if isUniqueViolation(err) {
			return PublicationResponse{}, ErrAlreadyPublished
		}

		return PublicationResponse{}, err
	}

	tpl := templatesFor(page.Language)
	name := s.affectedName(ctx, org.UID, page, incident)
	// A live incident gets the automation's levels, like an auto-published
	// one: publishing it is not declaring a level by hand.
	var write *impactWrite
	if incident.State != models.IncidentStateResolved {
		write = s.automaticWrite(ctx, pub, incident, true)
	}

	_, changes := s.postUpdateWithImpacts(ctx, page, pub, models.StatusUpdateKindInvestigating,
		title, tpl.render(keyOpenedBody, name), &actorUID, write)

	s.emitWithChanges(ctx, org.UID, models.EventTypeStatusPageIncidentPublished, pub, actorUID, changes)

	if incident.State == models.IncidentStateResolved {
		s.resolveRetroactively(ctx, page, pub, incident, actorUID)
	}

	s.publishHint(ctx, org.UID)

	resp := toResponse(pub)
	resp.Components = s.currentComponents(ctx, pub)

	return resp, nil
}

// publishTitle is the title of an incident published by hand: the one asked
// for, else one templated from the page's public resource name. Never
// incident.Title: that string is generated from the check SLUG and is
// internal vocabulary.
func (s *Service) publishTitle(
	ctx context.Context, orgUID string, page *models.StatusPage, incident *models.Incident,
	req *PublishIncidentRequest,
) (renderedText, error) {
	title := renderedText{}
	if req.Title != nil {
		title.Value = *req.Title
	}

	if title.Value == "" {
		title = s.templatedTitle(ctx, orgUID, page, incident)
	}

	if err := validateTitle(title.Value); err != nil {
		return renderedText{}, err
	}

	return title, nil
}

// resolveRetroactively closes a publication that was minted for an incident
// which had ALREADY resolved when it was published.
//
// The publication's `published_at` stays "now" — that is when the entry
// appeared on the page — while `resolved_at` is the incident's own resolution
// time, so the public duration matches the outage rather than the paperwork.
// The templated `resolved` update is posted on top of the `investigating` one
// the caller already wrote, which is what makes the entry read as a
// retroactive post-mortem instead of an outage that closed instantly.
func (s *Service) resolveRetroactively(
	ctx context.Context, page *models.StatusPage,
	pub *models.IncidentPublication, incident *models.Incident, actorUID string,
) {
	resolvedAt := *incidentResolvedAt(incident, s.clock.Now())

	resolved := models.PublicationStateResolved
	if err := s.updatePublicationRow(ctx, pub, &models.IncidentPublicationUpdate{
		PublicState: &resolved,
		ResolvedAt:  &resolvedAt,
	}); err != nil {
		// The entry exists and is visible; it is simply still open. Leaving it
		// that way is strictly better than failing the publish, which would
		// leave the operator with a half-written page and no error they can act
		// on.
		s.logger.WarnContext(ctx, "retroactive publish: failed to resolve publication",
			"publicationUid", pub.UID, "error", err)

		return
	}

	pub.PublicState = resolved
	pub.ResolvedAt = &resolvedAt

	tpl := templatesFor(page.Language)

	name := s.affectedName(ctx, incident.OrganizationUID, page, incident)

	s.postUpdate(ctx, page, pub, models.StatusUpdateKindResolved,
		tpl.render(keyResolvedTitle, name), tpl.render(keyResolvedBody, name), &actorUID)

	s.emit(ctx, incident.OrganizationUID, models.EventTypeStatusPageIncidentResolved, pub, actorUID)
}

// ListForIncident returns every live publication of one incident, across pages.
func (s *Service) ListForIncident(
	ctx context.Context, orgSlug, incidentUID string,
) ([]PublicationResponse, error) {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	pubs, err := s.db.ListIncidentPublications(ctx, &models.ListIncidentPublicationsFilter{
		OrganizationUID: org.UID,
		IncidentUID:     incidentUID,
	})
	if err != nil {
		return nil, err
	}

	out := make([]PublicationResponse, len(pubs))
	for idx, pub := range pubs {
		out[idx] = toResponse(pub)
		out[idx].Stale = s.isStale(ctx, org.UID, pub)
		out[idx].Components = s.currentComponents(ctx, pub)
	}

	return out, nil
}

// UnpublishIncident removes a publication from its page. The row is
// soft-deleted, which also frees the partial unique index so the same incident
// can be republished later.
func (s *Service) UnpublishIncident(
	ctx context.Context, orgSlug, incidentUID, publicationUID, actorUID string,
) error {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return err
	}

	pub, err := s.getPublication(ctx, org.UID, "", publicationUID)
	if err != nil {
		return err
	}

	if pub.IncidentUID == nil || *pub.IncidentUID != incidentUID {
		return ErrPublicationNotFound
	}

	if err := s.softDeletePublicationRow(ctx, pub); err != nil {
		return err
	}

	s.emit(ctx, org.UID, models.EventTypeStatusPageIncidentResolved, pub, actorUID)
	s.publishHint(ctx, org.UID)

	return nil
}

// --- Shared helpers ---

// loadUpdatesWith loads a publication's updates, with its impacts already
// read, each update carrying the component changes it made.
func (s *Service) loadUpdatesWith(
	ctx context.Context, orgUID string, pub *models.IncidentPublication, impacts *impactView,
) []PublicationUpdateResponse {
	updates, err := s.db.ListStatusUpdates(ctx, orgUID, models.StatusUpdatesFilter{
		StatusPageUID:          pub.StatusPageUID,
		IncidentPublicationUID: &pub.UID,
		Limit:                  200,
	})
	if err != nil {
		s.logger.WarnContext(ctx, "failed to load publication updates",
			"publicationUid", pub.UID, "error", err)

		return nil
	}

	out := make([]PublicationUpdateResponse, 0, len(updates))
	// ListStatusUpdates orders published_at DESC; the narrative reads oldest
	// first.
	for idx := len(updates) - 1; idx >= 0; idx-- {
		upd := updates[idx]
		out = append(out, PublicationUpdateResponse{
			UID:          upd.UID,
			Kind:         string(upd.Kind),
			Title:        upd.Title,
			BodyMarkdown: upd.BodyMarkdown,
			TitleI18n:    upd.TitleI18n,
			BodyI18n:     upd.BodyI18n,
			Translations: upd.Translations,
			PublishedAt:  upd.PublishedAt,
			AuthorUID:    upd.AuthorUID,

			ComponentChanges: impacts.changesFor(upd.UID),
		})
	}

	return out
}

// currentComponents returns a publication's current components for the
// operator.
func (s *Service) currentComponents(ctx context.Context, pub *models.IncidentPublication) []ComponentImpactResponse {
	return s.loadImpacts(ctx, pub).current(func(uid string) string { return s.userName(ctx, uid) })
}

// postPlainUpdateWithImpacts posts an update of plain (non-templated) text,
// with impact changes threaded on it.
func (s *Service) postPlainUpdateWithImpacts(
	ctx context.Context, page *models.StatusPage, pub *models.IncidentPublication,
	kind models.StatusUpdateKind, title, body string, authorUID *string, write *impactWrite,
) (*models.StatusUpdate, []ComponentChangeResponse) {
	return s.postUpdateWithImpacts(ctx, page, pub, kind,
		renderedText{Value: title}, renderedText{Value: body}, authorUID, write)
}

// postUpdate writes one status_updates row for the publication and fans it out
// to subscribers under the storm cap. Returns the written row, or nil on
// failure — a failed narrative post is logged and never fails the caller,
// because losing an update is better than losing the state transition.
// Templated text also keeps its recipes, so the page renders it in each
// visitor's language.
func (s *Service) postUpdate(
	ctx context.Context, page *models.StatusPage, pub *models.IncidentPublication,
	kind models.StatusUpdateKind, title, body renderedText, authorUID *string,
) *models.StatusUpdate {
	update, _ := s.postUpdateWithImpacts(ctx, page, pub, kind, title, body, authorUID, nil)

	return update
}

// postUpdateWithImpacts is postUpdate with an impact write threaded on the
// update: the update and the impact rows pointing at it are written in one
// transaction. Returns the written row and the component changes it made.
func (s *Service) postUpdateWithImpacts(
	ctx context.Context, page *models.StatusPage, pub *models.IncidentPublication,
	kind models.StatusUpdateKind, title, body renderedText, authorUID *string, write *impactWrite,
) (*models.StatusUpdate, []ComponentChangeResponse) {
	update := s.newPublicationStatusUpdate(page, pub, kind, title, body, authorUID)

	// writeImpacts, not s.db: the update it writes is what the page's
	// recentUpdates timeline renders, so the write carries the eviction.
	transitions, err := s.writeImpacts(ctx, pub, write, update)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to write publication update",
			"publicationUid", pub.UID, "error", err)

		return nil, nil
	}

	var changes []ComponentChangeResponse
	if len(transitions) > 0 {
		changes = transitionChanges(transitions, s.pageResources(ctx, pub.OrganizationUID, page.UID))
	}

	s.fanOut(ctx, page, pub, update, changes)

	return update, changes
}

// newPublicationStatusUpdate builds (without writing it) one timeline update
// of the publication.
func (s *Service) newPublicationStatusUpdate(
	page *models.StatusPage, pub *models.IncidentPublication,
	kind models.StatusUpdateKind, title, body renderedText, authorUID *string,
) *models.StatusUpdate {
	author := ""
	if authorUID != nil {
		author = *authorUID
	}

	update := models.NewStatusUpdate(pub.OrganizationUID, page.UID, author)
	update.Kind = kind
	update.Title = title.Value
	update.TitleI18n = title.I18n
	update.BodyMarkdown = body.Value
	update.BodyI18n = body.I18n
	update.IncidentUID = pub.IncidentUID
	update.IncidentPublicationUID = &pub.UID
	update.PublishedAt = s.clock.Now()
	update.CreatedAt = update.PublishedAt
	update.UpdatedAt = update.PublishedAt

	return update
}

// fanOut delivers one update to confirmed subscribers, under the
// per-publication storm cap. The cap protects a flapping group incident from
// mailing every subscriber a dozen times an hour; the update itself is always
// written, so the public page and the feed stay complete even when the mail
// stops.
func (s *Service) fanOut(
	ctx context.Context, page *models.StatusPage,
	pub *models.IncidentPublication, update *models.StatusUpdate, changes []ComponentChangeResponse,
) {
	if s.notifier == nil {
		return
	}

	if !s.consumeNotifyBudget(ctx, pub) {
		s.logger.InfoContext(ctx, "publication storm cap reached, update posted without subscriber mail",
			"publicationUid", pub.UID)

		return
	}

	priorCount := 0

	existing, err := s.db.ListStatusUpdates(ctx, pub.OrganizationUID, models.StatusUpdatesFilter{
		StatusPageUID:          page.UID,
		IncidentPublicationUID: &pub.UID,
		Limit:                  200,
	})
	if err == nil {
		priorCount = len(existing) - 1
		if priorCount < 0 {
			priorCount = 0
		}
	}

	event := &statusupdates.SubscriberUpdateEvent{
		StatusPageUID:       page.UID,
		IncidentUID:         pub.IncidentUID,
		Kind:                string(update.Kind),
		Title:               update.Title,
		BodyMarkdown:        update.BodyMarkdown,
		LinkURL:             update.LinkURL,
		PageName:            page.Name,
		IncidentUpdateCount: priorCount,
		PageLogoURL:         statuspageassets.PublicURL(page.Settings.LogoFileUID()),
		PageHideBranding:    page.Settings.HideBranding(),
		ComponentChanges:    subscriberChanges(changes),
	}

	if priorCount == 0 {
		event.Components = subscriberComponents(s.loadImpacts(ctx, pub).public())
	}

	bgCtx := context.WithoutCancel(ctx)

	go s.notifier.NotifyStatusUpdate(bgCtx, event)
}

// consumeNotifyBudget reserves one subscriber send inside the publication's
// rolling hour. Returns false when the cap is already spent.
func (s *Service) consumeNotifyBudget(ctx context.Context, pub *models.IncidentPublication) bool {
	budget := s.notifyCap(ctx, pub.OrganizationUID)
	now := s.clock.Now()

	windowStart := pub.NotifyWindowStart
	count := pub.NotifyWindowCount

	if windowStart == nil || now.Sub(*windowStart) >= notifyWindow {
		windowStart = &now
		count = 0
	}

	if count >= budget {
		return false
	}

	count++

	// s.db directly, NOT updatePublicationRow: the notify-budget counter is
	// bookkeeping about mail we sent, and nothing on the public page renders it.
	// Evicting the page's memoized view here would clear the memo on every
	// notification of a flapping incident, for no reader-visible gain.
	if err := s.db.UpdateIncidentPublication(ctx, pub.UID, &models.IncidentPublicationUpdate{
		NotifyWindowStart: windowStart,
		NotifyWindowCount: &count,
	}); err != nil {
		s.logger.WarnContext(ctx, "failed to persist publication notify budget",
			"publicationUid", pub.UID, "error", err)
	}

	pub.NotifyWindowStart = windowStart
	pub.NotifyWindowCount = count

	return true
}

// notifyCap resolves the per-hour subscriber send cap for an org.
func (s *Service) notifyCap(ctx context.Context, orgUID string) int {
	param, err := s.db.GetOrgParameter(ctx, orgUID, notifyCapParameterKey)
	if err != nil || param == nil {
		return models.DefaultPublicationNotifyCap
	}

	raw, ok := param.Value[models.ParameterValueKey]
	if !ok {
		return models.DefaultPublicationNotifyCap
	}

	switch value := raw.(type) {
	case float64:
		if value >= 0 {
			return int(value)
		}
	case int:
		if value >= 0 {
			return value
		}
	case int64:
		if value >= 0 {
			return int(value)
		}
	}

	return models.DefaultPublicationNotifyCap
}

// publishHint nudges open dashboards and status pages to refetch.
func (s *Service) publishHint(ctx context.Context, orgUID string) {
	s.rt.PublishImmediate(ctx, orgUID, "", realtime.KindIncidents)
}

// emit records the publication-lifecycle event row. These are DISTINCT from
// the internal incident.* events: an operational incident opening and a
// customer-visible incident being published are different facts, and a webhook
// consumer must be able to subscribe to one without the other.
func (s *Service) emit(
	ctx context.Context, orgUID string, eventType models.EventType,
	pub *models.IncidentPublication, actorUID string,
) {
	s.emitWithChanges(ctx, orgUID, eventType, pub, actorUID, nil)
}

// emitWithChanges is emit for an event that changed component impacts: the
// webhooks carry the changes.
func (s *Service) emitWithChanges(
	ctx context.Context, orgUID string, eventType models.EventType,
	pub *models.IncidentPublication, actorUID string, changes []ComponentChangeResponse,
) {
	actorType := models.ActorTypeSystem
	if actorUID != "" {
		actorType = models.ActorTypeUser
	}

	event := models.NewEvent(orgUID, eventType, actorType)
	if actorUID != "" {
		event.ActorUID = &actorUID
	}

	event.Payload["publication_uid"] = pub.UID
	event.Payload["status_page_uid"] = pub.StatusPageUID
	event.Payload["public_state"] = string(pub.PublicState)
	event.Payload["public_title"] = pub.PublicTitle

	if pub.IncidentUID != nil {
		event.Payload["incident_uid"] = *pub.IncidentUID
	}

	if err := s.db.CreateEvent(ctx, event); err != nil {
		s.logger.WarnContext(ctx, "failed to record publication event",
			"publicationUid", pub.UID, "error", err)
	}

	s.dispatchWebhooks(ctx, orgUID, eventType, pub, changes)
}

// isUniqueViolation reports whether the error is a duplicate-key violation on
// either dialect. String matching, like the incidents package's sibling helper:
// the drivers wrap errors differently and the caller always recovers by
// re-reading.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}

	msg := err.Error()

	return strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "duplicate key value") ||
		strings.Contains(msg, "SQLSTATE 23505")
}

// --- Public projection ---

// PublicIncident is the customer-facing shape of a publication. Every field is
// either operator-authored or templated from the page's own public resource
// names; there is deliberately no field a probe diagnostic could occupy.
type PublicIncident struct {
	UID               string                `json:"uid"`
	Title             string                `json:"title"`
	TitleI18n         *models.LocalizedText `json:"titleI18n,omitempty"`
	Translations      models.Translations   `json:"translations,omitempty"`
	State             string                `json:"state"`
	Severity          *string               `json:"severity,omitempty"`
	StartedAt         time.Time             `json:"startedAt"`
	ResolvedAt        *time.Time            `json:"resolvedAt,omitempty"`
	AffectedResources []string              `json:"affectedResources,omitempty"`
	// Components are the affected components and their current impact level
	// (spec 2026-12-03-03), worst first.
	Components []PublicComponentImpact `json:"components,omitempty"`
	Updates    []PublicIncidentUpdate  `json:"updates,omitempty"`
}

// PublicIncidentUpdate is one narrative entry on the public page.
type PublicIncidentUpdate struct {
	UID          string                `json:"uid"`
	Kind         string                `json:"kind"`
	Title        string                `json:"title"`
	BodyMarkdown string                `json:"bodyMarkdown"`
	TitleI18n    *models.LocalizedText `json:"titleI18n,omitempty"`
	BodyI18n     *models.LocalizedText `json:"bodyI18n,omitempty"`
	Translations models.Translations   `json:"translations,omitempty"`
	PublishedAt  time.Time             `json:"publishedAt"`
	// ComponentChanges are the impact changes this update made.
	ComponentChanges []ComponentChangeResponse `json:"componentChanges,omitempty"`
}

// ListPublicIncidents returns the publications to render on a status page.
// activeOnly=true is the banner/active-section feed; false returns the history
// within the page's own history window.
func (s *Service) ListPublicIncidents(
	ctx context.Context, page *models.StatusPage, activeOnly bool,
) ([]PublicIncident, error) {
	filter := &models.ListIncidentPublicationsFilter{
		OrganizationUID: page.OrganizationUID,
		StatusPageUID:   page.UID,
		ActiveOnly:      activeOnly,
		Limit:           100,
	}

	pubs, err := s.db.ListIncidentPublications(ctx, filter)
	if err != nil {
		return nil, err
	}

	cutoff := time.Time{}
	if !activeOnly && page.HistoryDays > 0 {
		cutoff = s.clock.Now().AddDate(0, 0, -page.HistoryDays)
	}

	out := make([]PublicIncident, 0, len(pubs))

	for _, pub := range pubs {
		if !cutoff.IsZero() && pub.PublishedAt.Before(cutoff) {
			continue
		}

		impacts := s.loadImpacts(ctx, pub)

		entry := PublicIncident{
			UID:               pub.UID,
			Title:             pub.PublicTitle,
			TitleI18n:         pub.PublicTitleI18n,
			Translations:      pub.Translations,
			State:             string(pub.PublicState),
			Severity:          pub.Severity,
			StartedAt:         pub.PublishedAt,
			ResolvedAt:        pub.ResolvedAt,
			AffectedResources: mergeNames(s.affectedResourceNames(ctx, page.OrganizationUID, pub), impacts.names()),
			Components:        impacts.public(),
		}

		updates := s.loadUpdatesWith(ctx, page.OrganizationUID, pub, impacts)
		for idx := range updates {
			entry.Updates = append(entry.Updates, PublicIncidentUpdate{
				UID:          updates[idx].UID,
				Kind:         updates[idx].Kind,
				Title:        updates[idx].Title,
				BodyMarkdown: updates[idx].BodyMarkdown,
				TitleI18n:    updates[idx].TitleI18n,
				BodyI18n:     updates[idx].BodyI18n,
				Translations: updates[idx].Translations,
				PublishedAt:  updates[idx].PublishedAt,

				ComponentChanges: updates[idx].ComponentChanges,
			})
		}

		out = append(out, entry)
	}

	return out, nil
}

// affectedResourceNames resolves the PUBLIC names of the page resources a
// publication covers. It walks the page's own resources, so the result can only
// ever contain names the page already renders — a check whose resource has no
// public_name contributes its check NAME (never its slug, never its target
// host), exactly the same fallback the resource list itself uses.
func (s *Service) affectedResourceNames(
	ctx context.Context, orgUID string, pub *models.IncidentPublication,
) []string {
	if pub.IncidentUID == nil {
		return nil
	}

	incident, err := s.db.GetIncident(ctx, orgUID, *pub.IncidentUID)
	if err != nil || incident == nil {
		return nil
	}

	checkUIDs := []string{incident.CheckUID}

	// Historical group incidents carry their members in incident_member_checks.
	// Those rows are frozen (nothing writes them any more) but they still have
	// to render, so the legacy expansion stays exactly as it was.
	if incident.CheckGroupUID != nil {
		members, memErr := s.db.ListIncidentMemberChecks(ctx, incident.UID)
		if memErr == nil {
			for _, member := range members {
				checkUIDs = append(checkUIDs, member.CheckUID)
			}
		}
	}

	// The group comes from the CHECK now (spec 2026-08-24-14), and a
	// consolidated entry covers every member that failed while it was open —
	// that breadth is precisely what consolidating buys the reader, since the
	// internal "N/M checks down" phrasing is deliberately never published.
	groupUID := s.incidentGroupUID(ctx, incident)

	var siblings []*models.Incident
	if groupUID != nil {
		siblings = s.groupSiblingIncidents(ctx, incident, *groupUID, false)
	}

	// The same breadth for the aggregates of the entry's page (spec
	// 2026-12-06-03): their names come from their public name.
	siblings = appendNewIncidents(siblings, s.aggregateSiblingIncidents(ctx, incident, pub.StatusPageUID, false))

	for _, sibling := range siblings {
		if !siblingOverlapsPublication(sibling, pub) {
			continue
		}

		checkUIDs = append(checkUIDs, sibling.CheckUID)
	}

	seen := make(map[string]struct{}, len(checkUIDs))
	names := make([]string, 0, len(checkUIDs))

	for _, checkUID := range checkUIDs {
		if checkUID == "" {
			continue
		}

		for _, name := range s.resourceNamesOnPage(ctx, orgUID, pub.StatusPageUID, checkUID, groupUID) {
			if _, dup := seen[name]; dup {
				continue
			}

			seen[name] = struct{}{}
			names = append(names, name)
		}
	}

	return names
}

// siblingOverlapsPublication reports whether a sibling group incident was
// live at any point during the publication's life. A member that failed and
// recovered long before the entry was published was never part of this public
// outage, and listing it would tell readers something untrue.
func siblingOverlapsPublication(sibling *models.Incident, pub *models.IncidentPublication) bool {
	if sibling == nil {
		return false
	}

	// Still down: it is affected right now, whenever it started.
	if sibling.ResolvedAt == nil {
		return true
	}

	return sibling.ResolvedAt.After(pub.PublishedAt)
}

// resourceNamesOnPage returns the public display names under which a check
// appears on one page, through its own component, its group's or an
// aggregate's.
func (s *Service) resourceNamesOnPage(
	ctx context.Context, orgUID, pageUID, checkUID string, groupUID *string,
) []string {
	return s.namesOnPage(ctx, orgUID, pageUID, checkUID, groupUID, true)
}

// namesOnPage is resourceNamesOnPage, optionally leaving the aggregates out.
// An aggregate without a public name is never named: falling through to the
// check name would expose a member the component deliberately rolls up.
func (s *Service) namesOnPage(
	ctx context.Context, orgUID, pageUID, checkUID string, groupUID *string, withAggregates bool,
) []string {
	targets, err := s.db.ListStatusPageTargetsForCheck(ctx, checkUID, groupUID)
	if err != nil {
		return nil
	}

	var names []string

	for _, target := range targets {
		if target.PageUID != pageUID || (target.ViaAggregate && !withAggregates) {
			continue
		}

		if name := s.targetName(ctx, orgUID, target, checkUID, groupUID); name != "" {
			names = append(names, name)
		}
	}

	return names
}

// targetName is the public name of one target of the check: its public name,
// else the group's or the check's name. An aggregate has no fallback ("").
func (s *Service) targetName(
	ctx context.Context, orgUID string, target *db.StatusPageTarget, checkUID string, groupUID *string,
) string {
	switch {
	case target.ResourcePublicName != nil && *target.ResourcePublicName != "":
		return *target.ResourcePublicName
	case target.ViaAggregate:
		return ""
	case target.ViaGroup:
		if groupUID != nil {
			if group, gErr := s.db.GetCheckGroup(ctx, orgUID, *groupUID); gErr == nil && group != nil {
				return group.Name
			}
		}

		return ""
	}

	if check, cErr := s.db.GetCheck(ctx, orgUID, checkUID); cErr == nil && check != nil && check.Name != nil {
		return *check.Name
	}

	return ""
}

// affectedName returns the single best public name for an incident on a page,
// used to build a templated title. Falls back to the empty string when the page
// shows the check only through an unnamed group.
func (s *Service) affectedName(
	ctx context.Context, orgUID string, page *models.StatusPage, incident *models.Incident,
) string {
	names := s.resourceNamesOnPage(ctx, orgUID, page.UID, incident.CheckUID, s.incidentGroupUID(ctx, incident))
	if len(names) > 0 {
		return names[0]
	}

	return ""
}

// templatedTitle builds the public title from the page's public resource name
// — never from incident.Title, which is generated from the check slug and is
// internal vocabulary.
func (s *Service) templatedTitle(
	ctx context.Context, orgUID string, page *models.StatusPage, incident *models.Incident,
) renderedText {
	tpl := templatesFor(page.Language)

	name := s.affectedName(ctx, orgUID, page, incident)
	if name == "" {
		return tpl.render(keyGroupOpenedTitle, "")
	}

	return tpl.render(keyOpenedTitle, name)
}

// PublicIncidentsView is the public incident history plus the visibility of
// the page it belongs to.
//
// The visibility never reaches the wire. It is here because this payload
// quotes incident titles and update bodies verbatim — the same text that made
// the Atom feed a leak — so the handler has to know who may cache the response
// (spec 2026-08-22-06). Deciding that from the page rather than from whether
// this caller was let in is the whole point: an unlocked visitor is authorized,
// the CDN in front of them is not.
type PublicIncidentsView struct {
	Incidents  []PublicIncident
	Visibility string
	// RefreshIntervalSeconds is the page's refresh interval, which sets the
	// response's max-age (spec 2026-12-12-01).
	RefreshIntervalSeconds int
}

// ViewPublicIncidents is the PUBLIC projection entry point: it resolves the
// page by org+slug and applies the same visibility gate as every other public
// status-page endpoint, so a private or disabled page's incidents are as
// invisible as the page itself.
func (s *Service) ViewPublicIncidents(
	ctx context.Context, orgSlug, slug string, activeOnly bool,
) (PublicIncidentsView, error) {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return PublicIncidentsView{}, err
	}

	page, err := s.db.GetStatusPageBySlug(ctx, org.UID, slug)
	if err != nil || page == nil {
		return PublicIncidentsView{}, ErrStatusPageNotFound
	}

	// Identical gate to statuspages.ViewStatusPage — literally the same
	// function, so the two cannot drift: not enabled, or private, is
	// indistinguishable from not existing; a password page's incident history
	// is part of what the password buys; and a kiosk token (spec
	// 2026-08-29-08) covers both, because the TV board renders this history.
	switch statuspagekiosk.Decide(ctx, page) {
	case statuspagekiosk.DecisionNotFound:
		return PublicIncidentsView{}, ErrStatusPageNotFound
	case statuspagekiosk.DecisionLocked:
		return PublicIncidentsView{}, statuspagelock.ErrLocked
	case statuspagekiosk.DecisionAllow:
	}

	incidents, err := s.ListPublicIncidents(ctx, page, activeOnly)
	if err != nil {
		return PublicIncidentsView{}, err
	}

	return PublicIncidentsView{
		Incidents: incidents, Visibility: page.Visibility, RefreshIntervalSeconds: page.RefreshIntervalSeconds,
	}, nil
}

// AppendIncidentUpdate appends a narrative update to every unresolved
// publication of an incident (the Slack `update` path, spec 2026-11-29-04)
// and returns the names of the status pages it reached. A page that fails is
// logged and skipped: the others still get the update.
func (s *Service) AppendIncidentUpdate(
	ctx context.Context, incident *models.Incident, actorUID string, kind models.StatusUpdateKind, body string,
) ([]string, error) {
	pubs, err := s.db.ListIncidentPublications(ctx, &models.ListIncidentPublicationsFilter{
		OrganizationUID: incident.OrganizationUID,
		IncidentUID:     incident.UID,
		ActiveOnly:      true,
	})
	if err != nil {
		return nil, err
	}

	pages := make([]string, 0, len(pubs))

	for _, pub := range pubs {
		page, pageErr := s.db.GetStatusPage(ctx, incident.OrganizationUID, pub.StatusPageUID)
		if pageErr != nil || page == nil {
			s.logger.WarnContext(ctx, "incident update: status page not found",
				"statusPageUid", pub.StatusPageUID, "error", pageErr)

			continue
		}

		if _, appendErr := s.appendUpdate(ctx, incident.OrganizationUID, page, pub, actorUID, &AppendUpdateRequest{
			Kind:         string(kind),
			BodyMarkdown: body,
		}); appendErr != nil {
			s.logger.WarnContext(ctx, "incident update: append failed",
				"statusPageUid", page.UID, "publicationUid", pub.UID, "error", appendErr)

			continue
		}

		pages = append(pages, page.Name)
	}

	return pages, nil
}
