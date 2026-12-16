package escalationcoverage

import (
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// PolicySource says which level of the precedence chain gave a check its
// effective escalation policy.
type PolicySource string

const (
	// PolicySourceCheck is the check's own policy.
	PolicySourceCheck PolicySource = "check"
	// PolicySourceGroup is the policy of the check's group or of a group above it.
	PolicySourceGroup PolicySource = "group"
	// PolicySourceOrgDefault is the organization's default policy.
	PolicySourceOrgDefault PolicySource = "org_default"
	// PolicySourceNone means no level names a live policy.
	PolicySourceNone PolicySource = ""
)

// PolicyLookup is what ResolvePolicy reads. The incident path backs it with
// database lookups, the coverage report with preloaded maps: the precedence
// itself exists once.
type PolicyLookup interface {
	// PolicyLive reports whether uid names a policy of the org that is not
	// soft-deleted.
	PolicyLive(uid string) bool
	// Group returns a live check group, or nil when it is missing or deleted.
	Group(uid string) *models.CheckGroup
	// OrgDefault returns the org's default policy UID, or nil. It is only
	// called when the check and its groups name no live policy.
	OrgDefault() *string
}

// ResolvePolicy picks the effective policy for a check, in precedence order:
// the check's own policy wins; otherwise the nearest group's (walking up at
// most MaxCheckGroupDepth parents); otherwise the organization's default;
// otherwise none. A candidate naming a soft-deleted policy is ignored and the
// chain continues.
func ResolvePolicy(check *models.Check, lookup PolicyLookup) (string, PolicySource) {
	if check == nil {
		return "", PolicySourceNone
	}

	if uid := livePolicy(lookup, check.EscalationPolicyUID); uid != "" {
		return uid, PolicySourceCheck
	}

	groupUID := check.CheckGroupUID
	for level := 0; level < models.MaxCheckGroupDepth && groupUID != nil && *groupUID != ""; level++ {
		group := lookup.Group(*groupUID)
		if group == nil {
			break
		}

		if uid := livePolicy(lookup, group.EscalationPolicyUID); uid != "" {
			return uid, PolicySourceGroup
		}

		groupUID = group.ParentUID
	}

	if uid := livePolicy(lookup, lookup.OrgDefault()); uid != "" {
		return uid, PolicySourceOrgDefault
	}

	return "", PolicySourceNone
}

func livePolicy(lookup PolicyLookup, policyUID *string) string {
	if policyUID == nil || *policyUID == "" || !lookup.PolicyLive(*policyUID) {
		return ""
	}

	return *policyUID
}

// PersonChannelTokens are the severity channel tokens that can deliver to a
// person (user, schedule or all-admins targets).
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var PersonChannelTokens = []string{
	"email", "sms", "voice", "push", "critical_push", "whatsapp", "telegram", "discord",
}

// SeverityAllowsPersonTargets reports whether a severity permits paging
// person-type targets (user / schedule / all_admins) at all. A nil filter (no
// severity) allows everything; otherwise any person-deliverable token opens the
// gate.
func SeverityAllowsPersonTargets(filter map[string]bool) bool {
	if filter == nil {
		return true
	}

	for _, tok := range PersonChannelTokens {
		if filter[tok] {
			return true
		}
	}

	return false
}
