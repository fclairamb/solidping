package listingtask

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	lanconfig "github.com/fclairamb/solidping/server/internal/checkers/checklanscan/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// UsageCounterKindLANAddresses is the org_usage_counters kind of the daily
// address quota of LAN listings: the addresses their chunks probed, per UTC
// day.
const UsageCounterKindLANAddresses = "lan_scan_addresses"

// lanRetryDelay is how long a LAN listing claimed by an agent that does not
// scan networks waits for one that does.
const lanRetryDelay = time.Minute

// requiredCapabilities are what an agent must report to list a check of a
// type: a LAN listing also needs the operator's consent to scan (A6). An
// agent older than spec 2026-12-19-05 reports "discovery" without
// "check-discovery", so it is never chosen.
func requiredCapabilities(checkType string) []string {
	if checkerdef.CheckType(checkType) == checkerdef.CheckTypeLANScan {
		return []string{Capability, models.CapabilityDiscovery}
	}

	return []string{Capability}
}

// prepareLAN applies the limits of a LAN listing to a claim: the claiming
// agent must scan networks, and the chunk is drawn from the daily address
// quota. It returns a Prepared when the claim must not run as is, or stop
// when the quota is spent: the listing then ends as partial, which counts no
// miss.
func (s *Server) prepareLAN(
	ctx context.Context, task *models.WorkerTask, identity *workertasks.WorkerIdentity, job *models.CheckJob,
	rawState json.RawMessage,
) (*workertasks.Prepared, bool, error) {
	if identity.IsAgent {
		prepared, err := s.lanAgent(ctx, task, identity)
		if err != nil || prepared != nil {
			return prepared, false, err
		}
	}

	addresses := chunkAddresses(job.Config, rawState)
	if addresses == 0 || s.deps.Quota == nil {
		return nil, false, nil
	}

	limit, err := s.deps.Quota(ctx, task.OrganizationUID)
	if err != nil {
		return nil, false, fmt.Errorf("read the address quota: %w", err)
	}

	if limit == nil {
		return nil, false, nil
	}

	drawn, err := drawAddresses(ctx, s.deps.DB.DB(), task.OrganizationUID, addresses, *limit)
	if err != nil {
		return nil, false, err
	}

	if !drawn {
		s.writeError(ctx, task, models.ListingErrorQuotaExceeded)

		return nil, true, nil
	}

	return nil, false, nil
}

// lanAgent defers a LAN listing claimed by an agent that does not scan
// networks while another live agent of the region does, and cancels it when
// none does.
func (s *Server) lanAgent(
	ctx context.Context, task *models.WorkerTask, identity *workertasks.WorkerIdentity,
) (*workertasks.Prepared, error) {
	worker := new(models.Worker)

	err := s.deps.DB.DB().NewSelect().Model(worker).
		Where("slug = ?", agents.WorkerSlug(identity.UID)).
		Limit(1).
		Scan(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("load the claiming agent: %w", err)
	}

	if err == nil && worker.Capability(models.CapabilityDiscovery) == models.CapabilityStatePresent {
		return nil, nil //nolint:nilnil // nil: the claim runs
	}

	if s.deps.Agents != nil {
		live, liveErr := s.deps.Agents.HasLiveAgentWith(ctx, task.OrganizationUID, task.Region,
			requiredCapabilities(string(checkerdef.CheckTypeLANScan))...)
		if liveErr != nil {
			return nil, fmt.Errorf("look for a capable agent: %w", liveErr)
		}

		if live {
			until := time.Now().Add(lanRetryDelay)

			return &workertasks.Prepared{DeferUntil: &until}, nil
		}
	}

	s.writeError(ctx, task, models.ListingErrorNoCapableWorker)

	return nil, workertasks.ErrCancelTask
}

// chunkAddresses is how many addresses the chunk a slice is about to list
// covers, 0 when the config or the cursor is not one (the worker then fails
// the listing).
func chunkAddresses(config map[string]any, rawState json.RawMessage) int {
	var state State

	if len(rawState) > 0 {
		if err := json.Unmarshal(rawState, &state); err != nil {
			return 0
		}
	}

	cfg := &lanconfig.LANScanConfig{}
	if err := cfg.FromMap(config); err != nil {
		return 0
	}

	chunk, ok := cfg.ChunkAt(state.Cursor)
	if !ok {
		return 0
	}

	return 1 << (32 - chunk.Bits())
}

// drawAddresses adds addresses to today's counter of the organization when
// the total stays within limit, false otherwise. One conditional upsert, so
// two slices cannot both pass the limit.
func drawAddresses(ctx context.Context, idb bun.IDB, orgUID string, addresses, limit int) (bool, error) {
	if addresses > limit {
		return false, nil
	}

	day := time.Now().UTC().Format(time.DateOnly)

	const query = `INSERT INTO org_usage_counters (organization_uid, kind, period_start, count)
VALUES (?, ?, ?, ?)
ON CONFLICT (organization_uid, kind, period_start)
DO UPDATE SET count = org_usage_counters.count + ?
WHERE org_usage_counters.count + ? <= ?`

	res, err := idb.NewRaw(query, orgUID, UsageCounterKindLANAddresses, day, addresses,
		addresses, addresses, limit).Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("draw the address quota: %w", err)
	}

	n, _ := res.RowsAffected()

	return n > 0, nil
}
