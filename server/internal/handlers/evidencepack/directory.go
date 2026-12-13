package evidencepack

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/csvsafe"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// directory resolves the uids the pack mentions into names, once each.
type directory struct {
	db     db.Service
	orgUID string

	users    map[string]string
	checks   map[string]string
	groups   map[string]string
	channels map[string]string
	policies map[string]string

	groupsLoaded   bool
	policiesLoaded bool
}

func newDirectory(dbService db.Service, orgUID string) *directory {
	return &directory{
		db: dbService, orgUID: orgUID,
		users: map[string]string{}, checks: map[string]string{}, groups: map[string]string{},
		channels: map[string]string{}, policies: map[string]string{},
	}
}

// user returns the email of a user uid. A value that is not a known user (the
// "system" or "auto" markers incidents record) is returned as is.
func (d *directory) user(ctx context.Context, uid *string) string {
	if uid == nil || *uid == "" {
		return ""
	}

	if label, ok := d.users[*uid]; ok {
		return label
	}

	label := *uid
	if user, err := d.db.GetUser(ctx, *uid); err == nil && user != nil && user.Email != "" {
		label = user.Email
	}

	d.users[*uid] = label

	return label
}

// checkName returns a check's name, falling back to its slug then its uid; a
// deleted check is still named.
func (d *directory) checkName(ctx context.Context, uid string) string {
	if uid == "" {
		return ""
	}

	if name, ok := d.checks[uid]; ok {
		return name
	}

	name := uid
	if check, err := d.db.GetCheckIncludingDeleted(ctx, d.orgUID, uid); err == nil && check != nil {
		name = displayName(check)
	}

	d.checks[uid] = name

	return name
}

func displayName(check *models.Check) string {
	switch {
	case check.Name != nil && *check.Name != "":
		return *check.Name
	case check.Slug != nil && *check.Slug != "":
		return *check.Slug
	default:
		return check.UID
	}
}

func (d *directory) groupName(ctx context.Context, uid string) string {
	if !d.groupsLoaded {
		d.groupsLoaded = true

		if groups, err := d.db.ListCheckGroups(ctx, d.orgUID); err == nil {
			for _, group := range groups {
				d.groups[group.UID] = group.Name
			}
		}
	}

	if name, ok := d.groups[uid]; ok {
		return name
	}

	return uid
}

func (d *directory) policyName(ctx context.Context, uid string) string {
	if !d.policiesLoaded {
		d.policiesLoaded = true

		if policies, err := d.db.ListEscalationPolicies(ctx, d.orgUID); err == nil {
			for _, policy := range policies {
				d.policies[policy.UID] = policy.Name
			}
		}
	}

	if name, ok := d.policies[uid]; ok {
		return name
	}

	return uid
}

func (d *directory) channelName(ctx context.Context, uid string) string {
	if name, ok := d.channels[uid]; ok {
		return name
	}

	name := uid
	if channel, err := d.db.GetChannel(ctx, uid); err == nil && channel != nil {
		name = channel.Name
	}

	d.channels[uid] = name

	return name
}

// utc formats an instant for a CSV: RFC 3339, UTC, empty when absent.
func utc(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}

	return value.UTC().Format(time.RFC3339)
}

func seconds(from time.Time, to *time.Time) string {
	if to == nil {
		return ""
	}

	return strconv.FormatInt(int64(to.Sub(from).Seconds()), 10)
}

// safeRecord neutralizes every cell against spreadsheet formula injection.
func safeRecord(record []string) []string {
	for i, cell := range record {
		record[i] = csvsafe.Neutralize(cell)
	}

	return record
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func joinSorted(values []string) string {
	return strings.Join(values, ";")
}
