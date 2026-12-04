package usage

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/meminfo"
	"github.com/fclairamb/solidping/server/internal/memlimit"
	"github.com/fclairamb/solidping/server/internal/runtimeenv"
	"github.com/fclairamb/solidping/server/internal/version"
)

// SchemaVersion changes only when a payload field changes meaning.
const SchemaVersion = 1

// otherType collects every type that is not in a built-in list.
const otherType = "other"

// Report is the payload of one ping. Build is its only producer.
type Report struct {
	SchemaVersion int       `json:"schemaVersion"`
	InstallUID    string    `json:"installUid,omitempty"`
	Date          time.Time `json:"date"`
	Version       string    `json:"version"`
	Context       Context   `json:"context"`
	Metrics       Metrics   `json:"metrics"`
}

// Context holds the facts about the install and its host. The host facts are
// inlined in the JSON object.
type Context struct {
	Commit           string     `json:"commit"`
	FirstVersion     string     `json:"firstVersion,omitempty"`
	FirstInstalledAt *time.Time `json:"firstInstalledAt,omitempty"`
	DeploymentMode   string     `json:"deploymentMode"`
	DBType           string     `json:"dbType"`
	Runtime          string     `json:"runtime"`
	Host
}

// Metrics holds the census and the archive switch. Type keys are only ever
// built-in type names or "other".
type Metrics struct {
	Users              int            `json:"users"`
	Orgs               int            `json:"orgs"`
	StatusPages        int            `json:"statusPages"`
	Checks             int            `json:"checks"`
	ChecksByType       map[string]int `json:"checksByType"`
	Integrations       int            `json:"integrations"`
	IntegrationsByType map[string]int `json:"integrationsByType"`
	ArchiveEnabled     bool           `json:"archiveEnabled"`
}

// Host holds host facts; one that cannot be read is omitted.
type Host struct {
	OS               string `json:"os"`
	Arch             string `json:"arch"`
	CPUs             int    `json:"cpus"`
	CPUModel         string `json:"cpuModel,omitempty"`
	Kernel           string `json:"kernel,omitempty"`
	MemoryTotalBytes uint64 `json:"memoryTotalBytes,omitempty"`
	MemoryUsedBytes  uint64 `json:"memoryUsedBytes,omitempty"`
}

// Deps are what Build reads. Now and HostFn default to the real thing.
type Deps struct {
	DB     db.Service
	Config *config.Config
	Now    func() time.Time
	HostFn func(ctx context.Context) Host
}

// Build produces the payload. It never writes anything.
func Build(ctx context.Context, deps Deps) (*Report, error) {
	counts, err := deps.DB.GetUsageCounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("read usage counts: %w", err)
	}

	identity, err := ReadIdentity(ctx, deps.DB)
	if err != nil {
		return nil, err
	}

	now := time.Now
	if deps.Now != nil {
		now = deps.Now
	}

	hostFn := CollectHost
	if deps.HostFn != nil {
		hostFn = deps.HostFn
	}

	info := version.Get()
	report := &Report{
		SchemaVersion: SchemaVersion,
		Date:          now().UTC(),
		Version:       info.Version,
		Context: Context{
			Commit:         info.Commit,
			DeploymentMode: deps.Config.Deployment.Mode,
			DBType:         dbType(deps.Config.Database.Type),
			Runtime:        string(runtimeenv.Detect()),
			Host:           hostFn(ctx),
		},
		Metrics: Metrics{
			Users:              counts.Users,
			Orgs:               counts.Orgs,
			StatusPages:        counts.StatusPages,
			Checks:             counts.Checks,
			ChecksByType:       bucketTypes(counts.ChecksByType, builtinCheckTypes()),
			Integrations:       counts.Integrations,
			IntegrationsByType: bucketTypes(counts.IntegrationsByType, builtinIntegrationTypes()),
			ArchiveEnabled:     deps.Config.Archive.Enabled,
		},
	}

	if identity != nil {
		report.InstallUID = identity.InstallUID
		report.Context.FirstVersion = identity.FirstVersion

		if !identity.FirstInstalledAt.IsZero() {
			first := identity.FirstInstalledAt
			report.Context.FirstInstalledAt = &first
		}
	}

	return report, nil
}

func dbType(configured string) string {
	switch {
	case strings.HasPrefix(configured, "postgres"):
		return "postgres"
	case strings.HasPrefix(configured, "sqlite"), configured == "":
		return "sqlite"
	default:
		return otherType
	}
}

func builtinCheckTypes() []string {
	types := checkerdef.ListCheckTypes(nil)
	out := make([]string, 0, len(types))

	for _, t := range types {
		out = append(out, string(t))
	}

	return out
}

func builtinIntegrationTypes() []string {
	types := models.AllConnectionTypes()
	out := make([]string, 0, len(types))

	for _, t := range types {
		out = append(out, string(t))
	}

	return out
}

// bucketTypes keeps built-in type names and sums everything else under "other",
// so a type string chosen by a user or a plugin never leaves the instance.
func bucketTypes(byType map[string]int, builtin []string) map[string]int {
	out := make(map[string]int, len(byType))

	for name, n := range byType {
		if slices.Contains(builtin, name) {
			out[name] += n
		} else {
			out[otherType] += n
		}
	}

	return out
}

// CollectHost reads the host facts of the real machine.
func CollectHost(ctx context.Context) Host {
	hostInfo := Host{OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runtime.NumCPU()}

	if infos, err := cpu.InfoWithContext(ctx); err == nil && len(infos) > 0 {
		hostInfo.CPUModel = infos[0].ModelName
	}

	if kernel, err := host.KernelVersionWithContext(ctx); err == nil {
		hostInfo.Kernel = kernel
	}

	if total, ok := memlimit.EffectiveMemoryBytes(); ok && total > 0 {
		hostInfo.MemoryTotalBytes = uint64(total)
	} else if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		hostInfo.MemoryTotalBytes = vm.Total
	}

	hostInfo.MemoryUsedBytes = processMemory()

	return hostInfo
}

func processMemory() uint64 {
	if status := meminfo.Collect(meminfo.DefaultRoots()).Status; status.Present {
		return status.RssAnonBytes + status.RssFileBytes + status.RssShmemBytes
	}

	var stats runtime.MemStats

	runtime.ReadMemStats(&stats)

	return stats.Sys
}
