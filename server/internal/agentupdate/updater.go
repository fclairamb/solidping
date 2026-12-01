package agentupdate

import (
	"bufio"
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
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/runtimeenv"
)

// ImageVersionEnv carries the version of the image's own binary across an
// exec, so a downloaded binary knows it is one and reports the image under it.
const ImageVersionEnv = "SP_AGENT_IMAGE_VERSION"

const (
	// maxBootAttempts is how many times a downloaded binary is started without
	// reaching the server before it is dropped.
	maxBootAttempts = 2
	// keptBinaries is how many downloaded versions are kept on disk: the one
	// about to run and the previous one.
	keptBinaries = 2
	// maxBinaryBytes bounds a download, compressed and uncompressed.
	maxBinaryBytes = 512 << 20
	// maxChecksumsBytes bounds the checksums file.
	maxChecksumsBytes = 64 << 10

	binaryPrefix  = "solidping-"
	tmpSuffix     = ".tmp"
	bootsSuffix   = ".boots"
	binaryPerm    = 0o755
	tmpPerm       = 0o700
	counterPerm   = 0o600
	updateDirPerm = 0o755
)

// binaryNamePattern is a downloaded binary: solidping-<release version>.
var binaryNamePattern = regexp.MustCompile(`^solidping-(\d+\.\d+\.\d+)$`)

// Errors of the update path. Each one makes the agent fall back to exit 0.
var (
	ErrUnsupportedArch  = errors.New("no release binary for this architecture")
	ErrInvalidVersion   = errors.New("not a release version")
	ErrChecksumMissing  = errors.New("asset not listed in the release checksums")
	ErrChecksumMismatch = errors.New("downloaded binary does not match the release checksum")
	ErrTooLarge         = errors.New("downloaded asset exceeds the size limit")
	ErrNotNewer         = errors.New("target version is not newer than the running one")
)

// Enabled reports whether self-update applies (SP_AGENT_SELF_UPDATE): never to
// a pinned agent nor to a dev build; auto self-updates on Docker and Podman
// only (Kubernetes pulls the image on restart, a bare binary is pinned).
func Enabled(mode config.AgentSelfUpdate, rt runtimeenv.Runtime, pinned bool, runningVersion string) bool {
	if pinned {
		return false
	}

	if _, ok := ReleaseVersion(runningVersion); !ok {
		return false
	}

	switch mode {
	case config.AgentSelfUpdateTrue:
		return true
	case config.AgentSelfUpdateFalse:
		return false
	case config.AgentSelfUpdateAuto:
		return rt == runtimeenv.Docker || rt == runtimeenv.Podman
	default:
		// Unset (a config not built from the environment): off.
		return false
	}
}

// Fetcher downloads a release asset through the agent's server.
type Fetcher interface {
	FetchRelease(ctx context.Context, version, asset string) (io.ReadCloser, error)
}

// Execer replaces the running process. Behind an interface so tests never
// replace the test process.
type Execer interface {
	Exec(path string, argv, env []string) error
}

// SyscallExecer is the real Execer: syscall.Exec.
type SyscallExecer struct{}

// Exec replaces the process image. It only returns on failure.
func (SyscallExecer) Exec(path string, argv, env []string) error {
	//nolint:gosec // the path is a binary this agent downloaded and verified against the release checksum
	if err := syscall.Exec(path, argv, env); err != nil {
		return fmt.Errorf("exec %s: %w", path, err)
	}

	return nil
}

// Updater downloads, selects and execs the agent's binaries.
type Updater struct {
	// Dir holds the downloaded binaries and their boot counters.
	Dir string
	// Arch is the release architecture (runtime.GOARCH).
	Arch string
	// Running is the version of the running binary.
	Running string
	// ImageVersion is the version of the image's own binary: Running unless
	// this process is a downloaded binary.
	ImageVersion string
	Fetcher      Fetcher
	Execer       Execer
	// Args and Environ are the process's, passed on to the new binary.
	Args    []string
	Environ []string
	Logger  *slog.Logger
}

// New builds the Updater of the running process.
func New(dir string, fetcher Fetcher, running string) *Updater {
	running, _ = ReleaseVersion(running)

	imageVersion := running
	if v, ok := ReleaseVersion(os.Getenv(ImageVersionEnv)); ok {
		imageVersion = v
	}

	return &Updater{
		Dir:          dir,
		Arch:         runtime.GOARCH,
		Running:      running,
		ImageVersion: imageVersion,
		Fetcher:      fetcher,
		Execer:       SyscallExecer{},
		Args:         os.Args,
		Environ:      os.Environ(),
		Logger:       slog.Default().With("component", "agent_update"),
	}
}

// SelfUpdated reports whether the running binary is a downloaded one.
func (u *Updater) SelfUpdated() bool {
	return u.ImageVersion != "" && u.ImageVersion != u.Running
}

func (u *Updater) binaryPath(version string) string {
	return filepath.Join(u.Dir, binaryPrefix+version)
}

func (u *Updater) counterPath(version string) string {
	return u.binaryPath(version) + bootsSuffix
}

// Download fetches the release binary of target into Dir, verifies its
// sha256 and returns the path of the executable. Nothing is left behind on a
// failure.
func (u *Updater) Download(ctx context.Context, target string) (string, error) {
	target, ok := ReleaseVersion(target)
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrInvalidVersion, target)
	}

	if !newer(target, u.Running) {
		return "", fmt.Errorf("%w: %s", ErrNotNewer, target)
	}

	asset := BinaryAsset(u.Arch)
	if !ValidAsset(asset) {
		return "", fmt.Errorf("%w: %s", ErrUnsupportedArch, u.Arch)
	}

	want, err := u.expectedChecksum(ctx, target, asset)
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(u.Dir, updateDirPerm); err != nil {
		return "", fmt.Errorf("create update dir: %w", err)
	}

	tmp := u.binaryPath(target) + tmpSuffix

	if err := u.downloadVerified(ctx, target, asset, want, tmp); err != nil {
		_ = os.Remove(tmp)

		return "", err
	}

	//nolint:gosec // an executable must be world-readable and executable
	if err := os.Chmod(tmp, binaryPerm); err != nil {
		_ = os.Remove(tmp)

		return "", fmt.Errorf("chmod downloaded binary: %w", err)
	}

	final := u.binaryPath(target)
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)

		return "", fmt.Errorf("install downloaded binary: %w", err)
	}

	// A fresh download starts with a clean crash counter.
	_ = os.Remove(u.counterPath(target))

	return final, nil
}

// expectedChecksum reads the sha256 of asset from the release checksums.
func (u *Updater) expectedChecksum(ctx context.Context, version, asset string) (string, error) {
	body, err := u.Fetcher.FetchRelease(ctx, version, ChecksumsAsset)
	if err != nil {
		return "", fmt.Errorf("fetch release checksums: %w", err)
	}

	defer func() { _ = body.Close() }()

	scanner := bufio.NewScanner(io.LimitReader(body, maxChecksumsBytes))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != asset {
			continue
		}

		sum := strings.ToLower(fields[0])
		if _, decodeErr := hex.DecodeString(sum); decodeErr != nil || len(sum) != sha256.Size*2 {
			continue
		}

		return sum, nil
	}

	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read release checksums: %w", err)
	}

	return "", fmt.Errorf("%w: %s", ErrChecksumMissing, asset)
}

// downloadVerified streams the gzipped asset into tmp, uncompressed, while
// hashing the compressed bytes (what the checksums file lists).
func (u *Updater) downloadVerified(ctx context.Context, version, asset, want, tmp string) error {
	body, err := u.Fetcher.FetchRelease(ctx, version, asset)
	if err != nil {
		return fmt.Errorf("fetch release binary: %w", err)
	}

	defer func() { _ = body.Close() }()

	hasher := sha256.New()
	limited := &io.LimitedReader{R: body, N: maxBinaryBytes + 1}
	compressed := io.TeeReader(limited, hasher)

	//nolint:gosec // tmp is inside the agent's own update dir
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, tmpPerm)
	if err != nil {
		return fmt.Errorf("create downloaded binary: %w", err)
	}

	copyErr := gunzipInto(out, compressed)
	closeErr := out.Close()

	if copyErr != nil {
		return copyErr
	}

	if closeErr != nil {
		return fmt.Errorf("write downloaded binary: %w", closeErr)
	}

	// Hash whatever follows the gzip member too: the checksum covers the file.
	if _, err := io.Copy(io.Discard, compressed); err != nil {
		return fmt.Errorf("read release binary: %w", err)
	}

	if limited.N <= 0 {
		return ErrTooLarge
	}

	if got := hex.EncodeToString(hasher.Sum(nil)); got != want {
		return fmt.Errorf("%w: got %s, want %s", ErrChecksumMismatch, got, want)
	}

	return nil
}

func gunzipInto(out io.Writer, compressed io.Reader) error {
	reader, err := gzip.NewReader(compressed)
	if err != nil {
		return fmt.Errorf("read release binary: %w", err)
	}

	written, err := io.Copy(out, io.LimitReader(reader, maxBinaryBytes+1))
	if err != nil {
		return fmt.Errorf("write downloaded binary: %w", err)
	}

	if written > maxBinaryBytes {
		return ErrTooLarge
	}

	return nil
}

// Exec starts the downloaded binary of version in place of this process: it
// counts the boot, cleans the update dir and execs. It returns only on
// failure, after dropping the binary, so the caller falls back to exit 0.
func (u *Updater) Exec(path, version string) error {
	boots := u.readBoots(version)
	if err := os.WriteFile(u.counterPath(version), []byte(strconv.Itoa(boots+1)), counterPerm); err != nil {
		return fmt.Errorf("write boot counter: %w", err)
	}

	u.Cleanup(version)

	err := u.Execer.Exec(path, u.Args, u.execEnv())
	if err == nil {
		// A test Execer that "succeeds" returns; the real one never does.
		return nil
	}

	// noexec mount, wrong architecture, ...: this binary will never start.
	u.drop(version)

	return err
}

// execEnv is the environment of the new binary: the image's version is
// carried over so it knows it was downloaded.
func (u *Updater) execEnv() []string {
	env := make([]string, 0, len(u.Environ)+1)

	for _, kv := range u.Environ {
		if !strings.HasPrefix(kv, ImageVersionEnv+"=") {
			env = append(env, kv)
		}
	}

	return append(env, ImageVersionEnv+"="+u.ImageVersion)
}

// SelectAtStartup execs the highest downloaded binary newer than the running
// one whose boot counter is below the limit. A binary that reached it is
// deleted and the next one is tried; with none left it returns nil and the
// caller runs on. It never execs into the running version or an older one.
func (u *Updater) SelectAtStartup() error {
	for _, version := range u.downloadedVersions() {
		if !newer(version, u.Running) {
			continue
		}

		if boots := u.readBoots(version); boots >= maxBootAttempts {
			u.Logger.Warn("Downloaded agent binary failed to reach the server twice; dropping it",
				"version", version, "boots", boots)
			u.drop(version)

			continue
		}

		u.Logger.Info("Starting the downloaded agent binary", "version", version, "image_version", u.ImageVersion)

		if err := u.Exec(u.binaryPath(version), version); err != nil {
			u.Logger.Warn("Could not start the downloaded agent binary; trying the next one",
				"version", version, "error", err)

			continue
		}

		return nil
	}

	return nil
}

// MarkHealthy resets the running binary's boot counter once it reached the
// server. A no-op on the image's own binary.
func (u *Updater) MarkHealthy() {
	if !u.SelfUpdated() {
		return
	}

	_ = os.Remove(u.counterPath(u.Running))
}

// Cleanup deletes every leftover download and keeps only the two highest
// downloaded versions (with their counters). keep, the binary about to run,
// is never deleted.
func (u *Updater) Cleanup(keep string) {
	entries, err := os.ReadDir(u.Dir)
	if err != nil {
		return
	}

	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, binaryPrefix) && strings.HasSuffix(name, tmpSuffix) {
			_ = os.Remove(filepath.Join(u.Dir, name))
		}
	}

	kept := 0

	for _, version := range u.downloadedVersions() {
		switch {
		case version == keep:
			continue
		case kept < keptBinaries-1:
			kept++
		default:
			u.drop(version)
		}
	}

	// Counters whose binary is gone.
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, bootsSuffix) {
			continue
		}

		binary := filepath.Join(u.Dir, strings.TrimSuffix(name, bootsSuffix))
		if _, statErr := os.Stat(binary); errors.Is(statErr, os.ErrNotExist) {
			_ = os.Remove(filepath.Join(u.Dir, name))
		}
	}
}

// downloadedVersions lists the downloaded binaries, highest version first.
func (u *Updater) downloadedVersions() []string {
	entries, err := os.ReadDir(u.Dir)
	if err != nil {
		return nil
	}

	var versions []string

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		if match := binaryNamePattern.FindStringSubmatch(entry.Name()); match != nil {
			if _, ok := ReleaseVersion(match[1]); ok {
				versions = append(versions, match[1])
			}
		}
	}

	sort.Slice(versions, func(i, j int) bool { return newer(versions[i], versions[j]) })

	return versions
}

func (u *Updater) readBoots(version string) int {
	raw, err := os.ReadFile(u.counterPath(version))
	if err != nil {
		return 0
	}

	boots, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return 0
	}

	return boots
}

func (u *Updater) drop(version string) {
	_ = os.Remove(u.binaryPath(version))
	_ = os.Remove(u.counterPath(version))
}
