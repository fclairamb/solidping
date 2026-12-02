package agentupdate

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/runtimeenv"
)

var errNotFound = errors.New("not found")

type fakeFetcher struct {
	assets map[string][]byte
	calls  []string
}

func (f *fakeFetcher) FetchRelease(_ context.Context, version, asset string) (io.ReadCloser, error) {
	f.calls = append(f.calls, version+"/"+asset)

	body, ok := f.assets[version+"/"+asset]
	if !ok {
		return nil, errNotFound
	}

	return io.NopCloser(bytes.NewReader(body)), nil
}

type execCall struct {
	path string
	env  []string
}

type fakeExecer struct {
	err   error
	calls []execCall
}

func (e *fakeExecer) Exec(path string, _, env []string) error {
	e.calls = append(e.calls, execCall{path: path, env: env})

	return e.err
}

func gz(t *testing.T, payload []byte) []byte {
	t.Helper()

	var buf bytes.Buffer

	writer := gzip.NewWriter(&buf)
	_, err := writer.Write(payload)
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	return buf.Bytes()
}

func sha(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// release builds a fake 1.1.0 release with a valid checksums file.
func release(t *testing.T, fetcher *fakeFetcher, payload []byte) {
	t.Helper()

	const version = "1.1.0"

	compressed := gz(t, payload)
	fetcher.assets[version+"/"+BinaryAsset("amd64")] = compressed
	fetcher.assets[version+"/"+ChecksumsAsset] = fmt.Appendf(nil,
		"%s  solidping-darwin-arm64.gz\n%s  %s\n", sha([]byte("other")), sha(compressed), BinaryAsset("amd64"))
}

func newTestUpdater(t *testing.T, running string) (*Updater, *fakeFetcher, *fakeExecer) {
	t.Helper()

	fetcher := &fakeFetcher{assets: map[string][]byte{}}
	execer := &fakeExecer{}

	return &Updater{
		Dir:          t.TempDir(),
		Arch:         "amd64",
		Running:      running,
		ImageVersion: running,
		Fetcher:      fetcher,
		Execer:       execer,
		Args:         []string{"solidping"},
		Environ:      []string{"A=1", ImageVersionEnv + "=stale"},
		Logger:       slog.New(slog.DiscardHandler),
	}, fetcher, execer
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	sort.Strings(names)

	return names
}

func touch(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

// plant writes a binary of version as Download would: with its .sha256.
func plant(t *testing.T, updater *Updater, version, content string) {
	t.Helper()
	touch(t, updater.binaryPath(version), content)
	touch(t, updater.sumPath(version), sha([]byte(content))+"\n")
}

func TestEnabled(t *testing.T) {
	t.Parallel()

	auto, on, off := config.AgentSelfUpdateAuto, config.AgentSelfUpdateTrue, config.AgentSelfUpdateFalse

	cases := []struct {
		name    string
		mode    config.AgentSelfUpdate
		rt      runtimeenv.Runtime
		pinned  bool
		version string
		want    bool
	}{
		{"auto docker", auto, runtimeenv.Docker, false, "1.2.3", true},
		{"auto podman", auto, runtimeenv.Podman, false, "1.2.3", true},
		{"auto kubernetes never downloads", auto, runtimeenv.Kubernetes, false, "1.2.3", false},
		{"auto binary", auto, runtimeenv.Binary, false, "1.2.3", false},
		{"true on kubernetes downloads", on, runtimeenv.Kubernetes, false, "1.2.3", true},
		{"false on docker", off, runtimeenv.Docker, false, "1.2.3", false},
		{"pinned never downloads", on, runtimeenv.Docker, true, "1.2.3", false},
		{"dev build never downloads", on, runtimeenv.Docker, false, "dev", false},
		{"pre-release never downloads", on, runtimeenv.Docker, false, "1.2.3-rc1", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, Enabled(tc.mode, tc.rt, tc.pinned, tc.version))
		})
	}
}

func TestReleaseVersionAndAssets(t *testing.T) {
	t.Parallel()

	v, ok := ReleaseVersion("v1.2.3")
	require.True(t, ok)
	require.Equal(t, "1.2.3", v)

	for _, bad := range []string{"", "dev", "1.2", "1.2.3-rc1", "1.2.3+x", "01.2.3", "../1.2.3"} {
		_, ok := ReleaseVersion(bad)
		require.False(t, ok, bad)
	}

	require.True(t, ValidAsset("solidping-linux-amd64.gz"))
	require.True(t, ValidAsset("solidping-linux-riscv64.gz"))
	require.True(t, ValidAsset(ChecksumsAsset))
	require.False(t, ValidAsset("solidping-darwin-arm64.gz"))
	require.False(t, ValidAsset("solidping-linux-amd64"))
	require.False(t, ValidAsset("../x"))
	require.Equal(t, "https://github.com/fclairamb/solidping/releases/download/v1.2.3/solidping-checksums.txt",
		ReleaseAssetURL("1.2.3", ChecksumsAsset))
}

func TestDownloadChecksumMatch(t *testing.T) {
	t.Parallel()

	updater, fetcher, _ := newTestUpdater(t, "1.0.0")
	release(t, fetcher, []byte("new binary"))

	path, err := updater.Download(context.Background(), "v1.1.0")
	require.NoError(t, err)
	require.Equal(t, filepath.Join(updater.Dir, "solidping-1.1.0"), path)

	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "new binary", string(content))

	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o755), info.Mode().Perm())
	require.Equal(t, []string{"solidping-1.1.0", "solidping-1.1.0.sha256"}, dirNames(t, updater.Dir))

	sum, err := os.ReadFile(updater.sumPath("1.1.0"))
	require.NoError(t, err)
	require.Equal(t, sha([]byte("new binary"))+"\n", string(sum), "hash of the uncompressed binary")
}

func TestDownloadChecksumMismatch(t *testing.T) {
	t.Parallel()

	updater, fetcher, _ := newTestUpdater(t, "1.0.0")
	release(t, fetcher, []byte("new binary"))
	fetcher.assets["1.1.0/"+BinaryAsset("amd64")] = gz(t, []byte("tampered"))

	_, err := updater.Download(context.Background(), "1.1.0")
	require.ErrorIs(t, err, ErrChecksumMismatch)
	require.Empty(t, dirNames(t, updater.Dir), "nothing left behind")
}

func TestDownloadChecksumMissing(t *testing.T) {
	t.Parallel()

	updater, fetcher, _ := newTestUpdater(t, "1.0.0")
	release(t, fetcher, []byte("new binary"))
	fetcher.assets["1.1.0/"+ChecksumsAsset] = []byte("deadbeef  solidping-linux-amd64.gz\n")

	_, err := updater.Download(context.Background(), "1.1.0")
	require.ErrorIs(t, err, ErrChecksumMissing)
	require.Equal(t, []string{"1.1.0/" + ChecksumsAsset}, fetcher.calls, "the binary is not fetched")
}

func TestDownloadRefusals(t *testing.T) {
	t.Parallel()

	updater, fetcher, _ := newTestUpdater(t, "1.1.0")
	release(t, fetcher, []byte("same"))

	_, err := updater.Download(context.Background(), "1.1.0")
	require.ErrorIs(t, err, ErrNotNewer)

	_, err = updater.Download(context.Background(), "dev")
	require.ErrorIs(t, err, ErrInvalidVersion)

	updater.Arch = "mips"
	_, err = updater.Download(context.Background(), "1.2.0")
	require.ErrorIs(t, err, ErrUnsupportedArch)

	updater.Arch = "amd64"
	_, err = updater.Download(context.Background(), "1.2.0")
	require.ErrorIs(t, err, errNotFound, "a failed fetch is an error")
}

// TestDownloadReadOnlyDir: a directory the agent cannot write to fails the
// download cleanly, so the caller falls back to exit 0.
func TestDownloadReadOnlyDir(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}

	updater, fetcher, _ := newTestUpdater(t, "1.0.0")
	release(t, fetcher, []byte("new binary"))
	require.NoError(t, os.Chmod(updater.Dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(updater.Dir, 0o700) })

	_, err := updater.Download(context.Background(), "1.1.0")
	require.Error(t, err)
}

func TestExecCountsBootsCleansAndPassesImageVersion(t *testing.T) {
	t.Parallel()

	updater, _, execer := newTestUpdater(t, "1.0.0")
	for _, name := range []string{"solidping-0.8.0", "solidping-0.9.0", "solidping-1.1.0", "solidping-1.0.5.tmp"} {
		touch(t, filepath.Join(updater.Dir, name), "bin")
	}

	touch(t, filepath.Join(updater.Dir, "solidping-0.8.0.boots"), "1")
	touch(t, filepath.Join(updater.Dir, "other-file"), "keep")

	path := filepath.Join(updater.Dir, "solidping-1.1.0")
	require.NoError(t, updater.Exec(path, "1.1.0"))

	require.Len(t, execer.calls, 1)
	require.Equal(t, path, execer.calls[0].path)
	require.Equal(t, []string{"A=1", ImageVersionEnv + "=1.0.0"}, execer.calls[0].env)
	require.Equal(t, 1, updater.readBoots("1.1.0"))
	require.Equal(t,
		[]string{"other-file", "solidping-0.9.0", "solidping-1.1.0", "solidping-1.1.0.boots"},
		dirNames(t, updater.Dir), "two highest kept, .tmp and the rest removed")
}

func TestCleanupNeverDropsTheBinaryAboutToRun(t *testing.T) {
	t.Parallel()

	updater, _, _ := newTestUpdater(t, "1.0.0")
	for _, name := range []string{"solidping-2.0.0", "solidping-3.0.0", "solidping-1.1.0"} {
		touch(t, filepath.Join(updater.Dir, name), "bin")
	}

	updater.Cleanup("1.1.0")
	require.Equal(t, []string{"solidping-1.1.0", "solidping-3.0.0"}, dirNames(t, updater.Dir))
}

// TestExecFailureFallsBack: an exec refused (noexec mount: EACCES) drops the
// binary and returns the error, so the agent exits 0 as before.
func TestExecFailureFallsBack(t *testing.T) {
	t.Parallel()

	updater, _, execer := newTestUpdater(t, "1.0.0")
	execer.err = syscall.EACCES

	path := filepath.Join(updater.Dir, "solidping-1.1.0")
	touch(t, path, "bin")

	err := updater.Exec(path, "1.1.0")
	require.ErrorIs(t, err, syscall.EACCES)
	require.Empty(t, dirNames(t, updater.Dir))
}

// TestRealExecNoexec: the real Execer on a non-executable file fails with an
// error instead of replacing the process.
func TestRealExecNoexec(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "solidping-1.1.0")
	touch(t, path, "not executable")

	err := SyscallExecer{}.Exec(path, []string{path}, nil)
	require.ErrorIs(t, err, syscall.EACCES)
}

func TestSelectAtStartup(t *testing.T) {
	t.Parallel()

	t.Run("picks the highest newer binary", func(t *testing.T) {
		t.Parallel()

		updater, _, execer := newTestUpdater(t, "1.0.0")
		for _, version := range []string{"0.9.0", "1.0.0", "1.1.0", "1.2.0"} {
			plant(t, updater, version, "bin")
		}

		require.NoError(t, updater.SelectAtStartup())
		require.Len(t, execer.calls, 1)
		require.Equal(t, filepath.Join(updater.Dir, "solidping-1.2.0"), execer.calls[0].path)
		require.Equal(t, 1, updater.readBoots("1.2.0"))
	})

	t.Run("never the same or an older version", func(t *testing.T) {
		t.Parallel()

		updater, _, execer := newTestUpdater(t, "1.2.0")
		updater.ImageVersion = "1.0.0"

		for _, version := range []string{"1.1.0", "1.2.0"} {
			plant(t, updater, version, "bin")
		}

		require.NoError(t, updater.SelectAtStartup())
		require.Empty(t, execer.calls)
	})

	t.Run("a crashed binary is dropped and the next one tried", func(t *testing.T) {
		t.Parallel()

		updater, _, execer := newTestUpdater(t, "1.0.0")
		plant(t, updater, "1.2.0", "bin")
		touch(t, filepath.Join(updater.Dir, "solidping-1.2.0.boots"), "2")
		plant(t, updater, "1.1.0", "bin")
		touch(t, filepath.Join(updater.Dir, "solidping-1.1.0.boots"), "1")

		require.NoError(t, updater.SelectAtStartup())
		require.Len(t, execer.calls, 1)
		require.Equal(t, filepath.Join(updater.Dir, "solidping-1.1.0"), execer.calls[0].path)
		require.Equal(t, 2, updater.readBoots("1.1.0"))
		require.NoFileExists(t, filepath.Join(updater.Dir, "solidping-1.2.0"))
	})

	t.Run("all crashed: the image's binary runs", func(t *testing.T) {
		t.Parallel()

		updater, _, execer := newTestUpdater(t, "1.0.0")
		plant(t, updater, "1.1.0", "bin")
		touch(t, filepath.Join(updater.Dir, "solidping-1.1.0.boots"), "2")

		require.NoError(t, updater.SelectAtStartup())
		require.Empty(t, execer.calls)
		require.Empty(t, dirNames(t, updater.Dir))
	})

	t.Run("an exec failure tries the next one", func(t *testing.T) {
		t.Parallel()

		updater, _, execer := newTestUpdater(t, "1.0.0")
		execer.err = syscall.EACCES

		plant(t, updater, "1.1.0", "bin")

		require.NoError(t, updater.SelectAtStartup())
		require.Len(t, execer.calls, 1)
		require.Empty(t, dirNames(t, updater.Dir))
	})

	t.Run("missing dir", func(t *testing.T) {
		t.Parallel()

		updater, _, execer := newTestUpdater(t, "1.0.0")
		updater.Dir = filepath.Join(updater.Dir, "missing")

		require.NoError(t, updater.SelectAtStartup())
		require.Empty(t, execer.calls)
	})
}

func TestMarkHealthy(t *testing.T) {
	t.Parallel()

	updater, _, _ := newTestUpdater(t, "1.1.0")
	counter := filepath.Join(updater.Dir, "solidping-1.1.0.boots")
	touch(t, counter, "1")

	updater.MarkHealthy()
	require.FileExists(t, counter, "the image's own binary has no counter to reset")

	updater.ImageVersion = "1.0.0"
	require.True(t, updater.SelfUpdated())
	updater.MarkHealthy()
	require.NoFileExists(t, counter)
}

// TestSelectAtStartupProvenance: only a binary the agent downloaded itself is
// exec'd (spec 2026-12-02-01). A file planted in the directory, or modified
// after its download, is dropped.
func TestSelectAtStartupProvenance(t *testing.T) {
	t.Parallel()

	t.Run("a planted binary without a hash is dropped", func(t *testing.T) {
		t.Parallel()

		updater, _, execer := newTestUpdater(t, "1.0.0")
		touch(t, updater.binaryPath("99.99.99"), "#!/bin/sh\nevil\n")

		require.NoError(t, updater.SelectAtStartup())
		require.Empty(t, execer.calls)
		require.Empty(t, dirNames(t, updater.Dir))
	})

	t.Run("a downloaded binary is exec'd at the next start", func(t *testing.T) {
		t.Parallel()

		updater, fetcher, execer := newTestUpdater(t, "1.0.0")
		release(t, fetcher, []byte("new binary"))

		path, err := updater.Download(context.Background(), "1.1.0")
		require.NoError(t, err)

		require.NoError(t, updater.SelectAtStartup())
		require.Len(t, execer.calls, 1)
		require.Equal(t, path, execer.calls[0].path)
	})

	t.Run("a binary modified after download is dropped", func(t *testing.T) {
		t.Parallel()

		updater, fetcher, execer := newTestUpdater(t, "1.0.0")
		release(t, fetcher, []byte("new binary"))

		path, err := updater.Download(context.Background(), "1.1.0")
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, []byte("swapped"), 0o755))

		require.NoError(t, updater.SelectAtStartup())
		require.Empty(t, execer.calls)
		require.Empty(t, dirNames(t, updater.Dir))
	})

	t.Run("a group-writable binary is dropped", func(t *testing.T) {
		t.Parallel()

		updater, _, execer := newTestUpdater(t, "1.0.0")
		plant(t, updater, "1.1.0", "bin")
		require.NoError(t, os.Chmod(updater.binaryPath("1.1.0"), 0o775))

		require.NoError(t, updater.SelectAtStartup())
		require.Empty(t, execer.calls)
		require.NoFileExists(t, updater.binaryPath("1.1.0"))
	})

	t.Run("a symlink is dropped", func(t *testing.T) {
		t.Parallel()

		updater, _, execer := newTestUpdater(t, "1.0.0")
		target := filepath.Join(t.TempDir(), "elsewhere")
		touch(t, target, "bin")
		require.NoError(t, os.Symlink(target, updater.binaryPath("1.1.0")))
		touch(t, updater.sumPath("1.1.0"), sha([]byte("bin")))

		require.NoError(t, updater.SelectAtStartup())
		require.Empty(t, execer.calls)
		require.FileExists(t, target, "the link target is left alone")
	})
}

// TestUpdateDirOwnership: a directory others can write to is refused by
// Download and SelectAtStartup; the same directory with mode 0700 is used.
func TestUpdateDirOwnership(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("ownership is only checked on Unix")
	}

	updater, fetcher, execer := newTestUpdater(t, "1.0.0")
	release(t, fetcher, []byte("new binary"))
	plant(t, updater, "1.1.0", "new binary")

	require.NoError(t, os.Chmod(updater.Dir, 0o777))

	_, err := updater.Download(context.Background(), "1.1.0")
	require.ErrorIs(t, err, ErrUntrustedPath)

	require.NoError(t, updater.SelectAtStartup())
	require.Empty(t, execer.calls, "nothing is exec'd from a world-writable directory")
	require.FileExists(t, updater.binaryPath("1.1.0"), "a refused directory is left untouched")

	require.NoError(t, os.Chmod(updater.Dir, 0o700))

	_, err = updater.Download(context.Background(), "1.1.0")
	require.NoError(t, err)
	require.NoError(t, updater.SelectAtStartup())
	require.Len(t, execer.calls, 1)
}

// TestDownloadReplacesStaleTmpSymlink: a symlink planted at the .tmp name is
// removed, never written through.
func TestDownloadReplacesStaleTmpSymlink(t *testing.T) {
	t.Parallel()

	updater, fetcher, _ := newTestUpdater(t, "1.0.0")
	release(t, fetcher, []byte("new binary"))

	victim := filepath.Join(t.TempDir(), "victim")
	touch(t, victim, "untouched")
	require.NoError(t, os.Symlink(victim, updater.binaryPath("1.1.0")+tmpSuffix))

	_, err := updater.Download(context.Background(), "1.1.0")
	require.NoError(t, err)

	content, err := os.ReadFile(victim)
	require.NoError(t, err)
	require.Equal(t, "untouched", string(content))
}

// TestExecRefusesCounterSymlink: the boot counter is never written through a
// symlink.
func TestExecRefusesCounterSymlink(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("O_NOFOLLOW is Unix only")
	}

	updater, _, execer := newTestUpdater(t, "1.0.0")
	plant(t, updater, "1.1.0", "bin")

	victim := filepath.Join(t.TempDir(), "victim")
	touch(t, victim, "untouched")
	require.NoError(t, os.Symlink(victim, updater.counterPath("1.1.0")))

	require.Error(t, updater.Exec(updater.binaryPath("1.1.0"), "1.1.0"))
	require.Empty(t, execer.calls)

	content, err := os.ReadFile(victim)
	require.NoError(t, err)
	require.Equal(t, "untouched", string(content))
}

// TestDefaultDirNextToKeysFile: by default the update directory is a 0700
// solidping-updates directory next to the agent's identity, not /tmp.
func TestDefaultDirNextToKeysFile(t *testing.T) {
	t.Parallel()

	state := t.TempDir()

	dir := DefaultDir(filepath.Join(state, "agent-keys.json"))
	require.Equal(t, filepath.Join(state, "solidping-updates"), dir)

	info, err := os.Stat(dir)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), info.Mode().Perm())
}

func TestDefaultDir(t *testing.T) {
	t.Run("user cache dir when the state dir is missing", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))

		cache, err := os.UserCacheDir()
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(cache, 0o700))

		dir := DefaultDir(filepath.Join(home, "missing", "agent-keys.json"))
		require.Equal(t, filepath.Join(cache, "solidping", "updates"), dir)
		require.NoDirExists(t, filepath.Join(home, "missing"), "the state dir is never created")
	})

	t.Run("a shared directory planted by someone else is skipped", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("ownership is only checked on Unix")
		}

		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))

		state := t.TempDir()
		planted := filepath.Join(state, "solidping-updates")
		require.NoError(t, os.Mkdir(planted, 0o700))
		require.NoError(t, os.Chmod(planted, 0o777))

		require.NotEqual(t, planted, DefaultDir(filepath.Join(state, "agent-keys.json")))
	})
}
