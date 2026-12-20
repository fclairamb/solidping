// Package monitoringcoverage answers "which of my checks would alert nobody?"
// (spec 2026-12-16-30): how every enabled check is routed, the gaps of every
// escalation policy, which members no policy reaches, and how long checks
// stayed disabled during a period. It is a pure computation over db.Service:
// it loads the organization once, then works in memory.
package monitoringcoverage

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/escalationcoverage"
)

// Period is the [From, To) window the disabled-check section covers. The
// routing, policy and member sections are a snapshot of now.
type Period struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// Routing says whether an incident on a check reaches someone.
type Routing string

const (
	// RoutingPaged means the effective policy has a step that reaches a person.
	RoutingPaged Routing = "paged"
	// RoutingChannelOnly means nobody is paged, but a shared channel (one of
	// the check's channels, or an integration the policy targets) gets it.
	RoutingChannelOnly Routing = "channel_only"
	// RoutingNone means an incident on the check alerts nobody.
	RoutingNone Routing = "none"
)

// Reasons given for a check that is not paged.
const (
	// ReasonNoPolicy means no level of the precedence chain names a live policy.
	ReasonNoPolicy = "no_policy"
	// ReasonPolicyReachesNobody means the effective policy reaches no one.
	ReasonPolicyReachesNobody = "policy_reaches_nobody"
	// ReasonPolicyReachesNoPerson means the effective policy only reaches
	// integrations: a channel gets the alert, nobody is paged.
	ReasonPolicyReachesNoPerson = "policy_reaches_no_person"
)

// Report is the monitoring coverage of one organization.
type Report struct {
	Period         Period           `json:"period"`
	GeneratedAt    time.Time        `json:"generatedAt"`
	Summary        Summary          `json:"summary"`
	Checks         []CheckRouting   `json:"checks"`
	Policies       []PolicyCoverage `json:"policies"`
	Members        []MemberCoverage `json:"members"`
	DisabledChecks []DisabledCheck  `json:"disabledChecks"`
}

// Summary holds the counts of the report.
type Summary struct {
	Checks                 int   `json:"checks"`
	ChecksPaged            int   `json:"checksPaged"`
	ChecksChannelOnly      int   `json:"checksChannelOnly"`
	ChecksUnrouted         int   `json:"checksUnrouted"`
	Policies               int   `json:"policies"`
	PoliciesWithGaps       int   `json:"policiesWithGaps"`
	PoliciesReachingNobody int   `json:"policiesReachingNobody"`
	Members                int   `json:"members"`
	MembersUnreached       int   `json:"membersUnreached"`
	ChecksDisabledInPeriod int   `json:"checksDisabledInPeriod"`
	DisabledSecondsTotal   int64 `json:"disabledSecondsTotal"`
}

// CheckRouting is the routing of one enabled check.
type CheckRouting struct {
	CheckUID     string                          `json:"checkUid"`
	Name         string                          `json:"name"`
	Type         string                          `json:"type"`
	Routing      Routing                         `json:"routing"`
	PolicyUID    string                          `json:"policyUid,omitempty"`
	PolicyName   string                          `json:"policyName,omitempty"`
	PolicySource escalationcoverage.PolicySource `json:"policySource"`
	Channels     []string                        `json:"channels"`
	Reason       string                          `json:"reason,omitempty"`
}

// Build computes the report of orgUID. now is the instant of the snapshot.
func Build(ctx context.Context, dbSvc db.Service, orgUID string, period Period, now time.Time) (*Report, error) {
	data, err := load(ctx, dbSvc, orgUID, period)
	if err != nil {
		return nil, err
	}

	report := &Report{
		Period:      Period{From: period.From.UTC(), To: period.To.UTC()},
		GeneratedAt: now.UTC(),
	}

	policies := data.policyCoverage(now)
	report.Policies = policies

	byUID := make(map[string]*PolicyCoverage, len(policies))
	for i := range policies {
		byUID[policies[i].PolicyUID] = &policies[i]
	}

	report.Checks = data.checkRouting(byUID)
	report.Members = data.memberCoverage()

	report.DisabledChecks = data.disabledChecks(ctx, dbSvc, period, now)

	report.Summary = summarize(report)

	return report, nil
}

func summarize(report *Report) Summary {
	summary := Summary{
		Checks:                 len(report.Checks),
		Policies:               len(report.Policies),
		Members:                len(report.Members),
		ChecksDisabledInPeriod: len(report.DisabledChecks),
	}

	for i := range report.Checks {
		switch report.Checks[i].Routing {
		case RoutingPaged:
			summary.ChecksPaged++
		case RoutingChannelOnly:
			summary.ChecksChannelOnly++
		case RoutingNone:
			summary.ChecksUnrouted++
		}
	}

	for i := range report.Policies {
		if len(report.Policies[i].Gaps) > 0 {
			summary.PoliciesWithGaps++
		}

		if !report.Policies[i].ReachesAnyone {
			summary.PoliciesReachingNobody++
		}
	}

	for i := range report.Members {
		if report.Members[i].Unreached {
			summary.MembersUnreached++
		}
	}

	for i := range report.DisabledChecks {
		summary.DisabledSecondsTotal += report.DisabledChecks[i].DisabledSeconds
	}

	return summary
}

// checkRouting routes every enabled check.
func (d *orgData) checkRouting(policies map[string]*PolicyCoverage) []CheckRouting {
	out := make([]CheckRouting, 0, len(d.checks))

	for _, check := range d.checks {
		if !check.Enabled {
			continue
		}

		row := CheckRouting{
			CheckUID: check.UID, Name: checkName(check), Type: check.Type, Channels: []string{},
		}

		hasChannel := false

		for _, integration := range d.checkChannels[check.UID] {
			row.Channels = append(row.Channels, integration.Name)
			hasChannel = hasChannel || integration.Enabled
		}

		sort.Strings(row.Channels)

		uid, source := escalationcoverage.ResolvePolicy(check, d)
		row.PolicyUID, row.PolicySource = uid, source

		policy := policies[uid]
		if policy != nil {
			row.PolicyName = policy.Name
		}

		switch {
		case policy != nil && policy.ReachesPerson:
			row.Routing = RoutingPaged
		case hasChannel || (policy != nil && policy.ReachesAnyone):
			row.Routing = RoutingChannelOnly
		default:
			row.Routing = RoutingNone
		}

		if row.Routing != RoutingPaged {
			row.Reason = notPagedReason(policy)
		}

		out = append(out, row)
	}

	return out
}

func notPagedReason(policy *PolicyCoverage) string {
	switch {
	case policy == nil:
		return ReasonNoPolicy
	case policy.ReachesAnyone:
		return ReasonPolicyReachesNoPerson
	default:
		return ReasonPolicyReachesNobody
	}
}

func checkName(check *models.Check) string {
	switch {
	case check.Name != nil && *check.Name != "":
		return *check.Name
	case check.Slug != nil && *check.Slug != "":
		return *check.Slug
	default:
		return check.UID
	}
}

func wrap(what string, err error) error {
	return fmt.Errorf("%s: %w", what, err)
}
