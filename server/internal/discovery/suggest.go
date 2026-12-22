package discovery

import (
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

const (
	// checkTypePing is the suggest-engine alias the urlparse layer uses; it is
	// normalized to "icmp" at promotion time.
	checkTypePing = "ping"
	checkTypeHTTP = "http"
	checkTypeTCP  = "tcp"
	// checkTypeDocker is the promoted check type for a discovered container; it
	// passes through normalizeCheckType unchanged.
	checkTypeDocker = "docker"
	// checkTypeKubernetes is the promoted check type for a discovered workload
	// (the replica-health monitor); it passes through normalizeCheckType
	// unchanged.
	checkTypeKubernetes = "kubernetes"
)

// schemeICMP is the scheme label used when building an ICMP check name/slug.
const schemeICMP = "icmp"

// Config keys shared across suggested-check builders.
const (
	cfgKeyHost = "host"
	cfgKeyURL  = "url"
	cfgKeyPort = "port"
)

// nonSlugChars matches any run of characters that are not lowercase
// alphanumerics, for slug normalization.
var nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)

// SuggestedCheck is one fully-formed suggested check within a group. A suggester
// emits these so promotion is "create these checks" rather than "pick from a
// host's suggestions". GroupKey/GroupLabel/Metadata are identical across every
// SuggestedCheck of the same group (the group is a render-time concern).
type SuggestedCheck struct {
	GroupKey   string          `json:"groupKey"`
	GroupLabel string          `json:"groupLabel"`
	Name       string          `json:"name"`
	Slug       string          `json:"slug"`
	Type       string          `json:"type"`
	Config     json.RawMessage `json:"config"`
	Metadata   json.RawMessage `json:"metadata,omitempty"` // group hints (denormalized)

	// ItemKey is the stable key of the check inside its group (docker,
	// port:8080/tcp; spec 2026-12-19-02). Empty: the slug stands for it.
	ItemKey string `json:"itemKey,omitempty"`
	// Owned names the fields discovery may update later on the promoted check
	// (name, config.containerName...).
	Owned []string `json:"owned,omitempty"`
	// Relation is what promotion applies towards the source check (through,
	// depends, autonomous). Empty for a row found by a scan.
	Relation string `json:"relation,omitempty"`
	// AutoCreate is the narrowest `discovery.autoCreate` mode that creates
	// this check without a person: "labeled" when the thing asks for it, "all"
	// otherwise. Empty: never created automatically, only suggested (spec
	// 2026-12-22-01).
	AutoCreate string `json:"autoCreate,omitempty"`
	// AutoConfig is merged over Config when the check is created
	// automatically.
	AutoConfig map[string]any `json:"autoConfig,omitempty"`
	// Period is the period asked for the check, applied at creation only.
	Period string `json:"period,omitempty"`
}

// SuggestChecks returns suggested checks for one LAN host as grouped rows. Every
// row shares groupKey=ip, groupLabel=hostname||ip, and metadata={openPorts,
// icmpReachable}. An ICMP check is emitted when reachable; one check is emitted
// per open port that maps to a known scheme (via defaultPorts). Slugs are deduped
// within the group.
func SuggestChecks(ip, hostname string, icmpReachable bool, openPorts []int) []SuggestedCheck {
	groupLabel := hostname
	if groupLabel == "" {
		groupLabel = ip
	}

	meta := lanMetadata(openPorts, icmpReachable)

	seen := make(map[string]struct{})

	var suggestions []SuggestedCheck

	if icmpReachable {
		suggestions = append(suggestions, SuggestedCheck{
			GroupKey:   ip,
			GroupLabel: groupLabel,
			Name:       checkName(groupLabel, schemeICMP),
			Slug:       dedupSlug(seen, checkSlug(groupLabel, schemeICMP, 0)),
			Type:       checkTypePing,
			Config:     mustJSON(map[string]any{cfgKeyHost: ip}),
			Metadata:   meta,
			ItemKey:    ItemKeyICMP,
		})
	}

	for _, port := range openPorts {
		sc := suggestForPort(ip, groupLabel, port, seen)
		if sc != nil {
			sc.Metadata = meta
			sc.ItemKey = fmt.Sprintf("%s%d", itemKeyPortPrefix, port)
			suggestions = append(suggestions, *sc)
		}
	}

	return suggestions
}

// lanMetadata builds the denormalized group-display metadata shared across a LAN
// host's suggested-check rows.
func lanMetadata(openPorts []int, icmpReachable bool) json.RawMessage {
	if openPorts == nil {
		openPorts = []int{}
	}

	return mustJSON(map[string]any{
		"openPorts":     openPorts,
		"icmpReachable": icmpReachable,
	})
}

// suggestForPort maps a port number to a suggested check, driven by the
// authoritative defaultPorts table (ports.go). A port absent from that table
// produces no suggestion.
func suggestForPort(ip, groupLabel string, port int, seen map[string]struct{}) *SuggestedCheck {
	for i := range defaultPorts {
		spec := defaultPorts[i]
		if spec.Port != port {
			continue
		}

		scheme := schemeForPort(spec, port)

		if spec.CheckType == checkTypeHTTP {
			return &SuggestedCheck{
				GroupKey:   ip,
				GroupLabel: groupLabel,
				Name:       checkName(groupLabel, scheme),
				Slug:       dedupSlug(seen, checkSlug(groupLabel, scheme, port)),
				Type:       checkTypeHTTP,
				Config:     mustJSON(map[string]any{cfgKeyURL: fmt.Sprintf(spec.URLTmpl, ip)}),
			}
		}

		return &SuggestedCheck{
			GroupKey:   ip,
			GroupLabel: groupLabel,
			Name:       fmt.Sprintf("%s/%d", checkName(groupLabel, scheme), port),
			Slug:       dedupSlug(seen, checkSlug(groupLabel, scheme, port)),
			Type:       checkTypeTCP,
			Config:     mustJSON(map[string]any{cfgKeyHost: ip, cfgKeyPort: port}),
		}
	}

	return nil
}

// schemeForPort returns the human scheme label for a port (e.g. "HTTP", "HTTPS",
// "TCP"). HTTP/HTTPS are distinguished by the URL template; everything else is a
// plain TCP port (the port number is carried separately, in the name suffix and
// slug).
func schemeForPort(spec portSpec, _ int) string {
	if spec.CheckType == checkTypeHTTP {
		if strings.HasPrefix(spec.URLTmpl, "https") {
			return "HTTPS"
		}

		return "HTTP"
	}

	return "TCP"
}

// checkName builds a human suggested-check name like "192.168.1.5 · HTTP".
func checkName(groupLabel, scheme string) string {
	return fmt.Sprintf("%s · %s", groupLabel, strings.ToUpper(scheme))
}

// checkSlug builds a URL-friendly slug like "http-192-168-1-5" or
// "tcp-192-168-1-5-22". The scheme leads so the slug always begins with a letter
// (the checks service requires `^[a-z][a-z0-9-]{2,49}$`) — group labels are often
// IPs, which start with a digit. A non-zero port is appended to disambiguate
// ports that would otherwise share a scheme.
func checkSlug(groupLabel, scheme string, port int) string {
	parts := []string{slugify(scheme), slugify(groupLabel)}
	if port != 0 {
		parts = append(parts, strconv.Itoa(port))
	}

	slug := strings.Trim(strings.Join(parts, "-"), "-")

	// Guard: a scheme that slugifies to empty (shouldn't happen) would leave a
	// leading digit. Prefix a stable letter to keep the slug valid.
	if slug == "" || (slug[0] >= '0' && slug[0] <= '9') {
		slug = "d-" + slug
	}

	// Cap at the checks-service maximum (50 chars) to keep promotion valid.
	const maxSlugLen = 50
	if len(slug) > maxSlugLen {
		slug = strings.Trim(slug[:maxSlugLen], "-")
	}

	return slug
}

// dedupSlug ensures slug uniqueness within a group, appending -2, -3… on
// collision. The chosen slug is recorded in seen.
func dedupSlug(seen map[string]struct{}, base string) string {
	candidate := base

	for i := 2; ; i++ {
		if _, taken := seen[candidate]; !taken {
			seen[candidate] = struct{}{}

			return candidate
		}

		candidate = fmt.Sprintf("%s-%d", base, i)
	}
}

// slugify lowercases and replaces non-alphanumeric runs with a single hyphen.
func slugify(s string) string {
	s = strings.ToLower(s)
	s = nonSlugChars.ReplaceAllString(s, "-")

	return strings.Trim(s, "-")
}

// ContainerPort is one port mapping of a discovered container, mirroring the
// Docker SDK's container.Port. Only ports with PublicPort != 0 (published to the
// host) are worker-reachable and become HTTP/TCP suggestions.
type ContainerPort struct {
	PrivatePort uint16 // container-side port (decides the scheme)
	PublicPort  uint16 // host-published port (what a worker connects to); 0 = not published
	Type        string // "tcp" | "udp"
	IP          string // host address the port is published on; "" when none
}

// ContainerSuggestInput carries the fields a container contributes to its
// suggested-check group.
type ContainerSuggestInput struct {
	ContainerID  string // group_key; the stable upsert identity
	Name         string // group_label; the container name (no leading slash)
	DisplayName  string // used in the names of the checks; "" for Name
	Image        string // metadata
	State        string // metadata (e.g. "running")
	HealthStatus string // metadata (from the status string, may be empty)
	DockerHost   string // the endpoint; the promoted docker check needs it
	HostAddress  string // host IP/hostname a worker reaches published ports on
	Ports        []ContainerPort
}

// schemeDocker/schemeHTTP/schemeHTTPS/schemeTCP are the scheme labels used when
// building suggested-check names/slugs for a container.
const (
	schemeDocker = "docker"
	schemeHTTP   = "HTTP"
	schemeHTTPS  = "HTTPS"
	schemeTCP    = "TCP"
)

// Lowercase scheme tokens used in URLs and as endpoint scheme keys (distinct
// from the uppercase name labels above).
const (
	schemeHTTPLower  = "http"
	schemeHTTPSLower = "https"
	schemeTCPLower   = "tcp"
	protocolUDP      = "udp"
)

// SuggestContainerChecks returns the grouped suggested checks for one discovered
// container. Every row shares group_key=containerID, group_label=name, and
// metadata={image, state, healthStatus, dockerHost}. A `docker` check is always
// emitted (the HEALTHCHECK mirror); each PUBLISHED port additionally yields an
// http/https/tcp check on the host-published port. Slugs are deduped within the
// group.
func SuggestContainerChecks(input *ContainerSuggestInput) []SuggestedCheck {
	groupLabel := input.Name
	if groupLabel == "" {
		groupLabel = input.ContainerID
	}

	displayName := input.DisplayName
	if displayName == "" {
		displayName = groupLabel
	}

	meta := containerMetadata(input)
	seen := make(map[string]struct{})

	var suggestions []SuggestedCheck

	// Primary: the docker check. Always emitted — it covers containers that
	// publish no ports (the "internal service behind a reverse proxy" case).
	dockerCfg := map[string]any{"containerName": input.Name}
	if input.DockerHost != "" {
		dockerCfg[cfgKeyHost] = input.DockerHost
	}

	suggestions = append(suggestions, SuggestedCheck{
		GroupKey:   input.ContainerID,
		GroupLabel: groupLabel,
		Name:       checkName(displayName, schemeDocker),
		Slug:       dedupSlug(seen, checkSlug(groupLabel, schemeDocker, 0)),
		Type:       checkTypeDocker,
		Config:     mustJSON(dockerCfg),
		Metadata:   meta,
	})

	// Secondary: one check per published port, reachable on the host address.
	host := input.HostAddress
	if host == "" {
		host = dockerHostAddress(input.DockerHost)
	}

	for i := range input.Ports {
		sc := suggestForContainerPort(input.ContainerID, groupLabel, displayName, host, input.Ports[i], seen)
		if sc != nil {
			sc.Metadata = meta
			suggestions = append(suggestions, *sc)
		}
	}

	return suggestions
}

// containerMetadata builds the denormalized group-display metadata shared across
// a container's suggested-check rows.
func containerMetadata(input *ContainerSuggestInput) json.RawMessage {
	return mustJSON(map[string]any{
		"image":        input.Image,
		"state":        input.State,
		"healthStatus": input.HealthStatus,
		"dockerHost":   input.DockerHost,
	})
}

// suggestForContainerPort maps one PUBLISHED container port to a suggested check
// on the host-published port. The scheme is decided by the container-side port:
// 80/8080 → http, 443/8443 → https, anything else → tcp. Unpublished ports
// (PublicPort == 0) yield no suggestion — they are not worker-reachable. Nor
// does a UDP port: a TCP check of it would always fail (spec 2026-12-22-01).
func suggestForContainerPort(
	containerID, groupLabel, displayName, host string, port ContainerPort, seen map[string]struct{},
) *SuggestedCheck {
	if port.PublicPort == 0 || port.Type == protocolUDP {
		return nil
	}

	public := int(port.PublicPort)
	hostPort := net.JoinHostPort(host, strconv.Itoa(public))

	switch port.PrivatePort {
	case 80, 8080:
		return &SuggestedCheck{
			GroupKey:   containerID,
			GroupLabel: groupLabel,
			Name:       checkName(displayName, schemeHTTP),
			Slug:       dedupSlug(seen, checkSlug(groupLabel, schemeHTTP, public)),
			Type:       checkTypeHTTP,
			Config:     mustJSON(map[string]any{cfgKeyURL: "http://" + hostPort}),
		}
	case 443, 8443:
		return &SuggestedCheck{
			GroupKey:   containerID,
			GroupLabel: groupLabel,
			Name:       checkName(displayName, schemeHTTPS),
			Slug:       dedupSlug(seen, checkSlug(groupLabel, schemeHTTPS, public)),
			Type:       checkTypeHTTP,
			Config:     mustJSON(map[string]any{cfgKeyURL: "https://" + hostPort}),
		}
	default:
		return &SuggestedCheck{
			GroupKey:   containerID,
			GroupLabel: groupLabel,
			Name:       fmt.Sprintf("%s/%d", checkName(displayName, schemeTCP), public),
			Slug:       dedupSlug(seen, checkSlug(groupLabel, schemeTCP, public)),
			Type:       checkTypeTCP,
			Config:     mustJSON(map[string]any{cfgKeyHost: host, cfgKeyPort: public}),
		}
	}
}

// Config keys for a promoted kubernetes (workload replica-health) check. They
// match the checkkubernetes.KubernetesConfig JSON shape so promotion creates a
// valid check directly.
const (
	cfgKeyClusterUID = "clusterUid"
	cfgKeyInCluster  = "inCluster"
	cfgKeyNamespace  = "namespace"
	cfgKeyKind       = "kind"
	cfgKeyName       = "name"
)

// schemeKubernetes is the scheme label used when building the workload
// replica-health check name/slug.
const schemeKubernetes = "k8s"

// KubernetesEndpoint is one externally-reachable address discovered for a
// workload (mirrors discovery.WorkloadEndpoint, decoupled so the suggester is
// independent of the engine's struct). Address may be empty for a NodePort whose
// node IP is unknown out-of-cluster — such an endpoint yields no suggestion.
type KubernetesEndpoint struct {
	Address string // worker-reachable host
	Port    int    // worker-reachable port
	Scheme  string // "http" | "https" | "tcp"
	Source  string // "LoadBalancer" | "NodePort" | "Ingress" (display hint)
}

// KubernetesCondition is a compact workload status condition (a group-display
// hint), mirroring discovery.WorkloadCondition.
type KubernetesCondition struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// KubernetesSuggestInput carries the fields one workload contributes to its
// suggested-check group.
type KubernetesSuggestInput struct {
	UID               string // group_key; the workload metadata.uid
	ClusterUID        string // the cluster connection the promoted check references
	InCluster         bool   // the promoted check reads its worker's own cluster instead
	Kind              string // "Deployment" | "ReplicaSet"
	Namespace         string
	Name              string
	Images            []string
	DesiredReplicas   int32
	ReadyReplicas     int32
	AvailableReplicas int32
	Conditions        []KubernetesCondition
	Endpoints         []KubernetesEndpoint
}

// SuggestKubernetesChecks returns the grouped suggested checks for one
// discovered workload. Every row shares group_key=workload uid,
// group_label="namespace/name", and the denormalized metadata. A primary
// `kubernetes` replica-health check is always emitted (it covers a workload that
// exposes nothing externally — the common ClusterIP case); each externally
// reachable endpoint additionally yields an http/https/tcp check. Slugs are
// deduped within the group.
func SuggestKubernetesChecks(input *KubernetesSuggestInput) []SuggestedCheck {
	groupLabel := input.Namespace + "/" + input.Name
	if input.Name == "" {
		groupLabel = input.UID
	}

	meta := kubernetesMetadata(input)
	seen := make(map[string]struct{})

	suggestions := make([]SuggestedCheck, 0, 1+len(input.Endpoints))

	config := map[string]any{
		cfgKeyNamespace: input.Namespace,
		cfgKeyKind:      input.Kind,
		cfgKeyName:      input.Name,
	}
	if input.InCluster {
		config[cfgKeyInCluster] = true
	} else {
		config[cfgKeyClusterUID] = input.ClusterUID
	}

	// Primary: the replica-health check. Always emitted.
	suggestions = append(suggestions, SuggestedCheck{
		GroupKey:   input.UID,
		GroupLabel: groupLabel,
		Name:       checkName(groupLabel, schemeKubernetes),
		Slug:       dedupSlug(seen, checkSlug(groupLabel, schemeKubernetes, 0)),
		Type:       checkTypeKubernetes,
		Config:     mustJSON(config),
		Metadata:   meta,
		ItemKey:    ItemKeyKubernetes,
	})

	// Secondary: one check per externally-reachable endpoint.
	for i := range input.Endpoints {
		sc := suggestForKubernetesEndpoint(input.UID, groupLabel, &input.Endpoints[i], seen)
		if sc != nil {
			sc.Metadata = meta
			sc.ItemKey = fmt.Sprintf("endpoint:%s:%s", input.Endpoints[i].Scheme,
				net.JoinHostPort(input.Endpoints[i].Address, strconv.Itoa(input.Endpoints[i].Port)))
			suggestions = append(suggestions, *sc)
		}
	}

	return suggestions
}

// kubernetesMetadata builds the denormalized group-display metadata shared
// across a workload's suggested-check rows.
func kubernetesMetadata(input *KubernetesSuggestInput) json.RawMessage {
	images := input.Images
	if images == nil {
		images = []string{}
	}

	endpoints := make([]map[string]any, 0, len(input.Endpoints))
	for i := range input.Endpoints {
		endpoint := &input.Endpoints[i]
		endpoints = append(endpoints, map[string]any{
			"address": endpoint.Address,
			"port":    endpoint.Port,
			"scheme":  endpoint.Scheme,
			"source":  endpoint.Source,
		})
	}

	conditions := make([]map[string]any, 0, len(input.Conditions))
	for i := range input.Conditions {
		cond := &input.Conditions[i]
		conditions = append(conditions, map[string]any{
			"type":   cond.Type,
			"status": cond.Status,
			"reason": cond.Reason,
		})
	}

	return mustJSON(map[string]any{
		cfgKeyClusterUID:    input.ClusterUID,
		cfgKeyKind:          input.Kind,
		cfgKeyNamespace:     input.Namespace,
		cfgKeyName:          input.Name,
		"images":            images,
		"desiredReplicas":   input.DesiredReplicas,
		"readyReplicas":     input.ReadyReplicas,
		"availableReplicas": input.AvailableReplicas,
		"conditions":        conditions,
		"endpoints":         endpoints,
	})
}

// suggestForKubernetesEndpoint maps one externally-reachable workload endpoint
// to a suggested http/tcp check. An endpoint without a worker-reachable address
// (a NodePort whose node IP is unknown out-of-cluster) yields no suggestion.
func suggestForKubernetesEndpoint(
	groupKey, groupLabel string, endpoint *KubernetesEndpoint, seen map[string]struct{},
) *SuggestedCheck {
	if endpoint.Address == "" {
		return nil
	}

	hostPort := net.JoinHostPort(endpoint.Address, strconv.Itoa(endpoint.Port))

	switch endpoint.Scheme {
	case schemeHTTPLower:
		return &SuggestedCheck{
			GroupKey:   groupKey,
			GroupLabel: groupLabel,
			Name:       checkName(groupLabel, schemeHTTP),
			Slug:       dedupSlug(seen, checkSlug(groupLabel, schemeHTTP, endpoint.Port)),
			Type:       checkTypeHTTP,
			Config:     mustJSON(map[string]any{cfgKeyURL: schemeHTTPLower + "://" + hostPort}),
		}
	case schemeHTTPSLower:
		return &SuggestedCheck{
			GroupKey:   groupKey,
			GroupLabel: groupLabel,
			Name:       checkName(groupLabel, schemeHTTPS),
			Slug:       dedupSlug(seen, checkSlug(groupLabel, schemeHTTPS, endpoint.Port)),
			Type:       checkTypeHTTP,
			Config:     mustJSON(map[string]any{cfgKeyURL: schemeHTTPSLower + "://" + hostPort}),
		}
	default:
		return &SuggestedCheck{
			GroupKey:   groupKey,
			GroupLabel: groupLabel,
			Name:       fmt.Sprintf("%s/%d", checkName(groupLabel, schemeTCP), endpoint.Port),
			Slug:       dedupSlug(seen, checkSlug(groupLabel, schemeTCP, endpoint.Port)),
			Type:       checkTypeTCP,
			Config:     mustJSON(map[string]any{cfgKeyHost: endpoint.Address, cfgKeyPort: endpoint.Port}),
		}
	}
}

// dockerHostAddress extracts a worker-reachable host from a Docker endpoint. For
// a tcp:// endpoint it returns the host part; for unix:// (and anything else) it
// returns localhost — a published port on a local socket is reachable on the
// loopback of the worker that shares it.
func dockerHostAddress(endpoint string) string {
	if host := tcpEndpointHost(endpoint); host != "" {
		return host
	}

	return "127.0.0.1"
}

// tcpEndpointHost is the host of a tcp:// Docker endpoint, "" for any other.
func tcpEndpointHost(endpoint string) string {
	const tcpPrefix = "tcp://"
	if strings.HasPrefix(endpoint, tcpPrefix) {
		hostPort := strings.TrimPrefix(endpoint, tcpPrefix)
		if host, _, err := net.SplitHostPort(hostPort); err == nil && host != "" {
			return host
		}

		return hostPort
	}

	return ""
}

// mustJSON marshals v to json.RawMessage, falling back to "{}" on the
// (practically impossible) marshal error of a map[string]any of scalars.
func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("{}")
	}

	return b
}
