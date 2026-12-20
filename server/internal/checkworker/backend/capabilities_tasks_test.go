package backend_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Executor capabilities join a reported set and never a nil one, which
// would turn "unknown" into "no IPv4/IPv6".
func TestWithTaskCapabilities(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.Nil(backend.WithTaskCapabilities(nil, []string{"crawl"}))
	r.Equal([]string{"ipv4", "crawl"}, backend.WithTaskCapabilities([]string{"ipv4"}, []string{"crawl"}))
	r.Equal([]string{}, backend.WithTaskCapabilities([]string{}, nil))

	base := []string{"ipv4"}
	_ = backend.WithTaskCapabilities(base, []string{"crawl"})
	r.Equal([]string{"ipv4"}, base, "the input set is not mutated")
}

// A worker running js reports that it holds a js check to its allowedHosts
// (spec 2026-12-17-33); one without js does not.
func TestCapabilitiesReportJSAllowedHosts(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	withJS := checkjobsvc.WithBuiltinTypes(t.Context(), []string{"http", "js"})
	r.Contains(backend.Capabilities(withJS, nil), models.CapabilityJSAllowedHosts)
	r.Contains(backend.Capabilities(withJS, nil), "check-type-js")

	withoutJS := checkjobsvc.WithBuiltinTypes(t.Context(), []string{"http"})
	r.NotContains(backend.Capabilities(withoutJS, nil), models.CapabilityJSAllowedHosts)
}

func TestWithKEKCapabilities(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.Nil(backend.WithKEKCapabilities(nil, []string{"kek-aa"}))
	r.Equal([]string{"ipv4", "kek-aa"}, backend.WithKEKCapabilities([]string{"ipv4"}, []string{"kek-aa"}))
	r.Equal([]string{}, backend.WithKEKCapabilities([]string{}, nil))

	base := []string{"ipv4"}
	_ = backend.WithKEKCapabilities(base, []string{"kek-aa"})
	r.Equal([]string{"ipv4"}, base, "the input set is not mutated")
}
