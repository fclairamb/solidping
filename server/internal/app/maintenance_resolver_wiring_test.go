package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
)

// The #1615 wiring builds ONE maintenance resolver per process
// (services.Registry.MaintenanceResolver) and hands it to every
// incidents.Service, so a maintenance-window write invalidates a single cache
// that every ingest path reads. The other #1615 tests pin the resolver and the
// invalidator halves in isolation; nothing asserted that the wiring's
// SetMaintenanceResolver CALLS actually ran — a deleted wiring line or a
// silently no-oping setter would leave each service on its own
// constructor-built resolver, undetected until a window edit took up to
// maintenance.CacheTTL to reach one ingest path.
//
// This test pins the wiring by pointer identity, booted through the real
// NewServer -> Initialize -> SetupRoutes path (bootWithConfig). Reachable
// without new API surface is the background incident path: NewServer stores
// backgroundIncidents in the Registry's A2AComments slot — a narrow interface
// whose implementation is always the concrete *incidents.Service — and
// incidents.Service.MaintenanceResolver() exposes the resolver the service
// actually uses, so require.Same against the Registry field is a real
// identity check, not a type-compatibility one.
//
// Deliberately NOT pinned here: the agent-worker, API-handler, heartbeat,
// email-check and MCP incidents.Service instances all live in unexported
// fields of other packages' types (workers.Service, agentws.Handler,
// heartbeat.Service, emailcheck.Handler, mcp.Handler) with no getters, so
// identity-checking them would require new exported getters across five
// packages solely for this test. A regression in one of those wiring lines
// resurfaces as a window write taking up to CacheTTL to reach that path.
func TestWiringSharesOneMaintenanceResolverWithIncidentServices(t *testing.T) {
	t.Parallel()

	server, _ := bootWithConfig(t.Context(), t, func(cfg *config.Config) {
		cfg.Node.Role = "all"
	})

	require.NotNil(t, server.services.MaintenanceResolver,
		"the wiring must build the process-wide maintenance resolver (issue #1615)")

	backgroundIncidents, ok := server.services.A2AComments.(*incidents.Service)
	require.True(t, ok, "A2AComments must hold the background *incidents.Service")

	require.Same(t, server.services.MaintenanceResolver,
		backgroundIncidents.MaintenanceResolver(),
		"the background incident path must use the process-wide maintenance resolver, not its own")
}
