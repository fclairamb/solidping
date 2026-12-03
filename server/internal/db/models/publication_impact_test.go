package models

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestComponentImpactLevels(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.True(ComponentImpactMajor.IsValid())
	r.False(ComponentImpact("bogus").IsValid())
	r.Equal(-1, ComponentImpact("bogus").Rank())
	r.Less(ComponentImpactDegraded.Rank(), ComponentImpactPartial.Rank())
	r.Less(ComponentImpactPartial.Rank(), ComponentImpactMajor.Rank())

	r.Equal(ComponentImpactMajor, WorseImpact(ComponentImpactPartial, ComponentImpactMajor))
	r.Equal(ComponentImpactPartial, WorseImpact(ComponentImpactPartial, ComponentImpactDegraded))

	r.Equal(ComponentImpactOperational, GroupImpact(0, 3))
	r.Equal(ComponentImpactOperational, GroupImpact(1, 0))
	r.Equal(ComponentImpactPartial, GroupImpact(1, 3))
	r.Equal(ComponentImpactMajor, GroupImpact(3, 3))

	r.Equal(PageStatusOperational, ComponentImpactOperational.PageStatus())
	r.Equal(PageStatusDegraded, ComponentImpactDegraded.PageStatus())
	r.Equal(PageStatusPartial, ComponentImpactPartial.PageStatus())
	r.Equal(PageStatusDown, ComponentImpactMajor.PageStatus())
	r.Equal(PageStatusOperational, ComponentImpact("bogus").PageStatus())

	startedAt := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	row := NewIncidentPublicationImpact("org", "pub", "res", ComponentImpactMajor, startedAt)
	r.Equal(ComponentImpactOperational, row.PreviousImpact)
	r.Nil(row.EndedAt)
}

func TestRollupUsesTheDeclaredImpact(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	impact := func(c ComponentImpact) *ComponentImpact { return &c }

	// A declared partial outage on a green check rolls the page up to partial.
	status, counts := RollupPageStatus([]PageResourceStatus{
		{Status: CheckStatusUp},
		{Status: CheckStatusUp, Impact: impact(ComponentImpactPartial)},
	})
	r.Equal(PageStatusPartial, status)
	r.Equal(1, counts.Partial)
	r.Equal(1, counts.Operational)

	// A declared major outage is down, whatever the check says.
	status, counts = RollupPageStatus([]PageResourceStatus{
		{Status: CheckStatusUp, Impact: impact(ComponentImpactMajor)},
		{Status: CheckStatusUp, Impact: impact(ComponentImpactPartial)},
	})
	r.Equal(PageStatusDown, status)
	r.Equal(1, counts.Down)

	// A declared degraded level on a down check: the declaration wins.
	status, counts = RollupPageStatus([]PageResourceStatus{
		{Status: CheckStatusDown, Impact: impact(ComponentImpactDegraded)},
	})
	r.Equal(PageStatusDegraded, status)
	r.Equal(1, counts.Degraded)

	// An operational declaration falls back to the live status.
	status, _ = RollupPageStatus([]PageResourceStatus{
		{Status: CheckStatusDown, Impact: impact(ComponentImpactOperational)},
	})
	r.Equal(PageStatusDown, status)
}
