package db

import "github.com/fclairamb/solidping/server/internal/db/models"

// CheckStatsScope is the filter the dashboard's stats queries apply
// (GetCheckStatusCounts, GetMatchingChecksAvailability; spec 2026-12-18-12):
// the caller's list filter, nil for none, with the internal switch forced to
// its default so the scope stays the non-internal checks the list shows by
// default, whatever the caller set. Paging and ordering fields are dropped as
// they mean nothing to an aggregate.
func CheckStatsScope(filter *models.ListChecksFilter) *models.ListChecksFilter {
	if filter == nil {
		return &models.ListChecksFilter{}
	}

	return &models.ListChecksFilter{
		Labels:         filter.Labels,
		CheckGroupUID:  filter.CheckGroupUID,
		Query:          filter.Query,
		Types:          filter.Types,
		Statuses:       filter.Statuses,
		StatusDisabled: filter.StatusDisabled,
		Sample:         filter.Sample,
		ExcludeUIDs:    filter.ExcludeUIDs,
	}
}
