package monitoringcoverage

import (
	"sort"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/escalationcoverage"
)

// GapKind names why a policy step may reach nobody.
type GapKind string

const (
	// GapNoSteps means the policy has no step.
	GapNoSteps GapKind = "no_steps"
	// GapEmptyStep means a step has no target.
	GapEmptyStep GapKind = "empty_step"
	// GapUserGone means a user target is deleted or no longer a member.
	GapUserGone GapKind = "user_gone"
	// GapScheduleGone means a schedule target is deleted.
	GapScheduleGone GapKind = "schedule_gone"
	// GapScheduleEmpty means a schedule's roster has no live member.
	GapScheduleEmpty GapKind = "schedule_empty"
	// GapScheduleNotStarted means a schedule starts in the future.
	GapScheduleNotStarted GapKind = "schedule_not_started"
	// GapIntegrationOff means a connection target is deleted or disabled.
	GapIntegrationOff GapKind = "integration_off"
	// GapSeveritySkipsPeople means the step's severity has no person channel,
	// so its person targets are skipped.
	GapSeveritySkipsPeople GapKind = "severity_skips_people"
)

// Gap is one finding on a policy. Step is 1-based; 0 for policy-wide gaps.
type Gap struct {
	Step   int     `json:"step"`
	Kind   GapKind `json:"kind"`
	Detail string  `json:"detail"`
}

// PolicyUsage says what uses a policy directly.
type PolicyUsage struct {
	Checks     int  `json:"checks"`
	Groups     int  `json:"groups"`
	OrgDefault bool `json:"orgDefault"`
}

// PolicyCoverage is the coverage of one live escalation policy.
type PolicyCoverage struct {
	PolicyUID string `json:"policyUid"`
	Name      string `json:"name"`
	// ReachesPerson is true when at least one step reaches a live member.
	ReachesPerson bool `json:"reachesPerson"`
	// ReachesAnyone is true when a step reaches a person or an enabled integration.
	ReachesAnyone bool        `json:"reachesAnyone"`
	Gaps          []Gap       `json:"gaps"`
	UsedBy        PolicyUsage `json:"usedBy"`
	Unused        bool        `json:"unused"`
}

// policyCoverage evaluates every live policy, sorted by name.
func (d *orgData) policyCoverage(now time.Time) []PolicyCoverage {
	usage := d.policyUsage()
	out := make([]PolicyCoverage, 0, len(d.esc.Policies))

	for _, policy := range d.esc.Policies {
		row := PolicyCoverage{
			PolicyUID: policy.UID, Name: policy.Name, Gaps: []Gap{}, UsedBy: usage[policy.UID],
		}
		row.Unused = row.UsedBy.Checks == 0 && row.UsedBy.Groups == 0 && !row.UsedBy.OrgDefault

		steps := d.esc.Steps[policy.UID]
		if len(steps) == 0 {
			row.Gaps = append(row.Gaps, Gap{Kind: GapNoSteps, Detail: "the policy has no step"})
		}

		for i, step := range steps {
			result := d.evaluateStep(step, i+1, now)
			row.Gaps = append(row.Gaps, result.gaps...)
			row.ReachesPerson = row.ReachesPerson || result.person
			row.ReachesAnyone = row.ReachesAnyone || result.person || result.integration
		}

		out = append(out, row)
	}

	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})

	return out
}

func (d *orgData) policyUsage() map[string]PolicyUsage {
	usage := map[string]PolicyUsage{}

	for _, check := range d.checks {
		if check.EscalationPolicyUID != nil {
			entry := usage[*check.EscalationPolicyUID]
			entry.Checks++
			usage[*check.EscalationPolicyUID] = entry
		}
	}

	for _, group := range d.groups {
		if group.EscalationPolicyUID != nil {
			entry := usage[*group.EscalationPolicyUID]
			entry.Groups++
			usage[*group.EscalationPolicyUID] = entry
		}
	}

	if uid := d.esc.DefaultPolicyUID(); uid != "" {
		entry := usage[uid]
		entry.OrgDefault = true
		usage[uid] = entry
	}

	return usage
}

type stepResult struct {
	gaps        []Gap
	person      bool
	integration bool
}

// evaluateStep mirrors the escalation step job's fan-out
// (jobtypes.EscalationStepJobRun.fanOutWithSeverity) on loaded data.
func (d *orgData) evaluateStep(step *models.EscalationPolicyStep, number int, now time.Time) stepResult {
	result := stepResult{}
	targets := d.esc.Targets[step.UID]

	if len(targets) == 0 {
		result.gaps = append(result.gaps, Gap{Step: number, Kind: GapEmptyStep, Detail: "the step has no target"})

		return result
	}

	filter := d.severityFilter(step)
	peopleAllowed := escalationcoverage.SeverityAllowsPersonTargets(filter)
	skippedPeople := false

	for _, target := range targets {
		gap, reached := d.evaluateTarget(target, now)
		if gap != nil {
			gap.Step = number
			result.gaps = append(result.gaps, *gap)
		}

		if target.TargetType == models.EscalationTargetConnection {
			result.integration = result.integration || (reached && d.connectionPassesSeverity(target, filter))

			continue
		}

		if !peopleAllowed {
			skippedPeople = true

			continue
		}

		result.person = result.person || reached
	}

	if skippedPeople {
		result.gaps = append(result.gaps, Gap{
			Step: number, Kind: GapSeveritySkipsPeople,
			Detail: "severity " + d.severities[*step.SeverityUID].Name + " has no person channel",
		})
	}

	return result
}

// severityFilter is the channel set of the step's severity, or nil when it has
// none (or it is deleted: the job then fires without a filter too).
func (d *orgData) severityFilter(step *models.EscalationPolicyStep) map[string]bool {
	if step.SeverityUID == nil || *step.SeverityUID == "" {
		return nil
	}

	severity := d.severities[*step.SeverityUID]
	if severity == nil {
		return nil
	}

	filter := map[string]bool{}
	for _, channel := range severity.ChannelList() {
		filter[channel] = true
	}

	return filter
}

// connectionPassesSeverity mirrors connectionPassesSeverityFilter of the job.
func (d *orgData) connectionPassesSeverity(target *models.EscalationPolicyTarget, filter map[string]bool) bool {
	if filter == nil {
		return true
	}

	integration := d.integrations[*target.TargetUID]

	if caps := models.CapabilitiesFor(integration.Type); caps.CanSendSMS || caps.CanPlaceCall {
		return (caps.CanSendSMS && filter["sms"]) || (caps.CanPlaceCall && filter["voice"])
	}

	return filter[string(integration.Type)]
}

// evaluateTarget says whether a target reaches someone, ignoring severity, and
// returns the gap it shows, if any.
func (d *orgData) evaluateTarget(target *models.EscalationPolicyTarget, now time.Time) (*Gap, bool) {
	uid := ""
	if target.TargetUID != nil {
		uid = *target.TargetUID
	}

	switch target.TargetType {
	case models.EscalationTargetUser:
		if d.liveMembers[uid] == nil {
			return &Gap{Kind: GapUserGone, Detail: "user " + uid + " is deleted or no longer a member"}, false
		}

		return nil, true
	case models.EscalationTargetAllAdmins:
		for _, member := range d.liveMembers {
			if member.Role.AtLeast(models.MemberRoleAdmin) {
				return nil, true
			}
		}

		return nil, false
	case models.EscalationTargetSchedule:
		return d.evaluateSchedule(uid, now)
	case models.EscalationTargetConnection:
		integration := d.integrations[uid]
		if integration == nil || !integration.Enabled {
			return &Gap{Kind: GapIntegrationOff, Detail: "integration " + d.integrationName(uid) + " is deleted or disabled"},
				false
		}

		return nil, true
	}

	return nil, false
}

func (d *orgData) evaluateSchedule(uid string, now time.Time) (*Gap, bool) {
	schedule := d.schedules[uid]
	if schedule == nil {
		return &Gap{Kind: GapScheduleGone, Detail: "schedule " + uid + " is deleted"}, false
	}

	if now.Before(schedule.StartAt) {
		return &Gap{
			Kind:   GapScheduleNotStarted,
			Detail: "schedule " + schedule.Name + " starts " + schedule.StartAt.UTC().Format(time.RFC3339),
		}, false
	}

	for _, userUID := range d.esc.Rosters[uid] {
		if d.liveMembers[userUID] != nil {
			return nil, true
		}
	}

	return &Gap{Kind: GapScheduleEmpty, Detail: "schedule " + schedule.Name + " has no live member"}, false
}

func (d *orgData) integrationName(uid string) string {
	if integration := d.integrations[uid]; integration != nil {
		return integration.Name
	}

	return uid
}
