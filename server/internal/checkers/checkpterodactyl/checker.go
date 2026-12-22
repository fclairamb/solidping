// Package checkpterodactyl provides a check on a Pterodactyl (or Pelican)
// game server panel, through its Client API.
//
// Without a server identifier the check watches the panel itself: it answers
// and accepts the key. With discovery on, it lists the servers the key can see
// (discover.go). With a server identifier, it watches that server: the state
// the panel reports for it and its usage against its own limits.
package checkpterodactyl

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checkpterodactyl/config"
)

// Output keys of this checker.
const (
	outputKeyServer        = "server"
	outputKeyServerName    = "server_name"
	outputKeyNode          = "node"
	outputKeyState         = "state"
	outputKeyPanelStatus   = "panel_status"
	outputKeyServersTotal  = "servers_total"
	outputKeyWarnings      = "warnings"
	outputKeyCPUPercent    = "cpu_percent"
	outputKeyCPULimit      = "cpu_limit_percent"
	outputKeyMemoryMB      = "memory_mb"
	outputKeyMemoryLimitMB = "memory_limit_mb"
	outputKeyDiskMB        = "disk_mb"
	outputKeyDiskLimitMB   = "disk_limit_mb"
	outputKeyUptimeSeconds = "uptime_s"
)

// Metric keys of this checker. Floats, so the aggregation averages them.
const (
	MetricCPUPercent    = "cpu_percent"
	MetricMemoryMB      = "memory_mb"
	MetricDiskMB        = "disk_mb"
	MetricUptimeSeconds = "uptime_s"
)

// Server states the Client API reports (current_state).
const (
	stateRunning  = "running"
	stateStarting = "starting"
	stateStopping = "stopping"
	stateOffline  = "offline"
)

// Server statuses the Client API reports (status); null means ready.
const (
	statusInstalling      = "installing"
	statusInstallFailed   = "install_failed"
	statusReinstallFailed = "reinstall_failed"
	statusSuspended       = "suspended"
	statusRestoringBackup = "restoring_backup"
)

const bytesPerMB = 1024 * 1024

// PterodactylChecker implements checkerdef.Checker.
type PterodactylChecker struct{}

// Type returns the check type identifier.
func (c *PterodactylChecker) Type() checkerdef.CheckType {
	return checkerdef.CheckTypePterodactyl
}

// Validate checks the configuration offline.
func (c *PterodactylChecker) Validate(spec *checkerdef.CheckSpec) error {
	return checkconfig.ValidateSpec(spec)
}

// Execute runs the check: the panel, or one server.
func (c *PterodactylChecker) Execute(ctx context.Context, config checkerdef.Config) (*checkerdef.Result, error) {
	cfg, err := checkerdef.AssertConfig[*PterodactylConfig](config)
	if err != nil {
		return nil, err
	}

	start := time.Now()
	client := newAPIClient(ctx, cfg)
	output := map[string]any{checkerdef.OutputKeyURL: cfg.BaseURL()}

	if cfg.Server == "" {
		return executePanel(ctx, client, output, start), nil
	}

	output[outputKeyServer] = cfg.Server

	return executeServer(ctx, cfg, client, output, start), nil
}

// executePanel checks that the panel answers and accepts the key, and counts
// the servers the key can see.
func executePanel(
	ctx context.Context, client *apiClient, output map[string]any, start time.Time,
) *checkerdef.Result {
	if _, err := client.getAccount(ctx); err != nil {
		return failure(output, start, err)
	}

	list, err := client.listServers(ctx, 1, 1)
	if err != nil {
		return failure(output, start, err)
	}

	output[outputKeyServersTotal] = list.Meta.Pagination.Total
	output[checkerdef.OutputKeyMessage] = fmt.Sprintf("the panel answers; the key sees %d server(s)",
		list.Meta.Pagination.Total)

	return &checkerdef.Result{Status: checkerdef.StatusUp, Duration: time.Since(start), Output: output}
}

// executeServer checks one server: what the panel says about it, then its
// live state and usage.
func executeServer(
	ctx context.Context, cfg *PterodactylConfig, client *apiClient, output map[string]any, start time.Time,
) *checkerdef.Result {
	server, err := client.getServer(ctx, cfg.Server)
	if err != nil {
		return failure(output, start, err)
	}

	describeServer(server, output)

	if status, message, done := panelVerdict(server); done {
		output[checkerdef.OutputKeyMessage] = message

		return &checkerdef.Result{Status: status, Duration: time.Since(start), Output: output}
	}

	resources, err := client.getResources(ctx, cfg.Server)
	if errors.Is(err, ErrStateConflict) {
		output[checkerdef.OutputKeyMessage] = "the panel reports the server busy (installing, transferring or restoring)"

		return &checkerdef.Result{Status: checkerdef.StatusWarning, Duration: time.Since(start), Output: output}
	}

	if err != nil {
		return failure(output, start, err)
	}

	return stateResult(cfg, server, resources, output, start)
}

// describeServer puts what the panel says about a server in the output.
func describeServer(server *serverAttributes, output map[string]any) {
	output[outputKeyServerName] = server.Name
	output[outputKeyNode] = server.Node

	if server.Status != "" {
		output[outputKeyPanelStatus] = server.Status
	}

	if server.Limits.CPU > 0 {
		output[outputKeyCPULimit] = server.Limits.CPU
	}

	if server.Limits.Memory > 0 {
		output[outputKeyMemoryLimitMB] = server.Limits.Memory
	}

	if server.Limits.Disk > 0 {
		output[outputKeyDiskLimitMB] = server.Limits.Disk
	}
}

// panelVerdict is the verdict of what the panel says about a server before
// its live state is read. done is false when the live state decides.
func panelVerdict(server *serverAttributes) (checkerdef.Status, string, bool) {
	switch {
	case server.IsSuspended || server.Status == statusSuspended:
		return checkerdef.StatusDown, "the server is suspended", true
	case server.Status == statusInstallFailed || server.Status == statusReinstallFailed:
		return checkerdef.StatusDown, "the installation of the server failed", true
	case server.IsInstalling || server.Status == statusInstalling:
		return checkerdef.StatusWarning, "the server is installing", true
	case server.IsTransferring:
		return checkerdef.StatusWarning, "the server is being transferred to another node", true
	case server.Status == statusRestoringBackup:
		return checkerdef.StatusWarning, "the server is restoring a backup", true
	case server.IsNodeUnderMaintenance:
		return checkerdef.StatusWarning, "the node of the server is under maintenance", true
	}

	return 0, "", false
}

// stateResult grades the live state and usage of a server.
func stateResult(
	cfg *PterodactylConfig, server *serverAttributes, resources *stats, output map[string]any, start time.Time,
) *checkerdef.Result {
	state := resources.Attributes.CurrentState
	usage := resources.Attributes.Resources

	output[outputKeyState] = state
	output[outputKeyCPUPercent] = usage.CPUAbsolute
	output[outputKeyMemoryMB] = usage.MemoryBytes / bytesPerMB
	output[outputKeyDiskMB] = usage.DiskBytes / bytesPerMB
	output[outputKeyUptimeSeconds] = usage.Uptime / int64(time.Second/time.Millisecond)

	metrics := map[string]any{
		MetricCPUPercent:    usage.CPUAbsolute,
		MetricMemoryMB:      float64(usage.MemoryBytes) / bytesPerMB,
		MetricDiskMB:        float64(usage.DiskBytes) / bytesPerMB,
		MetricUptimeSeconds: float64(usage.Uptime) / float64(time.Second/time.Millisecond),
	}

	result := &checkerdef.Result{Duration: time.Since(start), Output: output, Metrics: metrics}

	switch {
	case resources.Attributes.IsSuspended:
		result.Status = checkerdef.StatusDown
		output[checkerdef.OutputKeyMessage] = "the server is suspended"
	case state == stateRunning:
		result.Status = checkerdef.StatusUp
		output[checkerdef.OutputKeyMessage] = "the server is running"

		if warnings := thresholdWarnings(cfg, server, resources); len(warnings) > 0 {
			result.Status = checkerdef.StatusWarning
			output[outputKeyWarnings] = warnings
			output[checkerdef.OutputKeyMessage] = warnings[0]
		}
	case state == stateStarting:
		result.Status = checkerdef.StatusWarning
		output[checkerdef.OutputKeyMessage] = "the server is starting"
	case state == stateStopping || state == stateOffline:
		result.Status = checkerdef.StatusDown
		output[checkerdef.OutputKeyMessage] = "the server is " + state
	default:
		result.Status = checkerdef.StatusDown
		output[checkerdef.OutputKeyMessage] = fmt.Sprintf("the panel reports an unknown state %q", state)
	}

	return result
}

// thresholdWarnings lists the usage thresholds the server is past, each in
// percent of its own limit. A limit of 0 is unlimited: nothing to compare.
func thresholdWarnings(cfg *PterodactylConfig, server *serverAttributes, resources *stats) []string {
	usage := resources.Attributes.Resources
	limits := server.Limits

	var warnings []string

	check := func(name string, maxPercent int, used, limit float64) {
		if maxPercent <= 0 || limit <= 0 {
			return
		}

		percent := used / limit * 100
		if percent > float64(maxPercent) {
			warnings = append(warnings, fmt.Sprintf("%s at %.0f%% of its limit (threshold %d%%)", name, percent, maxPercent))
		}
	}

	check("CPU", cfg.MaxCPUPercent, usage.CPUAbsolute, float64(limits.CPU))
	check("memory", cfg.MaxMemoryPercent, float64(usage.MemoryBytes)/bytesPerMB, float64(limits.Memory))
	check("disk", cfg.MaxDiskPercent, float64(usage.DiskBytes)/bytesPerMB, float64(limits.Disk))

	return warnings
}

// failure is the result of a call that failed.
func failure(output map[string]any, start time.Time, err error) *checkerdef.Result {
	status := checkerdef.IPVersionFailureStatus(err)

	switch {
	case errors.Is(err, context.DeadlineExceeded):
		status = checkerdef.StatusTimeout
	case errors.Is(err, ErrRateLimited):
		// The key is throttled, the panel is fine: not the target's failure.
		status = checkerdef.StatusError
	case errors.Is(err, ErrKeyRefused), errors.Is(err, ErrServerNotFound), errors.Is(err, ErrNotAPanel),
		errors.Is(err, ErrUnexpectedStatus), errors.Is(err, ErrResponseTooLarge):
		status = checkerdef.StatusDown
	}

	output[checkerdef.OutputKeyError] = err.Error()

	return &checkerdef.Result{Status: status, Duration: time.Since(start), Output: output}
}
