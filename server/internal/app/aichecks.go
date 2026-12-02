package app

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/fclairamb/solidping/server/internal/ai"
	"github.com/fclairamb/solidping/server/internal/aichecks"
	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/checkers/checkjs"
	"github.com/fclairamb/solidping/server/internal/checkworker"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

// buildAIChecks wires AI-authored js checks (spec 2026-10-03-07). With no
// provider configured the service is disabled: the endpoints answer 404, no
// repair job is queued, and the script tools (MCP) still work.
func buildAIChecks(
	cfg *config.Config, dbService db.Service, checksSvc *checks.Service,
	entSvc *entitlements.Service, creds credentials.Service, svcList *services.Registry,
) *aichecks.Service {
	client, err := ai.New(&cfg.AI, &http.Client{})
	if err != nil {
		if errors.Is(err, ai.ErrDisabled) {
			// The default state, so DEBUG: an instance that never set SP_AI_*
			// has nothing to hear about. The dashboard still says the service
			// is off (the endpoints answer 404).
			slog.Debug("AI-authored checks disabled: SP_AI_PROVIDER is not set, no script is written or repaired")
		} else {
			slog.Warn("AI-authored checks disabled", "error", err)
		}

		client = nil
	}

	// The script tools run js in THIS process, which may not construct a check
	// worker (an api-only node), so the sub-check deployment gate the worker
	// installs must be installed here too, from the same config (spec
	// 2026-10-16-09): a script must not read this host's Docker socket on SaaS.
	checkjs.SetDeploymentGate(checkworker.NewDeploymentGate(cfg))

	svc := aichecks.NewService(&aichecks.Options{
		Client:       client,
		DB:           dbService,
		Checks:       checksSvc,
		Entitlements: entSvc,
		Credentials:  creds,
		// The guard is installed after NewServer (installEgressGuard), so it
		// is read at call time.
		Runner: &aichecks.Runner{Guard: func() *egress.Guard { return svcList.EgressGuard }},
	})
	svc.SetMailer(&aichecks.JobsMailer{Jobs: svcList.Jobs})
	svc.SetBaseURL(cfg.Server.BaseURL + config.DashboardBasePath)

	aichecks.SetEnabled(client != nil)

	if client != nil {
		svcList.AIRepair = svc

		slog.Info("AI-authored checks enabled", "provider", cfg.AI.Provider, "model", cfg.AI.Model)
	}

	return svc
}
