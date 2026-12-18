package checks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/secretref"
)

// applyCountCreated names the config.applied payload's created counter. A
// constant because "created" also appears as a sort key and a status string
// elsewhere in this package.
const applyCountCreated = "created"

// ManagedLabelKey is the reserved label that marks a check as owned by a
// config-as-code manifest. Its value is the manifest name (defaults to the
// org slug). Reconcile (delete-by-absence) only ever touches checks carrying
// this label with the matching value — hand-created checks are never adopted
// or deleted.
//
// It was `solidping.io/managed` until spec 2026-09-10-01. That spelling
// carries a dot and a slash, which the Postgres `labels_key_check` CHECK has
// refused since day one — so /apply and every importer that stamps it were
// broken on Postgres and only ever appeared to work against the laxer SQLite
// backend the test suites use. The key now obeys the one canonical rule
// (models.LabelKeyPattern); SQLite rows carrying the old spelling are renamed
// by migration 021.
const ManagedLabelKey = "solidping-managed"

// LegacyManagedLabelKey is the pre-2026-09-10 spelling of ManagedLabelKey,
// kept only so the SQLite migration and its test can name the same string the
// application used to write.
const LegacyManagedLabelKey = "solidping.io/managed"

// DefaultDeletionCap is the maximum number of managed checks a single apply
// will delete-by-absence without an explicit force opt-in. A bad manifest
// can't silently wipe a fleet.
const DefaultDeletionCap = 10

// Apply plan actions.
const (
	ApplyActionCreate = "create"
	ApplyActionUpdate = "update"
	// ApplyActionUnchanged is the action spec 2026-09-11-04 adds: the slug is
	// managed, present in both, and the normalized effective state already
	// matches — writing it would change nothing.
	ApplyActionUnchanged = ActionUnchanged
	ApplyActionRename    = "rename"
	ApplyActionDelete    = "delete"
	ApplyActionUnmanaged = "unmanaged"
)

var (
	// ErrDeletionCapExceeded is returned when an apply with prune would delete
	// more managed checks than the configured cap allows (without force).
	ErrDeletionCapExceeded = errors.New("deletion cap exceeded")
	// ErrUnresolvedSecretRef is returned when a ${env:…}/${param:…} reference
	// cannot be resolved. It is secretref.ErrUnresolved under its historical
	// name, kept so the handler's 400 mapping and every errors.Is in the test
	// suite keep naming the thing they already named.
	ErrUnresolvedSecretRef = secretref.ErrUnresolved
)

// secretRefPattern is the reference grammar, which now lives in
// internal/secretref so the write path, the dispatch path and the executing
// process cannot drift apart on what a reference looks like.
//
//nolint:gochecknoglobals // alias onto the one compiled pattern
var secretRefPattern = secretref.Pattern

// ApplyOptions controls a single apply run.
type ApplyOptions struct {
	// DryRun computes the plan and mutates nothing.
	DryRun bool
	// Prune enables delete-by-absence for managed checks absent from the file.
	Prune bool
	// Force lifts the deletion cap for this run.
	Force bool
	// DeletionCap is the max number of deletes allowed without Force. Zero
	// falls back to DefaultDeletionCap.
	DeletionCap int
}

// ApplyPlanEntry is one reconcile decision for a single slug.
type ApplyPlanEntry struct {
	// Kind is the resource kind of the entry (KindCheck, KindChannel, ...).
	Kind         string `json:"kind"`
	Slug         string `json:"slug"`
	PreviousSlug string `json:"previousSlug,omitempty"`
	Action       string `json:"action"`
	Reason       string `json:"reason,omitempty"`
	// Changes is the field-level diff behind an `update`, with secret-bearing
	// and reference-derived values masked. Absent for every other action.
	Changes []CheckFieldChange `json:"changes,omitempty"`
}

// ApplyResult is the extended import result returned by apply. It reports the
// full plan plus the create/update/delete/unmanaged counts and any warnings.
type ApplyResult struct {
	Manifest string `json:"manifest"`
	DryRun   bool   `json:"dryRun"`
	Pruned   bool   `json:"pruned"`
	Created  int    `json:"created"`
	Updated  int    `json:"updated"`
	// Unchanged counts the managed checks the manifest already describes
	// exactly. `created=0 updated=0 deleted=0` with a non-zero Unchanged is
	// the machine-readable "the file matches the instance".
	Unchanged int              `json:"unchanged"`
	Deleted   int              `json:"deleted"`
	Unmanaged int              `json:"unmanaged"`
	Plan      []ApplyPlanEntry `json:"plan"`
	Warnings  []string         `json:"warnings"`
	Errors    []ImportError    `json:"errors"`
}

// manifestName resolves the managed-label value for a document. The document's
// Organization field names the manifest; it falls back to the org slug so a
// plain export round-trips into a single managed scope.
func manifestName(doc *ExportDocument, orgSlug string) string {
	if doc.Organization != "" {
		return doc.Organization
	}

	return orgSlug
}

// ManifestName is the exported form of manifestName, for the multi-kind apply
// orchestrator, which must stamp the same owner on every kind.
func ManifestName(doc *ExportDocument, orgSlug string) string {
	return manifestName(doc, orgSlug)
}

// EnvRefAllow returns the operator allowlist of `${env:NAME}` names the
// service was wired with (nil denies every reference).
func (s *Service) EnvRefAllow() secretref.EnvAllowFunc {
	return s.envRefAllow
}

// computeApplyPlan diffs the manifest against the managed scope and returns the
// ordered plan. Pure with respect to the DB: it only reads. Matching is on
// slug within the managed-label scope; an explicit previousSlug (or uid) on a
// file check reconciles a rename in place.
func (s *Service) computeApplyPlan(
	ctx context.Context, org *models.Organization, snapshot *orgCheckSnapshot,
	doc *ExportDocument, manifest string,
) []ApplyPlanEntry {
	// managedSlugs: slug -> true for checks carrying our managed label.
	managedSlugs := make(map[string]bool)
	existingSlugs := make(map[string]bool, len(snapshot.rows))
	for slug, row := range snapshot.rows {
		existingSlugs[slug] = true
		for _, lbl := range snapshot.labels[row.UID] {
			if lbl.Key == ManagedLabelKey && lbl.Value == manifest {
				managedSlugs[slug] = true
			}
		}
	}

	plan := make([]ApplyPlanEntry, 0, len(doc.Checks))
	fileSlugs := make(map[string]bool, len(doc.Checks))
	templateNotes := map[int]string{}

	for i := range doc.Checks {
		entry := &doc.Checks[i]
		fileSlugs[entry.Slug] = true

		// Reserved template labels are never written by an apply: the entry
		// keeps the stored ones and drops the others, before the diff, and
		// its plan entry says so (spec 2026-12-17-30).
		// Every entry adds exactly one plan entry, at index len(plan).
		if note := s.reconcileImportTemplateLabels(ctx, org.UID, entry); note != "" {
			templateNotes[len(plan)] = note
		}

		// Rename: previousSlug present and refers to an existing managed check.
		prev := entry.PreviousSlug
		if prev != "" && prev != entry.Slug && existingSlugs[prev] {
			plan = append(plan, ApplyPlanEntry{
				Slug:         entry.Slug,
				PreviousSlug: prev,
				Action:       ApplyActionRename,
				Reason:       "previousSlug " + prev + " present in org",
			})
			// The previous slug is being consumed by the rename; mark it so the
			// delete-by-absence pass below doesn't also flag it.
			fileSlugs[prev] = true

			continue
		}

		// Resolved uid-or-slug, exactly as the upsert resolves it. The apply
		// itself goes through importChecks → resolveImportAction, so deciding
		// create-vs-update differently here would put a SECOND decision point
		// next to the one spec 2026-09-11-04 reduced them to — and it would
		// disagree: an entry naming a UID would dry-run as `create` and then
		// apply as `update`.
		_, existingRow := snapshot.lookup(entry.Slug)
		if existingRow == nil {
			plan = append(plan, ApplyPlanEntry{Slug: entry.Slug, Action: ApplyActionCreate})

			continue
		}

		// Ownership and delete-by-absence are keyed on the row's own SLUG,
		// which is not the identifier when the document named a UID. Marking
		// it present is what stops prune from deleting a managed check the
		// manifest does describe, under a name the file spells differently.
		owned := snapshot.ownedSlug(entry.Slug)
		fileSlugs[owned] = true

		if managedSlugs[owned] {
			// The heart of the round trip: a managed slug whose normalized
			// effective state already matches the manifest is `unchanged`, not
			// `update`. Computed against the snapshot the exporter itself
			// produces, so re-applying a fresh export is provably a no-op.
			action, changes := s.planApplyUpdate(ctx, org, snapshot, entry)
			plan = append(plan, ApplyPlanEntry{Slug: entry.Slug, Action: action, Changes: changes})

			continue
		}

		// Slug exists but is NOT managed by this manifest: report, never
		// auto-adopt. The apply will (re)stamp the managed label so a future
		// apply treats it as owned, but it is surfaced here for visibility.
		//
		// It is diffed all the same. `unmanaged` answers "who owns this?",
		// not "does it match?", and conflating the two made `sp checks diff`
		// print "No drift" for a first-time organization where EVERY check is
		// unmanaged and the file disagreed with all of them — the exact false
		// all-clear this spec exists to remove.
		_, changes := s.planApplyUpdate(ctx, org, snapshot, entry)
		plan = append(plan, ApplyPlanEntry{
			Slug:    entry.Slug,
			Action:  ApplyActionUnmanaged,
			Reason:  "slug exists without the managed label for this manifest",
			Changes: changes,
		})
	}

	for index, note := range templateNotes {
		plan[index].Reason = joinPlanReason(plan[index].Reason, note)
	}

	return appendAbsentDeletes(plan, managedSlugs, fileSlugs)
}

// appendAbsentDeletes adds the delete-by-absence entries: managed checks no
// longer present in the file.
func appendAbsentDeletes(plan []ApplyPlanEntry, managedSlugs, fileSlugs map[string]bool) []ApplyPlanEntry {
	absent := make([]string, 0)
	for slug := range managedSlugs {
		if !fileSlugs[slug] {
			absent = append(absent, slug)
		}
	}
	sort.Strings(absent)
	for _, slug := range absent {
		plan = append(plan, ApplyPlanEntry{
			Slug:   slug,
			Action: ApplyActionDelete,
			Reason: "managed check absent from manifest",
		})
	}

	return plan
}

// joinPlanReason appends note to a plan entry's reason.
func joinPlanReason(reason, note string) string {
	if reason == "" {
		return note
	}

	return reason + "; " + note
}

// planApplyUpdate decides update-vs-unchanged for one managed slug. Apply
// stamps the managed label AFTER this runs, so that label is excluded from the
// comparison — otherwise every managed check would report a label change that
// the very same apply immediately makes true.
func (s *Service) planApplyUpdate(
	ctx context.Context, org *models.Organization, snapshot *orgCheckSnapshot, entry *ExportCheck,
) (string, []CheckFieldChange) {
	current, existing := snapshot.lookup(entry.Slug)
	if current == nil || existing == nil {
		return ApplyActionUpdate, nil
	}

	changes := s.diffCheck(ctx, org, existing, current, entry, diffOptions{IgnoreManagedLabel: true})
	if len(changes) == 0 {
		return ApplyActionUnchanged, nil
	}

	return ApplyActionUpdate, changes
}

// validateSecretRefs walks every check's config and proves that every
// ${env:…}/${param:…} reference it carries RESOLVES — without storing what it
// resolved. It is the shared write-path gate: /import, /apply and a dry run of
// either all call it, so a document that one endpoint accepts is a document the
// other accepts, and a missing reference fails before any mutation.
//
// It deliberately does not mutate the document (spec 2026-09-11-03). Until that
// spec this function did `cfg[key] = resolved`, which put the resolved
// plaintext into whatever key held the reference — and only SecretFields() are
// split out into config_private, so a password resolved into an HTTP check's
// `body` was stored in the public `config` column and handed back by
// GET /checks/:uid and /checks/export. The reference is now what is stored; the
// value is materialized at execution (see secretref.APIResolver /
// secretref.ExecutionResolver).
func (s *Service) validateSecretRefs(
	ctx context.Context, orgUID string, doc *ExportDocument,
) ([]string, error) {
	findings, sawEnvRef := s.secretRefFindings(ctx, orgUID, doc)

	// The write path's contract is a single 400, so it reports the first
	// finding — but it reads the SAME list the document-validate endpoint
	// turns into one issue per check, so the two can never disagree about
	// which references resolve.
	if len(findings) > 0 {
		return nil, fmt.Errorf("check %q: %w", findings[0].where, findings[0].err)
	}

	if !sawEnvRef {
		return nil, nil
	}

	// ${env:} is the self-hosted form: it resolves against the environment of
	// whichever process ends up executing the check, which means an operator
	// deploy to change it and, for a check running on a deported agent, THAT
	// agent's environment rather than the API's. Both are features; neither is
	// obvious from the manifest, so say so once per document.
	return []string{
		"${env:…} resolves on the process that executes the check (a deported agent uses its own " +
			"environment, and changing the value needs a restart) — use ${param:…} for an " +
			"organization-managed value you can rotate over the API",
	}, nil
}

// secretRefFinding is one check whose config carries a reference that does not
// resolve, plus whether any ${env:} reference was seen at all (which is a
// warning, not a failure).
type secretRefFinding struct {
	where string
	err   error
}

// secretRefFindings walks every check's config and reports EVERY unresolvable
// reference, in document order. The single source of truth for both callers:
// validateSecretRefs (the write path, first error only) and secretRefIssues
// (the document-validate endpoint, all of them).
func (s *Service) secretRefFindings(
	ctx context.Context, orgUID string, doc *ExportDocument,
) ([]secretRefFinding, bool) {
	resolve := secretref.DocumentResolver(s.db, orgUID, s.envRefAllow)

	var (
		findings  []secretRefFinding
		sawEnvRef bool
	)

	for idx := range doc.Checks {
		cfg := doc.Checks[idx].Config

		secretref.VisitStrings(cfg, func(_ string, value string) {
			for _, match := range secretref.Pattern.FindAllStringSubmatch(value, -1) {
				if match[1] == secretref.SchemeEnv {
					sawEnvRef = true
				}
			}
		})

		// The SAME traversal execution uses, so the two cannot disagree about
		// what counts as a reference. Validating only top-level strings — which
		// this did until the spec-03 audit — let a nested one through: a gRPC
		// check's `metadata` is a map, so `metadata.authorization =
		// "${param:missing}"` passed both dry runs and then failed at execution,
		// which is exactly what dry run exists to prevent. The resolved copy is
		// thrown away: validation proves resolvability, it never stores.
		if _, _, err := secretref.ResolveConfig(ctx, cfg, resolve); err != nil {
			findings = append(findings, secretRefFinding{where: doc.Checks[idx].Slug, err: err})
		}
	}

	return findings, sawEnvRef
}

// ApplyChecks reconciles the manifest against the managed scope. With DryRun it
// computes the plan and mutates nothing. Otherwise it creates/updates via the
// existing upsert path (stamping the managed label on every owned check) and,
// when Prune is set, deletes managed checks absent from the file — gated by the
// deletion cap unless Force.
//
//nolint:cyclop,funlen // orchestrates plan → resolve → mutate → prune
func (s *Service) ApplyChecks(
	ctx context.Context, orgSlug string, doc *ExportDocument, opts ApplyOptions,
) (*ApplyResult, error) {
	// Config-as-code: versions written by an apply say so (spec 2026-10-03-06).
	ctx = WithChangeOrigin(ctx, models.CheckVersionOriginApply)

	if !isSupportedExportVersion(doc.Version) {
		return nil, ErrUnsupportedExportVersion
	}

	if len(doc.Checks) == 0 {
		return nil, ErrEmptyChecksArray
	}

	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	manifest := manifestName(doc, orgSlug)

	result := &ApplyResult{
		Manifest: manifest,
		DryRun:   opts.DryRun,
		Pruned:   opts.Prune,
		Errors:   []ImportError{},
		Warnings: []string{},
		Plan:     []ApplyPlanEntry{},
	}

	// Prove every secret reference resolves first, so a missing one fails
	// before any mutation. The reference itself is what gets stored.
	warnings, err := s.validateSecretRefs(ctx, org.UID, doc)
	if err != nil {
		return nil, err
	}
	result.Warnings = append(result.Warnings, warnings...)

	snapshot, err := s.loadOrgCheckSnapshot(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	plan := s.computeApplyPlan(ctx, org, snapshot, doc, manifest)
	for i := range plan {
		plan[i].Kind = KindCheck
	}
	result.Plan = plan

	changedSlugs := map[string][]string{}
	for i := range plan {
		collectUnappliable(changedSlugs, plan[i].Slug, plan[i].Changes)
	}
	result.Warnings = append(result.Warnings, unappliableWarnings(changedSlugs)...)

	for i := range plan {
		switch plan[i].Action {
		case ApplyActionCreate, ApplyActionRename:
			result.Created++
		case ApplyActionUpdate:
			result.Updated++
		case ApplyActionUnchanged:
			result.Unchanged++
		case ApplyActionUnmanaged:
			result.Unmanaged++
		case ApplyActionDelete:
			// counted in the prune section below
		}
	}

	// Deletion cap guard (applies even on dry-run so the operator sees the
	// refusal before they commit to the apply).
	deletes := s.pruneTargets(plan, opts)
	capLimit := opts.DeletionCap
	if capLimit <= 0 {
		capLimit = DefaultDeletionCap
	}
	if opts.Prune && !opts.Force && len(deletes) > capLimit {
		return nil, fmt.Errorf("%w: %d deletes requested, cap is %d (use force to override)",
			ErrDeletionCapExceeded, len(deletes), capLimit)
	}

	if opts.DryRun {
		// The dry run validates sealedSecrets like the write API, recipients
		// included (spec 2026-11-10-03 §4), and stores nothing.
		result.Errors = append(result.Errors, s.sealedSecretsErrors(ctx, org, snapshot, doc)...)

		// On dry-run, report what would be deleted so the count is meaningful.
		if opts.Prune {
			result.Deleted = len(deletes)
		}

		return result, nil
	}

	// Stamp the managed label on every owned check so future applies recognize
	// the scope. Done by injecting the label into each check's Labels map before
	// the upsert path persists it.
	s.stampManagedLabels(doc, manifest)

	// Create/update via the existing import path (handles groups, config,
	// labels, and dependsOn in two passes).
	importResult, err := s.importChecks(ctx, orgSlug, doc, false, diffOptions{IgnoreManagedLabel: true})
	if err != nil {
		return nil, err
	}
	result.Created = importResult.Created
	result.Updated = importResult.Updated
	result.Unchanged = importResult.Unchanged
	result.Errors = append(result.Errors, importResult.Errors...)

	// Prune managed, absent checks.
	if opts.Prune {
		for _, slug := range deletes {
			if delErr := s.DeleteCheck(ctx, orgSlug, slug); delErr != nil {
				result.Errors = append(result.Errors, ImportError{
					Index: -1, Slug: slug, Error: "prune delete: " + delErr.Error(),
				})

				continue
			}

			result.Deleted++
		}
	}

	// One config.applied event per apply, carrying the SUMMARY COUNTS and the
	// manifest name — never the manifest body. A config-as-code document is
	// exactly where secret references and check credentials live, so storing
	// it would defeat the whole redaction rule; the counts are what an auditor
	// asks about ("what changed in the 09:14 apply?") and the per-check
	// check.created/updated/deleted events already carry the detail.
	audit.Record(ctx, s.db, org.UID, models.EventTypeConfigApplied,
		audit.Target{Type: "manifest", Name: manifest},
		models.JSONMap{
			"manifest":        manifest,
			applyCountCreated: result.Created,
			"updated":         result.Updated,
			"unchanged":       result.Unchanged,
			"deleted":         result.Deleted,
			"unmanaged":       result.Unmanaged,
			"pruned":          opts.Prune,
			"forced":          opts.Force,
			"errors":          len(result.Errors),
		})

	return result, nil
}

// pruneTargets returns the slugs the plan marks for delete-by-absence. Empty
// when prune is off.
func (s *Service) pruneTargets(plan []ApplyPlanEntry, opts ApplyOptions) []string {
	if !opts.Prune {
		return nil
	}

	targets := make([]string, 0)
	for i := range plan {
		if plan[i].Action == ApplyActionDelete {
			targets = append(targets, plan[i].Slug)
		}
	}

	return targets
}

// stampManagedLabels injects the reserved managed label into every check's
// Labels map so the upsert path persists it. Rename entries also clear stale
// managed ownership of the previous slug by leaving it for the prune pass — but
// since a rename consumes previousSlug, no prune happens for it.
func (s *Service) stampManagedLabels(doc *ExportDocument, manifest string) {
	for i := range doc.Checks {
		if doc.Checks[i].Labels == nil {
			doc.Checks[i].Labels = make(map[string]string, 1)
		}
		doc.Checks[i].Labels[ManagedLabelKey] = manifest
	}
}

// ParseManifest unmarshals a manifest body that may be JSON or YAML into an
// ExportDocument. YAML is converted to JSON first so the struct's json tags are
// honored uniformly.
func ParseManifest(body []byte, contentType string) (*ExportDocument, error) {
	trimmed := strings.TrimLeft(string(body), " \t\r\n")

	isJSON := strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") ||
		strings.Contains(contentType, "json")

	var doc ExportDocument
	if isJSON {
		if err := json.Unmarshal(body, &doc); err != nil {
			return nil, fmt.Errorf("parse json manifest: %w", err)
		}

		return &doc, nil
	}

	jsonBytes, err := yamlToJSON(body)
	if err != nil {
		return nil, fmt.Errorf("parse yaml manifest: %w", err)
	}

	if err := json.Unmarshal(jsonBytes, &doc); err != nil {
		return nil, fmt.Errorf("parse yaml manifest: %w", err)
	}

	return &doc, nil
}

// yamlToJSON converts a YAML document into equivalent JSON bytes so a struct's
// json tags drive the unmarshal. yaml.v3 decodes mappings into
// map[string]interface{}, which json.Marshal handles directly.
func yamlToJSON(body []byte) ([]byte, error) {
	var raw any
	if err := yaml.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("decode yaml: %w", err)
	}

	jsonBytes, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("re-encode as json: %w", err)
	}

	return jsonBytes, nil
}

// sealedSecretsErrors validates every document entry carrying sealedSecrets
// against the regions it would have: its own, or the stored check's when the
// entry names none.
func (s *Service) sealedSecretsErrors(
	ctx context.Context, org *models.Organization, snapshot *orgCheckSnapshot, doc *ExportDocument,
) []ImportError {
	var out []ImportError

	for i := range doc.Checks {
		entry := &doc.Checks[i]
		_, existing := snapshot.lookup(entry.Slug)

		// A browser-sealed check whose target changes needs new secrets
		// (spec 2026-11-11-01).
		if err := s.plannedSealedTargetError(ctx, existing, entry.Config, entry.SealedSecrets); err != nil {
			out = append(out, *importErrorFor(i, entry.Slug, err))

			continue
		}

		if entry.SealedSecrets == nil {
			continue
		}

		regionList := entry.Regions
		if len(regionList) == 0 && existing != nil {
			regionList = existing.Regions
		}

		if _, err := s.validateClientSealing(
			ctx, org.UID, entry.Type, regionList, entry.Config, entry.SealedSecrets,
		); err != nil {
			out = append(out, *importErrorFor(i, entry.Slug, err))
		}
	}

	return out
}
