package checkerdef

import "context"

type organizationUIDKey struct{}

// WithOrganizationUID returns a context carrying the UID of the organization
// that owns the check being executed. The worker sets it; a checker that
// resolves an org-scoped reference (a freebox or kubernetes connection) hands
// it to its resolver, which must refuse a row of another organization.
func WithOrganizationUID(ctx context.Context, orgUID string) context.Context {
	return context.WithValue(ctx, organizationUIDKey{}, orgUID)
}

// OrganizationUIDFrom returns the UID WithOrganizationUID put on ctx, or "".
// A resolver must treat "" as "no organization" and refuse, never as "any".
func OrganizationUIDFrom(ctx context.Context) string {
	uid, _ := ctx.Value(organizationUIDKey{}).(string)

	return uid
}
