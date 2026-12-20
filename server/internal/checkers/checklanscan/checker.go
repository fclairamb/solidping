// Package checklanscan is the lan-scan check (spec 2026-12-19-05): a check
// whose run probes nothing and whose listing walks a network range, one
// chunk per page, and reports the hosts that answer with their open ports.
// It replaces the LAN discovery scans.
//
// Where it runs decides whether it may scan. On an agent, only when the
// operator started it with SP_AGENT_DISCOVERY_ENABLED and the range is inside
// SP_AGENT_DISCOVERY_CIDRS (Configure). Anywhere, never under an egress
// policy that refuses private targets.
package checklanscan

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checklanscan/config"
	disc "github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/egress"
)

// Probe settings of a chunk, those of the LAN scans it replaces.
const (
	scanConcurrency = 64
	probeTimeout    = "1s"
)

// Output keys of a run.
const (
	outputKeyAddresses = "addresses"
	outputKeyChunks    = "chunks"
)

// Errors of a range that cannot be scanned where the check runs.
var (
	ErrDiscoveryDisabled = errors.New(
		"this agent does not scan networks: its operator must start it with SP_AGENT_DISCOVERY_ENABLED=true")
	ErrNotAllowed    = errors.New("the range is outside the networks this agent may scan (SP_AGENT_DISCOVERY_CIDRS)")
	ErrEgressRefused = errors.New("LAN scans are not available: the egress policy of this deployment " +
		"refuses private targets; an operator can allow them with " + egress.EnvAllowPrivate + "=true")
)

// Settings say what the process running the check may scan.
type Settings struct {
	// Agent is set in a private-location agent: Enabled and Allowed apply.
	Agent bool
	// Enabled is SP_AGENT_DISCOVERY_ENABLED.
	Enabled bool
	// Allowed is SP_AGENT_DISCOVERY_CIDRS.
	Allowed []netip.Prefix
}

//nolint:gochecknoglobals // the process settings, set once at startup like checkbrowser.Configure
var settings atomic.Pointer[Settings]

// Configure sets what this process may scan. Not called: a server, which
// scans anything its egress policy allows.
func Configure(s Settings) {
	settings.Store(&s)
}

func current() Settings {
	if s := settings.Load(); s != nil {
		return *s
	}

	return Settings{}
}

// LANScanChecker implements checkerdef.Checker and checkerdef.Discoverer.
type LANScanChecker struct{}

var _ checkerdef.Discoverer = (*LANScanChecker)(nil)

// Type returns the check type identifier.
func (c *LANScanChecker) Type() checkerdef.CheckType {
	return checkerdef.CheckTypeLANScan
}

// Validate checks the configuration.
func (c *LANScanChecker) Validate(spec *checkerdef.CheckSpec) error {
	return checkconfig.ValidateSpec(spec)
}

// availability returns the coded refusal of a range where the check runs,
// nil when it may be scanned.
func availability(ctx context.Context, prefixes []netip.Prefix) error {
	settings := current()

	if settings.Agent {
		if !settings.Enabled {
			return checkerdef.NewListingError(checkerdef.ListingCodeDiscoveryDisabled, ErrDiscoveryDisabled)
		}

		for i := range prefixes {
			if !allowed(settings.Allowed, prefixes[i]) {
				return checkerdef.NewListingError(checkerdef.ListingCodeNotAllowed,
					fmt.Errorf("%w: %s", ErrNotAllowed, prefixes[i]))
			}
		}
	}

	if checkerdef.EgressEnforcing(ctx) {
		return checkerdef.NewListingError(checkerdef.ListingCodeEgressRefused, ErrEgressRefused)
	}

	return nil
}

func allowed(list []netip.Prefix, prefix netip.Prefix) bool {
	for i := range list {
		if list[i].Bits() <= prefix.Bits() && list[i].Contains(prefix.Addr()) {
			return true
		}
	}

	return false
}

// Execute probes nothing: it is up when the range can be scanned where the
// check runs, down with the reason otherwise.
func (c *LANScanChecker) Execute(ctx context.Context, config checkerdef.Config) (*checkerdef.Result, error) {
	cfg, err := checkerdef.AssertConfig[*LANScanConfig](config)
	if err != nil {
		return nil, err
	}

	start := time.Now()

	prefixes, err := cfg.Prefixes()
	if err != nil {
		return downResult(start, err.Error()), nil
	}

	if err := availability(ctx, prefixes); err != nil {
		return downResult(start, errors.Unwrap(err).Error()), nil
	}

	addresses := 0
	for i := range prefixes {
		addresses += 1 << (32 - prefixes[i].Bits())
	}

	return &checkerdef.Result{
		Status:   checkerdef.StatusUp,
		Duration: time.Since(start),
		Output: map[string]any{
			outputKeyAddresses: addresses,
			outputKeyChunks:    checkconfig.ChunkCount(prefixes),
		},
		Metrics: map[string]any{},
	}, nil
}

func downResult(start time.Time, message string) *checkerdef.Result {
	return &checkerdef.Result{
		Status:   checkerdef.StatusDown,
		Duration: time.Since(start),
		Output:   map[string]any{checkerdef.OutputKeyError: message},
		Metrics:  map[string]any{},
	}
}

// Discover implements checkerdef.Discoverer: it probes the chunk the cursor
// points to and returns one finding per host that answered, keyed by its
// address.
func (c *LANScanChecker) Discover(
	ctx context.Context, config checkerdef.Config, cursor string,
) (*checkerdef.Findings, error) {
	cfg, err := checkerdef.AssertConfig[*LANScanConfig](config)
	if err != nil {
		return nil, err
	}

	prefixes, err := cfg.Prefixes()
	if err != nil {
		return nil, err
	}

	ports, err := cfg.EffectivePorts(disc.DefaultPortList())
	if err != nil {
		return nil, err
	}

	if err = availability(ctx, prefixes); err != nil {
		return nil, err
	}

	index, err := checkconfig.ParseCursor(cursor)
	if err != nil {
		return nil, err
	}

	chunk, ok := checkconfig.Chunk(prefixes, index)
	if !ok {
		return &checkerdef.Findings{}, nil
	}

	return scanChunk(ctx, chunk, ports, index+1 < checkconfig.ChunkCount(prefixes), index)
}

// scanChunk probes the addresses of a chunk.
func scanChunk(
	ctx context.Context, chunk netip.Prefix, ports []int, more bool, index int,
) (*checkerdef.Findings, error) {
	hosts := make([]disc.HostInput, 0, 1<<(32-chunk.Bits()))
	for addr := chunk.Addr(); chunk.Contains(addr); addr = addr.Next() {
		hosts = append(hosts, disc.HostInput{IP: net.IP(addr.AsSlice())})
	}

	res, err := disc.ScanHosts(ctx, hosts, &disc.Config{
		Ports: ports, Concurrency: scanConcurrency, Timeout: probeTimeout, SkipSuggestions: true,
	})
	if err != nil {
		return nil, fmt.Errorf("scan %s: %w", chunk, err)
	}

	findings := &checkerdef.Findings{
		Items:   make([]checkerdef.Finding, 0, len(res.Hosts)),
		Partial: ctx.Err() != nil,
	}

	for i := range res.Hosts {
		findings.Items = append(findings.Items, HostFinding(&res.Hosts[i]))
	}

	if more {
		findings.Next = strconv.Itoa(index + 1)
	}

	return findings, nil
}

// HostFinding is the raw facts of one host that answered.
func HostFinding(host *disc.DiscoveredHost) checkerdef.Finding {
	label := host.Hostname
	if label == "" || len(label) > checkerdef.MaxFindingLabelBytes {
		label = host.IP
	}

	ports := make([]any, 0, len(host.OpenPorts))
	for _, port := range host.OpenPorts {
		ports = append(ports, port)
	}

	return checkerdef.Finding{
		Key:   host.IP,
		Label: label,
		Facts: map[string]any{
			disc.FactIP:            host.IP,
			disc.FactHostname:      host.Hostname,
			disc.FactICMPReachable: host.ICMPReachable,
			disc.FactOpenPorts:     ports,
		},
	}
}
