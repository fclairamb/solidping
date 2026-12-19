package discovery

import (
	"fmt"
	"strings"

	dockerconfig "github.com/fclairamb/solidping/server/internal/checkers/checkdocker/config"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Item keys of the checks suggested for a container.
const (
	// ItemKeyDocker is the docker check of a container.
	ItemKeyDocker = "docker"
	// itemKeyPortPrefix starts the key of a port check: port:<public>/<protocol>.
	itemKeyPortPrefix = "port:"
	// maxPort is the highest TCP or UDP port.
	maxPort = 65535
)

// Owned fields of a suggested check: what discovery may update later on the
// promoted check (spec 2026-12-19-03).
const (
	ownedName          = "name"
	ownedContainerName = "config.containerName"
	ownedURL           = "config.url"
	ownedPort          = "config.port"
)

//nolint:gochecknoinits // the built-in suggesters register with the registry, like the checkers
func init() {
	RegisterSuggester(checkerdef.CheckTypeDocker, SuggesterFunc(SuggestDockerFinding))
	RegisterSuggester(checkerdef.CheckTypeSleep, SuggesterFunc(SuggestSleepFinding))
}

// SuggestDockerFinding turns a container listed by a docker check into the
// suggested checks of SuggestContainerChecks: a docker check on the container,
// on the host of the source (A9), and one check per published port. Each
// depends on the source. Facts are untrusted: the name must be a valid
// container name, a port must be in range, anything else is dropped.
func SuggestDockerFinding(source *models.Check, _ string, finding checkerdef.Finding) []SuggestedCheck {
	name, _ := finding.Facts["name"].(string)
	if !dockerconfig.ValidContainerName(name) || strings.HasPrefix(name, "/") {
		return nil
	}

	host, _ := source.Config["host"].(string)

	input := &ContainerSuggestInput{
		ContainerID:  finding.Key,
		Name:         name,
		Image:        factString(finding.Facts, "image"),
		State:        factString(finding.Facts, "state"),
		HealthStatus: factString(finding.Facts, "health"),
		DockerHost:   host,
		Ports:        factPorts(finding.Facts["ports"]),
	}

	suggested := SuggestContainerChecks(input)

	// SuggestContainerChecks emits the docker check, then one check per
	// published port, in the order of the ports.
	published := make([]ContainerPort, 0, len(input.Ports))

	for _, port := range input.Ports {
		if port.PublicPort != 0 {
			published = append(published, port)
		}
	}

	for i := range suggested {
		suggested[i].Relation = models.DiscoveryRelationDepends

		if i == 0 {
			suggested[i].ItemKey = ItemKeyDocker
			suggested[i].Owned = []string{ownedName, ownedContainerName}

			continue
		}

		port := published[i-1]
		suggested[i].ItemKey = fmt.Sprintf("%s%d/%s", itemKeyPortPrefix, port.PublicPort, port.Type)

		if suggested[i].Type == checkTypeTCP {
			suggested[i].Owned = []string{ownedName, ownedPort}
		} else {
			suggested[i].Owned = []string{ownedName, ownedURL}
		}
	}

	return suggested
}

// factString reads a string fact, "" when absent or not a string.
func factString(facts map[string]any, key string) string {
	value, _ := facts[key].(string)

	return value
}

// factPorts reads the ports of a container finding, keeping only well-formed
// entries: a private port in range, a public port in range or 0, and tcp or
// udp.
func factPorts(raw any) []ContainerPort {
	list, _ := raw.([]any)
	ports := make([]ContainerPort, 0, len(list))

	for _, entry := range list {
		obj, ok := entry.(map[string]any)
		if !ok {
			continue
		}

		private, privateOK := factPort(obj["private"])
		public, publicOK := factPort(obj["public"])
		protocol, _ := obj["protocol"].(string)

		if !privateOK || !publicOK || private == 0 || (protocol != "tcp" && protocol != "udp") {
			continue
		}

		ip, _ := obj["ip"].(string)
		ports = append(ports, ContainerPort{
			PrivatePort: uint16(private), //nolint:gosec // bounded by factPort
			PublicPort:  uint16(public),  //nolint:gosec // bounded by factPort
			Type:        protocol,
			IP:          ip,
		})
	}

	return ports
}

// factPort reads a port number from a JSON fact: an integer from 0 to 65535.
func factPort(raw any) (int, bool) {
	var port int

	switch number := raw.(type) {
	case float64:
		if number != float64(int(number)) {
			return 0, false
		}

		port = int(number)
	case int:
		port = number
	default:
		return 0, false
	}

	return port, port >= 0 && port <= maxPort
}

// SuggestSleepFinding is the suggester of the synthetic sleep source: one sleep
// check per thing, depending on the source, named after the label.
func SuggestSleepFinding(_ *models.Check, _ string, finding checkerdef.Finding) []SuggestedCheck {
	name, _ := finding.Facts["name"].(string)
	if name == "" {
		return nil
	}

	label := finding.Label
	if label == "" {
		label = name
	}

	return []SuggestedCheck{{
		GroupKey:   finding.Key,
		GroupLabel: label,
		Name:       label,
		Slug:       slugify(name),
		Type:       string(checkerdef.CheckTypeSleep),
		Config:     mustJSON(map[string]any{"sleep_ms": 1}),
		ItemKey:    string(checkerdef.CheckTypeSleep),
		Owned:      []string{ownedName},
		Relation:   models.DiscoveryRelationDepends,
	}}
}
