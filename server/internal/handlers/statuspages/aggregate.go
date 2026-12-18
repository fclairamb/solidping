package statuspages

// Aggregate resources (spec 2026-12-06-02, issue #1273).
//
// A resource can target a check, a check group, or an AGGREGATE: one public
// component rolled up from the checks its selector picks, by labels or by
// hand. It renders exactly like a group component (one name, one rolled-up
// status, one availability bar, no response time chart, members never listed
// publicly), but a check can feed any number of aggregates while staying in
// its single group.
//
// The selector is the source of truth; the reconciler (selector.go)
// materializes the members into status_page_resource_members, and every
// reader uses that table. Rendering a page never evaluates a selector.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

var (
	// ErrResourceSelectorInvalid is returned when a resource `selector` is not
	// valid JSON or carries a key ResourceSelector does not define. Strict for
	// the same reason as ErrSelectorInvalid: a typo must not become a rule
	// that silently matches nothing.
	ErrResourceSelectorInvalid = errors.New("selector is not a valid aggregate rule")
	// ErrResourceSelectorCheckNotFound is returned when a hand-picked check is
	// not a check of the organization.
	ErrResourceSelectorCheckNotFound = errors.New("selector checkUids contains an unknown check")
	// ErrAggregatePublicNameRequired is returned when an aggregate has no
	// public name: there is no check or group name to fall back on.
	ErrAggregatePublicNameRequired = errors.New("an aggregated component needs a public name")
)

// parseResourceSelector strictly decodes a raw resource `selector`. An absent
// key or an explicit null yields nil (no aggregate requested).
func parseResourceSelector(raw *json.RawMessage) (*models.ResourceSelector, error) {
	if raw == nil {
		return nil, nil //nolint:nilnil // absent means "no selector"
	}

	trimmed := strings.TrimSpace(string(*raw))
	if trimmed == "" || trimmed == jsonNull {
		return nil, nil //nolint:nilnil // absent and null both mean "no selector"
	}

	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.DisallowUnknownFields()

	var selector models.ResourceSelector
	if err := decoder.Decode(&selector); err != nil {
		return nil, ErrResourceSelectorInvalid
	}

	if err := selector.Validate(); err != nil {
		return nil, err
	}

	return &selector, nil
}

// aggregateValidationError reports whether err is a rejected resource
// selector, answered as VALIDATION_ERROR on the `selector` field.
func aggregateValidationError(err error) bool {
	return errors.Is(err, ErrResourceSelectorInvalid) ||
		errors.Is(err, ErrResourceSelectorCheckNotFound) ||
		errors.Is(err, models.ErrResourceSelectorEmpty) ||
		errors.Is(err, models.ErrResourceSelectorAmbiguous) ||
		errors.Is(err, models.ErrResourceSelectorTooManyChecks) ||
		errors.Is(err, models.ErrResourceSelectorDuplicateCheck) ||
		errors.Is(err, models.ErrSelectorLabelsEmpty) ||
		errors.Is(err, models.ErrSelectorTooManyLabels) ||
		errors.Is(err, models.ErrSelectorLabelKeyInvalid) ||
		errors.Is(err, models.ErrSelectorLabelValueInvalid)
}

// resourceTarget is a resolved resource target: exactly one field is set.
type resourceTarget struct {
	checkUID *string
	groupUID *string
	selector *models.ResourceSelector
}

// resolveTarget validates that exactly one of a check, a group or a selector
// was given, and canonicalizes it: identifiers (UID or slug) become UIDs.
func (s *Service) resolveTarget(
	ctx context.Context, orgUID, checkIdentifier, groupIdentifier string, selector *models.ResourceSelector,
) (resourceTarget, error) {
	if selector == nil {
		checkUID, groupUID, err := s.resolveResourceTarget(ctx, orgUID, checkIdentifier, groupIdentifier)

		return resourceTarget{checkUID: checkUID, groupUID: groupUID}, err
	}

	if checkIdentifier != "" || groupIdentifier != "" {
		return resourceTarget{}, ErrResourceTargetInvalid
	}

	canonical, err := s.canonicalResourceSelector(ctx, orgUID, selector)
	if err != nil {
		return resourceTarget{}, err
	}

	return resourceTarget{selector: canonical}, nil
}

// canonicalResourceSelector stores hand-picked checks as UIDs: each entry may
// be a UID or a slug, and must be a check of the organization (internal
// checks included, as for a single check resource). Two entries naming the
// same check are a duplicate.
func (s *Service) canonicalResourceSelector(
	ctx context.Context, orgUID string, selector *models.ResourceSelector,
) (*models.ResourceSelector, error) {
	if selector.Labels != nil {
		return selector, nil
	}

	uids := make([]string, 0, len(selector.CheckUIDs))

	for _, identifier := range selector.CheckUIDs {
		check, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, identifier)
		if err != nil || check == nil || db.IsTemplateCheck(ctx, s.db, check.UID) {
			return nil, fmt.Errorf("%w: %s", ErrResourceSelectorCheckNotFound, identifier)
		}

		uids = append(uids, check.UID)
	}

	canonical := &models.ResourceSelector{CheckUIDs: uids}
	if err := canonical.Validate(); err != nil {
		return nil, err
	}

	return canonical, nil
}

// requireAggregatePublicName refuses an aggregate without a public name.
func requireAggregatePublicName(name *string) error {
	if name == nil || strings.TrimSpace(*name) == "" {
		return ErrAggregatePublicNameRequired
	}

	return nil
}

// convertResourceToAdminResponse is convertResourceToResponse plus the
// aggregate's selector. Only reachable from authenticated org-scoped
// endpoints: a selector spells out the organization's label taxonomy.
func convertResourceToAdminResponse(resource *models.StatusPageResource) StatusPageResourceResponse {
	response := convertResourceToResponse(resource)
	response.Selector = resource.Selector

	return response
}

// enrichAggregateAdmin fills the admin-only member diagnostics of every
// aggregate among the responses: the member count, the match total, the
// truncation flag and the hand-picked checks that no longer exist.
// Best-effort: a failed lookup leaves the fields empty rather than failing
// the dashboard.
func (s *Service) enrichAggregateAdmin(ctx context.Context, orgUID string, responses []StatusPageResourceResponse) {
	var uids []string

	for i := range responses {
		if responses[i].Selector != nil {
			uids = append(uids, responses[i].UID)
		}
	}

	if len(uids) == 0 {
		return
	}

	members, err := s.db.ListStatusPageResourceMembers(ctx, uids, false)
	if err != nil {
		logLoadFailure(ctx, slog.LevelError, "Failed to list aggregate members", err, "orgUid", orgUID)

		return
	}

	for i := range responses {
		response := &responses[i]
		if response.Selector == nil {
			continue
		}

		count := len(members[response.UID])
		response.MemberCount = &count

		match, matchErr := s.aggregateMatches(ctx, orgUID, response.Selector)
		if matchErr != nil {
			logLoadFailure(ctx, slog.LevelError, "Failed to count aggregate matches",
				matchErr, "orgUid", orgUID, "resourceUid", response.UID)

			continue
		}

		response.SelectorMatchTotal = match.total
		response.SelectorTruncated = match.total > models.ResourceSelectorMaxChecks
		response.SelectorMissingCheckUIDs = match.missing
	}
}

// loadAggregateMembers attaches to every aggregate response its enabled,
// non-deleted members, read from the members table in one query. A failed
// read leaves the aggregates empty ("no data") rather than failing the page.
func (s *Service) loadAggregateMembers(ctx context.Context, sections []StatusPageSectionResponse) {
	var uids []string

	for i := range sections {
		for j := range sections[i].Resources {
			if sections[i].Resources[j].aggregate {
				uids = append(uids, sections[i].Resources[j].UID)
			}
		}
	}

	if len(uids) == 0 {
		return
	}

	members, err := s.db.ListStatusPageResourceMembers(ctx, uids, true)
	if err != nil {
		logLoadFailure(ctx, slog.LevelError, "Failed to list aggregate members for status page", err)

		return
	}

	for i := range sections {
		for j := range sections[i].Resources {
			resource := &sections[i].Resources[j]
			if resource.aggregate {
				resource.aggregateMembers = members[resource.UID]
			}
		}
	}
}

// getAggregateInfo builds the live block of an AGGREGATE resource, with the
// group rules: its public name, the status rolled up from its enabled members
// by models.RollupGroupStatus, and maintenance when any window covering an
// enabled member is active. No type, member name or count.
func (s *Service) getAggregateInfo(
	ctx context.Context, resource *StatusPageResourceResponse, counts map[string]map[models.CheckStatus]int,
) (*ResourceCheckInfo, models.CheckStatus) {
	name := ""
	if resource.PublicName != nil {
		name = *resource.PublicName
	}

	rolled := models.RollupGroupStatus(counts[resource.UID])

	return &ResourceCheckInfo{
		Name:          &name,
		Type:          "",
		Status:        publicCheckStatus(rolled),
		InMaintenance: s.anyMemberInMaintenance(ctx, resource.aggregateMembers),
	}, rolled
}

// anyMemberInMaintenance reports whether a window targeting one of the checks
// (or its group) is active right now.
func (s *Service) anyMemberInMaintenance(ctx context.Context, checkUIDs []string) bool {
	for _, checkUID := range checkUIDs {
		windows, err := s.db.ListMaintenanceWindowsForCheck(ctx, checkUID)
		if err != nil {
			logLoadFailure(ctx, slog.LevelError, "Failed to load maintenance windows for aggregate member",
				err, "checkUid", checkUID)

			continue
		}

		if anyWindowActive(windows) {
			return true
		}
	}

	return false
}

// aggregateStatusCounts loads the member status counts of the given
// aggregates in one query; nil (rendered as unknown) when it fails.
func (s *Service) aggregateStatusCounts(
	ctx context.Context, orgUID string, resourceUIDs []string,
) map[string]map[models.CheckStatus]int {
	if len(resourceUIDs) == 0 {
		return nil
	}

	counts, err := s.db.GetStatusPageResourceMemberStatusCounts(ctx, orgUID, resourceUIDs)
	if err != nil {
		logLoadFailure(ctx, slog.LevelError, "Failed to load aggregate status counts for status page",
			err, "orgUID", orgUID)

		return nil
	}

	return counts
}
