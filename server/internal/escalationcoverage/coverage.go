// Package escalationcoverage answers "would an escalation policy ever page this
// member?". Personal notification methods (Telegram, WhatsApp, SMS, DMs) only
// fire when an escalation step targets the member, so a member of an org with
// no such policy has methods that are silently dead.
package escalationcoverage

import (
	"context"
	"fmt"
	"slices"
	"sort"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// CoveredBy says how an escalation policy reaches a member.
type CoveredBy string

const (
	// CoveredByOrgDefault means the org default policy pages the member, so every
	// check without a closer policy pages them.
	CoveredByOrgDefault CoveredBy = "org_default"
	// CoveredBySomeChecks means only policies assigned to some checks or groups page
	// the member.
	CoveredBySomeChecks CoveredBy = "some_checks"
	// CoveredByNone means no live policy pages the member.
	CoveredByNone CoveredBy = "none"
)

// Paging is the coverage of one member in one org.
type Paging struct {
	CoveredBy CoveredBy `json:"coveredBy"`
	// PolicyCount is the number of live escalation policies in the org.
	PolicyCount int `json:"policyCount"`
}

// Compute evaluates the coverage of userUID in orgUID. A step targets the
// member directly (`user`), through `all_admins` when they are an admin, or
// through a `schedule` they belong to. Soft-deleted policies are ignored.
//
// It loads the org's policies once (LoadOrg) and runs the same matcher as
// ComputeAll, so a single member and the whole org can never disagree.
func Compute(ctx context.Context, dbSvc db.Service, orgUID, userUID string) (*Paging, error) {
	org, err := LoadOrg(ctx, dbSvc, orgUID)
	if err != nil {
		return nil, err
	}

	return org.Paging(userUID, memberIsAdmin(ctx, dbSvc, orgUID, userUID)), nil
}

// ComputeAll evaluates the coverage of every member of orgUID, keyed by user
// UID, from one load of the org's policies.
func ComputeAll(ctx context.Context, dbSvc db.Service, orgUID string) (map[string]*Paging, error) {
	org, err := LoadOrg(ctx, dbSvc, orgUID)
	if err != nil {
		return nil, err
	}

	members, err := dbSvc.ListMembersByOrg(ctx, orgUID)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}

	out := make(map[string]*Paging, len(members))
	for _, member := range members {
		out[member.UserUID] = org.Paging(member.UserUID, member.Role.AtLeast(models.MemberRoleAdmin))
	}

	return out, nil
}

// Org is the escalation configuration of one organization, loaded once: its
// live policies, their steps (by position) and targets, and the rosters of the
// schedules those targets name.
type Org struct {
	Organization *models.Organization
	Policies     []*models.EscalationPolicy
	// Steps lists each policy's steps by position, keyed by policy UID.
	Steps map[string][]*models.EscalationPolicyStep
	// Targets lists each step's targets, keyed by step UID.
	Targets map[string][]*models.EscalationPolicyTarget
	// Rosters lists the user UIDs of each targeted schedule, keyed by schedule UID.
	Rosters map[string][]string
	// Assigned counts the live checks and groups that name each policy directly.
	Assigned map[string]int
}

// LoadOrg loads the escalation configuration of orgUID.
func LoadOrg(ctx context.Context, dbSvc db.Service, orgUID string) (*Org, error) {
	policies, err := dbSvc.ListEscalationPolicies(ctx, orgUID)
	if err != nil {
		return nil, fmt.Errorf("list escalation policies: %w", err)
	}

	org := &Org{
		Policies: policies,
		Steps:    make(map[string][]*models.EscalationPolicyStep, len(policies)),
		Targets:  map[string][]*models.EscalationPolicyTarget{},
		Rosters:  map[string][]string{},
		Assigned: map[string]int{},
	}

	if len(policies) == 0 {
		return org, nil
	}

	if org.Organization, err = dbSvc.GetOrganization(ctx, orgUID); err != nil {
		return nil, fmt.Errorf("get organization: %w", err)
	}

	if err = org.loadSteps(ctx, dbSvc); err != nil {
		return nil, err
	}

	if org.Assigned, err = assignedPolicies(ctx, dbSvc, orgUID); err != nil {
		return nil, err
	}

	return org, nil
}

func (o *Org) loadSteps(ctx context.Context, dbSvc db.Service) error {
	var stepUIDs []string

	for _, policy := range o.Policies {
		steps, err := dbSvc.ListEscalationPolicySteps(ctx, policy.UID)
		if err != nil {
			return fmt.Errorf("list policy steps: %w", err)
		}

		sort.SliceStable(steps, func(i, j int) bool { return steps[i].Position < steps[j].Position })
		o.Steps[policy.UID] = steps

		for _, step := range steps {
			stepUIDs = append(stepUIDs, step.UID)
		}
	}

	if len(stepUIDs) == 0 {
		return nil
	}

	targets, err := dbSvc.ListEscalationPolicyTargets(ctx, stepUIDs)
	if err != nil {
		return fmt.Errorf("list policy targets: %w", err)
	}

	for _, target := range targets {
		o.Targets[target.StepUID] = append(o.Targets[target.StepUID], target)

		if target.TargetType != models.EscalationTargetSchedule || target.TargetUID == nil {
			continue
		}

		if _, done := o.Rosters[*target.TargetUID]; done {
			continue
		}

		users, err := dbSvc.ListOnCallScheduleUsers(ctx, *target.TargetUID)
		if err != nil {
			return fmt.Errorf("list schedule users: %w", err)
		}

		roster := make([]string, 0, len(users))
		for _, u := range users {
			roster = append(roster, u.UserUID)
		}

		o.Rosters[*target.TargetUID] = roster
	}

	return nil
}

// DefaultPolicyUID is the org default escalation policy, or "".
func (o *Org) DefaultPolicyUID() string {
	if o.Organization == nil || o.Organization.DefaultEscalationPolicyUID == nil {
		return ""
	}

	return *o.Organization.DefaultEscalationPolicyUID
}

// Paging evaluates the coverage of one user from the loaded configuration.
func (o *Org) Paging(userUID string, isAdmin bool) *Paging {
	paging := &Paging{CoveredBy: CoveredByNone, PolicyCount: len(o.Policies)}
	matcher := &targetMatcher{rosters: o.Rosters, userUID: userUID, isAdmin: isAdmin}
	defaultUID := o.DefaultPolicyUID()

	for _, policy := range o.Policies {
		if !o.policyPagesUser(matcher, policy.UID) {
			continue
		}

		if policy.UID == defaultUID {
			paging.CoveredBy = CoveredByOrgDefault

			return paging
		}

		if o.Assigned[policy.UID] > 0 {
			paging.CoveredBy = CoveredBySomeChecks
		}
	}

	return paging
}

func (o *Org) policyPagesUser(matcher *targetMatcher, policyUID string) bool {
	for _, step := range o.Steps[policyUID] {
		for _, target := range o.Targets[step.UID] {
			if matcher.matches(target) {
				return true
			}
		}
	}

	return false
}

// assignedPolicies counts, per policy UID, the checks and groups using it.
func assignedPolicies(ctx context.Context, dbSvc db.Service, orgUID string) (map[string]int, error) {
	checks, err := dbSvc.CountChecksByEscalationPolicy(ctx, orgUID)
	if err != nil {
		return nil, fmt.Errorf("count checks by policy: %w", err)
	}

	groups, err := dbSvc.CountCheckGroupsByEscalationPolicy(ctx, orgUID)
	if err != nil {
		return nil, fmt.Errorf("count groups by policy: %w", err)
	}

	total := make(map[string]int, len(checks)+len(groups))
	for uid, n := range checks {
		total[uid] += n
	}

	for uid, n := range groups {
		total[uid] += n
	}

	return total, nil
}

// memberIsAdmin is false for a non-member or a failed lookup: such a user
// cannot be reached through all_admins.
func memberIsAdmin(ctx context.Context, dbSvc db.Service, orgUID, userUID string) bool {
	member, err := dbSvc.GetMemberByUserAndOrg(ctx, userUID, orgUID)
	if err != nil || member == nil {
		return false
	}

	return member.Role.AtLeast(models.MemberRoleAdmin)
}

// targetMatcher decides whether a policy target reaches one member. It mirrors
// the escalation step job's fan-out (jobtypes.EscalationStepJobRun.fanOutWithSeverity),
// which is tied to a live incident and cannot be shared: keep both in sync.
// Compute and ComputeAll both go through it: one matcher, two callers.
type targetMatcher struct {
	rosters map[string][]string
	userUID string
	isAdmin bool
}

func (m *targetMatcher) matches(target *models.EscalationPolicyTarget) bool {
	switch target.TargetType {
	case models.EscalationTargetUser:
		return target.TargetUID != nil && *target.TargetUID == m.userUID
	case models.EscalationTargetAllAdmins:
		return m.isAdmin
	case models.EscalationTargetSchedule:
		if target.TargetUID == nil {
			return false
		}

		return slices.Contains(m.rosters[*target.TargetUID], m.userUID)
	case models.EscalationTargetConnection:
		// Integrations are org-level, not personal.
	}

	return false
}
