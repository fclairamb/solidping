package checkfreeboxline

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	disc "github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/integrations/freebox"
)

// discoverPageSize is how many hosts one page probes: their default ports at
// 64 probes at once, one second a probe, stay inside the 30 seconds of a
// page.
const discoverPageSize = 32

var _ checkerdef.Discoverer = (*FreeboxLineChecker)(nil)

// Discover implements checkerdef.Discoverer (spec 2026-12-19-05): the hosts
// the Freebox knows behind it, probed like a LAN scan probes, one page of
// hosts at a time. A host that answers nothing keeps the reachability the box
// reports, so no known device is dropped. The cursor is the offset of the
// next host in the box's stable order. Without the pairing grant, the
// listing fails with FREEBOX_NOT_GRANTED.
func (c *FreeboxLineChecker) Discover(
	ctx context.Context, config checkerdef.Config, cursor string,
) (*checkerdef.Findings, error) {
	cfg, err := checkerdef.AssertConfig[*FreeboxLineConfig](config)
	if err != nil {
		return nil, err
	}

	offset, err := strconv.Atoi(cursor)
	if cursor == "" {
		offset, err = 0, nil
	}

	if err != nil || offset < 0 {
		return nil, fmt.Errorf("%w: invalid freebox cursor %q", checkerdef.ErrInvalidDiscovery, cursor)
	}

	hosts, err := c.lanHosts(ctx, cfg)
	if err != nil {
		return nil, err
	}

	page := &checkerdef.Findings{Items: make([]checkerdef.Finding, 0)}
	if offset >= len(hosts) {
		return page, nil
	}

	end := min(offset+discoverPageSize, len(hosts))
	if end < len(hosts) {
		page.Next = strconv.Itoa(end)
	}

	inputs := make([]disc.HostInput, 0, end-offset)
	for i := offset; i < end; i++ {
		inputs = append(inputs, disc.HostInput{IP: net.ParseIP(hosts[i].IP), HostnameHint: hosts[i].Name})
	}

	scanned, err := disc.ScanHosts(ctx, inputs, &disc.Config{})
	if err != nil {
		return nil, fmt.Errorf("scan freebox hosts: %w", err)
	}

	page.Partial = ctx.Err() != nil

	byIP := make(map[string]*disc.DiscoveredHost, len(scanned.Hosts))
	for i := range scanned.Hosts {
		byIP[scanned.Hosts[i].IP] = &scanned.Hosts[i]
	}

	for i := offset; i < end; i++ {
		page.Items = append(page.Items, freeboxFinding(&hosts[i], byIP[hosts[i].IP]))
	}

	return page, nil
}

// lanHosts lists the hosts of the box once each by IPv4 address, in its
// order.
func (c *FreeboxLineChecker) lanHosts(ctx context.Context, cfg *FreeboxLineConfig) ([]freebox.LanHost, error) {
	resolver := resolverFromContext(ctx)
	if resolver == nil {
		return nil, ErrResolverNotConfigured
	}

	conn, err := resolver(ctx, cfg.ConnectionUID)
	if err != nil {
		return nil, notGranted(fmt.Errorf("resolve freebox connection: %w", err))
	}

	client := freebox.NewClientWithAppID(conn.BaseURL, conn.AppID, conn.AppToken)
	if checkerdef.EgressEnforcing(ctx) {
		client = client.WithTransport(checkerdef.HTTPTransportFor(ctx, false))
	}

	listed, err := freebox.ListLanHosts(ctx, client)
	if err != nil {
		return nil, notGranted(err)
	}

	hosts := make([]freebox.LanHost, 0, len(listed))
	seen := make(map[string]bool, len(listed))

	for i := range listed {
		ip := net.ParseIP(listed[i].IP)
		if ip == nil || ip.To4() == nil || seen[ip.String()] {
			continue
		}

		seen[ip.String()] = true
		listed[i].IP = ip.String()
		hosts = append(hosts, listed[i])
	}

	return hosts, nil
}

// notGranted codes an error of a box that is not paired.
func notGranted(err error) error {
	if errors.Is(err, freebox.ErrFreeboxNotGranted) {
		return checkerdef.NewListingError(checkerdef.ListingCodeFreeboxNotGranted, err)
	}

	return err
}

// freeboxFinding is the raw facts of one host: what the probes saw when it
// answered, the box's reachability otherwise.
func freeboxFinding(host *freebox.LanHost, scanned *disc.DiscoveredHost) checkerdef.Finding {
	label := host.Name
	if label == "" || len(label) > checkerdef.MaxFindingLabelBytes {
		label = host.IP
	}

	facts := map[string]any{
		disc.FactIP:            host.IP,
		disc.FactHostname:      host.Name,
		disc.FactICMPReachable: host.Reachable,
		disc.FactOpenPorts:     []any{},
	}

	if scanned != nil {
		ports := make([]any, 0, len(scanned.OpenPorts))
		for _, port := range scanned.OpenPorts {
			ports = append(ports, port)
		}

		facts[disc.FactHostname] = scanned.Hostname
		facts[disc.FactICMPReachable] = scanned.ICMPReachable
		facts[disc.FactOpenPorts] = ports
	}

	return checkerdef.Finding{Key: host.IP, Label: label, Facts: facts}
}
