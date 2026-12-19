// Package config holds the lan-scan check's configuration: the range and the
// ports of a LAN listing (spec 2026-12-19-05), their parsing, their rules
// (ValidateSpec) and the chunks a listing walks, one per page.
//
// It is free of the scanner the parent checklanscan package links, so the
// server side of a listing (the address quota) and `sp checks validate` reach
// it without the probing code.
package config

import (
	"fmt"
	"net/netip"
	"strconv"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// Config keys.
const (
	KeyCIDRs = "cidrs"
	KeyPorts = "ports"
)

// Limits of a range.
const (
	// ChunkAddresses is the most addresses one page of a listing probes. It is
	// below checkerdef.MaxFindingsPerPage, so a chunk where every address
	// answers still fits in one page.
	ChunkAddresses = 128
	// chunkBits is the prefix length of a full chunk.
	chunkBits = 25
	// MaxAddresses is the most addresses a range may cover: 4,096 chunks of
	// 4,096 addresses, the ceiling of the LAN scans it replaces.
	MaxAddresses = 4096 * 4096
	// MaxPorts is the most ports a listing probes on each host.
	MaxPorts = 32
	maxPort  = 65535
	// maxCIDRs is the most CIDRs a range lists.
	maxCIDRs = 64
)

// LANScanConfig is the configuration of a lan-scan check.
type LANScanConfig struct {
	// CIDRs is the IPv4 range to list, as CIDRs. Required.
	CIDRs []string `json:"cidrs"`
	// Ports are probed on every host. Empty: the default port list.
	Ports []int `json:"ports,omitempty"`
}

// FromMap populates the configuration from a map.
func (c *LANScanConfig) FromMap(configMap map[string]any) error {
	c.CIDRs, c.Ports = nil, nil

	if raw, ok := configMap[KeyCIDRs]; ok && raw != nil {
		cidrs, err := readCIDRs(raw)
		if err != nil {
			return err
		}

		c.CIDRs = cidrs
	}

	if raw, ok := configMap[KeyPorts]; ok && raw != nil {
		ports, err := readPorts(raw)
		if err != nil {
			return err
		}

		c.Ports = ports
	}

	return nil
}

func readCIDRs(raw any) ([]string, error) {
	if typed, ok := raw.([]string); ok {
		return append([]string(nil), typed...), nil
	}

	list, ok := raw.([]any)
	if !ok {
		return nil, checkerdef.NewConfigError(KeyCIDRs, "must be a list of CIDRs")
	}

	cidrs := make([]string, 0, len(list))

	for _, entry := range list {
		text, isText := entry.(string)
		if !isText {
			return nil, checkerdef.NewConfigError(KeyCIDRs, "must be a list of CIDRs")
		}

		cidrs = append(cidrs, text)
	}

	return cidrs, nil
}

func readPorts(raw any) ([]int, error) {
	if typed, ok := raw.([]int); ok {
		return append([]int(nil), typed...), nil
	}

	list, ok := raw.([]any)
	if !ok {
		return nil, checkerdef.NewConfigError(KeyPorts, "must be a list of port numbers")
	}

	ports := make([]int, 0, len(list))

	for _, entry := range list {
		switch number := entry.(type) {
		case float64:
			if number != float64(int(number)) {
				return nil, checkerdef.NewConfigError(KeyPorts, "must be a list of port numbers")
			}

			ports = append(ports, int(number))
		case int:
			ports = append(ports, number)
		default:
			return nil, checkerdef.NewConfigError(KeyPorts, "must be a list of port numbers")
		}
	}

	return ports, nil
}

// GetConfig returns the configuration as a map.
func (c *LANScanConfig) GetConfig() map[string]any {
	out := map[string]any{KeyCIDRs: append([]string(nil), c.CIDRs...)}

	if len(c.Ports) > 0 {
		out[KeyPorts] = append([]int(nil), c.Ports...)
	}

	return out
}

// SchemaBaselines implements checkerdef.SchemaBaseliner: a range the
// validator accepts, which the schema generator cannot guess (it has no CIDR
// to offer for a list of strings), so it can check the required keys.
func (c *LANScanConfig) SchemaBaselines() []map[string]any {
	return []map[string]any{{KeyCIDRs: []any{"192.168.1.0/24"}}}
}

// Prefixes parses the range: masked IPv4 prefixes, duplicates removed.
func (c *LANScanConfig) Prefixes() ([]netip.Prefix, error) {
	if len(c.CIDRs) == 0 {
		return nil, checkerdef.NewConfigError(KeyCIDRs, "is required")
	}

	if len(c.CIDRs) > maxCIDRs {
		return nil, checkerdef.NewConfigErrorf(KeyCIDRs, "at most %d CIDRs, got %d", maxCIDRs, len(c.CIDRs))
	}

	out := make([]netip.Prefix, 0, len(c.CIDRs))
	seen := make(map[netip.Prefix]bool, len(c.CIDRs))
	total := 0

	for _, cidr := range c.CIDRs {
		prefix, err := netip.ParsePrefix(cidr)
		if err != nil || !prefix.Addr().Is4() {
			return nil, checkerdef.NewConfigErrorf(KeyCIDRs, "%q is not an IPv4 CIDR", cidr)
		}

		prefix = prefix.Masked()
		if seen[prefix] {
			continue
		}

		seen[prefix] = true
		total += 1 << (32 - prefix.Bits())

		if total > MaxAddresses {
			return nil, checkerdef.NewConfigErrorf(KeyCIDRs, "the range covers more than %d addresses", MaxAddresses)
		}

		out = append(out, prefix)
	}

	return out, nil
}

// EffectivePorts returns the ports to probe: the configured ones,
// deduplicated, or defaults when none is set. They are checked: 1 to 65535,
// at most MaxPorts.
func (c *LANScanConfig) EffectivePorts(defaults []int) ([]int, error) {
	if len(c.Ports) == 0 {
		return append([]int(nil), defaults...), nil
	}

	out := make([]int, 0, len(c.Ports))
	seen := make(map[int]bool, len(c.Ports))

	for _, port := range c.Ports {
		if port < 1 || port > maxPort {
			return nil, checkerdef.NewConfigErrorf(KeyPorts, "invalid port %d", port)
		}

		if !seen[port] {
			seen[port] = true
			out = append(out, port)
		}
	}

	if len(out) > MaxPorts {
		return nil, checkerdef.NewConfigErrorf(KeyPorts, "at most %d ports, got %d", MaxPorts, len(out))
	}

	return out, nil
}

// chunksOf is how many chunks a prefix makes.
func chunksOf(prefix netip.Prefix) uint32 {
	if prefix.Bits() >= chunkBits {
		return 1
	}

	return uint32(1) << (chunkBits - prefix.Bits())
}

// ChunkCount is how many chunks, so pages, a listing of the range walks.
func ChunkCount(prefixes []netip.Prefix) int {
	total := 0
	for i := range prefixes {
		total += int(chunksOf(prefixes[i]))
	}

	return total
}

// Chunk returns the chunk at index: a prefix of at most ChunkAddresses
// addresses. False past the last chunk.
func Chunk(prefixes []netip.Prefix, index int) (netip.Prefix, bool) {
	// The whole IPv4 space holds 1<<chunkBits chunks: no index reaches it. The
	// cursor comes back from the worker, so the bound is checked here, and the
	// index is converted once, before the walk of the prefixes.
	if index < 0 || index >= 1<<chunkBits {
		return netip.Prefix{}, false
	}

	rest := uint32(index)

	for i := range prefixes {
		prefix := prefixes[i]

		count := chunksOf(prefix)
		if rest >= count {
			rest -= count

			continue
		}

		if count == 1 {
			return prefix, true
		}

		// rest < count <= 1<<chunkBits and the base is aligned on the prefix:
		// the sum stays inside the prefix, so inside 32 bits.
		base := prefix.Addr().As4()
		value := uint32(base[0])<<24 | uint32(base[1])<<16 | uint32(base[2])<<8 | uint32(base[3])
		value += rest * ChunkAddresses

		addr := netip.AddrFrom4([4]byte{byte(value >> 24), byte(value >> 16), byte(value >> 8), byte(value)})

		return netip.PrefixFrom(addr, chunkBits), true
	}

	return netip.Prefix{}, false
}

// ParseCursor reads the cursor of a listing: the index of the next chunk, 0
// for an empty cursor.
func ParseCursor(cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}

	index, err := strconv.Atoi(cursor)
	if err != nil || index < 0 {
		return 0, fmt.Errorf("%w: invalid lan-scan cursor %q", checkerdef.ErrInvalidDiscovery, cursor)
	}

	return index, nil
}

// ChunkAt returns the chunk the cursor points to, or false when the cursor
// is invalid or past the end.
func (c *LANScanConfig) ChunkAt(cursor string) (netip.Prefix, bool) {
	prefixes, err := c.Prefixes()
	if err != nil {
		return netip.Prefix{}, false
	}

	index, err := ParseCursor(cursor)
	if err != nil {
		return netip.Prefix{}, false
	}

	return Chunk(prefixes, index)
}

// Contains reports whether an address is in the range.
func Contains(prefixes []netip.Prefix, addr netip.Addr) bool {
	for i := range prefixes {
		if prefixes[i].Contains(addr) {
			return true
		}
	}

	return false
}

// ValidateSpec validates a check spec offline and fills in its name and slug.
func ValidateSpec(spec *checkerdef.CheckSpec) error {
	cfg := &LANScanConfig{}
	if err := cfg.FromMap(spec.Config); err != nil {
		return err
	}

	prefixes, err := cfg.Prefixes()
	if err != nil {
		return err
	}

	if _, err := cfg.EffectivePorts(nil); err != nil {
		return err
	}

	if spec.Name == "" {
		spec.Name = "LAN " + prefixes[0].String()
	}

	if spec.Slug == "" {
		spec.Slug = "lan-" + slugOf(prefixes[0])
	}

	return nil
}

// slugOf turns a prefix into slug characters: 10.0.0.0/24 gives 10-0-0-0-24.
func slugOf(prefix netip.Prefix) string {
	out := []byte(prefix.String())
	for i := range out {
		if out[i] == '.' || out[i] == '/' {
			out[i] = '-'
		}
	}

	return string(out)
}
