package monitoringcoverage

import (
	"context"
	"sort"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/escalationcoverage"
)

// orgData is everything the report reads, loaded once per organization.
type orgData struct {
	esc           *escalationcoverage.Org
	checks        []*models.Check
	groups        map[string]*models.CheckGroup
	policies      map[string]*models.EscalationPolicy
	schedules     map[string]*models.OnCallSchedule
	severities    map[string]*models.Severity
	integrations  map[string]*models.Integration
	checkChannels map[string][]*models.Integration
	members       []*models.OrganizationMember
	// liveMembers is keyed by user UID: members whose user is not deleted.
	liveMembers map[string]*models.OrganizationMember
	routes      map[string][]*models.UserNotificationRoute
	versions    map[string][]*models.CheckVersion
}

func load(ctx context.Context, dbSvc db.Service, orgUID string, period Period) (*orgData, error) {
	esc, err := escalationcoverage.LoadOrg(ctx, dbSvc, orgUID)
	if err != nil {
		return nil, wrap("load escalation policies", err)
	}

	data := &orgData{esc: esc}

	if err = data.loadChecks(ctx, dbSvc, orgUID); err != nil {
		return nil, err
	}

	if err = data.loadRouting(ctx, dbSvc, orgUID); err != nil {
		return nil, err
	}

	if err = data.loadMembers(ctx, dbSvc, orgUID); err != nil {
		return nil, err
	}

	versions, err := dbSvc.ListCheckVersionsForPeriod(ctx, orgUID, period.From, period.To)
	if err != nil {
		return nil, wrap("list check versions", err)
	}

	data.versions = make(map[string][]*models.CheckVersion)
	for _, version := range versions {
		data.versions[version.CheckUID] = append(data.versions[version.CheckUID], version)
	}

	return data, nil
}

func (d *orgData) loadChecks(ctx context.Context, dbSvc db.Service, orgUID string) error {
	internal := "false"

	checks, _, err := dbSvc.ListChecks(ctx, orgUID, &models.ListChecksFilter{Internal: &internal})
	if err != nil {
		return wrap("list checks", err)
	}

	sort.SliceStable(checks, func(i, j int) bool {
		left, right := strings.ToLower(checkName(checks[i])), strings.ToLower(checkName(checks[j]))
		if left != right {
			return left < right
		}

		return checks[i].UID < checks[j].UID
	})

	d.checks = checks

	groups, err := dbSvc.ListCheckGroups(ctx, orgUID)
	if err != nil {
		return wrap("list check groups", err)
	}

	d.groups = make(map[string]*models.CheckGroup, len(groups))
	for _, group := range groups {
		d.groups[group.UID] = group
	}

	return nil
}

func (d *orgData) loadRouting(ctx context.Context, dbSvc db.Service, orgUID string) error {
	d.policies = make(map[string]*models.EscalationPolicy, len(d.esc.Policies))
	for _, policy := range d.esc.Policies {
		d.policies[policy.UID] = policy
	}

	schedules, err := dbSvc.ListOnCallSchedules(ctx, orgUID)
	if err != nil {
		return wrap("list schedules", err)
	}

	d.schedules = make(map[string]*models.OnCallSchedule, len(schedules))
	for _, schedule := range schedules {
		d.schedules[schedule.UID] = schedule
	}

	severities, err := dbSvc.ListSeverities(ctx, &models.ListSeveritiesFilter{OrganizationUID: orgUID})
	if err != nil {
		return wrap("list severities", err)
	}

	d.severities = make(map[string]*models.Severity, len(severities))
	for _, severity := range severities {
		d.severities[severity.UID] = severity
	}

	integrations, err := dbSvc.ListChannels(ctx, &models.ListIntegrationsFilter{OrganizationUID: orgUID})
	if err != nil {
		return wrap("list integrations", err)
	}

	d.integrations = make(map[string]*models.Integration, len(integrations))
	for _, integration := range integrations {
		d.integrations[integration.UID] = integration
	}

	links, err := dbSvc.ListCheckChannelLinks(ctx, orgUID)
	if err != nil {
		return wrap("list check channels", err)
	}

	d.checkChannels = make(map[string][]*models.Integration)

	for _, link := range links {
		if integration := d.integrations[link.ConnectionUID]; integration != nil {
			d.checkChannels[link.CheckUID] = append(d.checkChannels[link.CheckUID], integration)
		}
	}

	return nil
}

func (d *orgData) loadMembers(ctx context.Context, dbSvc db.Service, orgUID string) error {
	members, err := dbSvc.ListMembersByOrg(ctx, orgUID)
	if err != nil {
		return wrap("list members", err)
	}

	d.members = members
	d.liveMembers = make(map[string]*models.OrganizationMember, len(members))
	d.routes = make(map[string][]*models.UserNotificationRoute, len(members))

	for _, member := range members {
		if member.User == nil || member.User.DeletedAt != nil {
			continue
		}

		d.liveMembers[member.UserUID] = member

		routes, routesErr := dbSvc.ListUserContactsWithRoutes(ctx, member.UserUID, orgUID)
		if routesErr != nil {
			return wrap("list routes of "+member.UserUID, routesErr)
		}

		d.routes[member.UserUID] = routes
	}

	return nil
}

// PolicyLive implements escalationcoverage.PolicyLookup.
func (d *orgData) PolicyLive(uid string) bool {
	_, ok := d.policies[uid]

	return ok
}

// Group implements escalationcoverage.PolicyLookup.
func (d *orgData) Group(uid string) *models.CheckGroup {
	return d.groups[uid]
}

// OrgDefault implements escalationcoverage.PolicyLookup.
func (d *orgData) OrgDefault() *string {
	if uid := d.esc.DefaultPolicyUID(); uid != "" {
		return &uid
	}

	return nil
}
