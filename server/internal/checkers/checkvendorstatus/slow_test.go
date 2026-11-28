//go:build slowtests

package checkvendorstatus

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/catalog"
)

// Every catalog URL must still answer the Statuspage v2 summary. A vendor that
// changes format breaks this nightly, not a customer.
func TestCatalogURLsServeAV2Summary(t *testing.T) {
	t.Parallel()

	for _, entry := range catalog.All() {
		t.Run(entry.Slug, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			listing, err := ListComponents(ctx, entry.URL)
			require.NoError(t, err)
			require.NotEmpty(t, listing.Components)
		})
	}
}

// An Uptime.com-hosted page is read through its /statuspage/<slug>/ajax
// endpoint. The page is the vendor's own, found through its root HTML.
func TestUptimeComPageParses(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	listing, err := ListComponents(ctx, "https://status.uptime.com")
	require.NoError(t, err)
	require.Equal(t, "uptime-com", listing.Format)
	require.NotEmpty(t, listing.Components)
}

// An Instatus-hosted page is read through its v2/components.json endpoint.
func TestInstatusPageParses(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	listing, err := ListComponents(ctx, "https://status.instatus.com")
	require.NoError(t, err)
	require.Equal(t, "instatus", listing.Format)
	require.NotEmpty(t, listing.Components)
}

// A Better Stack-hosted page is read through its index.json endpoint.
func TestBetterStackPageParses(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	listing, err := ListComponents(ctx, "https://status.betterstack.com")
	require.NoError(t, err)
	require.Equal(t, "better-stack", listing.Format)
	require.NotEmpty(t, listing.Components)
}
