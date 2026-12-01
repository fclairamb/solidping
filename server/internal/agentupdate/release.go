// Package agentupdate lets a deported agent update its own binary on an
// upgrade request (spec 2026-12-01-05): it downloads the server's release
// binary through the server, verifies its sha256 against the release's
// checksums file, and execs it in place. A container restart policy reuses
// the local image, so without this an agent asked to upgrade comes back on
// its old version.
//
// Every failure (download, checksum, write, a noexec or read-only directory,
// an exec error) falls back to the plain exit-and-restart. A crash-loop guard
// drops a downloaded binary that failed to connect twice, and only the two
// highest downloaded versions are kept on disk.
package agentupdate

import (
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/mod/semver"
)

const (
	// ChecksumsAsset is the release asset listing the sha256 of every
	// solidping-* asset (sha256sum format, of the .gz files).
	ChecksumsAsset = "solidping-checksums.txt"
	// binaryAssetPrefix prefixes the gzipped Linux binaries of a release.
	binaryAssetPrefix = "solidping-linux-"
	// ReleaseDownloadBase is where the server redirects a release asset to.
	ReleaseDownloadBase = "https://github.com/fclairamb/solidping/releases/download"
)

// releaseVersionPattern is a strict release version: no prefix, no
// pre-release, no build metadata.
var releaseVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// SupportedArches are the Linux architectures a release ships a binary for.
//
//nolint:gochecknoglobals // read-only lookup table
var SupportedArches = []string{"amd64", "arm64", "riscv64"}

// ReleaseVersion normalizes v (an optional leading "v") and reports whether it
// is a strict release semver. A dev build ("dev", "1.2.3-rc1", a commit) is
// not.
func ReleaseVersion(v string) (string, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")

	return v, releaseVersionPattern.MatchString(v)
}

// BinaryAsset is the release asset of the Linux binary for arch.
func BinaryAsset(arch string) string {
	return binaryAssetPrefix + arch + ".gz"
}

// ValidAsset reports whether asset is one the server forwards: a supported
// Linux binary or the checksums file.
func ValidAsset(asset string) bool {
	if asset == ChecksumsAsset {
		return true
	}

	for _, arch := range SupportedArches {
		if asset == BinaryAsset(arch) {
			return true
		}
	}

	return false
}

// ReleaseAssetURL is the GitHub download URL of asset in release version.
func ReleaseAssetURL(version, asset string) string {
	return fmt.Sprintf("%s/v%s/%s", ReleaseDownloadBase, version, asset)
}

// newer reports whether a is a strictly higher release than b. Invalid
// versions are never newer.
func newer(a, b string) bool {
	ca, cb := "v"+strings.TrimPrefix(a, "v"), "v"+strings.TrimPrefix(b, "v")
	if !semver.IsValid(ca) || !semver.IsValid(cb) {
		return false
	}

	return semver.Compare(ca, cb) > 0
}
