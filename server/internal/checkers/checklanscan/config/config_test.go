package config_test

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checklanscan/config"
)

func TestFromMapAndGetConfig(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	cfg := &config.LANScanConfig{}

	r.NoError(cfg.FromMap(map[string]any{"cidrs": []any{"10.0.0.0/24"}, "ports": []any{float64(22), 80}}))
	r.Equal([]string{"10.0.0.0/24"}, cfg.CIDRs)
	r.Equal([]int{22, 80}, cfg.Ports)
	r.Equal(map[string]any{"cidrs": []string{"10.0.0.0/24"}, "ports": []int{22, 80}}, cfg.GetConfig())

	r.NoError(cfg.FromMap(map[string]any{"cidrs": []string{"10.0.1.0/24"}, "ports": []int{443}}))
	r.Equal([]string{"10.0.1.0/24"}, cfg.CIDRs)
	r.Equal([]int{443}, cfg.Ports)

	r.NoError(cfg.FromMap(map[string]any{"cidrs": []any{"10.0.2.0/24"}}))
	r.Equal(map[string]any{"cidrs": []string{"10.0.2.0/24"}}, cfg.GetConfig())

	for _, bad := range []map[string]any{
		{"cidrs": "10.0.0.0/24"},
		{"cidrs": []any{1}},
		{"ports": "22"},
		{"ports": []any{"22"}},
		{"ports": []any{22.5}},
	} {
		r.Error(cfg.FromMap(bad), bad)
	}
}

func TestPrefixes(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	prefixes, err := (&config.LANScanConfig{CIDRs: []string{"10.0.0.7/24", "10.0.0.0/24", "10.0.1.0/25"}}).Prefixes()
	r.NoError(err)
	r.Equal([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/24"), netip.MustParsePrefix("10.0.1.0/25")}, prefixes)

	for _, cidrs := range [][]string{
		nil,
		{"nope"},
		{"2001:db8::/64"},
		{"10.0.0.0/7"},
		{"10.0.0.0/8", "11.0.0.0/32"},
	} {
		_, err := (&config.LANScanConfig{CIDRs: cidrs}).Prefixes()
		r.Error(err, cidrs)
	}

	many := make([]string, 65)
	for i := range many {
		many[i] = netip.AddrFrom4([4]byte{10, 0, byte(i), 0}).String() + "/32"
	}

	_, err = (&config.LANScanConfig{CIDRs: many}).Prefixes()
	r.ErrorContains(err, "at most 64")

	_, err = (&config.LANScanConfig{CIDRs: []string{"10.0.0.0/8"}}).Prefixes()
	r.NoError(err, "a /8 is the largest range")
}

func TestEffectivePorts(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	ports, err := (&config.LANScanConfig{}).EffectivePorts([]int{22})
	r.NoError(err)
	r.Equal([]int{22}, ports)

	ports, err = (&config.LANScanConfig{Ports: []int{80, 22, 80}}).EffectivePorts(nil)
	r.NoError(err)
	r.Equal([]int{80, 22}, ports)

	_, err = (&config.LANScanConfig{Ports: []int{0}}).EffectivePorts(nil)
	r.Error(err)
	_, err = (&config.LANScanConfig{Ports: []int{65536}}).EffectivePorts(nil)
	r.Error(err)

	tooMany := make([]int, 33)
	for i := range tooMany {
		tooMany[i] = i + 1
	}

	_, err = (&config.LANScanConfig{Ports: tooMany}).EffectivePorts(nil)
	r.ErrorContains(err, "at most 32")
}

func TestChunks(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	prefixes := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/23"), netip.MustParsePrefix("192.168.1.0/30")}

	r.Equal(5, config.ChunkCount(prefixes))

	want := []string{"10.0.0.0/25", "10.0.0.128/25", "10.0.1.0/25", "10.0.1.128/25", "192.168.1.0/30"}
	for i, expected := range want {
		chunk, ok := config.Chunk(prefixes, i)
		r.True(ok)
		r.Equal(expected, chunk.String())
	}

	_, ok := config.Chunk(prefixes, 5)
	r.False(ok)
	_, ok = config.Chunk(prefixes, -1)
	r.False(ok)

	r.True(config.Contains(prefixes, netip.MustParseAddr("10.0.1.200")))
	r.False(config.Contains(prefixes, netip.MustParseAddr("10.0.2.1")))

	cfg := &config.LANScanConfig{CIDRs: []string{"10.0.0.0/24"}}

	chunk, ok := cfg.ChunkAt("1")
	r.True(ok)
	r.Equal("10.0.0.128/25", chunk.String())

	_, ok = cfg.ChunkAt("x")
	r.False(ok)
	_, ok = (&config.LANScanConfig{}).ChunkAt("")
	r.False(ok)

	index, err := config.ParseCursor("")
	r.NoError(err)
	r.Zero(index)

	_, err = config.ParseCursor("-1")
	r.ErrorIs(err, checkerdef.ErrInvalidDiscovery)
}

// TestChunkIndexBounds: a cursor comes back from the worker, so an index far
// past the range must be refused and never wrap into a chunk of the range.
func TestChunkIndexBounds(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// The widest range: its last chunk is the last /25 of the IPv4 space, and
	// the index after it is refused.
	everything := []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}
	lastIndex := config.ChunkCount(everything) - 1

	chunk, ok := config.Chunk(everything, lastIndex)
	r.True(ok)
	r.Equal("255.255.255.128/25", chunk.String())

	_, ok = config.Chunk(everything, lastIndex+1)
	r.False(ok)

	// Positive control: index 1 of this range is a real chunk.
	cfg := &config.LANScanConfig{CIDRs: []string{"10.0.0.0/23"}}

	chunk, ok = cfg.ChunkAt("1")
	r.True(ok)
	r.Equal("10.0.0.128/25", chunk.String())

	// 2^32+1 is 1 once truncated to 32 bits: it must not give that chunk. It
	// goes through the cursor, as a worker's answer does, so the test builds
	// where int is 32 bits too.
	_, ok = cfg.ChunkAt("4294967297")
	r.False(ok)

	_, ok = (&config.LANScanConfig{CIDRs: []string{"0.0.0.0/0"}}).ChunkAt("4294967297")
	r.False(ok)
}

func TestValidateSpec(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	spec := &checkerdef.CheckSpec{Config: map[string]any{"cidrs": []any{"192.168.1.0/24"}}}
	r.NoError(config.ValidateSpec(spec))
	r.Equal("LAN 192.168.1.0/24", spec.Name)
	r.Equal("lan-192-168-1-0-24", spec.Slug)

	r.Error(config.ValidateSpec(&checkerdef.CheckSpec{Config: map[string]any{}}))
	r.Error(config.ValidateSpec(&checkerdef.CheckSpec{Config: map[string]any{"cidrs": 1}}))
	r.Error(config.ValidateSpec(&checkerdef.CheckSpec{Config: map[string]any{
		"cidrs": []any{"10.0.0.0/24"}, "ports": []any{float64(0)},
	}}))
}
