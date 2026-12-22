package discovery

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/egress"
)

// defaultContainerListTimeout is the per-endpoint timeout applied when the job
// config does not set one.
const defaultContainerListTimeout = 10 * time.Second

// Container health-status words recognized in a container's Status string.
const (
	HealthHealthy   = "healthy"
	HealthUnhealthy = "unhealthy"
	HealthStarting  = "starting"
)

// DiscoveredContainer is one container enumerated from a configured
// Docker-compatible endpoint. It is the engine's output, independent of the job
// plumbing and of the suggested-check shape, so it can be unit-tested against a
// fake Docker API.
type DiscoveredContainer struct {
	ID           string          // full container ID — the group identity
	Name         string          // container name, leading slash stripped
	Image        string          // image reference
	State        string          // e.g. "running"
	Status       string          // human status, e.g. "Up 2 hours (healthy)"
	HealthStatus string          // parsed from Status when present, else ""
	Ports        []ContainerPort // published + exposed ports
	// Labels are the solidping.* labels of the container, nil when it has none.
	Labels map[string]string
}

// ListContainers connects to one Docker-compatible endpoint and returns its
// running containers. It builds the client exactly as the docker checker does
// (host + API-version negotiation), so it works against Docker and Podman
// sockets and tcp:// endpoints unchanged. The caller is responsible for
// per-endpoint error handling (log-and-continue).
func ListContainers(ctx context.Context, endpoint string, timeout time.Duration) ([]DiscoveredContainer, error) {
	if timeout <= 0 {
		timeout = defaultContainerListTimeout
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// API-version negotiation is on by default in this client, so the endpoint
	// host is the only thing worth configuring — same wiring as the docker
	// checker, so Docker sockets, Podman sockets and tcp:// all work unchanged.
	opts, err := containerClientOpts(ctx, endpoint)
	if err != nil {
		return nil, err
	}

	cli, err := client.New(opts...)
	if err != nil {
		return nil, fmt.Errorf("create docker client for %q: %w", endpoint, err)
	}

	defer func() { _ = cli.Close() }()

	// All:false → running containers only; the suggestion set stays scoped to
	// things currently worth monitoring (decision 3 in the spec).
	listed, err := cli.ContainerList(ctx, client.ContainerListOptions{All: false})
	if err != nil {
		return nil, fmt.Errorf("list containers on %q: %w", endpoint, err)
	}

	summaries := listed.Items

	return MapContainerSummaries(summaries), nil
}

// MapContainerSummaries maps the answer of a Docker container list. Shared
// by the container scan and the docker checker's listing (spec 2026-12-19-02).
func MapContainerSummaries(summaries []container.Summary) []DiscoveredContainer {
	out := make([]DiscoveredContainer, 0, len(summaries))
	for i := range summaries {
		out = append(out, mapSummary(&summaries[i]))
	}

	return out
}

// containerClientOpts builds the Docker client options for endpoint. With no
// enforcing egress guard on ctx the client keeps its own transport. Under an
// enforcing guard a unix:// (or any non-tcp) endpoint is refused, since a local
// socket is not an IP dial the policy can judge, and a tcp:// endpoint is
// dialed through the guard, pinned to the configured host.
func containerClientOpts(ctx context.Context, endpoint string) ([]client.Opt, error) {
	opts := make([]client.Opt, 0, 2) // host + the optional guarded dialer
	opts = append(opts, client.WithHost(endpoint))

	hostURL, err := client.ParseHostURL(endpoint)
	if err != nil {
		return nil, fmt.Errorf("parse docker endpoint %q: %w", endpoint, err)
	}

	guard := egress.FromContext(ctx)
	if !guard.Enforcing() {
		// The client dials a unix:// endpoint itself: it must be a listed
		// Docker socket, like a docker check's host (spec 2026-11-27-03).
		if hostURL.Scheme == "unix" {
			if err := checkerdef.DockerSocketAllowed(checkerdef.DockerSocketAllowlistFrom(ctx), hostURL.Host); err != nil {
				return nil, err
			}
		}

		return opts, nil
	}

	if hostURL.Scheme != schemeTCPLower {
		denied := &egress.DeniedError{Host: endpoint}
		egress.RecordDenial(ctx, denied)

		return nil, denied
	}

	addr := hostURL.Host
	opts = append(opts, client.WithDialContext(
		func(dialCtx context.Context, network, _ string) (net.Conn, error) {
			return guard.DialContext(dialCtx, network, addr)
		},
	))

	return opts, nil
}

// mapSummary converts a Docker container summary into a DiscoveredContainer.
func mapSummary(summary *container.Summary) DiscoveredContainer {
	ports := make([]ContainerPort, 0, len(summary.Ports))
	for i := range summary.Ports {
		ports = append(ports, ContainerPort{
			PrivatePort: summary.Ports[i].PrivatePort,
			PublicPort:  summary.Ports[i].PublicPort,
			Type:        summary.Ports[i].Type,
			IP:          portIP(summary.Ports[i]),
		})
	}

	return DiscoveredContainer{
		ID:           summary.ID,
		Name:         containerName(summary.Names),
		Image:        summary.Image,
		State:        string(summary.State),
		Status:       summary.Status,
		HealthStatus: parseHealthStatus(summary.Status),
		Ports:        ports,
		Labels:       solidpingLabels(summary.Labels),
	}
}

// solidpingLabels keeps the labels discovery reads: any other label of a
// container is none of our business and never leaves its host.
func solidpingLabels(labels map[string]string) map[string]string {
	var out map[string]string

	for key, value := range labels {
		if !strings.HasPrefix(key, ContainerLabelPrefix) {
			continue
		}

		if out == nil {
			out = map[string]string{}
		}

		out[key] = value
	}

	return out
}

// portIP is the host address a port is published on, "" when unset.
func portIP(port container.PortSummary) string {
	if !port.IP.IsValid() {
		return ""
	}

	return port.IP.String()
}

// containerName returns the first name with its leading slash stripped (Docker
// reports names as "/web"), mirroring how the docker checker derives its name.
func containerName(names []string) string {
	if len(names) == 0 {
		return ""
	}

	return strings.TrimPrefix(names[0], "/")
}

// parseHealthStatus extracts the health word from a container status string. The
// list endpoint does not return State.Health, but the Status string embeds it as
// a parenthesised suffix when a HEALTHCHECK is declared, e.g. "Up 2 hours
// (healthy)" / "Up 5 minutes (unhealthy)" / "Up 1 second (health: starting)".
func parseHealthStatus(status string) string {
	open := strings.LastIndex(status, "(")
	if open < 0 {
		return ""
	}

	end := strings.LastIndex(status, ")")
	if end <= open {
		return ""
	}

	inner := strings.TrimSpace(status[open+1 : end])

	// "health: starting" → "starting"; "healthy"/"unhealthy" pass through.
	if rest, ok := strings.CutPrefix(inner, "health:"); ok {
		inner = strings.TrimSpace(rest)
	}

	switch inner {
	case HealthHealthy, HealthUnhealthy, HealthStarting:
		return inner
	default:
		return ""
	}
}
