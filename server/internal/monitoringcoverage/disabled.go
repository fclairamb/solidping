package monitoringcoverage

import (
	"context"
	"time"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// NoteHistoryTruncated is set on a disabled check whose oldest kept version is
// inside the period: only models.CheckVersionRetention versions are kept per
// check, and the time before that version is not counted.
const NoteHistoryTruncated = "history truncated: only the last 100 versions of a check are kept, " +
	"the time before the oldest one is not counted"

// DisabledInterval is one stretch of time a check was disabled. To is nil when
// the check was still disabled at the end of the period. From is clipped to
// the period: StartedBeforePeriod tells that it was disabled earlier, and then
// DisabledBy is unknown.
type DisabledInterval struct {
	From                time.Time  `json:"from"`
	To                  *time.Time `json:"to"`
	DisabledBy          string     `json:"disabledBy"`
	EnabledBy           string     `json:"enabledBy"`
	StartedBeforePeriod bool       `json:"startedBeforePeriod,omitempty"`
}

// DisabledCheck is a check that was disabled at some moment of the period.
type DisabledCheck struct {
	CheckUID          string `json:"checkUid"`
	Name              string `json:"name"`
	DisabledSeconds   int64  `json:"disabledSeconds"`
	CurrentlyDisabled bool   `json:"currentlyDisabled"`
	HistoryTruncated  bool   `json:"historyTruncated"`
	// HistoryStartsAt is the date of the oldest kept version when
	// HistoryTruncated: the time before it is not counted.
	HistoryStartsAt *time.Time         `json:"historyStartsAt,omitempty"`
	Notes           string             `json:"notes,omitempty"`
	Intervals       []DisabledInterval `json:"intervals"`
}

// disabledChecks replays each check's versions over the period. A check
// deleted during the period is not listed: it is not loaded.
func (d *orgData) disabledChecks(
	ctx context.Context, dbSvc db.Service, period Period, now time.Time,
) []DisabledCheck {
	actors := newActorDirectory(dbSvc, d.liveMembers)
	out := []DisabledCheck{}

	for _, check := range d.checks {
		if row := d.disabledCheck(ctx, actors, check, period, now); row != nil {
			out = append(out, *row)
		}
	}

	return out
}

//nolint:cyclop,funlen // one linear replay of a check's history
func (d *orgData) disabledCheck(
	ctx context.Context, actors *actorDirectory, check *models.Check, period Period, now time.Time,
) *DisabledCheck {
	row := &DisabledCheck{
		CheckUID: check.UID, Name: checkName(check), CurrentlyDisabled: !check.Enabled,
		Intervals: []DisabledInterval{},
	}

	// The state at the start of the period, and when that start is.
	enabled, start := true, period.From
	known := false

	var inPeriod []*models.CheckVersion

	for _, version := range d.versions[check.UID] {
		if version.CreatedAt.Before(period.From) {
			enabled, known = snapshotEnabled(version), true

			continue
		}

		inPeriod = append(inPeriod, version)
	}

	switch {
	case known:
	case len(inPeriod) > 0:
		// No version before the period: the check was created inside it (its
		// first version), or the versions before it were pruned.
		first := inPeriod[0]
		start = first.CreatedAt

		if first.Version > 1 && check.CreatedAt.Before(period.From) {
			historyStart := start.UTC()
			row.HistoryTruncated, row.Notes, row.HistoryStartsAt = true, NoteHistoryTruncated, &historyStart
		}
	default:
		// No version up to the end of the period: the current state held.
		enabled = check.Enabled
		if check.CreatedAt.After(start) {
			start = check.CreatedAt
		}
	}

	var open *DisabledInterval

	if !enabled && start.Before(period.To) {
		open = &DisabledInterval{From: start, StartedBeforePeriod: known}
	}

	for _, version := range inPeriod {
		next := snapshotEnabled(version)
		if next == enabled {
			continue
		}

		actor := actors.name(ctx, version)
		changedAt := version.CreatedAt

		if next {
			if open != nil {
				open.To, open.EnabledBy = &changedAt, actor
				row.Intervals = append(row.Intervals, *open)
				open = nil
			}
		} else {
			open = &DisabledInterval{From: changedAt, DisabledBy: actor}
		}

		enabled = next
	}

	if open != nil {
		row.Intervals = append(row.Intervals, *open)
	}

	if len(row.Intervals) == 0 {
		return nil
	}

	end := period.To
	if now.Before(end) {
		end = now
	}

	for i := range row.Intervals {
		until := end
		if row.Intervals[i].To != nil {
			until = *row.Intervals[i].To
		}

		if until.After(row.Intervals[i].From) {
			row.DisabledSeconds += int64(until.Sub(row.Intervals[i].From) / time.Second)
		}

		row.Intervals[i].From = row.Intervals[i].From.UTC()
	}

	return row
}

// snapshotEnabled reads the enabled flag of a version snapshot. A snapshot
// without it is read as enabled, the default of a new check.
func snapshotEnabled(version *models.CheckVersion) bool {
	value, ok := version.Snapshot["enabled"].(bool)

	return !ok || value
}

// actorDirectory names the author of a version: the user's email, or the
// version origin when there is no user.
type actorDirectory struct {
	db    db.Service
	cache map[string]string
}

func newActorDirectory(dbSvc db.Service, members map[string]*models.OrganizationMember) *actorDirectory {
	cache := make(map[string]string, len(members))
	for uid, member := range members {
		cache[uid] = member.User.Email
	}

	return &actorDirectory{db: dbSvc, cache: cache}
}

func (a *actorDirectory) name(ctx context.Context, version *models.CheckVersion) string {
	if version.ActorUserUID == nil || *version.ActorUserUID == "" {
		return string(version.Origin)
	}

	uid := *version.ActorUserUID
	if email, ok := a.cache[uid]; ok {
		return email
	}

	// A former member: look the user up once. A user gone for good is named by
	// the origin of the change.
	email := string(version.Origin)
	if user, err := a.db.GetUser(ctx, uid); err == nil && user != nil {
		email = user.Email
	}

	a.cache[uid] = email

	return email
}
