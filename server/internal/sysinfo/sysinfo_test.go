package sysinfo_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/sysinfo"
)

func TestParseOSRelease(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.Equal("Debian GNU/Linux 12 (bookworm)", sysinfo.ParseOSRelease(strings.NewReader(
		"PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\nNAME=\"Debian GNU/Linux\"\n")))
	r.Equal("Alpine", sysinfo.ParseOSRelease(strings.NewReader("ID=alpine\nPRETTY_NAME='Alpine'\n")))
	r.Equal("Bare", sysinfo.ParseOSRelease(strings.NewReader("PRETTY_NAME=Bare\n")))
	r.Empty(sysinfo.ParseOSRelease(strings.NewReader("ID=x\n")))
	r.Empty(sysinfo.ParseOSRelease(strings.NewReader("")))
}

func TestCollect(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	info := sysinfo.Collect()

	r.Equal(runtime.GOOS, info.OS)
	r.Equal(runtime.GOARCH, info.Arch)
	r.Positive(info.CPUs)
	r.False(info.IsZero())
	zero := sysinfo.Info{}
	r.True(zero.IsZero())
}

func TestSanitize(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	info := sysinfo.Info{OS: " linux\x00\n", Kernel: strings.Repeat("é", 300), CPUs: -3}
	sysinfo.Sanitize(&info)
	r.Equal("linux", info.OS)
	r.Len([]rune(info.Kernel), sysinfo.MaxLen)
	r.Zero(info.CPUs)
	huge := sysinfo.Info{CPUs: 1 << 30}
	sysinfo.Sanitize(&huge)
	r.Zero(huge.CPUs)
}

// TestSanitizeWrapper: the wrapper is cleaned and capped, and a version
// without a name is dropped (spec 2026-12-09-02).
func TestSanitizeWrapper(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	info := sysinfo.Info{Wrapper: sysinfo.Wrapper{Name: " android\n", Version: strings.Repeat("9", 100)}}
	sysinfo.Sanitize(&info)
	r.Equal("android", info.Wrapper.Name)
	r.Len(info.Wrapper.Version, sysinfo.MaxWrapperLen)
	r.False(info.IsZero())

	orphan := sysinfo.Info{Wrapper: sysinfo.Wrapper{Version: "0.2.1"}}
	sysinfo.Sanitize(&orphan)
	r.True(orphan.IsZero(), "a version alone is not reported")
}

func TestOSNameFrom(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty")
	good := filepath.Join(dir, "good")
	r.NoError(os.WriteFile(empty, []byte("ID=x\n"), 0o600))
	r.NoError(os.WriteFile(good, []byte("PRETTY_NAME=\"Acme Linux\"\n"), 0o600))

	r.Equal("Acme Linux", sysinfo.OSNameFrom(filepath.Join(dir, "missing"), empty, good))
	r.Empty(sysinfo.OSNameFrom(filepath.Join(dir, "missing"), empty))
}
