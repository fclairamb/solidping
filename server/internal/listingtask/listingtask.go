// Package listingtask runs the listings of checks with discovery on as
// worker tasks of the check (spec 2026-12-19-02): a check type that can list
// what its target holds (the containers of a Docker endpoint) reports them
// from where the check runs, private-location agents included, and the server
// turns them into suggested checks next to the scan results.
//
// One listing is one worker_tasks row of kind "check_discovery", per check
// and region. A listing is due after an up result, once per discovery period
// (AfterResult), or on demand (Server.RunNow). The worker side (Executor)
// builds the checker config as a run does and calls Discover page by page;
// the server side records each page (AcceptStep, Complete) through
// discovery.Sink, counts the misses of a complete listing and keeps the
// listing state in check_discovery_states.
package listingtask

import (
	"time"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// Names of the kind.
const (
	// Kind is the worker_tasks.kind of a listing.
	Kind = "check_discovery"
	// Capability is what a worker running the executor reports.
	Capability = "check-discovery"
)

// SliceBudget is how long one page may take, unless the check type sets its
// own (CheckTypeMeta.DiscoverySliceBudget).
const SliceBudget = 30 * time.Second

// sliceBudgetOf is the slice budget of a check type.
func sliceBudgetOf(checkType string) time.Duration {
	if meta := checkerdef.GetCheckTypeMeta(checkerdef.CheckType(checkType)); meta != nil &&
		meta.DiscoverySliceBudget > 0 {
		return meta.DiscoverySliceBudget
	}

	return SliceBudget
}

// Payload keys of a listing task.
const (
	// payloadJobRegion is the region of the check_jobs row the listing runs
	// for, as the state row and the discovered rows record it ("" for none).
	payloadJobRegion = "jobRegion"
	// payloadManual marks a listing asked with "Discover now": it counts no
	// miss (A11).
	payloadManual = "manual"
)

// Error codes of a slice, reported by the executor or the server.
const (
	codeInvalidInput    = "invalid_input"
	codeInvalidConfig   = "invalid_config"
	codeNotSupported    = "not_supported"
	codeListFailed      = "list_failed"
	codePayloadRejected = "payload_rejected"
	codeSourceGone      = "source_gone"
)

// Input is the claim input: the job a check run would receive.
type Input struct {
	Job          agents.AgentJob `json:"job"`
	ParamOverlay map[string]any  `json:"paramOverlay,omitempty"` // in-process worker only, as crawltask does
	// Stop asks the worker to end the listing now, as partial, without
	// listing: the daily address quota is spent (spec 2026-12-19-05).
	Stop bool `json:"stop,omitempty"`
}

// State is what a slice hands to the next one.
type State struct {
	Cursor  string `json:"cursor"`
	Partial bool   `json:"partial,omitempty"` // a previous page was partial
	// IncludesStopped is Findings.IncludesStopped of every page so far.
	IncludesStopped bool `json:"includesStopped,omitempty"`
}

// Page is the output of a step and the body of a finish.
type Page struct {
	Items   []checkerdef.Finding `json:"items"`
	Partial bool                 `json:"partial,omitempty"` // this page or a previous one
	// IncludesStopped tells that every page so far held the stopped things too
	// (spec 2026-12-22-01). An agent older than that does not send it.
	IncludesStopped bool `json:"includesStopped,omitempty"`
}
