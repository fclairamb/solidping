package checkpterodactyl

import (
	"context"
	"strconv"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checkpterodactyl/config"
)

// Listing constants.
const (
	// discoverPageSize is how many servers one page of the listing asks for.
	discoverPageSize = 50
	// maxFactBytes caps a string fact, so a finding stays small.
	maxFactBytes = 200
)

// The facts of a finding are shared with the suggester through the config
// package, which the discovery package may import.
const (
	FindingKeyPrefix = checkconfig.FindingKeyPrefix
	FactIdentifier   = checkconfig.FactIdentifier
	FactName         = checkconfig.FactName
	FactNode         = checkconfig.FactNode
	FactEgg          = checkconfig.FactEgg
	FactDockerImage  = checkconfig.FactDockerImage
	FactStatus       = checkconfig.FactStatus
	FactSuspended    = checkconfig.FactSuspended
	FactSFTPHost     = checkconfig.FactSFTPHost
	FactGameIP       = checkconfig.FactGameIP
	FactGameIPAlias  = checkconfig.FactGameIPAlias
	FactGamePort     = checkconfig.FactGamePort
)

var _ checkerdef.Discoverer = (*PterodactylChecker)(nil)

// Discover implements checkerdef.Discoverer: the servers the key can see, one
// page of the Client API at a time. The cursor is the next page number.
func (c *PterodactylChecker) Discover(
	ctx context.Context, config checkerdef.Config, cursor string,
) (*checkerdef.Findings, error) {
	cfg, err := checkerdef.AssertConfig[*PterodactylConfig](config)
	if err != nil {
		return nil, err
	}

	page := 1
	if cursor != "" {
		if parsed, parseErr := strconv.Atoi(cursor); parseErr == nil && parsed > 1 {
			page = parsed
		}
	}

	ctx, cancel := context.WithTimeout(ctx, cfg.ResolveTimeout())
	defer cancel()

	list, err := newAPIClient(ctx, cfg).listServers(ctx, page, discoverPageSize)
	if err != nil {
		return nil, err
	}

	findings := &checkerdef.Findings{Items: make([]checkerdef.Finding, 0, len(list.Data))}
	seen := make(map[string]bool, len(list.Data))

	for i := range list.Data {
		finding, ok := serverFinding(&list.Data[i].Attributes)
		if !ok || seen[finding.Key] {
			continue
		}

		seen[finding.Key] = true
		findings.Items = append(findings.Items, finding)
	}

	if list.Meta.Pagination.TotalPages > page && len(list.Data) > 0 {
		findings.Next = strconv.Itoa(page + 1)
	}

	return findings, nil
}

// serverFinding is the raw facts of one server; false when it has no usable
// identity.
func serverFinding(server *serverAttributes) (checkerdef.Finding, bool) {
	identity := server.UUID
	if identity == "" {
		identity = server.Identifier
	}

	if identity == "" || server.Identifier == "" || len(FindingKeyPrefix+identity) > checkerdef.MaxFindingKeyBytes {
		return checkerdef.Finding{}, false
	}

	label := truncate(server.Name)
	if label == "" {
		label = server.Identifier
	}

	facts := map[string]any{
		FactIdentifier:  truncate(server.Identifier),
		FactName:        truncate(server.Name),
		FactNode:        truncate(server.Node),
		FactEgg:         truncate(server.Relationships.Egg.Attributes.Name),
		FactDockerImage: truncate(server.DockerImage),
		FactStatus:      truncate(server.Status),
		FactSuspended:   server.IsSuspended,
		FactSFTPHost:    truncate(server.SFTPDetails.IP),
	}

	if alloc, ok := defaultAllocation(server); ok {
		facts[FactGameIP] = truncate(alloc.IP)
		facts[FactGamePort] = alloc.Port

		if alloc.IPAlias != nil {
			facts[FactGameIPAlias] = truncate(*alloc.IPAlias)
		}
	}

	return checkerdef.Finding{Key: FindingKeyPrefix + identity, Label: label, Facts: facts}, true
}

// defaultAllocation is the default allocation of a server, or its first one.
func defaultAllocation(server *serverAttributes) (allocation, bool) {
	allocations := server.Relationships.Allocations.Data
	for i := range allocations {
		if allocations[i].Attributes.IsDefault {
			return allocations[i].Attributes, true
		}
	}

	if len(allocations) > 0 {
		return allocations[0].Attributes, true
	}

	return allocation{}, false
}

// truncate keeps a string fact under maxFactBytes.
func truncate(value string) string {
	if len(value) > maxFactBytes {
		return value[:maxFactBytes]
	}

	return value
}
