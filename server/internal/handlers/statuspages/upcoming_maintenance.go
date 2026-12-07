package statuspages

import (
	"context"
	"log/slog"
	"sort"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

const (
	// maintenanceBlockMax caps the entries of each maintenance block.
	maintenanceBlockMax = 10
	// upcomingOccurrencesPerWindow is how many occurrences of a window are
	// expanded to find the next one that has not started.
	upcomingOccurrencesPerWindow = 2
	hoursPerDay                  = 24 * time.Hour
)

// PublicMaintenance is one announced maintenance occurrence on a public page.
type PublicMaintenance struct {
	// UID is the maintenance window UID (a recurring window repeats it).
	UID   string `json:"uid"`
	Title string `json:"title"`
	// Description is operator-authored plain text; omitted when empty.
	Description string    `json:"description,omitempty"`
	StartsAt    time.Time `json:"startsAt"`
	EndsAt      time.Time `json:"endsAt"`
	// Active is true while the occurrence is in progress.
	Active bool `json:"active"`
	// AffectedResources are the page's own public resource names the window
	// targets; a resource the page does not show never appears. May be empty:
	// a window published on a page that shows none of its checks is legitimate.
	AffectedResources []string `json:"affectedResources"`
}

// PublicMaintenanceBlocks are the three maintenance blocks of a public page
// (spec 2026-12-01-03). Every list is always present (possibly empty).
type PublicMaintenanceBlocks struct {
	// Ongoing are the occurrences in progress now (always shown).
	Ongoing []PublicMaintenance `json:"ongoing"`
	// Upcoming holds each window's next occurrence starting within the page's
	// maintenanceUpcomingDays (empty when that is 0).
	Upcoming []PublicMaintenance `json:"upcoming"`
	// Past holds each window's last occurrence that ended within the page's
	// maintenancePastDays (empty when that is 0).
	Past []PublicMaintenance `json:"past"`
}

// legacyUpcoming is the pre-0.61 `upcomingMaintenance` list (ongoing then
// upcoming), still emitted for one minor version for cached status0 bundles.
func (b *PublicMaintenanceBlocks) legacyUpcoming() []PublicMaintenance {
	if b == nil {
		return nil
	}

	var out []PublicMaintenance

	out = append(out, b.Ongoing...)
	out = append(out, b.Upcoming...)

	if len(out) > maintenanceBlockMax {
		out = out[:maintenanceBlockMax]
	}

	return out
}

// loadMaintenance computes the page's maintenance blocks from the windows
// published on it (explicit link only) and the already-enriched sections. A
// lookup failure never fails the page.
func (s *Service) loadMaintenance(
	ctx context.Context, page *models.StatusPage, sections []StatusPageSectionResponse, now time.Time,
) *PublicMaintenanceBlocks {
	empty := &PublicMaintenanceBlocks{
		Ongoing: []PublicMaintenance{}, Upcoming: []PublicMaintenance{}, Past: []PublicMaintenance{},
	}

	windows, err := s.db.ListMaintenanceWindowsForStatusPage(ctx, page.UID)
	if err != nil {
		logLoadFailure(ctx, slog.LevelError, "Failed to load maintenance windows for status page",
			err, "statusPageUID", page.UID)

		return empty
	}

	if len(windows) == 0 {
		return empty
	}

	byWindow := make(map[string]*models.MaintenanceWindow, len(windows))
	for _, w := range windows {
		byWindow[w.UID] = w
	}

	names := s.affectedResourceNames(ctx, sections, byWindow)

	return buildMaintenanceBlocks(
		byWindow, names, now, page.MaintenanceUpcomingDays, page.MaintenancePastDays)
}

// affectedResourceNames maps each published window to the public names of the
// page's resources it targets (directly, through a group, or through a member
// of an aggregate).
func (s *Service) affectedResourceNames(
	ctx context.Context, sections []StatusPageSectionResponse, published map[string]*models.MaintenanceWindow,
) map[string][]string {
	names := make(map[string][]string)

	for i := range sections {
		for j := range sections[i].Resources {
			resource := &sections[i].Resources[j]
			if resource.Check == nil || resource.Check.disabled {
				continue
			}

			name := resourcePublicName(resource)
			if name == "" {
				continue
			}

			var (
				windows []*models.MaintenanceWindow
				err     error
			)

			switch {
			case resource.aggregate:
				windows, err = s.aggregateMaintenanceWindows(ctx, resource.aggregateMembers)
			case resource.CheckGroupUID != nil:
				windows, err = s.db.ListMaintenanceWindowsForCheckGroup(ctx, *resource.CheckGroupUID)
			case resource.CheckUID != nil:
				windows, err = s.db.ListMaintenanceWindowsForCheck(ctx, *resource.CheckUID)
			}

			if err != nil {
				logLoadFailure(ctx, slog.LevelError, "Failed to load maintenance windows for status page",
					err, "resourceUID", resource.UID)

				continue
			}

			for _, w := range windows {
				if _, ok := published[w.UID]; ok && !containsString(names[w.UID], name) {
					names[w.UID] = append(names[w.UID], name)
				}
			}
		}
	}

	return names
}

// buildMaintenanceBlocks selects, per window, at most one occurrence for each
// block: the one in progress, the next one starting within upcomingDays and
// the last one that ended within pastDays (0 hides the block).
func buildMaintenanceBlocks(
	byWindow map[string]*models.MaintenanceWindow, names map[string][]string, now time.Time,
	upcomingDays, pastDays int,
) *PublicMaintenanceBlocks {
	blocks := &PublicMaintenanceBlocks{
		Ongoing: []PublicMaintenance{}, Upcoming: []PublicMaintenance{}, Past: []PublicMaintenance{},
	}
	upcomingEnd := now.Add(time.Duration(upcomingDays) * hoursPerDay)
	pastStart := now.Add(-time.Duration(pastDays) * hoursPerDay)

	for uid, window := range byWindow {
		entry := func(occ *models.Occurrence, active bool) PublicMaintenance {
			out := PublicMaintenance{
				UID:               uid,
				Title:             window.Title,
				StartsAt:          occ.StartAt,
				EndsAt:            occ.EndAt,
				Active:            active,
				AffectedResources: append([]string{}, names[uid]...),
			}
			if window.Description != nil {
				out.Description = *window.Description
			}

			return out
		}

		occurrences := models.NextOccurrences(window, now, upcomingOccurrencesPerWindow)
		for i := range occurrences {
			occ := &occurrences[i]

			if !occ.StartAt.After(now) {
				blocks.Ongoing = append(blocks.Ongoing, entry(occ, true))

				continue
			}

			if upcomingDays > 0 && !occ.StartAt.After(upcomingEnd) {
				blocks.Upcoming = append(blocks.Upcoming, entry(occ, false))
			}

			// At most one upcoming occurrence per window.
			break
		}

		if pastDays > 0 {
			if prev := models.PreviousOccurrence(window, now); prev != nil && !prev.EndAt.Before(pastStart) {
				blocks.Past = append(blocks.Past, entry(prev, false))
			}
		}
	}

	sortMaintenance(blocks.Ongoing, true)
	sortMaintenance(blocks.Upcoming, true)
	sortMaintenance(blocks.Past, false)

	blocks.Ongoing = capMaintenance(blocks.Ongoing)
	blocks.Upcoming = capMaintenance(blocks.Upcoming)
	blocks.Past = capMaintenance(blocks.Past)

	return blocks
}

// sortMaintenance orders by start time (ascending for ongoing and upcoming,
// most recent first for past), with the UID as a stable tie-break.
func sortMaintenance(list []PublicMaintenance, ascending bool) {
	sort.Slice(list, func(left, right int) bool {
		if !list[left].StartsAt.Equal(list[right].StartsAt) {
			if ascending {
				return list[left].StartsAt.Before(list[right].StartsAt)
			}

			return list[left].StartsAt.After(list[right].StartsAt)
		}

		return list[left].UID < list[right].UID
	})
}

func capMaintenance(list []PublicMaintenance) []PublicMaintenance {
	if len(list) > maintenanceBlockMax {
		return list[:maintenanceBlockMax]
	}

	return list
}

func resourcePublicName(resource *StatusPageResourceResponse) string {
	if resource.PublicName != nil && *resource.PublicName != "" {
		return *resource.PublicName
	}

	if resource.Check != nil && resource.Check.Name != nil {
		return *resource.Check.Name
	}

	return ""
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}

	return false
}

// aggregateMaintenanceWindows returns the windows covering any member of an
// aggregate (a window on the member itself or on its group), each once.
func (s *Service) aggregateMaintenanceWindows(
	ctx context.Context, memberUIDs []string,
) ([]*models.MaintenanceWindow, error) {
	seen := make(map[string]struct{})

	var out []*models.MaintenanceWindow

	for _, checkUID := range memberUIDs {
		windows, err := s.db.ListMaintenanceWindowsForCheck(ctx, checkUID)
		if err != nil {
			return nil, err
		}

		for _, window := range windows {
			if _, dup := seen[window.UID]; dup {
				continue
			}

			seen[window.UID] = struct{}{}
			out = append(out, window)
		}
	}

	return out, nil
}
