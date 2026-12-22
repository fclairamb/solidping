package checkerdef_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

func TestDiscoverySettingsFrom(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		config  map[string]any
		want    checkerdef.DiscoverySettings
		wantErr string
	}{
		{name: "absent", config: map[string]any{"host": "x"}},
		{name: "null", config: map[string]any{"discovery": nil}},
		{
			name:   "defaults",
			config: map[string]any{"discovery": map[string]any{}},
			want: checkerdef.DiscoverySettings{
				Present: true, Enabled: true, Period: 15 * time.Minute, Schedule: "periodic",
				AutoCreate: "off",
			},
		},
		{
			name: "all set",
			config: map[string]any{"discovery": map[string]any{
				"enabled": false, "period": "1h", "goneAfter": float64(4),
			}},
			want: checkerdef.DiscoverySettings{
				Present: true, Period: time.Hour, GoneAfter: 4, Schedule: "periodic",
				AutoCreate: "off",
			},
		},
		{
			name:   "int goneAfter",
			config: map[string]any{"discovery": map[string]any{"goneAfter": 30}},
			want: checkerdef.DiscoverySettings{
				Present: true, Enabled: true, Period: 15 * time.Minute, GoneAfter: 30, Schedule: "periodic", AutoCreate: "off",
			},
		},
		{
			name:   "int64 goneAfter",
			config: map[string]any{"discovery": map[string]any{"goneAfter": int64(1)}},
			want: checkerdef.DiscoverySettings{
				Present: true, Enabled: true, Period: 15 * time.Minute, GoneAfter: 1, Schedule: "periodic", AutoCreate: "off",
			},
		},
		{name: "not an object", config: map[string]any{"discovery": true}, wantErr: "must be an object"},
		{name: "bad enabled", config: disc(map[string]any{"enabled": "yes"}), wantErr: "boolean"},
		{name: "period not a string", config: disc(map[string]any{"period": 5}), wantErr: "duration string"},
		{name: "period unparsable", config: disc(map[string]any{"period": "soon"}), wantErr: "period"},
		{name: "period too short", config: disc(map[string]any{"period": "4m"}), wantErr: "between"},
		{name: "period too long", config: disc(map[string]any{"period": "25h"}), wantErr: "between"},
		{name: "goneAfter zero", config: disc(map[string]any{"goneAfter": float64(0)}), wantErr: "between"},
		{name: "goneAfter 31", config: disc(map[string]any{"goneAfter": float64(31)}), wantErr: "between"},
		{name: "goneAfter fraction", config: disc(map[string]any{"goneAfter": 1.5}), wantErr: "integer"},
		{name: "goneAfter string", config: disc(map[string]any{"goneAfter": "2"}), wantErr: "integer"},
		{name: "unknown field", config: disc(map[string]any{"every": "1h"}), wantErr: "unknown field"},
		{
			name:   "manual",
			config: disc(map[string]any{"schedule": "manual"}),
			want: checkerdef.DiscoverySettings{
				Present: true, Enabled: true, Period: 15 * time.Minute, Schedule: checkerdef.DiscoveryScheduleManual,
				AutoCreate: "off",
			},
		},
		{
			name:   "periodic written out",
			config: disc(map[string]any{"schedule": "periodic", "period": "1h"}),
			want: checkerdef.DiscoverySettings{
				Present: true, Enabled: true, Period: time.Hour, Schedule: "periodic",
				AutoCreate: "off",
			},
		},
		{name: "unknown schedule", config: disc(map[string]any{"schedule": "hourly"}), wantErr: "schedule must be"},
		{name: "schedule not a string", config: disc(map[string]any{"schedule": true}), wantErr: "schedule must be"},
		{
			name:   "autoCreate and address",
			config: disc(map[string]any{"autoCreate": "all", "address": "docker.acme.com"}),
			want: checkerdef.DiscoverySettings{
				Present: true, Enabled: true, Period: 15 * time.Minute, Schedule: "periodic",
				AutoCreate: "all", Address: "docker.acme.com",
			},
		},
		{
			name:   "address as an IPv6",
			config: disc(map[string]any{"autoCreate": "labeled", "address": "fd00::1"}),
			want: checkerdef.DiscoverySettings{
				Present: true, Enabled: true, Period: 15 * time.Minute, Schedule: "periodic",
				AutoCreate: "labeled", Address: "fd00::1",
			},
		},
		{name: "unknown autoCreate", config: disc(map[string]any{"autoCreate": "some"}), wantErr: "autoCreate must be"},
		{name: "autoCreate not a string", config: disc(map[string]any{"autoCreate": true}), wantErr: "autoCreate must be"},
		{name: "address not a string", config: disc(map[string]any{"address": 12}), wantErr: "address must be a string"},
		{
			name: "address with a scheme", config: disc(map[string]any{"address": "http://acme.com"}),
			wantErr: "without scheme",
		},
		{name: "address with a port", config: disc(map[string]any{"address": "acme.com:80"}), wantErr: "without scheme"},
		{
			name: "address too long", config: disc(map[string]any{"address": strings.Repeat("a", 254)}),
			wantErr: "without scheme",
		},
		{
			name:    "manual with autoCreate",
			config:  disc(map[string]any{"schedule": "manual", "autoCreate": "all"}),
			wantErr: "autoCreate \"all\" cannot be set with schedule \"manual\"",
		},
		{
			name:    "manual with period",
			config:  disc(map[string]any{"schedule": "manual", "period": "1h"}),
			wantErr: "period cannot be set with schedule \"manual\"",
		},
		{
			name:    "manual with goneAfter",
			config:  disc(map[string]any{"schedule": "manual", "goneAfter": float64(3)}),
			wantErr: "goneAfter cannot be set with schedule \"manual\"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := checkerdef.DiscoverySettingsFrom(tt.config)
			if tt.wantErr != "" {
				require.ErrorIs(t, err, checkerdef.ErrInvalidDiscovery)
				require.Contains(t, err.Error(), tt.wantErr)

				return
			}

			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestDiscoverySettingsEqualIsNormalized(t *testing.T) {
	t.Parallel()

	short, err := checkerdef.DiscoverySettingsFrom(map[string]any{"discovery": map[string]any{"enabled": true}})
	require.NoError(t, err)

	full, err := checkerdef.DiscoverySettingsFrom(map[string]any{"discovery": map[string]any{
		"enabled": true, "period": "15m",
	}})
	require.NoError(t, err)

	require.True(t, short.Equal(full), "the default period written out is the same setting")
	require.False(t, short.Equal(checkerdef.DiscoverySettings{}), "present differs from absent")
}

func TestEffectiveGoneAfter(t *testing.T) {
	t.Parallel()

	require.Equal(t, 2, checkerdef.DiscoverySettings{}.EffectiveGoneAfter(checkerdef.CheckTypeDocker))
	require.Equal(t, 5, checkerdef.DiscoverySettings{GoneAfter: 5}.EffectiveGoneAfter(checkerdef.CheckTypeDocker))
	require.Equal(t, 2, checkerdef.DiscoverySettings{}.EffectiveGoneAfter(checkerdef.CheckTypeHTTP),
		"a type without a default falls back to 2")
}

func TestValidateDiscoveryConfig(t *testing.T) {
	t.Parallel()

	ok := map[string]any{"discovery": map[string]any{"period": "1h"}}

	require.NoError(t, checkerdef.ValidateDiscoveryConfig("docker", ok))
	require.NoError(t, checkerdef.ValidateDiscoveryConfig("http", map[string]any{"url": "https://acme.com"}))

	assertField := func(err error, contains string) {
		t.Helper()

		var cfgErr *checkerdef.ConfigError

		require.ErrorAs(t, err, &cfgErr)
		require.Equal(t, "discovery", cfgErr.Parameter)
		require.Contains(t, cfgErr.Message, contains)
	}

	assertField(checkerdef.ValidateDiscoveryConfig("http", ok), "cannot list")
	assertField(checkerdef.ValidateDiscoveryConfig("docker", map[string]any{"discovery": map[string]any{"period": "1m"}}),
		"between")
	assertField(checkerdef.ValidateDiscoveryConfig("docker", map[string]any{
		"discovery": map[string]any{}, "tunnelCheckUid": "0198c1c0-0000-7000-8000-000000000001",
	}), "tunnel")
}

func TestValidateFindings(t *testing.T) {
	t.Parallel()

	finding := func(key string) checkerdef.Finding {
		return checkerdef.Finding{Key: key, Label: key, Facts: map[string]any{"name": key}}
	}

	require.NoError(t, checkerdef.ValidateFindings(nil))
	require.NoError(t, checkerdef.ValidateFindings([]checkerdef.Finding{finding("a"), finding("b")}))

	many := make([]checkerdef.Finding, checkerdef.MaxFindingsPerPage+1)
	for i := range many {
		many[i] = finding(strings.Repeat("k", i%50+1) + string(rune('a'+i%26)))
	}

	require.ErrorIs(t, checkerdef.ValidateFindings(many), checkerdef.ErrTooManyFindings)
	require.ErrorIs(t, checkerdef.ValidateFindings([]checkerdef.Finding{finding("")}), checkerdef.ErrFindingKey)
	require.ErrorIs(t, checkerdef.ValidateFindings([]checkerdef.Finding{finding(strings.Repeat("k", 201))}),
		checkerdef.ErrFindingKey)
	require.ErrorIs(t, checkerdef.ValidateFindings([]checkerdef.Finding{
		{Key: "a", Label: strings.Repeat("l", 201)},
	}), checkerdef.ErrFindingLabel)
	require.ErrorIs(t, checkerdef.ValidateFindings([]checkerdef.Finding{
		{Key: "a", Facts: map[string]any{"blob": strings.Repeat("x", 5000)}},
	}), checkerdef.ErrFindingFacts)
	require.ErrorIs(t, checkerdef.ValidateFindings([]checkerdef.Finding{
		{Key: "a", Facts: map[string]any{"bad": func() {}}},
	}), checkerdef.ErrFindingFacts)
	require.ErrorIs(t, checkerdef.ValidateFindings([]checkerdef.Finding{finding("a"), finding("a")}),
		checkerdef.ErrDuplicateFinding)
}

// disc wraps settings in the discovery key of a config.
func disc(settings map[string]any) map[string]any {
	return map[string]any{"discovery": settings}
}

var errNotAllowed = errors.New("not allowed")

func TestListingError(t *testing.T) {
	t.Parallel()

	cause := errNotAllowed
	err := fmt.Errorf("wrapped: %w", checkerdef.NewListingError("discovery_not_allowed", cause))

	require.Equal(t, "discovery_not_allowed", checkerdef.ListingErrorCode(err))
	require.ErrorIs(t, err, cause)
	require.Contains(t, err.Error(), "discovery_not_allowed: not allowed")
	require.Empty(t, checkerdef.ListingErrorCode(cause))
}

func TestValidateDiscoveryAutoCreate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	all := disc(map[string]any{"autoCreate": "all"})

	r.NoError(checkerdef.ValidateDiscoveryConfig("docker", all))
	r.NoError(checkerdef.ValidateDiscoveryConfig("kubernetes", disc(map[string]any{"autoCreate": "off"})))
	r.NoError(checkerdef.ValidateDiscoveryRegions(all, []string{"eu"}))
	r.NoError(checkerdef.ValidateDiscoveryRegions(all, nil))
	r.NoError(checkerdef.ValidateDiscoveryRegions(disc(map[string]any{}), []string{"eu", "us"}))
	r.NoError(checkerdef.ValidateDiscoveryRegions(nil, []string{"eu", "us"}))

	for _, err := range []error{
		checkerdef.ValidateDiscoveryConfig("kubernetes", all),
		checkerdef.ValidateDiscoveryConfig("sleep", disc(map[string]any{"address": "acme.com"})),
		checkerdef.ValidateDiscoveryRegions(all, []string{"eu", "us"}),
	} {
		var configErr *checkerdef.ConfigError

		r.ErrorAs(err, &configErr)
		r.Equal(checkerdef.DiscoveryConfigKey, configErr.Parameter)
	}

	r.True(checkerdef.DiscoverySettings{Enabled: true, AutoCreate: "labeled"}.AutoCreates())
	r.False(checkerdef.DiscoverySettings{AutoCreate: "all"}.AutoCreates(), "discovery is off")
	r.False(checkerdef.DiscoverySettings{Enabled: true, AutoCreate: "off"}.AutoCreates())
}
