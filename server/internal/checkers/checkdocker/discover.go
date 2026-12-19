package checkdocker

import (
	"context"
	"fmt"
	"sort"

	"github.com/moby/moby/client"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/discovery"
)

// FindingKeyPrefix starts the key of a container finding: the key is the
// container name, which survives a container recreated for an image update
// (spec 2026-12-19-02), unlike its ID.
const FindingKeyPrefix = "name:"

var _ checkerdef.Discoverer = (*DockerChecker)(nil)

// Discover implements checkerdef.Discoverer: the running containers of the
// endpoint the check talks to, whatever its mode, one page at a time. The
// Docker API has no cursor, so each page lists, sorts by name and returns the
// page after the cursor (the last name of the previous page). The client is
// the checker's own, so the egress guard and the socket allowlist apply.
func (c *DockerChecker) Discover(
	ctx context.Context, config checkerdef.Config, cursor string,
) (*checkerdef.Findings, error) {
	cfg, err := checkerdef.AssertConfig[*DockerConfig](config)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, cfg.ResolveTimeout())
	defer cancel()

	cli, err := createClient(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create docker client: %w", err)
	}

	defer func() { _ = cli.Close() }()

	listed, err := cli.ContainerList(ctx, client.ContainerListOptions{All: false})
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	return pageContainers(discovery.MapContainerSummaries(listed.Items), cursor, checkerdef.MaxFindingsPerPage), nil
}

// pageContainers sorts the containers by name and returns the page of at most
// size findings after cursor.
func pageContainers(containers []discovery.DiscoveredContainer, cursor string, size int) *checkerdef.Findings {
	named := make([]discovery.DiscoveredContainer, 0, len(containers))

	for i := range containers {
		if containers[i].Name != "" && containers[i].Name > cursor {
			named = append(named, containers[i])
		}
	}

	sort.Slice(named, func(i, j int) bool { return named[i].Name < named[j].Name })

	page := &checkerdef.Findings{Items: make([]checkerdef.Finding, 0, min(len(named), size))}

	for i := range named {
		if len(page.Items) == size {
			page.Next = page.Items[len(page.Items)-1].Label

			break
		}

		page.Items = append(page.Items, containerFinding(&named[i]))
	}

	return page
}

// containerFinding is the raw facts of one container.
func containerFinding(ctr *discovery.DiscoveredContainer) checkerdef.Finding {
	ports := make([]any, 0, len(ctr.Ports))

	for i := range ctr.Ports {
		port := &ctr.Ports[i]
		ports = append(ports, map[string]any{
			"private":  int(port.PrivatePort),
			"public":   int(port.PublicPort),
			"protocol": port.Type,
			"ip":       port.IP,
		})
	}

	return checkerdef.Finding{
		Key:   FindingKeyPrefix + ctr.Name,
		Label: ctr.Name,
		Facts: map[string]any{
			"name":   ctr.Name,
			"image":  ctr.Image,
			"state":  ctr.State,
			"status": ctr.Status,
			"health": ctr.HealthStatus,
			"ports":  ports,
		},
	}
}
