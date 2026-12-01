package statuspages

import (
	"context"
	"log/slog"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// RegionLabel is the public, display-only part of a region definition. Nothing
// else about a region (capabilities, agents) ever reaches the public page.
type RegionLabel struct {
	Name  string
	Emoji string
}

// RegionLabelProvider resolves region display labels for an org, keyed by the
// STORED region key: the cloud slug (`eu-west`) or `@<slug>` for a private
// location.
type RegionLabelProvider interface {
	RegionLabels(ctx context.Context, orgUID string) (map[string]RegionLabel, error)
}

// SetRegionLabelProvider overrides the provider (tests).
func (s *Service) SetRegionLabelProvider(p RegionLabelProvider) {
	s.regionLabels = p
}

// regionsLabelProvider is the default provider, over the regions service.
type regionsLabelProvider struct {
	svc *regions.Service
}

func newRegionsLabelProvider(dbService db.Service) RegionLabelProvider {
	return regionsLabelProvider{svc: regions.NewService(dbService)}
}

func (p regionsLabelProvider) RegionLabels(ctx context.Context, orgUID string) (map[string]RegionLabel, error) {
	global, err := p.svc.GetGlobalRegions(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // logged by the caller
	}

	custom, err := p.svc.GetOrgCustomRegions(ctx, orgUID)
	if err != nil {
		return nil, err //nolint:wrapcheck // logged by the caller
	}

	// No capacity hint: the summed lengths could overflow, and the map grows on its own.
	labels := make(map[string]RegionLabel)
	for idx := range global {
		def := &global[idx]
		labels[def.Slug] = RegionLabel{Name: def.Name, Emoji: def.Emoji}
	}

	for idx := range custom {
		def := &custom[idx]
		labels[regions.PrivateRegionSlug(def.Slug)] = RegionLabel{Name: def.Name, Emoji: def.Emoji}
	}

	return labels, nil
}

// forEachSeries calls visit on every response-time series of the page.
func forEachSeries(sections []StatusPageSectionResponse, visit func(series *ResponseTimeSeries)) {
	for i := range sections {
		for j := range sections[i].Resources {
			data := sections[i].Resources[j].Availability
			if data == nil {
				continue
			}

			for k := range data.ResponseTimeSeries {
				visit(&data.ResponseTimeSeries[k])
			}
		}
	}
}

// applyRegionLabels fills regionName / regionEmoji on every response-time
// series of the page, resolving the labels once per page view. A lookup
// failure never fails the page: series keep their slug only.
func (s *Service) applyRegionLabels(ctx context.Context, orgUID string, sections []StatusPageSectionResponse) {
	if s.regionLabels == nil {
		return
	}

	hasSeries := false

	forEachSeries(sections, func(*ResponseTimeSeries) { hasSeries = true })

	if !hasSeries {
		return
	}

	labels, err := s.regionLabels.RegionLabels(ctx, orgUID)
	if err != nil {
		logLoadFailure(ctx, slog.LevelWarn, "Failed to load region labels for status page", err)

		return
	}

	forEachSeries(sections, func(series *ResponseTimeSeries) {
		if series.Region == nil {
			return
		}

		label, ok := labels[*series.Region]
		if !ok || strings.TrimSpace(label.Name) == "" {
			return
		}

		name := label.Name
		series.RegionName = &name

		if label.Emoji != "" {
			emoji := label.Emoji
			series.RegionEmoji = &emoji
		}
	})
}
