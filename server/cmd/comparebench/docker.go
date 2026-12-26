package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// targetHost is the name the containers reach the harness by, on Linux and
// on Docker Desktop alike.
const targetHost = "host.docker.internal"

var errDocker = errors.New("docker")

// docker runs a command of the docker CLI and returns its trimmed output.
func docker(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)

	var stderr strings.Builder

	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%w %s: %w: %s", errDocker, args[0], err, strings.TrimSpace(stderr.String()))
	}

	return strings.TrimSpace(string(out)), nil
}

// newEngineClient reaches the engine the docker CLI uses. The Go client reads
// DOCKER_HOST but no context: with DOCKER_CONTEXT, or a context selected with
// `docker context use`, it would sample another engine than the CLI's.
func newEngineClient(ctx context.Context) (*client.Client, error) {
	opts := []client.Opt{client.FromEnv}

	if os.Getenv("DOCKER_HOST") == "" {
		host, err := docker(ctx, "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
		if err != nil {
			return nil, err
		}

		opts = append(opts, client.WithHost(host))
	}

	api, err := client.New(opts...)
	if err != nil {
		return nil, fmt.Errorf("docker client: %w", err)
	}

	return api, nil
}

// checkEngine fails before the warm-up when the engine cannot give an honest
// measure: some do not report the anonymous memory, or ignore the CPU pinning
// without an error.
func (s *sampler) checkEngine(ctx context.Context, names []string, lim limits) error {
	for _, name := range names {
		if _, err := s.read(ctx, name); err != nil {
			return err
		}

		pinned, err := docker(ctx, "inspect", "--format", "{{.HostConfig.CpusetCpus}}", name)
		if err != nil {
			return err
		}

		if pinned != lim.Cpuset {
			return fmt.Errorf("%w: the engine ignored -cpuset %s on %s", errDocker, lim.Cpuset, name)
		}
	}

	return nil
}

// limits are the resources given to every container of a run.
type limits struct {
	CPUs   string `json:"cpus"`
	Memory string `json:"memory"`
	Cpuset string `json:"cpuset,omitempty"`
}

// containerSpec is one container of a stack.
type containerSpec struct {
	name    string // docker name, also its hostname on the bench network
	image   string
	env     []string
	publish int // container port published on a random loopback port, 0 for none
	command []string
}

func runContainer(ctx context.Context, network string, spec *containerSpec, lim limits) error {
	args := []string{
		"run", "-d", "--name", spec.name, "--network", network,
		"--add-host", targetHost + ":host-gateway",
		// memory-swap = memory: no swap, or the limit would not mean what it says.
		"--cpus", lim.CPUs, "--memory", lim.Memory, "--memory-swap", lim.Memory,
	}

	if lim.Cpuset != "" {
		args = append(args, "--cpuset-cpus", lim.Cpuset)
	}

	if spec.publish != 0 {
		args = append(args, "-p", fmt.Sprintf("127.0.0.1::%d", spec.publish))
	}

	for _, kv := range spec.env {
		args = append(args, "-e", kv)
	}

	args = append(args, spec.image)
	args = append(args, spec.command...)

	_, err := docker(ctx, args...)

	return err
}

// publishedURL is where the harness reaches a published container port.
func publishedURL(ctx context.Context, name string, port int) (string, error) {
	out, err := docker(ctx, "port", name, fmt.Sprintf("%d/tcp", port))
	if err != nil {
		return "", err
	}

	return "http://" + strings.Fields(out)[0], nil
}

// removeStack deletes the containers, their volumes and their network. It has
// its own deadline: an interrupted run must clean up too.
func removeStack(network string, names []string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	for _, name := range names {
		_, _ = docker(ctx, "rm", "-f", "-v", name)
	}

	_, _ = docker(ctx, "network", "rm", network)
}

// sample is one reading of a container's own counters.
type sample struct {
	At time.Time `json:"at"`
	// CPUNanos is the CPU time used since the container started.
	CPUNanos uint64 `json:"cpuNanos"`
	// AnonBytes is the memory the kernel cannot reclaim by dropping file
	// cache: what counts for the OOM killer.
	AnonBytes uint64 `json:"anonBytes"`
	// WorkingSetBytes is the usage minus the inactive file cache, the number
	// `docker stats` and `kubectl top` show.
	WorkingSetBytes  uint64 `json:"workingSetBytes"`
	ThrottledPeriods uint64 `json:"throttledPeriods"`
	// DiskWriteBytes is nil when the kernel does not report block I/O (some
	// cgroup v1 hosts and VMs): unknown is not zero.
	DiskWriteBytes *uint64 `json:"diskWriteBytes,omitempty"`
}

// sampler reads the counters through the Docker API, which answers the same
// way on cgroup v1, cgroup v2 and Docker Desktop.
type sampler struct{ api *client.Client }

func (s *sampler) read(ctx context.Context, name string) (sample, error) {
	result, err := s.api.ContainerStats(ctx, name, client.ContainerStatsOptions{})
	if err != nil {
		return sample{}, fmt.Errorf("stats of %s: %w", name, err)
	}

	defer func() { _ = result.Body.Close() }()

	var stats container.StatsResponse
	if err := json.NewDecoder(result.Body).Decode(&stats); err != nil {
		return sample{}, fmt.Errorf("decode the stats of %s: %w", name, err)
	}

	return toSample(&stats)
}

func toSample(stats *container.StatsResponse) (sample, error) {
	mem := stats.MemoryStats.Stats

	// cgroup v2 names it anon, v1 total_rss.
	anon, ok := mem["anon"]
	if !ok {
		anon, ok = mem["total_rss"]
	}

	if !ok || stats.CPUStats.CPUUsage.TotalUsage == 0 {
		return sample{}, fmt.Errorf("%w: no anonymous memory or CPU counter for container %s: "+
			"it stopped, or this engine does not report them", errDocker, stats.Name)
	}

	inactiveFile, ok := mem["inactive_file"]
	if v1, isV1 := mem["total_inactive_file"]; isV1 {
		inactiveFile = v1
	} else if !ok {
		inactiveFile = 0
	}

	out := sample{
		At:               stats.Read,
		CPUNanos:         stats.CPUStats.CPUUsage.TotalUsage,
		AnonBytes:        anon,
		WorkingSetBytes:  stats.MemoryStats.Usage - min(inactiveFile, stats.MemoryStats.Usage),
		ThrottledPeriods: stats.CPUStats.ThrottlingData.ThrottledPeriods,
	}

	for index := range stats.BlkioStats.IoServiceBytesRecursive {
		entry := &stats.BlkioStats.IoServiceBytesRecursive[index]
		if strings.EqualFold(entry.Op, "write") {
			if out.DiskWriteBytes == nil {
				out.DiskWriteBytes = new(uint64)
			}

			*out.DiskWriteBytes += entry.Value
		}
	}

	return out, nil
}

// hostInfo is what a reader needs to judge a number, and to reproduce it.
type hostInfo struct {
	Kernel        string            `json:"kernel"`
	OS            string            `json:"os"`
	Arch          string            `json:"arch"`
	CPUModel      string            `json:"cpuModel,omitempty"`
	CPUs          string            `json:"cpus"`
	MemoryBytes   string            `json:"memoryBytes"`
	Docker        string            `json:"docker"`
	CgroupVersion string            `json:"cgroupVersion"`
	Images        map[string]string `json:"images"`
}

func describeHost(ctx context.Context, images []string) (hostInfo, error) {
	const format = "{{.KernelVersion}}|{{.OperatingSystem}}|{{.Architecture}}|{{.NCPU}}|" +
		"{{.MemTotal}}|{{.ServerVersion}}|{{.CgroupVersion}}"

	out, err := docker(ctx, "info", "--format", format)
	if err != nil {
		return hostInfo{}, err
	}

	fields := strings.Split(out, "|")
	if len(fields) != 7 {
		return hostInfo{}, fmt.Errorf("%w: unexpected answer to docker info: %q", errDocker, out)
	}

	info := hostInfo{
		Kernel: fields[0], OS: fields[1], Arch: fields[2], CPUs: fields[3],
		MemoryBytes: fields[4], Docker: fields[5], CgroupVersion: fields[6],
		CPUModel: cpuModel(ctx), Images: map[string]string{},
	}

	for _, image := range images {
		if _, err := docker(ctx, "image", "inspect", image); err != nil {
			if _, err := docker(ctx, "pull", "-q", image); err != nil {
				return hostInfo{}, err
			}
		}

		id, err := docker(ctx, "image", "inspect", "--format", "{{.Id}}", image)
		if err != nil {
			return hostInfo{}, err
		}

		info.Images[image] = id
	}

	return info, nil
}

// loadAverage and cpuModel read /proc on Linux and sysctl on macOS.
func loadAverage(ctx context.Context) string {
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return sysctl(ctx, "vm.loadavg")
	}

	return strings.TrimSpace(string(raw))
}

// oneMinuteLoad reads "0.52 0.58 0.59 1/389 12345" (Linux) and
// "{ 2.59 2.79 2.99 }" (macOS). It is 0 when the load is unknown.
func oneMinuteLoad(loads string) float64 {
	fields := strings.Fields(strings.Trim(loads, "{} "))
	if len(fields) == 0 {
		return 0
	}

	load, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}

	return load
}

func cpuModel(ctx context.Context) string {
	raw, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return sysctl(ctx, "machdep.cpu.brand_string")
	}

	lines := strings.Split(string(raw), "\n")

	index := slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, "model name") })
	if index < 0 {
		return ""
	}

	_, model, _ := strings.Cut(lines[index], ":")

	return strings.TrimSpace(model)
}

// sysctl is empty where the command or the name does not exist.
func sysctl(ctx context.Context, name string) string {
	out, err := exec.CommandContext(ctx, "sysctl", "-n", name).Output()
	if err != nil {
		return ""
	}

	return strings.TrimSpace(string(out))
}
