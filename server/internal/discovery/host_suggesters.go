package discovery

import (
	"net/netip"
	"slices"
	"strings"
	"unicode"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	lanconfig "github.com/fclairamb/solidping/server/internal/checkers/checklanscan/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Facts of a host finding (lan-scan, freebox_line; spec 2026-12-19-05).
const (
	FactIP            = "ip"
	FactHostname      = "hostname"
	FactICMPReachable = "icmpReachable"
	FactOpenPorts     = "openPorts"
)

// Facts of a workload finding (kubernetes).
const (
	FactUID               = "uid"
	FactKind              = "kind"
	FactNamespace         = "namespace"
	FactName              = "name"
	FactImages            = "images"
	FactDesiredReplicas   = "desiredReplicas"
	FactReadyReplicas     = "readyReplicas"
	FactAvailableReplicas = "availableReplicas"
	FactConditions        = "conditions"
	FactEndpoints         = "endpoints"
)

// Item keys of the checks suggested for a host or a workload.
const (
	// ItemKeyICMP is the ping check of a host.
	ItemKeyICMP = "icmp"
	// ItemKeyKubernetes is the replica-health check of a workload.
	ItemKeyKubernetes = "kubernetes"
	// maxHostnameLength caps a hostname fact.
	maxHostnameLength = 253
)

//nolint:gochecknoinits // the built-in suggesters register with the registry, like the checkers
func init() {
	RegisterSuggester(checkerdef.CheckTypeLANScan, SuggesterFunc(SuggestLANFinding))
	RegisterSuggester(checkerdef.CheckTypeFreeboxLine, SuggesterFunc(SuggestFreeboxFinding))
	RegisterSuggester(checkerdef.CheckTypeKubernetes, SuggesterFunc(SuggestKubernetesFinding))
}

// SuggestLANFinding turns a host listed by a lan-scan check into the checks a
// LAN scan suggested for it (SuggestChecks): a ping when it answered ICMP, one
// check per open port of a known service. Each is autonomous: the scan only
// lists hosts, its own state says nothing about them (A8). Facts are
// untrusted: the address must be in the range of the source, the ports among
// those it probes, the hostname sane.
func SuggestLANFinding(source *models.Check, _ string, finding checkerdef.Finding) []SuggestedCheck {
	cfg := &lanconfig.LANScanConfig{}
	if err := cfg.FromMap(source.Config); err != nil {
		return nil
	}

	prefixes, err := cfg.Prefixes()
	if err != nil {
		return nil
	}

	ports, err := cfg.EffectivePorts(DefaultPortList())
	if err != nil {
		return nil
	}

	addr, ok := hostAddress(finding)
	if !ok || !lanconfig.Contains(prefixes, addr) {
		return nil
	}

	return hostSuggestions(addr, finding, ports, CleanHostname)
}

// SuggestFreeboxFinding turns a host behind a Freebox, listed by its
// freebox_line check, into the checks the Freebox scan suggested for it:
// those of its open ports when it answered the probes, a ping when the box
// says it is reachable otherwise. Each is autonomous (A8).
func SuggestFreeboxFinding(_ *models.Check, _ string, finding checkerdef.Finding) []SuggestedCheck {
	addr, ok := hostAddress(finding)
	if !ok {
		return nil
	}

	return hostSuggestions(addr, finding, DefaultPortList(), cleanDeviceName)
}

// hostAddress reads the IPv4 address of a host finding, which must also be
// its key.
func hostAddress(finding checkerdef.Finding) (netip.Addr, bool) {
	text, _ := finding.Facts[FactIP].(string)

	addr, err := netip.ParseAddr(text)
	if err != nil || !addr.Is4() || addr.String() != finding.Key {
		return netip.Addr{}, false
	}

	return addr, true
}

// hostSuggestions is SuggestChecks over the cleaned facts of a host, each
// check autonomous and owning its name.
func hostSuggestions(
	addr netip.Addr, finding checkerdef.Finding, allowed []int, clean func(string) string,
) []SuggestedCheck {
	icmp, _ := finding.Facts[FactICMPReachable].(bool)
	hostname := clean(factString(finding.Facts, FactHostname))

	open := make([]int, 0)

	list, _ := finding.Facts[FactOpenPorts].([]any)
	for _, entry := range list {
		port, ok := factPort(entry)
		if ok && slices.Contains(allowed, port) && !slices.Contains(open, port) {
			open = append(open, port)
		}
	}

	slices.Sort(open)

	suggested := SuggestChecks(addr.String(), hostname, icmp, open)
	for i := range suggested {
		suggested[i].Relation = models.DiscoveryRelationAutonomous
		suggested[i].Owned = []string{ownedName}
	}

	return suggested
}

// CleanHostname lowercases a name and empties one longer than 253 characters
// or outside [a-z0-9.-].
func CleanHostname(name string) string {
	name = strings.ToLower(name)
	if len(name) > maxHostnameLength {
		return ""
	}

	for _, char := range name {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '.' && char != '-' {
			return ""
		}
	}

	return name
}

// cleanDeviceName keeps the name a Freebox gives a device ("Living room
// TV"), as its scan did, without control characters and at most 200 bytes.
func cleanDeviceName(name string) string {
	name = strings.TrimSpace(name)
	if len(name) > checkerdef.MaxFindingLabelBytes {
		return ""
	}

	for _, char := range name {
		if unicode.IsControl(char) {
			return ""
		}
	}

	return name
}

// SuggestKubernetesFinding turns a workload listed by a kubernetes check into
// the checks a Kubernetes scan suggested for it (SuggestKubernetesChecks), on
// the cluster of the source. Each depends on the source: a cluster API that
// is down says something about every workload behind it (A8). The workload
// the source itself watches is not suggested again.
func SuggestKubernetesFinding(source *models.Check, _ string, finding checkerdef.Finding) []SuggestedCheck {
	clusterUID, _ := source.Config["clusterUid"].(string)
	inCluster, _ := source.Config[cfgKeyInCluster].(bool)
	input := kubernetesInput(finding)

	if (clusterUID == "" && !inCluster) || input == nil {
		return nil
	}

	if input.Namespace == source.Config["namespace"] && input.Kind == source.Config["kind"] &&
		input.Name == source.Config["name"] {
		return nil
	}

	input.ClusterUID = clusterUID
	input.InCluster = inCluster

	suggested := SuggestKubernetesChecks(input)
	for i := range suggested {
		suggested[i].Relation = models.DiscoveryRelationDepends
		suggested[i].Owned = []string{ownedName}
	}

	return suggested
}

// kubernetesInput reads a workload finding, nil when it is not one.
func kubernetesInput(finding checkerdef.Finding) *KubernetesSuggestInput {
	facts := finding.Facts
	input := &KubernetesSuggestInput{
		UID:       factString(facts, FactUID),
		Kind:      factString(facts, FactKind),
		Namespace: factString(facts, FactNamespace),
		Name:      factString(facts, FactName),
	}

	if input.UID == "" || input.UID != finding.Key || input.Namespace == "" || input.Name == "" ||
		(input.Kind != workloadKindDeployment && input.Kind != workloadKindReplicaSet) {
		return nil
	}

	input.DesiredReplicas = factInt32(facts[FactDesiredReplicas])
	input.ReadyReplicas = factInt32(facts[FactReadyReplicas])
	input.AvailableReplicas = factInt32(facts[FactAvailableReplicas])

	images, _ := facts[FactImages].([]any)
	for _, image := range images {
		if text, ok := image.(string); ok && text != "" {
			input.Images = append(input.Images, text)
		}
	}

	conditions, _ := facts[FactConditions].([]any)
	for _, entry := range conditions {
		obj, _ := entry.(map[string]any)
		if obj == nil {
			continue
		}

		input.Conditions = append(input.Conditions, KubernetesCondition{
			Type: factString(obj, "type"), Status: factString(obj, "status"), Reason: factString(obj, "reason"),
		})
	}

	endpoints, _ := facts[FactEndpoints].([]any)
	for _, entry := range endpoints {
		if endpoint, ok := kubernetesEndpoint(entry); ok {
			input.Endpoints = append(input.Endpoints, endpoint)
		}
	}

	return input
}

// kubernetesEndpoint reads one endpoint fact: an address without spaces or
// slashes, a port from 1 to 65535, and a known scheme.
func kubernetesEndpoint(entry any) (KubernetesEndpoint, bool) {
	obj, _ := entry.(map[string]any)
	if obj == nil {
		return KubernetesEndpoint{}, false
	}

	address := factString(obj, "address")
	port, ok := factPort(obj["port"])
	scheme := factString(obj, "scheme")

	if !ok || port == 0 || address == "" || strings.ContainsAny(address, " /\\@?#") ||
		(scheme != schemeHTTPLower && scheme != schemeHTTPSLower && scheme != schemeTCPLower) {
		return KubernetesEndpoint{}, false
	}

	return KubernetesEndpoint{Address: address, Port: port, Scheme: scheme, Source: factString(obj, "source")}, true
}

// factInt32 reads a replica count, 0 when it is not a number in range.
func factInt32(raw any) int32 {
	number, ok := raw.(float64)
	if !ok {
		if value, isInt := raw.(int); isInt {
			number = float64(value)
		}
	}

	if number < 0 || number > 1<<31-1 || number != float64(int64(number)) {
		return 0
	}

	return int32(number)
}
