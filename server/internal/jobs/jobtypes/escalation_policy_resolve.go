package jobtypes

import (
	"context"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/escalationcoverage"
)

// ResolveEscalationPolicyUID picks the effective policy for a check, in
// precedence order: the check's own policy wins; otherwise the check group's;
// otherwise the organization's default; otherwise none.
//
// The org default is opt-in: an org that never sets one keeps the historical
// check → group → none behavior exactly (the extra lookups only fire when the
// higher-precedence levels resolve to nothing).
//
// A candidate at any level is honored only when the referenced policy still
// exists (livePolicyUID drops soft-deleted ones). This is what makes the
// delete-guard promise true: policy deletion is a soft delete, so the FK
// `on delete set null` never fires and the stale UID lingers on the row — but
// the resolver ignores it and continues the chain, so a deleted policy's checks
// "fall back to inherited escalation" (group → org default → none) exactly as
// the delete confirmation says.
//
// Lives here rather than in handlers/incidents because two callers now need
// it: incident-open (which schedules the escalation cycle) and the Slack
// on-call mention resolver, which must name the same humans the escalation
// machinery would page. Duplicating the precedence chain would let the two
// drift, and a mention that disagrees with who actually gets paged is worse
// than no mention at all.
//
// The precedence itself is escalationcoverage.ResolvePolicy, shared with the
// monitoring coverage report: this function only backs it with lookups.
func ResolveEscalationPolicyUID(ctx context.Context, dbSvc db.Service, check *models.Check) string {
	if check == nil {
		return ""
	}

	uid, _ := escalationcoverage.ResolvePolicy(check, &dbPolicyLookup{ctx: ctx, db: dbSvc, orgUID: check.OrganizationUID})

	return uid
}

// dbPolicyLookup answers ResolvePolicy with one query per question, asked only
// when the chain reaches it.
type dbPolicyLookup struct {
	ctx    context.Context //nolint:containedctx // lives for one ResolvePolicy call
	db     db.Service
	orgUID string
}

// PolicyLive drops soft-deleted policies (GetEscalationPolicy ignores them).
func (l *dbPolicyLookup) PolicyLive(uid string) bool {
	_, err := l.db.GetEscalationPolicy(l.ctx, l.orgUID, uid)

	return err == nil
}

func (l *dbPolicyLookup) Group(uid string) *models.CheckGroup {
	group, err := l.db.GetCheckGroup(l.ctx, l.orgUID, uid)
	if err != nil {
		return nil
	}

	return group
}

func (l *dbPolicyLookup) OrgDefault() *string {
	org, err := l.db.GetOrganization(l.ctx, l.orgUID)
	if err != nil || org == nil {
		return nil
	}

	return org.DefaultEscalationPolicyUID
}
