package monitoringcoverage

import (
	"sort"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/escalationcoverage"
)

// MemberCoverage says whether an escalation policy reaches a member. Contact
// values never appear: channel types and flags only.
type MemberCoverage struct {
	UserUID           string                               `json:"userUid"`
	Email             string                               `json:"email"`
	Name              string                               `json:"name,omitempty"`
	Role              string                               `json:"role"`
	CoveredBy         escalationcoverage.CoveredBy         `json:"coveredBy"`
	Channels          []escalationcoverage.ChannelCoverage `json:"channels"`
	EmailFallbackOnly bool                                 `json:"emailFallbackOnly"`
	// Unreached is true when no live policy pages the member.
	Unreached bool `json:"unreached"`
	// HasUnusedMethods is true when the member is unreached but has set up a
	// working personal channel besides email: methods no policy ever uses.
	HasUnusedMethods bool `json:"hasUnusedMethods"`
}

// memberCoverage lists every live member, viewers included, sorted by email.
func (d *orgData) memberCoverage() []MemberCoverage {
	out := make([]MemberCoverage, 0, len(d.liveMembers))

	for _, member := range d.members {
		if d.liveMembers[member.UserUID] != member {
			continue
		}

		channels, emailOnly := escalationcoverage.MemberChannels(d.routes[member.UserUID])
		paging := d.esc.Paging(member.UserUID, member.Role.AtLeast(models.MemberRoleAdmin))
		unreached := paging.CoveredBy == escalationcoverage.CoveredByNone

		out = append(out, MemberCoverage{
			UserUID: member.UserUID, Email: member.User.Email, Name: member.User.Name, Role: string(member.Role),
			CoveredBy: paging.CoveredBy, Channels: channels, EmailFallbackOnly: emailOnly,
			Unreached: unreached, HasUnusedMethods: unreached && !emailOnly,
		})
	}

	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Email) < strings.ToLower(out[j].Email) })

	return out
}
