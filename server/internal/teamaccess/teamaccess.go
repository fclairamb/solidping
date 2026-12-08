// Package teamaccess decides what a member may change when the right comes
// from a team (spec 2026-12-08-03, discussion #1257).
//
// The organization role is the base. A member with the user role or above
// edits everything, as before. A viewer edits nothing, unless one of their
// teams has the edit right on a check group: they then edit that group, its
// sub-groups and the checks inside them, and nothing else. A link only adds
// to the role; it never removes a right.
package teamaccess

import (
	"context"
	"errors"
	"fmt"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Scope is what one request may change. The zero value edits nothing; Full
// edits everything.
type Scope struct {
	all    bool
	groups map[string]struct{}
}

// Full is the scope of a member with the user role or above, of a super admin
// and of a trusted service: no restriction.
func Full() *Scope {
	return &Scope{all: true}
}

// None is the scope of a viewer with no team right.
func None() *Scope {
	return &Scope{}
}

// ForLinkedGroups builds the scope of the given linked check groups: each of
// them and every group below it, among the live groups of the organization.
func ForLinkedGroups(groups []*models.CheckGroup, linked []string) *Scope {
	scope := &Scope{groups: map[string]struct{}{}}
	if len(linked) == 0 {
		return scope
	}

	roots := make(map[string]struct{}, len(linked))
	for _, uid := range linked {
		roots[uid] = struct{}{}
	}

	tree := models.NewCheckGroupTree(groups)

	for _, group := range groups {
		if _, ok := roots[group.UID]; ok {
			scope.groups[group.UID] = struct{}{}

			continue
		}

		for _, ancestor := range tree.Ancestors(group.UID) {
			if _, ok := roots[ancestor.UID]; ok {
				scope.groups[group.UID] = struct{}{}

				break
			}
		}
	}

	return scope
}

// Unrestricted reports whether the scope edits everything.
func (s *Scope) Unrestricted() bool {
	return s == nil || s.all
}

// Any reports whether the scope can edit something.
func (s *Scope) Any() bool {
	return s.Unrestricted() || len(s.groups) > 0
}

// CanEditGroup reports whether the group may be edited (its name, slug,
// description, escalation policy, and the checks it holds).
func (s *Scope) CanEditGroup(uid string) bool {
	if s.Unrestricted() {
		return true
	}

	_, ok := s.groups[uid]

	return ok
}

// CanEditIn reports whether something placed in the group may be changed: a
// check in it, or a sub-group under it. A nil or empty group is the top level
// (or no group), which only an unrestricted scope may change.
func (s *Scope) CanEditIn(groupUID *string) bool {
	if s.Unrestricted() {
		return true
	}

	if groupUID == nil || *groupUID == "" {
		return false
	}

	return s.CanEditGroup(*groupUID)
}

// Groups returns the editable groups of a restricted scope, nil when
// unrestricted.
func (s *Scope) Groups() []string {
	if s.Unrestricted() {
		return nil
	}

	out := make([]string, 0, len(s.groups))
	for uid := range s.groups {
		out = append(out, uid)
	}

	return out
}

type scopeKey struct{}

// WithScope returns a context carrying the scope.
func WithScope(ctx context.Context, scope *Scope) context.Context {
	return context.WithValue(ctx, scopeKey{}, scope)
}

// FromContext returns the scope of the request. A context without one is
// unrestricted: the role gates of the route decide, as they did before teams.
func FromContext(ctx context.Context) *Scope {
	if scope, ok := ctx.Value(scopeKey{}).(*Scope); ok && scope != nil {
		return scope
	}

	return Full()
}

// Store is the database access Resolve needs.
type Store interface {
	ListUserTeamLinks(
		ctx context.Context, orgUID, userUID string, entityType models.TeamEntityType,
	) ([]*models.TeamLink, error)
	ListCheckGroups(ctx context.Context, orgUID string) ([]*models.CheckGroup, error)
}

// Resolve computes a member's scope from their role and their teams.
func Resolve(ctx context.Context, store Store, orgUID, userUID string, role models.MemberRole) (*Scope, error) {
	if role.AtLeast(models.MemberRoleUser) {
		return Full(), nil
	}

	links, err := store.ListUserTeamLinks(ctx, orgUID, userUID, models.TeamEntityCheckGroup)
	if err != nil {
		return nil, fmt.Errorf("list team links: %w", err)
	}

	linked := make([]string, 0, len(links))
	for _, link := range links {
		if link.Access == models.TeamAccessEdit {
			linked = append(linked, link.EntityUID)
		}
	}

	if len(linked) == 0 {
		return None(), nil
	}

	groups, err := store.ListCheckGroups(ctx, orgUID)
	if err != nil {
		return nil, fmt.Errorf("list check groups: %w", err)
	}

	return ForLinkedGroups(groups, linked), nil
}

// ErrForbidden is returned when the scope does not cover the object a request
// changes. Handlers answer it with a 403.
var ErrForbidden = errors.New("your teams do not give you the edit right on this")
