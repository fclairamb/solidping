package checkdocker

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/moby/moby/client"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/discovery"
)

// FindingKeyPrefix starts the key of a container finding: the key is the
// container name, which survives a container recreated for an image update
// (spec 2026-12-19-02), unlike its ID.
const FindingKeyPrefix = "name:"

var _ checkerdef.Discoverer = (*DockerChecker)(nil)

// Discover implements checkerdef.Discoverer: the containers, stopped ones
// included (spec 2026-12-22-01), of the endpoint the check talks to, whatever its mode, one page at a time. The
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

	listed, err := cli.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	page := pageContainers(discovery.MapContainerSummaries(listed.Items), cursor, checkerdef.MaxFindingsPerPage)
	page.IncludesStopped = true

	return page, nil
}

// pageContainers sorts the containers by name and returns the page of at most
// size findings after cursor. A container whose name cannot be a finding key is
// left out: it must not get its page refused.
func pageContainers(containers []discovery.DiscoveredContainer, cursor string, size int) *checkerdef.Findings {
	named := make([]discovery.DiscoveredContainer, 0, len(containers))

	for i := range containers {
		name := containers[i].Name
		if name != "" && name > cursor && len(FindingKeyPrefix)+len(name) <= checkerdef.MaxFindingKeyBytes {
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

	facts := map[string]any{
		"name":   ctr.Name,
		"image":  truncateFact(ctr.Image),
		"state":  ctr.State,
		"status": truncateFact(ctr.Status),
		"health": ctr.HealthStatus,
	}

	fitFacts(facts, ports, ctr.Labels)

	return checkerdef.Finding{Key: FindingKeyPrefix + ctr.Name, Label: ctr.Name, Facts: facts}
}

const (
	// maxLabelValueBytes is the longest label value a finding carries.
	maxLabelValueBytes = 512
	// maxTextFactBytes caps the image and the status.
	maxTextFactBytes = 512
	// labelsReserve is what the labels may use before ports are dropped.
	labelsReserve = 1024

	factPorts           = "ports"
	factLabels          = "labels"
	factLabelsTruncated = "labelsTruncated"
)

// fitFacts adds the ports and the labels to the facts and keeps the whole under
// checkerdef.MaxFindingFactsBytes, so that one container never gets its page
// refused: the ports leave labelsReserve to the labels, and among the labels
// the explicit checks are dropped before those that say whether to watch the
// container.
func fitFacts(facts map[string]any, ports []any, labels map[string]string) {
	facts[factPorts] = []any{}
	room := checkerdef.MaxFindingFactsBytes - jsonSize(facts)
	portRoom := room

	if len(labels) > 0 {
		room -= labelsOverhead
		portRoom = room - labelsReserve
	}

	fitting := 0

	for _, port := range ports {
		size := jsonSize(port) + 1
		if size > portRoom {
			break
		}

		portRoom -= size
		room -= size
		fitting++
	}

	facts[factPorts] = ports[:fitting]

	order := make([]string, 0, len(labels))
	for key := range labels {
		order = append(order, key)
	}

	sort.Slice(order, func(i, j int) bool {
		left, right := isCheckLabel(order[i]), isCheckLabel(order[j])
		if left != right {
			return right
		}

		return order[i] < order[j]
	})

	kept := map[string]any{}

	for _, key := range order {
		value := labels[key]
		// The key, the value, a colon and a comma.
		size := jsonSize(key) + jsonSize(value) + 2

		if len(value) > maxLabelValueBytes || size > room {
			facts[factLabelsTruncated] = true

			continue
		}

		room -= size
		kept[key] = value
	}

	if len(kept) > 0 {
		facts[factLabels] = kept
	}
}

// labelsOverhead is the JSON around the labels: their key and the truncated
// flag.
const labelsOverhead = 64

func isCheckLabel(key string) bool {
	return strings.HasPrefix(key, discovery.ContainerLabelPrefix+"check.")
}

func jsonSize(value any) int {
	raw, err := json.Marshal(value)
	if err != nil {
		return checkerdef.MaxFindingFactsBytes + 1
	}

	return len(raw)
}

func truncateFact(text string) string {
	if len(text) <= maxTextFactBytes {
		return text
	}

	return strings.ToValidUTF8(text[:maxTextFactBytes], "")
}
