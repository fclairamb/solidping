package sealing

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Hybrid (post-quantum) sealing keys in per-agent regions (issue #1177 part C).
//
// A per-agent region is classic while one of its active agents' current key
// is classic, hybrid otherwise; its blobs are sealed only to keys of its kind.
// In a classic region, an agent's hybrid key waits in next_sealing_public_key
// until the region switches: the first one opens a window, stored per org and
// region in ParamKeyRegionWindows.

// Org parameter keys of part C. Org-scoped `parameters` rows: no migration.
const (
	// ParamKeyRegionWindows holds a JSON map region -> RegionWindow.
	ParamKeyRegionWindows = "sealing.region_windows"
	// ParamKeyClassicNoticeSent records that the once-per-org notice about
	// classic keys was sent (or when the server first saw one).
	ParamKeyClassicNoticeSent = "sealing.classic_notice_sent"
)

// RegionWindow is the switch window of one classic per-agent region.
type RegionWindow struct {
	StartedAt time.Time `json:"startedAt"`
	// EmailsSent counts the window emails already sent (at most three).
	EmailsSent int `json:"emailsSent"`
}

// ClassicNotice is the once-per-org classic key notice state.
type ClassicNotice struct {
	// FirstSeenAt is when the server first saw a classic shared region key
	// or an agent that cannot convert on its own.
	FirstSeenAt time.Time `json:"firstSeenAt"`
	// SentAt is when the notice was sent, zero until then.
	SentAt time.Time `json:"sentAt,omitzero"`
}

// PerAgentRegionKind returns the kind a per-agent region's blobs are sealed
// to: classic while an active agent's current key is classic, hybrid
// otherwise (no agent, or every current key hybrid).
func PerAgentRegionKind(agents []*models.Agent) credentials.Kind {
	for _, agent := range agents {
		if agent.Status == models.AgentStatusActive && models.IsClassicSealingKey(agent.SealingPublicKey) {
			return credentials.KindClassic
		}
	}

	return credentials.KindHybrid
}

// keyOfKind reports whether a stored key is of kind.
func keyOfKind(recipient string, kind credentials.Kind) bool {
	if kind == credentials.KindHybrid {
		return models.IsHybridSealingKey(recipient)
	}

	return models.IsClassicSealingKey(recipient)
}

// IsClassicPerAgentRegion reports whether region is a per-agent region (no
// shared region key) whose blobs are sealed to classic keys.
func IsClassicPerAgentRegion(ctx context.Context, store Store, orgUID, region string) (bool, error) {
	keys, err := RegionKeys(ctx, store, orgUID)
	if err != nil {
		return false, err
	}

	if _, shared := keys[region]; shared {
		return false, nil
	}

	agents, err := store.ListActiveAgentsByRegion(ctx, orgUID, region)
	if err != nil {
		return false, fmt.Errorf("list active agents for %s: %w", region, err)
	}

	return PerAgentRegionKind(agents) == credentials.KindClassic, nil
}

// RegionWindows returns the org's open switch windows. A missing or
// malformed row reads as none.
func RegionWindows(ctx context.Context, store Store, orgUID string) (map[string]RegionWindow, error) {
	out := map[string]RegionWindow{}

	if err := readJSONParam(ctx, store, orgUID, ParamKeyRegionWindows, &out); err != nil {
		return nil, err
	}

	return out, nil
}

// SetRegionWindows stores the org's switch windows. An empty map deletes the
// row.
func SetRegionWindows(ctx context.Context, store Store, orgUID string, windows map[string]RegionWindow) error {
	if len(windows) == 0 {
		return store.DeleteOrgParameter(ctx, orgUID, ParamKeyRegionWindows)
	}

	return store.SetOrgParameter(ctx, orgUID, ParamKeyRegionWindows, windows, false)
}

// OpenRegionWindow opens the switch window of a classic region, unless one is
// already open. It reports whether it opened it.
func OpenRegionWindow(ctx context.Context, store Store, orgUID, region string, now time.Time) (bool, error) {
	windows, err := RegionWindows(ctx, store, orgUID)
	if err != nil {
		return false, err
	}

	if _, open := windows[region]; open {
		return false, nil
	}

	windows[region] = RegionWindow{StartedAt: now.UTC()}

	return true, SetRegionWindows(ctx, store, orgUID, windows)
}

// CloseRegionWindow drops the switch window of a region.
func CloseRegionWindow(ctx context.Context, store Store, orgUID, region string) error {
	windows, err := RegionWindows(ctx, store, orgUID)
	if err != nil {
		return err
	}

	if _, open := windows[region]; !open {
		return nil
	}

	delete(windows, region)

	return SetRegionWindows(ctx, store, orgUID, windows)
}

// GetClassicNotice returns the org's classic key notice state, nil when the
// server never saw a classic key needing one.
func GetClassicNotice(ctx context.Context, store Store, orgUID string) (*ClassicNotice, error) {
	var out ClassicNotice

	if err := readJSONParam(ctx, store, orgUID, ParamKeyClassicNoticeSent, &out); err != nil {
		return nil, err
	}

	if out.FirstSeenAt.IsZero() {
		return nil, nil //nolint:nilnil // no notice state yet
	}

	return &out, nil
}

// SetClassicNotice stores the org's classic key notice state.
func SetClassicNotice(ctx context.Context, store Store, orgUID string, notice ClassicNotice) error {
	return store.SetOrgParameter(ctx, orgUID, ParamKeyClassicNoticeSent, notice, false)
}

// readJSONParam decodes an org parameter's value into out. A missing or
// malformed row leaves out untouched.
func readJSONParam(ctx context.Context, store Store, orgUID, key string, out any) error {
	param, err := store.GetOrgParameter(ctx, orgUID, key)
	if err != nil {
		return fmt.Errorf("read %s: %w", key, err)
	}

	if param == nil {
		return nil
	}

	raw, err := json.Marshal(param.Value[models.ParameterValueKey])
	if err != nil {
		return nil //nolint:nilerr // a malformed row reads as none
	}

	_ = json.Unmarshal(raw, out)

	return nil
}

// SwitchWindow is how long a classic per-agent region waits for its agents
// to convert before it switches with the converted ones only. A constant:
// tests override it on the switch service.
const SwitchWindow = 30 * 24 * time.Hour
