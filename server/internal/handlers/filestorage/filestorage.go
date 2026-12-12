// Package filestorage defines the storage seam for file blobs and the
// pluggable backend factory. Backends self-register by URI scheme prefix
// (file://, s3://). Callers should use NewFileStorage to get the configured
// "write" backend, and GetStorageForURI to resolve any blob's URI back to
// the backend that can read it.
package filestorage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/google/uuid"
)

// GroupType is a coarse logical grouping under which files are stored. The
// only required guarantee is that the same fileID is unique within a
// (orgUID, group) pair. Adding a new group is a code change so we have a
// single source of truth on what's expected to live on disk.
type GroupType string

// Defined groups. Add new ones here as new use cases land.
const (
	GroupTypeReports     GroupType = "reports"
	GroupTypeScreenshots GroupType = "screenshots"
	// GroupTypeOrgLogos holds organization logos (spec 2026-08-08-12). Unlike
	// the other groups these blobs are served over an unsigned public route,
	// so keeping them in their own group makes "what is world-readable" a
	// storage-level question, not a per-row one.
	GroupTypeOrgLogos GroupType = "org-logos"
	// GroupTypeStatusPageAssets holds per-status-page brand assets — the
	// uploaded logo and favicon (spec 2026-08-21-07). Same reasoning as
	// GroupTypeOrgLogos: these blobs are served over an unsigned public route,
	// so "what is world-readable" stays a storage-level question rather than a
	// per-row one.
	GroupTypeStatusPageAssets GroupType = "status-page-assets"
	// GroupTypeCheckState holds the state files of multi-step check runs
	// (spec 2026-10-03-03): server-written, never served to anyone but the
	// worker that resumes the run.
	GroupTypeCheckState GroupType = "check-state"
	// GroupTypeArchives holds the Vortex archives of compacted results (spec
	// 2026-11-25-01): server-written, never served over HTTP, and with no
	// `files` row. The fileID is deterministic
	// (<checkUID>/<YYYY-MM-DD>/<HH>.vortex, <checkUID>/<YYYY-MM-DD>.vortex), so
	// the blobs are addressed by key only and reaped by DeletePrefix.
	GroupTypeArchives GroupType = "archives"
	// GroupTypeAgentImages holds the cached agent container image (manifests
	// and layers) the built-in registry serves when ghcr.io is down. Not
	// org-owned: it lives under the nil org UUID, with no `files` row.
	GroupTypeAgentImages GroupType = "agent-images"
)

// FileMetadata is the small bag of attributes a backend may need to write
// the blob (Content-Type for S3, name for diagnostics). It is not the
// authoritative metadata — that's the `files` table row.
type FileMetadata struct {
	Filename string
	MimeType string
	Size     int64
}

// FileStorage abstracts the bytes-only side of file storage. The metadata
// (size, sha, mime, name) lives in the `files` table; this interface only
// touches the blob.
type FileStorage interface {
	WriteFile(ctx context.Context, orgUID uuid.UUID, group GroupType, fileID string,
		r io.Reader, meta FileMetadata) (uri string, err error)
	ReadFile(ctx context.Context, orgUID uuid.UUID, group GroupType, fileID string) (
		io.ReadCloser, *FileMetadata, error)
	ParseURI(uri string) (orgUID uuid.UUID, group GroupType, fileID string, err error)
	// DeleteFile removes the blob. A blob that is already gone is NOT an
	// error: the only caller is a retention prune (spec 2026-09-25-34), which
	// may race another prune of the same row.
	DeleteFile(ctx context.Context, orgUID uuid.UUID, group GroupType, fileID string) error
	// DeletePrefix removes every blob of (orgUID, group) whose fileID starts
	// with prefix, and returns how many were removed. An empty prefix removes
	// the whole group of the org. The prefix must be empty or end with "/" (a
	// directory of fileIDs) and never climb out of the group (ErrInvalidPrefix).
	// It exists for the blobs that have no `files` row, the archives, which an
	// org deletion must still reap.
	DeletePrefix(ctx context.Context, orgUID uuid.UUID, group GroupType, prefix string) (int, error)
}

// Errors returned by storage backends and the factory.
var (
	ErrInvalidURI         = errors.New("invalid file URI")
	ErrUnknownBackend     = errors.New("no storage backend registered for URI prefix")
	ErrFileNotFound       = errors.New("file not found in storage")
	ErrUnsupportedBackend = errors.New("unsupported file storage backend")
	ErrInvalidPrefix      = errors.New("invalid file storage prefix")
)

// ValidatePrefix checks a DeletePrefix prefix: empty, or a "/"-terminated
// relative path with no empty, "." or ".." segment.
func ValidatePrefix(prefix string) error {
	if prefix == "" {
		return nil
	}

	if !strings.HasSuffix(prefix, "/") || strings.HasPrefix(prefix, "/") || strings.Contains(prefix, "\\") {
		return ErrInvalidPrefix
	}

	for _, segment := range strings.Split(strings.TrimSuffix(prefix, "/"), "/") {
		if segment == "" || segment == "." || segment == ".." {
			return ErrInvalidPrefix
		}
	}

	return nil
}

// BuildPath returns the conventional "<orgUID>/<group>/<fileID>" key used by
// the local FS and S3 backends. Centralized so the two backends agree.
func BuildPath(orgUID uuid.UUID, group GroupType, fileID string) string {
	return fmt.Sprintf("%s/%s/%s", orgUID.String(), string(group), fileID)
}

// ParsePath inverts BuildPath. Returns ErrInvalidURI on malformed input.
func ParsePath(rest string) (uuid.UUID, GroupType, string, error) {
	parts := strings.SplitN(rest, "/", 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return uuid.Nil, "", "", ErrInvalidURI
	}

	orgUID, err := uuid.Parse(parts[0])
	if err != nil {
		return uuid.Nil, "", "", fmt.Errorf("%w: %w", ErrInvalidURI, err)
	}

	return orgUID, GroupType(parts[1]), parts[2], nil
}

// SchemeFromURI returns the "<scheme>://" prefix of a URI, or an error if
// the URI does not have one.
func SchemeFromURI(uri string) (string, string, error) {
	idx := strings.Index(uri, "://")
	if idx < 0 {
		return "", "", ErrInvalidURI
	}

	return uri[:idx+3], uri[idx+3:], nil
}

// factoryRegistry holds the backend factories keyed by URI scheme prefix
// (e.g. "file://"). It is package-level so backends can register from their
// own init() — this is the registration pattern used by the standard library
// (image, sql) and is deliberate.
//
//nolint:gochecknoglobals // factory registry must be package-level for self-registration
var (
	factoryMu sync.RWMutex
	factories = map[string]StorageFactory{}
)

// StorageFactory builds a backend instance from configuration.
type StorageFactory func(cfg *Config) (FileStorage, error)

// Config is the subset of *config.Config that the storage factories need.
// We pass it as a struct (not the full *config.Config) to keep this package
// free of an import cycle on the config package.
type Config struct {
	Type           string
	LocalRoot      string
	S3Bucket       string
	S3Region       string
	S3Prefix       string
	S3Endpoint     string // custom endpoint for S3-compatible stores (MinIO, R2, Garage, Ceph)
	S3UsePathStyle bool   // path-style addressing — required by MinIO/Garage/Ceph
	S3AccessKey    string // optional static access key (else the ambient AWS chain)
	S3SecretKey    string // optional static secret key — never logged
}

// RegisterStorageFactory registers a backend factory under a URI scheme
// prefix (e.g. "file://", "s3://"). Idempotent — re-registering replaces
// the previous entry.
func RegisterStorageFactory(prefix string, factory StorageFactory) {
	factoryMu.Lock()
	defer factoryMu.Unlock()

	factories[prefix] = factory
}

// GetStorageForURI resolves the right backend to read a previously written
// URI. Each call constructs a fresh backend from cfg — backends are tiny
// stateless adapters, no connection pooling here.
func GetStorageForURI(uri string, cfg *Config) (FileStorage, error) {
	prefix, _, err := SchemeFromURI(uri)
	if err != nil {
		return nil, err
	}

	factoryMu.RLock()
	factory, ok := factories[prefix]
	factoryMu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownBackend, prefix)
	}

	return factory(cfg)
}

// NewFileStorage returns the backend selected by cfg.Type. Used to resolve
// the "current" backend for new writes.
func NewFileStorage(cfg *Config) (FileStorage, error) {
	prefix, ok := schemeForType(cfg.Type)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedBackend, cfg.Type)
	}

	factoryMu.RLock()
	factory, registered := factories[prefix]
	factoryMu.RUnlock()

	if !registered {
		return nil, fmt.Errorf("%w: %q (no factory registered)", ErrUnsupportedBackend, cfg.Type)
	}

	return factory(cfg)
}

// schemeForType maps cfg.Type ("local", "s3") to its URI scheme prefix.
// Centralized so adding a new type means changing exactly two lines.
func schemeForType(typ string) (string, bool) {
	switch typ {
	case "local", "":
		return "file://", true
	case "s3":
		return "s3://", true
	default:
		return "", false
	}
}
