package statuspages

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/regions"
)

var errLabelLookup = errors.New("boom")

type fakeRegionLabels struct {
	labels map[string]RegionLabel
	err    error
	calls  int
}

func (f *fakeRegionLabels) RegionLabels(context.Context, string) (map[string]RegionLabel, error) {
	f.calls++

	return f.labels, f.err
}

func labelTestSections(keys ...string) []StatusPageSectionResponse {
	resources := make([]StatusPageResourceResponse, 0, len(keys))

	for _, key := range keys {
		series := ResponseTimeSeries{}
		if key != "" {
			value := key
			series.Region = &value
		}

		resources = append(resources, StatusPageResourceResponse{
			Availability: &ResourceAvailabilityData{ResponseTimeSeries: []ResponseTimeSeries{series}},
		})
	}

	return []StatusPageSectionResponse{{Resources: resources}}
}

func TestApplyRegionLabels(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	fake := &fakeRegionLabels{labels: map[string]RegionLabel{
		"eu-west":    {Name: "Europe West", Emoji: "EU"},
		"@paris-dc":  {Name: "Paris DC", Emoji: "P"},
		"@no-name":   {Name: " ", Emoji: "X"},
		"@only-name": {Name: "Only"},
	}}
	svc := &Service{regionLabels: fake}
	sections := labelTestSections("eu-west", "@paris-dc", "@gone", "@no-name", "@only-name", "")

	svc.applyRegionLabels(t.Context(), "org", sections)

	get := func(i int) ResponseTimeSeries { return sections[0].Resources[i].Availability.ResponseTimeSeries[0] }

	r.Equal(1, fake.calls, "resolved once per page view")
	r.Equal("Europe West", *get(0).RegionName)
	r.Equal("EU", *get(0).RegionEmoji)
	r.Equal("Paris DC", *get(1).RegionName)
	r.Equal("eu-west", *get(0).Region, "key unchanged")
	r.Nil(get(2).RegionName, "unknown key")
	r.Nil(get(3).RegionName, "empty name")
	r.Nil(get(3).RegionEmoji)
	r.Equal("Only", *get(4).RegionName)
	r.Nil(get(4).RegionEmoji)
	r.Nil(get(5).RegionName, "no region")
}

func TestApplyRegionLabelsLookupFailureKeepsSlugs(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc := &Service{regionLabels: &fakeRegionLabels{err: errLabelLookup}}
	sections := labelTestSections("eu-west")

	svc.applyRegionLabels(t.Context(), "org", sections)

	series := sections[0].Resources[0].Availability.ResponseTimeSeries[0]
	r.Equal("eu-west", *series.Region)
	r.Nil(series.RegionName)
}

func TestDefaultRegionLabelProviderCloudAndPrivate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, _, org := memoTestSetup(t)

	r.NoError(regions.NewService(svc.db).SetOrgCustomRegions(ctx, org.UID, []regions.RegionDefinition{
		{Slug: "paris-dc", Name: "Paris DC", Emoji: "P"},
	}))

	global, err := regions.NewService(svc.db).GetGlobalRegions(ctx)
	r.NoError(err)
	r.NotEmpty(global)

	sections := labelTestSections(global[0].Slug, "@paris-dc", "@missing")
	svc.applyRegionLabels(ctx, org.UID, sections)

	get := func(i int) ResponseTimeSeries { return sections[0].Resources[i].Availability.ResponseTimeSeries[0] }

	r.Equal(global[0].Name, *get(0).RegionName)
	r.Equal("Paris DC", *get(1).RegionName)
	r.Equal("P", *get(1).RegionEmoji)
	r.Nil(get(2).RegionName)
}
