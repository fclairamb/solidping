package checks

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkversion"
	"github.com/fclairamb/solidping/server/internal/db/dbctx"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/teamaccess"
)

// Keeping linked checks in sync with their template (spec 2026-12-17-31). A
// linked check carries `solidping-template-linked: <org>/<slug>` and the
// TemplateHash of the template it was last updated from. The template page
// lists them, plans an update, and applies it: a three-way merge per check
// (template_merge.go) through the normal update path.

var (
	// ErrTemplateHasLinkedChecks refuses changing the type of a template
	// that has linked checks.
	ErrTemplateHasLinkedChecks = errors.New("the type of a template with linked checks cannot change")
	// ErrNotTemplateLinked refuses detaching a check that is not linked to a
	// template.
	ErrNotTemplateLinked = errors.New("the check is not linked to a template")
)

// The state of a linked check against its template.
const (
	TemplateLinkStateUpToDate = "upToDate"
	TemplateLinkStateBehind   = "behind"
	TemplateLinkStateOrphan   = "orphan"
)

// The action of a linked check in a propagation plan or result.
const (
	TemplateActionUpdate      = "update"
	TemplateActionNone        = "none"
	TemplateActionNeedsReview = "needsReview"
	TemplateActionSkipped     = "skipped"
	TemplateActionUpdated     = "updated"
	TemplateActionFailed      = "failed"
)

// The reasons of a skipped or needs-review entry.
const (
	TemplateReasonNoAccess     = "noAccess"
	TemplateReasonNotSelected  = "notSelected"
	TemplateReasonBaseNotFound = "baseNotFound"
)

// LinkedCheck is one linked check the caller can see.
type LinkedCheck struct {
	UID          string `json:"uid"`
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	Organization string `json:"organization"`
	State        string `json:"state"`
}

// LinkedChecksResponse is the answer of GET …/template/linked.
type LinkedChecksResponse struct {
	Template string        `json:"template"`
	Hash     string        `json:"hash"`
	Data     []LinkedCheck `json:"data"`
	// HiddenCount is how many linked checks sit in organizations the caller
	// is not a member of. Nothing else is said about them.
	HiddenCount int `json:"hiddenCount"`
}

// PropagateTemplateRequest is the body of POST …/template/propagate.
type PropagateTemplateRequest struct {
	// CheckUIDs restricts the update to these checks. Absent: every check
	// whose action is `update`. A `needsReview` check is updated only when
	// listed.
	CheckUIDs []string `json:"checkUids,omitempty"`
}

// TemplatePropagationEntry is the plan, or the outcome, of one linked check.
type TemplatePropagationEntry struct {
	UID          string             `json:"uid"`
	Slug         string             `json:"slug"`
	Name         string             `json:"name"`
	Organization string             `json:"organization"`
	State        string             `json:"state"`
	Action       string             `json:"action"`
	Reason       string             `json:"reason,omitempty"`
	Changes      []TemplateChange   `json:"changes"`
	Conflicts    []TemplateConflict `json:"conflicts"`
	Error        string             `json:"error,omitempty"`
}

// TemplatePropagationResult is the answer of POST …/template/propagate.
type TemplatePropagationResult struct {
	Template string                     `json:"template"`
	Hash     string                     `json:"hash"`
	DryRun   bool                       `json:"dryRun"`
	Checks   []TemplatePropagationEntry `json:"checks"`
	// HiddenCount is how many linked checks sit in organizations the caller
	// is not a member of: skipped, not named.
	HiddenCount int `json:"hiddenCount"`
	Updated     int `json:"updated"`
	Failed      int `json:"failed"`
}

// syncTemplate is a template resolved for the sync endpoints.
type syncTemplate struct {
	org      *models.Organization
	template *models.Check
	ref      string
	hash     string
}

// linkedTarget is one linked check with what the caller may do with it.
type linkedTarget struct {
	check    *models.Check
	org      *models.Organization
	labels   map[string]string
	scope    *teamaccess.Scope
	visible  bool
	editable bool
	state    string
	// discoveryAdmin: the caller may change the discovery settings of the
	// check, by their role in its organization (spec 2026-12-20-01).
	discoveryAdmin bool
}

// loadSyncTemplate resolves a template of the organization.
func (s *Service) loadSyncTemplate(ctx context.Context, orgSlug, identifier string) (*syncTemplate, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return nil, ErrOrganizationNotFound
	}

	template, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || template == nil {
		return nil, ErrCheckNotFound
	}

	if !isTemplateLabelsOf(ctx, s, template.UID) {
		return nil, fmt.Errorf("%w: the check is not a template", ErrTemplateNotFound)
	}

	hash, err := templateHashOf(template)
	if err != nil {
		return nil, err
	}

	return &syncTemplate{
		org: org, template: template, hash: hash,
		ref: org.Slug + "/" + derefOr(template.Slug, template.UID),
	}, nil
}

// orgAccess is what the caller may see and edit in one organization.
type orgAccess struct {
	org     *models.Organization
	scope   *teamaccess.Scope
	visible bool
	// discoveryAdmin: the caller may change discovery settings there.
	discoveryAdmin bool
}

// accessIn resolves the caller's access to another organization than the
// request's: a member sees it, and edits what their role and teams allow. An
// API token never reaches past its own organization.
func (s *Service) accessIn(ctx context.Context, orgUID string) (*orgAccess, error) {
	org, err := s.db.GetOrganization(ctx, orgUID)
	if err != nil {
		return nil, fmt.Errorf("load organization: %w", err)
	}

	access := &orgAccess{org: org, scope: teamaccess.None()}

	userUID, _ := callerChangeIdentity(ctx)
	if userUID == "" || audit.ActorFromContext(ctx).Type == models.ActorTypeAPIToken {
		return access, nil
	}

	member, err := s.db.GetMemberByUserAndOrg(ctx, userUID, orgUID)
	if err != nil || member == nil {
		return access, nil //nolint:nilerr // not a member: nothing visible
	}

	scope, err := teamaccess.Resolve(ctx, s.db, orgUID, userUID, member.Role)
	if err != nil {
		return nil, fmt.Errorf("resolve team access: %w", err)
	}

	access.visible, access.scope = true, scope
	access.discoveryAdmin = member.Role.AtLeast(models.MemberRoleAdmin)

	return access, nil
}

// linkedTargets lists the checks linked to the template, with the caller's
// access and their state.
func (s *Service) linkedTargets(ctx context.Context, tmpl *syncTemplate) ([]*linkedTarget, error) {
	checks, err := s.db.ListChecksWithLabel(ctx, models.TemplateLinkedLabelKey, tmpl.ref)
	if err != nil {
		return nil, err
	}

	uids := make([]string, 0, len(checks))
	for _, check := range checks {
		uids = append(uids, check.UID)
	}

	labels, err := s.db.GetLabelsForChecks(ctx, uids)
	if err != nil {
		return nil, fmt.Errorf("load linked check labels: %w", err)
	}

	accesses := map[string]*orgAccess{
		tmpl.org.UID: {
			org: tmpl.org, scope: teamaccess.FromContext(ctx), visible: true,
			discoveryAdmin: CanEditDiscovery(ctx),
		},
	}

	targets := make([]*linkedTarget, 0, len(checks))

	for _, check := range checks {
		access, known := accesses[check.OrganizationUID]
		if !known {
			access, err = s.accessIn(ctx, check.OrganizationUID)
			if err != nil {
				return nil, err
			}

			accesses[check.OrganizationUID] = access
		}

		labelMap := checkversion.LabelMap(labels[check.UID])

		state := TemplateLinkStateBehind
		if labelMap[models.TemplateHashLabelKey] == tmpl.hash {
			state = TemplateLinkStateUpToDate
		}

		targets = append(targets, &linkedTarget{
			check: check, org: access.org, labels: labelMap, scope: access.scope,
			visible:        access.visible,
			editable:       access.visible && access.scope.CanEditIn(check.CheckGroupUID),
			state:          state,
			discoveryAdmin: access.discoveryAdmin,
		})
	}

	return targets, nil
}

// ListTemplateLinkedChecks lists the checks linked to a template.
func (s *Service) ListTemplateLinkedChecks(
	ctx context.Context, orgSlug, identifier string,
) (*LinkedChecksResponse, error) {
	tmpl, err := s.loadSyncTemplate(ctx, orgSlug, identifier)
	if err != nil {
		return nil, err
	}

	targets, err := s.linkedTargets(ctx, tmpl)
	if err != nil {
		return nil, err
	}

	response := &LinkedChecksResponse{Template: tmpl.ref, Hash: tmpl.hash, Data: []LinkedCheck{}}

	for _, target := range targets {
		if !target.visible {
			response.HiddenCount++

			continue
		}

		response.Data = append(response.Data, LinkedCheck{
			UID: target.check.UID, Slug: derefOr(target.check.Slug, ""), Name: derefOr(target.check.Name, ""),
			Organization: target.org.Slug, State: target.state,
		})
	}

	return response, nil
}

// templateBases finds the base of a merge: the template as it was when a
// check was last updated from it, by TemplateHash, among its applied
// versions (newest first).
type templateBases struct {
	byHash map[string]*checkversion.Snapshot
}

func (s *Service) loadTemplateBases(ctx context.Context, templateUID string) (*templateBases, error) {
	versions, err := s.db.ListCheckVersions(ctx, templateUID, 0)
	if err != nil {
		return nil, fmt.Errorf("list template versions: %w", err)
	}

	bases := &templateBases{byHash: map[string]*checkversion.Snapshot{}}

	for _, version := range versions {
		snap, err := checkversion.FromJSONMap(version.Snapshot)

		hash := ""
		if err == nil {
			hash, err = checkversion.TemplateHash(snap)
		}

		if _, seen := bases.byHash[hash]; !seen && err == nil && version.Status == models.CheckVersionStatusApplied {
			bases.byHash[hash] = snap
		}
	}

	return bases, nil
}

// planned is the plan of one target: its entry and what to write.
type planned struct {
	target *linkedTarget
	entry  TemplatePropagationEntry
	config map[string]any
	period string
}

// planTarget plans the update of one visible linked check.
func planTarget(tmpl *syncTemplate, bases *templateBases, target *linkedTarget) *planned {
	check := target.check
	plan := &planned{target: target, entry: TemplatePropagationEntry{
		UID: check.UID, Slug: derefOr(check.Slug, ""), Name: derefOr(check.Name, ""),
		Organization: target.org.Slug, State: target.state,
		Changes: []TemplateChange{}, Conflicts: []TemplateConflict{},
	}}

	switch {
	case !target.editable:
		plan.entry.Action, plan.entry.Reason = TemplateActionSkipped, TemplateReasonNoAccess

		return plan
	case target.state == TemplateLinkStateUpToDate:
		plan.entry.Action = TemplateActionNone

		return plan
	}

	ours := checkversion.Build(check, nil)
	theirs := checkversion.Build(tmpl.template, nil)
	hidden := checkversion.HiddenConfigKeys(check.Type, check.ConfigPrivateKeys)
	oursConfig := withoutHidden(normalizedConfig(ours.Config), hidden)

	if base, found := bases.byHash[target.labels[models.TemplateHashLabelKey]]; found {
		merged := mergeTemplate(&templateMergeInput{
			Base: base.Config, Theirs: theirs.Config, Ours: ours.Config,
			BasePeriod: base.Period, TheirsPeriod: theirs.Period, OursPeriod: ours.Period,
			Hidden: hidden,
		})

		plan.config, plan.period = merged.Config, merged.Period
		plan.entry.Action = TemplateActionUpdate
		plan.entry.Conflicts = append(plan.entry.Conflicts, merged.Conflicts...)
	} else {
		plan.config, plan.period = forceTemplate(check.Type, theirs.Config, ours.Config, hidden), theirs.Period
		plan.entry.Action, plan.entry.Reason = TemplateActionNeedsReview, TemplateReasonBaseNotFound
	}

	plan.entry.Changes = append(plan.entry.Changes, diffTemplateConfig(templatePathConfig, oursConfig, plan.config)...)
	if plan.period != ours.Period {
		plan.entry.Changes = append(plan.entry.Changes, TemplateChange{
			Path: templatePathPeriod, From: ours.Period, To: plan.period,
		})
	}

	return plan
}

// PropagateTemplate plans, and unless dryRun applies, the update of the
// checks linked to a template.
func (s *Service) PropagateTemplate(
	ctx context.Context, orgSlug, identifier string, req *PropagateTemplateRequest, dryRun bool,
) (*TemplatePropagationResult, error) {
	tmpl, err := s.loadSyncTemplate(ctx, orgSlug, identifier)
	if err != nil {
		return nil, err
	}

	if !teamaccess.FromContext(ctx).CanEditIn(tmpl.template.CheckGroupUID) {
		return nil, teamaccess.ErrForbidden
	}

	targets, err := s.linkedTargets(ctx, tmpl)
	if err != nil {
		return nil, err
	}

	bases, err := s.loadTemplateBases(ctx, tmpl.template.UID)
	if err != nil {
		return nil, err
	}

	result := &TemplatePropagationResult{
		Template: tmpl.ref, Hash: tmpl.hash, DryRun: dryRun, Checks: []TemplatePropagationEntry{},
	}

	var selected map[string]bool
	if req != nil && req.CheckUIDs != nil {
		selected = make(map[string]bool, len(req.CheckUIDs))
		for _, uid := range req.CheckUIDs {
			selected[uid] = true
		}
	}

	plans, hidden := planTargets(tmpl, bases, targets)
	result.HiddenCount = hidden

	// Refused before any write: a propagation that would change the
	// discovery settings of a check the caller may not (spec 2026-12-20-01).
	if !dryRun {
		if gateErr := assertPropagationDiscovery(plans, selected); gateErr != nil {
			return nil, gateErr
		}
	}

	for _, plan := range plans {
		if !dryRun {
			s.applyPlanned(ctx, tmpl, plan, selected)
		}

		switch plan.entry.Action {
		case TemplateActionUpdated:
			result.Updated++
		case TemplateActionFailed:
			result.Failed++
		}

		result.Checks = append(result.Checks, plan.entry)
	}

	return result, nil
}

// planTargets plans the update of the linked checks the caller sees, and
// counts the others.
func planTargets(tmpl *syncTemplate, bases *templateBases, targets []*linkedTarget) ([]*planned, int) {
	plans := make([]*planned, 0, len(targets))
	hidden := 0

	for _, target := range targets {
		if !target.visible {
			hidden++

			continue
		}

		plans = append(plans, planTarget(tmpl, bases, target))
	}

	return plans, hidden
}

// plannedWrite reports whether applyPlanned writes the plan.
func plannedWrite(entry *TemplatePropagationEntry, selected map[string]bool) bool {
	switch entry.Action {
	case TemplateActionUpdate:
		return selected == nil || selected[entry.UID]
	case TemplateActionNeedsReview:
		return selected[entry.UID]
	default:
		return false
	}
}

// assertPropagationDiscovery refuses a propagation that would add, change or
// remove the discovery settings of a check whose organization does not give
// the caller the admin role. The update path runs the same gate on each
// write; this one answers before the first.
func assertPropagationDiscovery(plans []*planned, selected map[string]bool) error {
	for _, plan := range plans {
		if plan.target.discoveryAdmin || !plannedWrite(&plan.entry, selected) {
			continue
		}

		stored := plan.target.check.Config
		before, beforeErr := checkerdef.DiscoverySettingsFrom(stored)
		after, afterErr := checkerdef.DiscoverySettingsFrom(mergePatchConfig(stored, plan.config, nil))

		if beforeErr == nil && afterErr == nil && !after.Equal(before) {
			return ErrDiscoveryAdminOnly
		}
	}

	return nil
}

// applyPlanned writes one planned update when it is selected, and records
// the outcome on its entry.
func (s *Service) applyPlanned(ctx context.Context, tmpl *syncTemplate, plan *planned, selected map[string]bool) {
	entry := &plan.entry
	listed := selected[entry.UID]

	switch entry.Action {
	case TemplateActionUpdate:
		if selected != nil && !listed {
			entry.Action, entry.Reason = TemplateActionSkipped, TemplateReasonNotSelected

			return
		}
	case TemplateActionNeedsReview:
		if !listed {
			return
		}
	default:
		return
	}

	if err := s.writeFromTemplate(ctx, tmpl, plan); err != nil {
		entry.Action, entry.Error = TemplateActionFailed, err.Error()

		return
	}

	entry.Action, entry.State = TemplateActionUpdated, TemplateLinkStateUpToDate
}

// writeFromTemplate updates one linked check through the normal update path,
// with its hash label set to the template's current hash in the same write.
func (s *Service) writeFromTemplate(ctx context.Context, tmpl *syncTemplate, plan *planned) error {
	target := plan.target

	writeCtx := WithChangeOrigin(ctx, models.CheckVersionOriginApply)
	if source := dbctx.ChangeSourceFromContext(writeCtx); source != nil {
		source.Reason = "updated from template " + tmpl.ref
	}

	writeCtx = teamaccess.WithScope(withTemplateLabelWriter(writeCtx), target.scope)
	writeCtx = WithDiscoveryEditor(writeCtx, target.discoveryAdmin)

	labels := maps.Clone(target.labels)
	labels[models.TemplateHashLabelKey] = tmpl.hash

	config := plan.config
	update := &UpdateCheckRequest{Config: &config, Labels: &labels}

	if plan.period != checkversion.FormatPeriod(target.check.Period) {
		period := plan.period
		update.Period = &period
	}

	_, err := s.UpdateCheck(writeCtx, target.org.Slug, target.check.UID, update)

	return err
}

// DetachTemplateLink turns a linked check into a copy: its
// `solidping-template-linked` label becomes `solidping-template-source` with
// the same value. The hash label stays.
func (s *Service) DetachTemplateLink(ctx context.Context, orgSlug, identifier string) (CheckResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return CheckResponse{}, ErrOrganizationNotFound
	}

	check, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || check == nil {
		return CheckResponse{}, ErrCheckNotFound
	}

	labels, err := s.storedLabelMap(ctx, check.UID)
	if err != nil {
		return CheckResponse{}, err
	}

	ref := labels[models.TemplateLinkedLabelKey]
	if ref == "" {
		return CheckResponse{}, ErrNotTemplateLinked
	}

	delete(labels, models.TemplateLinkedLabelKey)
	labels[models.TemplateSourceLabelKey] = ref

	ctx = withCallerChangeSource(ctx)
	if source := dbctx.ChangeSourceFromContext(ctx); source != nil {
		source.Reason = "detached from template " + ref
	}

	return s.UpdateCheck(withTemplateLabelWriter(ctx), orgSlug, check.UID, &UpdateCheckRequest{Labels: &labels})
}

// attachTemplateLinkState fills the state of a linked check's template
// source.
func (s *Service) attachTemplateLinkState(ctx context.Context, response *CheckResponse) {
	if source := response.TemplateSource; source != nil && source.Kind == TemplateSourceKindLinked {
		source.State = s.templateLinkState(ctx, source.Ref, source.Hash)
	}
}

// templateLinkState is the state of a linked check against its template:
// orphan when the reference names no template any more.
func (s *Service) templateLinkState(ctx context.Context, ref, hash string) string {
	orgSlug, slug, err := parseTemplateRef(ref)
	if err != nil {
		return TemplateLinkStateOrphan
	}

	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return TemplateLinkStateOrphan
	}

	template, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, slug)
	if err != nil || template == nil || !isTemplateLabelsOf(ctx, s, template.UID) {
		return TemplateLinkStateOrphan
	}

	current, err := templateHashOf(template)
	if err != nil || current != hash {
		return TemplateLinkStateBehind
	}

	return TemplateLinkStateUpToDate
}

// assertTemplateTypeKept refuses an upsert that would change the type of a
// template with linked checks.
func (s *Service) assertTemplateTypeKept(
	ctx context.Context, org *models.Organization, existing *models.Check, newType string,
) error {
	if newType == "" || newType == existing.Type || !isTemplateLabelsOf(ctx, s, existing.UID) {
		return nil
	}

	linked, err := s.db.ListChecksWithLabel(ctx, models.TemplateLinkedLabelKey,
		org.Slug+"/"+derefOr(existing.Slug, existing.UID))
	if err != nil {
		return err
	}

	if len(linked) > 0 {
		return ErrTemplateHasLinkedChecks
	}

	return nil
}
