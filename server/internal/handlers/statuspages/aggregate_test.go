package statuspages

// Tests for aggregated status page components (spec 2026-12-06-02, issue
// #1273): one component rolled up from the checks a selector picks, by labels
// or by hand, rendered like a group component.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// resourceSelectorRaw marshals a resource selector into a request field.
func resourceSelectorRaw(t *testing.T, selector any) *json.RawMessage {
	t.Helper()

	raw := selectorRaw(t, selector)

	return &raw
}

// rawResourceSelector wraps a literal resource selector into a request field.
func rawResourceSelector(literal string) *json.RawMessage {
	raw := json.RawMessage(literal)

	return &raw
}

// createAggregate adds an aggregate resource with the given selector to the
// section, and returns the admin response.
func createAggregate(
	ctx context.Context, t *testing.T, svc *Service, orgSlug, pageUID, sectionUID, name string, selector any,
) StatusPageResourceResponse {
	t.Helper()

	resource, err := svc.CreateResource(ctx, orgSlug, pageUID, sectionUID, CreateResourceRequest{
		Selector: resourceSelectorRaw(t, selector), PublicName: &name,
	})
	require.NoError(t, err)

	return resource
}

// seedStatusCheck creates a named check in the given status, with labels.
func seedStatusCheck(
	ctx context.Context, t *testing.T, svc *Service, orgUID, name string,
	status models.CheckStatus, labels map[string]string,
) *models.Check {
	t.Helper()

	check := models.NewCheck(orgUID, "check-"+strings.ToLower(name), "http")
	check.Name = &name
	check.Status = status
	require.NoError(t, svc.db.CreateCheck(ctx, check))
	setCheckLabels(ctx, t, svc, orgUID, check.UID, labels)

	return check
}

// aggregateMembers reads the members table of one resource.
func aggregateMembers(ctx context.Context, t *testing.T, svc *Service, resourceUID string) []string {
	t.Helper()

	members, err := svc.db.ListStatusPageResourceMembers(ctx, []string{resourceUID}, false)
	require.NoError(t, err)

	return members[resourceUID]
}

// adminResource returns the admin view of one resource of the section.
func adminResource(
	ctx context.Context, t *testing.T, svc *Service, orgSlug, pageUID, sectionUID, resourceUID string,
) StatusPageResourceResponse {
	t.Helper()

	resources, err := svc.ListResources(ctx, orgSlug, pageUID, sectionUID)
	require.NoError(t, err)

	for _, resource := range resources {
		if resource.UID == resourceUID {
			return resource
		}
	}

	require.Failf(t, "resource not found", "%s", resourceUID)

	return StatusPageResourceResponse{}
}

func TestCreateAggregate_Validation(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	check := models.NewCheck(org.UID, "api", "http")
	r.NoError(svc.db.CreateCheck(ctx, check))

	name := "Core API"
	blank := "  "

	tests := []struct {
		name string
		req  CreateResourceRequest
		want error
	}{
		{"selector and check", CreateResourceRequest{
			Selector: rawResourceSelector(`{"labels":{"tier":"core"}}`), CheckUID: check.UID, PublicName: &name,
		}, ErrResourceTargetInvalid},
		{"selector and group", CreateResourceRequest{
			Selector: rawResourceSelector(`{"labels":{"tier":"core"}}`), CheckGroupUID: "web", PublicName: &name,
		}, ErrResourceTargetInvalid},
		{"null selector alone", CreateResourceRequest{Selector: rawResourceSelector(`null`)}, ErrResourceTargetInvalid},
		{"no public name", CreateResourceRequest{
			Selector: rawResourceSelector(`{"labels":{"tier":"core"}}`),
		}, ErrAggregatePublicNameRequired},
		{"blank public name", CreateResourceRequest{
			Selector: rawResourceSelector(`{"labels":{"tier":"core"}}`), PublicName: &blank,
		}, ErrAggregatePublicNameRequired},
		{"unknown key", CreateResourceRequest{
			Selector: rawResourceSelector(`{"lables":{"tier":"core"}}`), PublicName: &name,
		}, ErrResourceSelectorInvalid},
		{"not an object", CreateResourceRequest{
			Selector: rawResourceSelector(`"tier=core"`), PublicName: &name,
		}, ErrResourceSelectorInvalid},
		{
			"empty",
			CreateResourceRequest{Selector: rawResourceSelector(`{}`), PublicName: &name},
			models.ErrResourceSelectorEmpty,
		},
		{"both shapes", CreateResourceRequest{
			Selector: rawResourceSelector(`{"labels":{"tier":"core"},"checkUids":["api"]}`), PublicName: &name,
		}, models.ErrResourceSelectorAmbiguous},
		{"bad label key", CreateResourceRequest{
			Selector: rawResourceSelector(`{"labels":{"Bad Key":"core"}}`), PublicName: &name,
		}, models.ErrSelectorLabelKeyInvalid},
		{"unknown check", CreateResourceRequest{
			Selector: rawResourceSelector(`{"checkUids":["nope"]}`), PublicName: &name,
		}, ErrResourceSelectorCheckNotFound},
		{"slug and uid of one check", CreateResourceRequest{
			Selector: rawResourceSelector(`{"checkUids":["api","` + check.UID + `"]}`), PublicName: &name,
		}, models.ErrResourceSelectorDuplicateCheck},
	}

	for _, tc := range tests {
		_, err := svc.CreateResource(ctx, org.Slug, page.UID, section.UID, tc.req)
		r.ErrorIs(err, tc.want, tc.name)
	}

	// A slug is stored as the check's UID.
	created := createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, name,
		map[string]any{"checkUids": []string{"api"}})
	r.NotNil(created.Selector)
	r.Equal([]string{check.UID}, created.Selector.CheckUIDs)
	r.Nil(created.CheckUID)
	r.Nil(created.CheckGroupUID)
	r.NotNil(created.MemberCount)
	r.Equal(1, *created.MemberCount, "the create reconciles, so the response carries the member count")
}

func TestAggregate_HTTPValidationErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")
	router := newCoverRouter(NewHandler(svc, &config.Config{}))

	path := "/orgs/" + org.Slug + "/status-pages/" + page.UID + "/sections/" + section.UID + "/resources"

	tests := []struct {
		body  string
		field string
	}{
		{`{"selector":{"labels":{"tier":"core"}}}`, `"publicName"`},
		{`{"selector":{"checkUids":["nope"]},"publicName":"Core"}`, `"selector"`},
		{`{"selector":{"lables":{}},"publicName":"Core"}`, `"selector"`},
		{`{"selector":{"labels":{"tier":"core"}},"checkUid":"x","publicName":"Core"}`, `"checkGroupUid"`},
	}

	for _, tc := range tests {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(tc.body))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		r.Equal(http.StatusUnprocessableEntity, rec.Code, tc.body)
		r.Contains(rec.Body.String(), "VALIDATION_ERROR", tc.body)
		r.Contains(rec.Body.String(), tc.field, tc.body)
	}
}

// TestAggregate_LabelsFollowTheChecks is the core promise: membership follows
// the labels with no action on the status page, and internal checks never
// match.
func TestAggregate_LabelsFollowTheChecks(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	core := map[string]string{"tier": "core"}
	api := seedLabeledCheck(ctx, t, svc, org.UID, "API", core)
	db := seedLabeledCheck(ctx, t, svc, org.UID, "Database", map[string]string{"tier": "core", "env": "prod"})
	edge := seedLabeledCheck(ctx, t, svc, org.UID, "Edge", map[string]string{"tier": "edge"})

	internal := models.NewCheck(org.UID, "internal-probe", "http")
	internal.Internal = true
	r.NoError(svc.db.CreateCheck(ctx, internal))
	setCheckLabels(ctx, t, svc, org.UID, internal.UID, core)

	agg := createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Core", map[string]any{"labels": core})
	r.ElementsMatch([]string{api.UID, db.UID}, aggregateMembers(ctx, t, svc, agg.UID))
	r.Equal(2, *agg.MemberCount)
	r.Equal(2, agg.SelectorMatchTotal)
	r.False(agg.SelectorTruncated)

	// Adding the label to a check makes it a member.
	setCheckLabels(ctx, t, svc, org.UID, edge.UID, core)
	svc.ReconcileOrgSelectors(ctx, org.UID)
	r.ElementsMatch([]string{api.UID, db.UID, edge.UID}, aggregateMembers(ctx, t, svc, agg.UID))

	// Removing it drops it.
	setCheckLabels(ctx, t, svc, org.UID, db.UID, map[string]string{"env": "prod"})
	svc.ReconcileOrgSelectors(ctx, org.UID)
	r.ElementsMatch([]string{api.UID, edge.UID}, aggregateMembers(ctx, t, svc, agg.UID))

	// A deleted check drops out.
	r.NoError(svc.db.DeleteCheck(ctx, api.UID))
	svc.ReconcileOrgSelectors(ctx, org.UID)
	r.Equal([]string{edge.UID}, aggregateMembers(ctx, t, svc, agg.UID))

	// A disabled check stays a member: the roll-up ignores it, as a group's does.
	disabled := false
	r.NoError(svc.db.UpdateCheck(ctx, edge.UID, &models.CheckUpdate{Enabled: &disabled}))
	svc.ReconcileOrgSelectors(ctx, org.UID)
	r.Equal([]string{edge.UID}, aggregateMembers(ctx, t, svc, agg.UID))
}

// TestAggregate_HandPickedChecks pins a checkUids aggregate: exactly the
// listed checks (internal ones included), a deleted one leaves the members
// but stays in the stored list, reported as missing.
func TestAggregate_HandPickedChecks(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	api := seedLabeledCheck(ctx, t, svc, org.UID, "API", nil)
	seedLabeledCheck(ctx, t, svc, org.UID, "Not listed", nil)

	internal := models.NewCheck(org.UID, "internal-probe", "http")
	internal.Internal = true
	r.NoError(svc.db.CreateCheck(ctx, internal))

	agg := createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Core",
		map[string]any{"checkUids": []string{api.UID, internal.UID}})
	r.ElementsMatch([]string{api.UID, internal.UID}, aggregateMembers(ctx, t, svc, agg.UID))

	r.NoError(svc.db.DeleteCheck(ctx, internal.UID))
	svc.ReconcileOrgSelectors(ctx, org.UID)
	r.Equal([]string{api.UID}, aggregateMembers(ctx, t, svc, agg.UID))

	admin := adminResource(ctx, t, svc, org.Slug, page.UID, section.UID, agg.UID)
	r.Equal([]string{api.UID, internal.UID}, admin.Selector.CheckUIDs, "the stored list is the operator's intent")
	r.Equal([]string{internal.UID}, admin.SelectorMissingCheckUIDs)
	r.Equal(1, *admin.MemberCount)
	r.Equal(1, admin.SelectorMatchTotal)

	// The editor's page view carries the same diagnostics.
	full, err := svc.GetStatusPage(ctx, org.Slug, page.UID, GetStatusPageOptions{IncludeSections: true})
	r.NoError(err)
	r.Equal(1, *full.Sections[0].Resources[0].MemberCount)
	r.Equal([]string{internal.UID}, full.Sections[0].Resources[0].SelectorMissingCheckUIDs)
}

// TestAggregate_SameCheckFeedsSeveralComponents pins that a check can be a
// member of two aggregates of the same page and shown alone there too.
func TestAggregate_SameCheckFeedsSeveralComponents(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	shared := seedStatusCheck(ctx, t, svc, org.UID, "Database", models.CheckStatusDown, map[string]string{"tier": "core"})

	first := createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Checkout",
		map[string]any{"labels": map[string]string{"tier": "core"}})
	second := createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Search",
		map[string]any{"checkUids": []string{shared.UID}})
	_, err := svc.CreateResource(ctx, org.Slug, page.UID, section.UID, CreateResourceRequest{CheckUID: shared.UID})
	r.NoError(err)

	r.Equal([]string{shared.UID}, aggregateMembers(ctx, t, svc, first.UID))
	r.Equal([]string{shared.UID}, aggregateMembers(ctx, t, svc, second.UID))

	view, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)
	r.Len(view.Sections[0].Resources, 3)

	names := make([]string, 0, 3)

	for _, resource := range view.Sections[0].Resources {
		r.NotNil(resource.Check)
		r.Equal("down", resource.Check.Status)
		names = append(names, *resource.Check.Name)
	}

	r.Equal([]string{"Checkout", "Search", "Database"}, names)
}

// TestAggregate_RollupFollowsTheGroupRules pins the status of an aggregate:
// the group roll-up over its enabled members.
func TestAggregate_RollupFollowsTheGroupRules(t *testing.T) {
	t.Parallel()

	type member struct {
		status  models.CheckStatus
		enabled bool
	}

	tests := []struct {
		name    string
		members []member
		want    string
	}{
		{"all up", []member{{models.CheckStatusUp, true}, {models.CheckStatusUp, true}}, "up"},
		{"all down", []member{{models.CheckStatusDown, true}, {models.CheckStatusDown, true}}, "down"},
		{"some down", []member{{models.CheckStatusUp, true}, {models.CheckStatusDown, true}}, "degraded"},
		{"disabled ignored", []member{{models.CheckStatusUp, true}, {models.CheckStatusDown, false}}, "up"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx, svc, org := setupStatusPagesTest(t)
			page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

			uids := make([]string, 0, len(tc.members))

			for i, m := range tc.members {
				check := models.NewCheck(org.UID, fmt.Sprintf("member-%d", i), "http")
				check.Status = m.status
				check.Enabled = m.enabled
				r.NoError(svc.db.CreateCheck(ctx, check))

				uids = append(uids, check.UID)
			}

			createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Core", map[string]any{"checkUids": uids})

			view, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
			r.NoError(err)

			info := view.Sections[0].Resources[0].Check
			r.NotNil(info)
			r.Equal(tc.want, info.Status)
			r.Equal("Core", *info.Name)
			r.Empty(info.Type)

			summary, err := svc.ViewStatusPageSummary(ctx, org.Slug, page.Slug)
			r.NoError(err)
			r.NotEmpty(summary.Status)
		})
	}
}

// TestAggregate_Maintenance pins that a window on any enabled member (or on
// its group) puts the aggregate in maintenance, and names it in the upcoming
// maintenance block.
func TestAggregate_Maintenance(t *testing.T) {
	t.Parallel()

	for _, target := range []string{"none", "member", "member-group"} {
		t.Run(target, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx, svc, org := setupStatusPagesTest(t)
			page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

			group := models.NewCheckGroup(org.UID, "Databases", "databases")
			r.NoError(svc.db.CreateCheckGroup(ctx, group))

			quiet := models.NewCheck(org.UID, "quiet", "http")
			r.NoError(svc.db.CreateCheck(ctx, quiet))

			member := models.NewCheck(org.UID, "member", "http")
			member.CheckGroupUID = &group.UID
			r.NoError(svc.db.CreateCheck(ctx, member))

			now := time.Now()

			if target != "none" {
				win := models.NewMaintenanceWindow(org.UID, "Planned", now.Add(-time.Hour), now.Add(time.Hour))
				r.NoError(svc.db.CreateMaintenanceWindow(ctx, win))

				if target == "member" {
					r.NoError(svc.db.SetMaintenanceWindowChecks(ctx, win.UID, []string{member.UID}, nil))
				} else {
					r.NoError(svc.db.SetMaintenanceWindowChecks(ctx, win.UID, nil, []string{group.UID}))
				}

				r.NoError(svc.db.SetMaintenanceWindowStatusPages(ctx, win.UID, []string{page.UID}))
			}

			createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Storage",
				map[string]any{"checkUids": []string{quiet.UID, member.UID}})

			view, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
			r.NoError(err)
			r.Equal(target != "none", view.Sections[0].Resources[0].Check.InMaintenance)

			if target == "none" {
				return
			}

			r.NotNil(view.Maintenance)
			r.Len(view.Maintenance.Ongoing, 1)
			r.Equal([]string{"Storage"}, view.Maintenance.Ongoing[0].AffectedResources)
		})
	}
}

// TestAggregate_AvailabilityMergesMembersWithoutResponseTimes pins that an
// aggregate merges its members' availability like a group, and never carries
// a response time series, even with a single member.
func TestAggregate_AvailabilityMergesMembersWithoutResponseTimes(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "7d")
	svc.cfg.Aggregation.RetentionRaw = 7 * 24

	first := models.NewCheck(org.UID, "first", "http")
	second := models.NewCheck(org.UID, "second", "http")

	for _, check := range []*models.Check{first, second} {
		check.Status = models.CheckStatusUp
		r.NoError(svc.db.CreateCheck(ctx, check))
	}

	now := time.Now().UTC()
	yesterday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)

	seed := func(checkUID string, up, down int) {
		for i := range up + down {
			status := models.ResultStatusUp
			if i >= up {
				status = models.ResultStatusDown
			}

			res := models.NewResult(org.UID, checkUID, status, 42)
			res.PeriodStart = yesterday.Add(time.Duration(i) * time.Minute)
			r.NoError(svc.db.CreateResult(ctx, res))
		}
	}

	seed(first.UID, 9, 1)
	seed(second.UID, 90, 0)

	createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Both",
		map[string]any{"checkUids": []string{first.UID, second.UID}})
	createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Alone",
		map[string]any{"checkUids": []string{first.UID}})
	_, err := svc.CreateResource(ctx, org.Slug, page.UID, section.UID, CreateResourceRequest{CheckUID: first.UID})
	r.NoError(err)

	view, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)

	resources := view.Sections[0].Resources
	r.Len(resources, 3)

	both := resources[0].Availability
	r.NotNil(both)
	r.NotNil(both.OverallAvailabilityPct)
	r.InDelta(99.0, *both.OverallAvailabilityPct, 0.01, "weighted like a group: (9+90)/(10+90)")
	r.Empty(both.ResponseTimeSeries)

	alone := resources[1].Availability
	r.NotNil(alone)
	r.InDelta(90.0, *alone.OverallAvailabilityPct, 0.01)
	r.Empty(alone.ResponseTimeSeries, "a one-member aggregate must not leak its member's response times")

	single := resources[2].Availability
	r.NotNil(single)
	r.NotEmpty(single.ResponseTimeSeries, "the same check shown alone keeps its chart")
}

// TestAggregate_PublicPayloadsHideTheSelector pins that no public endpoint
// exposes an aggregate's selector, members or member count.
func TestAggregate_PublicPayloadsHideTheSelector(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	member := seedLabeledCheck(ctx, t, svc, org.UID, "Secret member name", map[string]string{"team": "payments"})
	agg := createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Payments",
		map[string]any{"labels": map[string]string{"team": "payments"}})

	view, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)

	def, err := svc.ViewDefaultStatusPage(ctx, org.Slug, AllViewOptions())
	r.NoError(err)

	summary, err := svc.ViewStatusPageSummary(ctx, org.Slug, page.Slug)
	r.NoError(err)

	badge, err := svc.GenerateBadge(ctx, org.Slug, page.Slug, BadgeOptions{})
	r.NoError(err)

	for name, payload := range map[string]string{
		"view": mustMarshalJSON(t, view), "default": mustMarshalJSON(t, def),
		"summary": mustMarshalJSON(t, summary), "badge": mustMarshalJSON(t, badge),
	} {
		r.NotContains(payload, "selector", name)
		r.NotContains(payload, "payments", name, "the label taxonomy stays private")
		r.NotContains(payload, "memberCount", name)
		r.NotContains(payload, "checkUids", name)
		r.NotContains(payload, member.UID, name)
		r.NotContains(payload, "Secret member name", name)
	}

	r.Contains(mustMarshalJSON(t, view), "Payments")
	r.Contains(mustMarshalJSON(t, view), agg.UID)

	// The authenticated payload does carry it.
	full, err := svc.GetStatusPage(ctx, org.Slug, page.UID, GetStatusPageOptions{IncludeSections: true})
	r.NoError(err)
	r.Contains(mustMarshalJSON(t, full), `"selector":{"labels":{"team":"payments"}}`)
}

// TestAggregate_RenderingReadsOnlyTheMembersTable pins that a page view never
// evaluates a selector: with the backstop not due, a check that started
// matching is not shown until the reconciler writes it.
func TestAggregate_RenderingReadsOnlyTheMembersTable(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	seedStatusCheck(ctx, t, svc, org.UID, "Up", models.CheckStatusUp, map[string]string{"tier": "core"})

	agg := createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Core",
		map[string]any{"labels": map[string]string{"tier": "core"}})

	seedStatusCheck(ctx, t, svc, org.UID, "Down", models.CheckStatusDown, map[string]string{"tier": "core"})

	// The backstop has just run: the next view is not due for one.
	svc.reconcileMarks.due(page.UID, time.Now())
	svc.InvalidateOrg(org.UID)

	view, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)
	r.Equal("up", view.Sections[0].Resources[0].Check.Status, "the read path never evaluates the selector")

	// The reconciler writes the member; then the page follows.
	r.NoError(svc.ReconcilePage(ctx, org.UID, page.UID))
	r.Len(aggregateMembers(ctx, t, svc, agg.UID), 2)

	view, err = svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)
	r.Equal("degraded", view.Sections[0].Resources[0].Check.Status)
}

// TestAggregate_BackstopRepairsAMissingMember pins that the view-time
// backstop restores a member row lost outside the write paths.
func TestAggregate_BackstopRepairsAMissingMember(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	check := seedLabeledCheck(ctx, t, svc, org.UID, "API", map[string]string{"tier": "core"})
	agg := createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Core",
		map[string]any{"labels": map[string]string{"tier": "core"}})

	r.NoError(svc.db.UpdateStatusPageResourceMembers(ctx, agg.UID, nil, []string{check.UID}))
	r.Empty(aggregateMembers(ctx, t, svc, agg.UID))

	svc.reconcileMarks.invalidate(page.UID)

	_, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)
	r.Equal([]string{check.UID}, aggregateMembers(ctx, t, svc, agg.UID))
}

// TestAggregate_TruncatesAt200 pins the blast-radius cap: the first 200
// matches in alphabetical order, and the overflow reported to the admin.
func TestAggregate_TruncatesAt200(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	label, err := svc.db.GetOrCreateLabel(ctx, org.UID, "tier", "core")
	r.NoError(err)

	total := models.ResourceSelectorMaxChecks + 1

	var last string

	for i := range total {
		name := fmt.Sprintf("check %03d", i)
		check := models.NewCheck(org.UID, fmt.Sprintf("check-%03d", i), "http")
		check.Name = &name
		r.NoError(svc.db.CreateCheck(ctx, check))
		r.NoError(svc.db.SetCheckLabels(ctx, check.UID, []string{label.UID}))

		last = check.UID
	}

	agg := createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Core",
		map[string]any{"labels": map[string]string{"tier": "core"}})

	r.Equal(models.ResourceSelectorMaxChecks, *agg.MemberCount)
	r.Equal(total, agg.SelectorMatchTotal)
	r.True(agg.SelectorTruncated)
	r.NotContains(aggregateMembers(ctx, t, svc, agg.UID), last, "the last one alphabetically is the one left out")
}

// TestUpdateAggregate pins the update matrix: replacing the rule, switching
// to a check and back, and the public name an aggregate cannot lose.
func TestUpdateAggregate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	api := seedLabeledCheck(ctx, t, svc, org.UID, "API", map[string]string{"tier": "core"})
	web := seedLabeledCheck(ctx, t, svc, org.UID, "Web", map[string]string{"tier": "edge"})

	agg := createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Core",
		map[string]any{"labels": map[string]string{"tier": "core"}})

	update := func(req UpdateResourceRequest) (StatusPageResourceResponse, error) {
		return svc.UpdateResource(ctx, org.Slug, page.UID, section.UID, agg.UID, req)
	}

	// Replace the rule: the members follow.
	_, err := update(UpdateResourceRequest{
		Selector: resourceSelectorRaw(t, map[string]any{"checkUids": []string{"no-such-check"}}),
	})
	r.ErrorIs(err, ErrResourceSelectorCheckNotFound)

	updated, err := update(UpdateResourceRequest{
		Selector: resourceSelectorRaw(t, map[string]any{"checkUids": []string{web.UID}}),
	})
	r.NoError(err)
	r.Equal([]string{web.UID}, updated.Selector.CheckUIDs)
	r.Equal(1, *updated.MemberCount)
	r.Equal([]string{web.UID}, aggregateMembers(ctx, t, svc, agg.UID))

	// More than one target in one request.
	_, err = update(UpdateResourceRequest{
		Selector: resourceSelectorRaw(t, map[string]any{"checkUids": []string{web.UID}}), CheckUID: &api.UID,
	})
	r.ErrorIs(err, ErrResourceTargetInvalid)

	// An aggregate cannot lose its public name.
	empty := ""
	_, err = update(UpdateResourceRequest{PublicName: &empty})
	r.ErrorIs(err, ErrAggregatePublicNameRequired)

	_, err = update(UpdateResourceRequest{Selector: rawResourceSelector(`{"labels":{}}`)})
	r.ErrorIs(err, models.ErrSelectorLabelsEmpty)

	// Switch to a check: the selector and the members go.
	updated, err = update(UpdateResourceRequest{CheckUID: &api.UID})
	r.NoError(err)
	r.Nil(updated.Selector)
	r.Nil(updated.MemberCount)
	r.Equal(api.UID, *updated.CheckUID)
	r.Empty(aggregateMembers(ctx, t, svc, agg.UID))

	// A check resource may clear its public name; switching back to an
	// aggregate then needs one.
	_, err = update(UpdateResourceRequest{PublicName: &empty})
	r.NoError(err)

	_, err = update(UpdateResourceRequest{
		Selector: resourceSelectorRaw(t, map[string]any{"labels": map[string]string{"tier": "core"}}),
	})
	r.ErrorIs(err, ErrAggregatePublicNameRequired)

	name := "Core again"
	updated, err = update(UpdateResourceRequest{
		Selector: resourceSelectorRaw(t, map[string]any{"labels": map[string]string{"tier": "core"}}), PublicName: &name,
	})
	r.NoError(err)
	r.Nil(updated.CheckUID)
	r.Equal([]string{api.UID}, aggregateMembers(ctx, t, svc, agg.UID))

	// A cosmetic edit leaves the target alone.
	explanation := "Our core services"
	updated, err = update(UpdateResourceRequest{Explanation: &explanation, Selector: rawResourceSelector(`null`)})
	r.NoError(err)
	r.NotNil(updated.Selector)
}

// TestAggregate_MembershipChangeEvictsTheMemo pins the memo rule of the
// reconciler: a no-op reconcile leaves the memoized view, a membership change
// evicts it.
func TestAggregate_MembershipChangeEvictsTheMemo(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	seedLabeledCheck(ctx, t, svc, org.UID, "API", map[string]string{"tier": "core"})
	createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Core",
		map[string]any{"labels": map[string]string{"tier": "core"}})

	_, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)
	r.NotEmpty(svc.memo.memoKeysForPage(page.UID))

	r.NoError(svc.ReconcilePage(ctx, org.UID, page.UID))
	r.NotEmpty(svc.memo.memoKeysForPage(page.UID), "a no-op reconcile must not evict")

	seedLabeledCheck(ctx, t, svc, org.UID, "DB", map[string]string{"tier": "core"})
	r.NoError(svc.ReconcilePage(ctx, org.UID, page.UID))
	r.Empty(svc.memo.memoKeysForPage(page.UID), "a membership change evicts")
}

func TestDiffMembers(t *testing.T) {
	t.Parallel()

	add, remove := diffMembers([]string{"a", "b"}, []string{"b", "c"})
	require.Equal(t, []string{"a"}, add)
	require.Equal(t, []string{"c"}, remove)

	add, remove = diffMembers(nil, nil)
	require.Empty(t, add)
	require.Empty(t, remove)
}

// TestAggregate_EmbedAndKioskPayloadsHideTheSelector pins the two remaining
// public surfaces: the embed widget (the page view and summary, requested
// with the narrowest and the widest include sets) and the kiosk wallboard
// (the same reads, opened by a kiosk token). None may carry the selector or
// any admin-only diagnostic of an aggregate.
func TestAggregate_EmbedAndKioskPayloadsHideTheSelector(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	member := seedLabeledCheck(ctx, t, svc, org.UID, "Secret member name", map[string]string{"team": "payments"})
	createAggregate(ctx, t, svc, org.Slug, page.UID, section.UID, "Payments",
		map[string]any{"labels": map[string]string{"team": "payments"}})

	token, err := svc.GenerateKioskToken(ctx, org.Slug, page.Slug)
	r.NoError(err)

	kiosk := kioskCtx(ctx, token.Token)

	payloads := map[string]string{}

	for name, opts := range map[string]ViewOptions{"all": AllViewOptions(), "none": {}} {
		embed, viewErr := svc.ViewStatusPage(ctx, org.Slug, page.Slug, opts)
		r.NoError(viewErr)

		payloads["embed-"+name] = mustMarshalJSON(t, embed)

		wall, viewErr := svc.ViewStatusPage(kiosk, org.Slug, page.Slug, opts)
		r.NoError(viewErr)

		payloads["kiosk-"+name] = mustMarshalJSON(t, wall)

		wallDefault, viewErr := svc.ViewDefaultStatusPage(kiosk, org.Slug, opts)
		r.NoError(viewErr)

		payloads["kiosk-default-"+name] = mustMarshalJSON(t, wallDefault)
	}

	embedSummary, err := svc.ViewStatusPageSummary(ctx, org.Slug, page.Slug)
	r.NoError(err)

	payloads["embed-summary"] = mustMarshalJSON(t, embedSummary)

	kioskSummary, err := svc.ViewStatusPageSummary(kiosk, org.Slug, page.Slug)
	r.NoError(err)

	payloads["kiosk-summary"] = mustMarshalJSON(t, kioskSummary)

	for name, payload := range payloads {
		for _, forbidden := range []string{
			"selector", "memberCount", "selectorMatchTotal", "selectorTruncated",
			"selectorMissingCheckUids", "checkUids", "payments", "Secret member name", member.UID,
		} {
			r.NotContains(payload, forbidden, name)
		}
	}

	r.Contains(payloads["kiosk-all"], "Payments", "positive control: the aggregate is rendered")
}
