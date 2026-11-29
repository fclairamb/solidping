//go:build slowtests

package checkvendorstatus

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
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

			// AWS has no public service catalog: the user types the id. A feed
			// (RSS/Atom, e.g. Azure) lists incidents, never components.
			if entry.Format != "aws" && entry.Format != "feed" {
				require.NotEmpty(t, listing.Components)
			}
		})
	}
}

// The live Google Cloud and AWS documents parse (the open incidents may be none).
func TestGoogleCloudAndAWSDocumentsParse(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for _, cfg := range []*VendorStatusConfig{
		{URL: "https://status.cloud.google.com"},
		{URL: "https://health.aws.amazon.com"},
	} {
		result, err := (&VendorStatusChecker{}).Execute(ctx, cfg)
		require.NoError(t, err)
		require.NotEqual(t, checkerdef.StatusError, result.Status, cfg.URL)
		require.NotEmpty(t, result.ConfigPatch["format"], cfg.URL)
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

// A Status.io-hosted page is read through api.status.io, its id found in the
// root HTML.
func TestStatusIOPageParses(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	listing, err := ListComponents(ctx, "https://status.status.io")
	require.NoError(t, err)
	require.Equal(t, "status-io", listing.Format)
	require.NotEmpty(t, listing.Components)
}

// An UptimeRobot-hosted page is read through its getMonitorList endpoint.
func TestUptimeRobotPageParses(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	listing, err := ListComponents(ctx, "https://status.uptimerobot.com")
	require.NoError(t, err)
	require.Equal(t, "uptimerobot", listing.Format)
	require.NotEmpty(t, listing.Components)
}

// A Statuspal-hosted page is read through the summary of its subdomain.
func TestStatuspalPageParses(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	listing, err := ListComponents(ctx, "https://statuspal.statuspal.io")
	require.NoError(t, err)
	require.Equal(t, "statuspal", listing.Format)
	require.NotEmpty(t, listing.Components)
}
