package checks_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// TestRegionConfig covers the dashboard's cloud-region editor (spec
// 2026-12-14-01): rename and add freely, refuse to remove a region in use.
func TestRegionConfig(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	svc, _, org := newRegionHealthService(t)

	config, err := svc.GetRegionConfig(ctx)
	r.NoError(err)
	r.Len(config.Regions, 2)
	r.Empty(config.DefaultRegions)

	createRegionCheck(t, svc, org.Slug, []string{"healthy"})

	// Rename "healthy", drop the unused region, add one, and set a default.
	config, err = svc.SetRegionConfig(ctx, &checks.RegionConfig{
		Regions: []regions.RegionDefinition{
			{Slug: "healthy", Emoji: "🇫🇷", Name: "Paris"},
			{Slug: "tokyo", Emoji: "🇯🇵", Name: "Tokyo"},
		},
		DefaultRegions: []string{"healthy"},
	})
	r.NoError(err)
	r.Equal([]regions.RegionDefinition{
		{Slug: "healthy", Emoji: "🇫🇷", Name: "Paris"},
		{Slug: "tokyo", Emoji: "🇯🇵", Name: "Tokyo"},
	}, config.Regions)
	r.Equal([]string{"healthy"}, config.DefaultRegions)

	// "healthy" is named by a check: removing it would strand it.
	_, err = svc.SetRegionConfig(ctx, &checks.RegionConfig{
		Regions: []regions.RegionDefinition{{Slug: "tokyo", Name: "Tokyo"}},
	})
	r.ErrorIs(err, checks.ErrRegionInUse)
	r.Contains(err.Error(), "healthy")

	// A default must name a listed region.
	_, err = svc.SetRegionConfig(ctx, &checks.RegionConfig{
		Regions:        []regions.RegionDefinition{{Slug: "healthy"}, {Slug: "tokyo"}},
		DefaultRegions: []string{"nowhere"},
	})
	r.ErrorIs(err, regions.ErrUnknownRegion)

	// Nothing above changed the stored list.
	config, err = svc.GetRegionConfig(ctx)
	r.NoError(err)
	r.Len(config.Regions, 2)
	r.Equal("Paris", config.Regions[0].Name)
}

// TestRegionConfigHandler maps every outcome of the region editor onto its
// HTTP status.
func TestRegionConfigHandler(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, _, org := newRegionHealthService(t)
	handler := checks.NewHandler(svc, &config.Config{})

	createRegionCheck(t, svc, org.Slug, []string{"healthy"})

	call := func(method, body string) int {
		req := httptest.NewRequestWithContext(
			t.Context(), method, "/api/v1/system/regions", strings.NewReader(body))
		rec := httptest.NewRecorder()

		if method == http.MethodGet {
			r.NoError(handler.GetRegionConfig(rec, req))
		} else {
			r.NoError(handler.SetRegionConfig(rec, req))
		}

		return rec.Code
	}

	tests := []struct {
		name   string
		method string
		body   string
		want   int
	}{
		{"read", http.MethodGet, "", http.StatusOK},
		{"invalid JSON", http.MethodPut, "{", http.StatusUnprocessableEntity},
		{"empty list", http.MethodPut, `{"regions":[]}`, http.StatusUnprocessableEntity},
		{"bad slug", http.MethodPut, `{"regions":[{"slug":"@office"}]}`, http.StatusUnprocessableEntity},
		{
			"duplicate slug", http.MethodPut,
			`{"regions":[{"slug":"healthy"},{"slug":"healthy"}]}`,
			http.StatusUnprocessableEntity,
		},
		{
			"unknown default", http.MethodPut,
			`{"regions":[{"slug":"healthy"},{"slug":"dark-unused"}],"defaultRegions":["nowhere"]}`,
			http.StatusUnprocessableEntity,
		},
		{"region in use", http.MethodPut, `{"regions":[{"slug":"dark-unused"}]}`, http.StatusConflict},
		{
			"saved", http.MethodPut,
			`{"regions":[{"slug":"healthy","name":"Paris"}],"defaultRegions":["healthy"]}`,
			http.StatusOK,
		},
	}

	for _, tc := range tests {
		r.Equalf(tc.want, call(tc.method, tc.body), tc.name)
	}
}
