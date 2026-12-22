package discovery

import (
	"encoding/json"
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
	ownedHost          = "config.host"
)

// ItemKeyLabelPrefix starts the key of an explicit check of a container:
// label:<key> for solidping.check.<key>.
const ItemKeyLabelPrefix = "label:"

// Facts of a container finding.
const (
	factState           = "state"
	factLabels          = "labels"
	factLabelsTruncated = "labelsTruncated"
)

//nolint:gochecknoinits // the built-in suggesters register with the registry, like the checkers
func init() {
	RegisterSuggester(checkerdef.CheckTypeDocker, dockerSuggester{})
	RegisterSuggester(checkerdef.CheckTypeSleep, SuggesterFunc(SuggestSleepFinding))
}

// dockerSuggester is the suggester of the containers a docker check lists.
type dockerSuggester struct{}

// Suggest implements FindingSuggester.
func (dockerSuggester) Suggest(source *models.Check, region string, finding checkerdef.Finding) []SuggestedCheck {
	return SuggestDockerFinding(source, region, finding)
}

// Presence implements PresenceReader: Docker reports no published port for a
// container that is stopped, or that is between two restarts.
func (dockerSuggester) Presence(finding checkerdef.Finding) Presence {
	return presenceOf(factString(finding.Facts, factState))
}

// presenceOf is the presence of a container in a Docker state.
func presenceOf(state string) Presence {
	switch state {
	case "exited", "dead", "created", "paused":
		return PresenceStopped
	case "restarting":
		return PresenceUnstable
	default:
		return PresenceRunning
	}
}

// SuggestDockerFinding turns a container listed by a docker check into its
// suggested checks: a docker check on the container, on the host of the source
// (A9), then the checks its solidping.check.* labels name, or one check per
// published port without any (spec 2026-12-22-01). Each depends on the source.
// Facts are untrusted: the name must be a valid container name, a port must be
// in range, a label must follow its format, anything else is dropped. A
// container with solidping.enable=false suggests nothing.
func SuggestDockerFinding(source *models.Check, _ string, finding checkerdef.Finding) []SuggestedCheck {
	name, _ := finding.Facts["name"].(string)
	if !dockerconfig.ValidContainerName(name) || strings.HasPrefix(name, "/") {
		return nil
	}

	truncated, _ := finding.Facts[factLabelsTruncated].(bool)

	labels := parseContainerLabels(factStrings(finding.Facts[factLabels]), truncated)
	if labels.Disabled {
		return nil
	}

	host, _ := source.Config["host"].(string)
	settings, _ := checkerdef.DiscoverySettingsFrom(source.Config)

	input := &ContainerSuggestInput{
		ContainerID:  finding.Key,
		Name:         name,
		DisplayName:  labels.Name,
		Image:        factString(finding.Facts, "image"),
		State:        factString(finding.Facts, factState),
		HealthStatus: factString(finding.Facts, "health"),
		DockerHost:   host,
		HostAddress:  settings.Address,
	}

	if len(labels.Checks) == 0 {
		input.Ports = publishedPorts(factPorts(finding.Facts["ports"]))
	}

	// The docker check, then one check per port, in the order of the ports.
	suggested := SuggestContainerChecks(input)
	suggested[0].ItemKey = ItemKeyDocker
	suggested[0].Owned = []string{ownedName, ownedContainerName}

	mode := checkerdef.AutoCreateAll
	if labels.Auto || len(labels.Checks) > 0 {
		mode = checkerdef.AutoCreateLabeled
	}

	suggested[0].AutoCreate = mode

	address := settings.Address
	if address == "" {
		address = tcpEndpointHost(host)
	}

	for i := range input.Ports {
		decoratePortCheck(&suggested[i+1], &input.Ports[i], settings.Address != "")

		if portReachable(address, input.Ports[i].IP) {
			suggested[i+1].AutoCreate = mode
		}
	}

	suggested = append(suggested, explicitChecks(input, labels.Checks)...)

	for i := range suggested {
		suggested[i].Relation = models.DiscoveryRelationDepends
		suggested[i].Period = labels.Period
		suggested[i].Metadata = withLabelErrors(suggested[i].Metadata, labels.Errors)
	}

	return suggested
}

// decoratePortCheck sets the item key, the owned fields and the automatic
// config of the check of a published port. The host follows the source only
// when its settings name it.
func decoratePortCheck(suggested *SuggestedCheck, port *ContainerPort, ownsHost bool) {
	suggested.ItemKey = fmt.Sprintf("%s%d/%s", itemKeyPortPrefix, port.PublicPort, port.Type)

	if suggested.Type == checkTypeTCP {
		suggested.Owned = []string{ownedName, ownedPort}
		if ownsHost {
			suggested.Owned = append(suggested.Owned, ownedHost)
		}

		return
	}

	suggested.Owned = []string{ownedName, ownedURL}
	// A root that answers 401 or 404 proves that the service answers.
	suggested.AutoConfig = map[string]any{"expected_status_codes": []string{"2XX", "3XX", "4XX"}}
}

// portReachable reports whether a port published on ip can be expected to
// answer on address: the address is known, and a port bound to the loopback of
// the Docker host answers only on it.
func portReachable(address, ip string) bool {
	return address != "" && (!isLoopbackHost(ip) || isLoopbackHost(address))
}

// publishedPorts keeps the ports a check can reach: published, TCP, and once
// each (Docker lists a port once per address family). Of two bindings of one
// port, the one that is not on the loopback wins.
func publishedPorts(ports []ContainerPort) []ContainerPort {
	out := make([]ContainerPort, 0, len(ports))
	index := map[uint16]int{}

	for i := range ports {
		port := ports[i]
		if port.PublicPort == 0 || port.Type != schemeTCPLower {
			continue
		}

		pos, seen := index[port.PublicPort]
		if !seen {
			index[port.PublicPort] = len(out)
			out = append(out, port)

			continue
		}

		if isLoopbackHost(out[pos].IP) && !isLoopbackHost(port.IP) {
			out[pos] = port
		}
	}

	return out
}

// explicitChecks are the checks the solidping.check.* labels name.
func explicitChecks(input *ContainerSuggestInput, checks []labelCheck) []SuggestedCheck {
	name := input.DisplayName
	if name == "" {
		name = input.Name
	}

	meta := containerMetadata(input)
	seen := map[string]struct{}{}
	out := make([]SuggestedCheck, 0, len(checks))

	for i := range checks {
		check := &checks[i]
		suggested := SuggestedCheck{
			GroupKey:   input.ContainerID,
			GroupLabel: input.Name,
			Name:       fmt.Sprintf("%s · %s", name, check.Key),
			Slug:       dedupSlug(seen, checkSlug(input.Name, check.Key, 0)),
			ItemKey:    ItemKeyLabelPrefix + check.Key,
			Metadata:   meta,
			AutoCreate: checkerdef.AutoCreateLabeled,
		}

		if check.URL != "" {
			suggested.Type = checkTypeHTTP
			suggested.Config = mustJSON(map[string]any{cfgKeyURL: check.URL})
			suggested.Owned = []string{ownedName, ownedURL}
		} else {
			suggested.Type = checkTypeTCP
			suggested.Config = mustJSON(map[string]any{cfgKeyHost: check.Host, cfgKeyPort: check.Port})
			suggested.Owned = []string{ownedName, ownedHost, ownedPort}
		}

		out = append(out, suggested)
	}

	return out
}

// withLabelErrors adds the ignored labels of a container to the metadata of its
// rows, for the suggestions page.
func withLabelErrors(meta json.RawMessage, errs []LabelError) json.RawMessage {
	if len(errs) == 0 {
		return meta
	}

	return withMetadata(meta, map[string]any{"labelErrors": errs})
}

// factStrings reads a map of strings, dropping the other values.
func factStrings(raw any) map[string]string {
	obj, _ := raw.(map[string]any)
	out := make(map[string]string, len(obj))

	for key, value := range obj {
		if text, ok := value.(string); ok {
			out[key] = text
		}
	}

	return out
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
			PrivatePort: uint16(private),
			PublicPort:  uint16(public),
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
		AutoCreate: checkerdef.AutoCreateAll,
	}}
}
