package checksleep

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

func TestSleepDiscoverPages(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	checker := &SleepChecker{}
	cfg := &SleepConfig{SleepMs: 1, DiscoverCount: 450, DiscoverLabelSuffix: " (renamed)"}

	var (
		cursor string
		pages  int
		keys   []string
	)

	for {
		page, err := checker.Discover(ctx, cfg, cursor)
		r.NoError(err)
		r.NoError(checkerdef.ValidateFindings(page.Items))

		pages++

		for _, item := range page.Items {
			keys = append(keys, item.Key)
		}

		if page.Next == "" {
			break
		}

		cursor = page.Next
	}

	r.Equal(3, pages)
	r.Len(keys, 450)
	r.Equal("thing-0001", keys[0])
	r.Equal("thing-0450", keys[449])

	page, err := checker.Discover(ctx, cfg, "")
	r.NoError(err)
	r.Equal("thing-0001 (renamed)", page.Items[0].Label)

	empty, err := checker.Discover(ctx, &SleepConfig{SleepMs: 1}, "")
	r.NoError(err)
	r.Empty(empty.Items)
	r.Empty(empty.Next)

	_, err = checker.Discover(ctx, cfg, "nope")
	r.Error(err)

	_, err = checker.Discover(ctx, cfg, "-1")
	r.Error(err)
}

func TestSleepDiscoverConfig(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	cfg := &SleepConfig{}
	r.NoError(cfg.FromMap(map[string]any{"sleep_ms": float64(5), "discoverCount": float64(3), "discoverLabelSuffix": "x"}))
	r.Equal(3, cfg.DiscoverCount)
	r.Equal(map[string]any{"sleep_ms": 5, "discoverCount": 3, "discoverLabelSuffix": "x"}, cfg.GetConfig())

	r.Error((&SleepConfig{}).FromMap(map[string]any{"discoverCount": "3"}))
	r.Error((&SleepConfig{}).FromMap(map[string]any{"discoverLabelSuffix": 3}))

	spec := &checkerdef.CheckSpec{Config: map[string]any{"sleep_ms": float64(5), "discoverCount": float64(-1)}}
	r.Error((&SleepChecker{}).Validate(spec))

	_, err := (&SleepChecker{}).Discover(t.Context(), &wrongConfig{}, "")
	r.Error(err)
}

type wrongConfig struct{}

func (*wrongConfig) FromMap(map[string]any) error { return nil }
func (*wrongConfig) GetConfig() map[string]any    { return nil }
