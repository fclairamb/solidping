// Package agentregistry is a minimal, read-only OCI registry served at the
// host root (spec 2026-11-22-04). It exposes one repository, `solidping`, so a
// private-location agent can run `<server-host>/solidping:current` and follow
// the server's own version on every restart.
//
// A manifest is fetched from the upstream registry (ghcr) with an anonymous
// pull token and returned byte for byte, with the upstream Content-Type and
// Docker-Content-Digest. With a Store, the image of the server's own version
// (manifests and layers) is also kept in the file storage (S3 or local) and served from there, so an
// agent can be installed or restarted while the upstream is down. Without a
// Store, or for a layer no stored version references, a blob request is
// answered with a 307 to the signed URL the upstream redirects to. The images
// are public: there is no auth.
package agentregistry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/fclairamb/solidping/server/internal/utils/ctxerr"
)

// statusClientClosedRequest is nginx's status for a client that closed the
// connection before the answer. Nobody receives it: it only keeps the access
// log and the metrics from counting the request as a 200 or a server error.
const statusClientClosedRequest = 499

// PathPrefix is the registry API root. Registries live at the host root:
// clients derive `/v2/` from the image reference and accept no path prefix.
const PathPrefix = "/v2"

// RepositoryName is the one repository this registry serves.
const RepositoryName = "solidping"

// CurrentTag resolves to the server's own version.
const CurrentTag = "current"

const (
	// DefaultUpstream is the registry the images are published to.
	DefaultUpstream = "https://ghcr.io"
	// DefaultUpstreamRepository is the image's path on the upstream.
	DefaultUpstreamRepository = "fclairamb/solidping"
	// DefaultTagTTL is how long a tag's resolution to a digest is cached.
	// Short on purpose: `current` must follow a server upgrade or rollback.
	DefaultTagTTL = 5 * time.Minute
	// tokenTTL bounds how long an anonymous pull token is reused.
	tokenTTL = 4 * time.Minute
	// upstreamTimeout bounds one upstream round trip.
	upstreamTimeout = 20 * time.Second
	// upstreamRetryDelay is the pause before the one retry of an upstream
	// call that failed on the network (a TLS handshake timeout, a dropped
	// connection): long enough to step over a blip, short enough for the
	// client pulling the image.
	upstreamRetryDelay = 500 * time.Millisecond
	// maxManifestBytes caps a manifest read from the upstream.
	maxManifestBytes = 4 << 20
	// maxCachedManifests bounds the by-digest cache.
	maxCachedManifests = 64
	// maxCachedTags bounds the tag cache.
	maxCachedTags = 64
	// maxWarmedChildren bounds the per-platform manifests Run fetches from
	// the current version's index (a few platforms plus their attestations).
	maxWarmedChildren = 16
)

// manifestAccept is sent upstream on every manifest request, whatever the
// client asked for: the answer is then the same for every client and can be
// cached by digest. Multi-arch images are an index, which every current client
// (Docker, containerd, CRI-O) understands.
const manifestAccept = "application/vnd.oci.image.index.v1+json, " +
	"application/vnd.docker.distribution.manifest.list.v2+json, " +
	"application/vnd.oci.image.manifest.v1+json, " +
	"application/vnd.docker.distribution.manifest.v2+json"

var (
	digestPattern = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	// tagPattern accepts a release version tag (what the CI publishes, without
	// the leading "v"). Anything else is refused before any upstream call, so
	// a scanner cannot turn this endpoint into a fan-out of upstream requests.
	tagPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+(\.[0-9]+)?(-[0-9A-Za-z.-]+)?$`)
)

// Errors reported to the caller as a 502.
var (
	errUpstreamStatus   = errors.New("unexpected upstream status")
	errUpstreamDigest   = errors.New("upstream manifest digest mismatch")
	errUpstreamNoType   = errors.New("upstream manifest has no content type")
	errUpstreamTooLarge = errors.New("upstream manifest too large")
	errUpstreamNoToken  = errors.New("upstream returned no token")
	errUpstreamRedirect = errors.New("upstream did not redirect the blob")
	errNotFound         = errors.New("not found upstream")
	// errUpstreamNetwork marks an upstream call that got no HTTP answer at
	// all. Only this kind is retried: an answer, even an error, is final.
	errUpstreamNetwork = errors.New("upstream unreachable")
)

// Config configures a Registry.
type Config struct {
	// Upstream is the upstream registry base URL (default DefaultUpstream).
	Upstream string
	// UpstreamRepository is the image path on the upstream.
	UpstreamRepository string
	// Version returns the server's own version; "" or "dev" means an
	// untagged build, for which `current` does not exist.
	Version func() string
	// TagTTL is how long a tag-to-digest resolution is cached.
	TagTTL time.Duration
	// HTTPClient performs the upstream calls. It must not follow redirects
	// for blobs; New wraps it to make sure.
	HTTPClient *http.Client
	// Logger defaults to slog.Default().
	Logger *slog.Logger
	// Store keeps the image in the file storage. nil keeps only the memory caches, and
	// layers are then redirected to the upstream.
	Store Store
	// KeepVersions is how many image versions the Store keeps
	// (default DefaultKeepVersions).
	KeepVersions int
	// BlobHTTPClient downloads layers into the Store, following the
	// upstream's redirect (default: a client with a long timeout).
	BlobHTTPClient *http.Client
}

type cachedManifest struct {
	body        []byte
	contentType string
}

type cachedTag struct {
	digest    string
	expiresAt time.Time
}

// Registry serves the read-only registry API.
type Registry struct {
	upstream   string
	repository string
	version    func() string
	tagTTL     time.Duration
	client     *http.Client
	logger     *slog.Logger

	mu        sync.Mutex
	manifests map[string]cachedManifest
	tags      map[string]cachedTag
	token     string
	tokenExp  time.Time

	store        Store
	keepVersions int
	blobClient   *http.Client
	downloads    singleflight.Group
	indexMu      sync.Mutex
	index        *storeIndex
	// lastBackgroundCache is when the last background cache of a version
	// other than the current one started (guarded by mu).
	lastBackgroundCache time.Time
	// lastPull is when this process last served a manifest (unix nanos, 0
	// for never). With the index's LastPulledAt, it tells whether the image
	// is worth caching (see inUse).
	lastPull atomic.Int64
	// lowSpaceWarned holds what a low-disk-space refusal was logged for as
	// a warning already (see roomFor).
	lowSpaceWarned sync.Map
}

// New creates a Registry.
func New(cfg *Config) *Registry {
	upstream := strings.TrimRight(cfg.Upstream, "/")
	if upstream == "" {
		upstream = DefaultUpstream
	}

	repository := cfg.UpstreamRepository
	if repository == "" {
		repository = DefaultUpstreamRepository
	}

	tagTTL := cfg.TagTTL
	if tagTTL <= 0 {
		tagTTL = DefaultTagTTL
	}

	base := cfg.HTTPClient
	if base == nil {
		base = &http.Client{Timeout: upstreamTimeout}
	}

	client := *base
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	keepVersions := cfg.KeepVersions
	if keepVersions <= 0 {
		keepVersions = DefaultKeepVersions
	}

	blobClient := cfg.BlobHTTPClient
	if blobClient == nil {
		blobClient = &http.Client{Timeout: blobDownloadTimeout}
	}

	return &Registry{
		upstream:     upstream,
		repository:   repository,
		version:      cfg.Version,
		tagTTL:       tagTTL,
		client:       &client,
		logger:       logger.With("component", "agent_registry"),
		store:        cfg.Store,
		keepVersions: keepVersions,
		blobClient:   blobClient,
		manifests:    map[string]cachedManifest{},
		tags:         map[string]cachedTag{},
	}
}

// ServeHTTP implements http.Handler.
func (r *Registry) ServeHTTP(writer http.ResponseWriter, req *http.Request) {
	writer.Header().Set("Docker-Distribution-Api-Version", "registry/2.0")

	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		writeError(writer, http.StatusMethodNotAllowed, "UNSUPPORTED", "the registry is read-only")

		return
	}

	rest := strings.TrimPrefix(req.URL.Path, PathPrefix)
	if rest == "" || rest == "/" {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusOK)

		if req.Method == http.MethodGet {
			_, _ = writer.Write([]byte("{}"))
		}

		return
	}

	name, kind, ref, ok := splitPath(rest)
	if !ok {
		writeError(writer, http.StatusNotFound, "NAME_UNKNOWN", "repository name not known to registry")

		return
	}

	if name != RepositoryName {
		writeError(writer, http.StatusNotFound, "NAME_UNKNOWN", "repository name not known to registry")

		return
	}

	switch kind {
	case "manifests":
		r.serveManifest(writer, req, ref)
	case "blobs":
		r.serveBlob(writer, req, ref)
	default:
		writeError(writer, http.StatusNotFound, "NAME_UNKNOWN", "repository name not known to registry")
	}
}

// splitPath parses "/<name>/<kind>/<ref>" (name has no slash here: the one
// repository is a single segment).
func splitPath(rest string) (string, string, string, bool) {
	parts := strings.Split(strings.TrimPrefix(rest, "/"), "/")
	if len(parts) < 3 {
		return "", "", "", false
	}

	// A multi-segment repository name ("acme/other/manifests/x") is simply an
	// unknown repository.
	ref := parts[len(parts)-1]
	kind := parts[len(parts)-2]
	name := strings.Join(parts[:len(parts)-2], "/")

	return name, kind, ref, true
}

// serveManifest answers a manifest by `current`, a version tag or a digest.
func (r *Registry) serveManifest(writer http.ResponseWriter, req *http.Request, ref string) {
	if ref == CurrentTag {
		ref = r.currentVersion()
		if ref == "" {
			writeError(writer, http.StatusNotFound, "MANIFEST_UNKNOWN",
				"this server is an untagged build: there is no current image")

			return
		}
	}

	if !digestPattern.MatchString(ref) && !tagPattern.MatchString(ref) {
		writeError(writer, http.StatusNotFound, "MANIFEST_UNKNOWN", "manifest unknown")

		return
	}

	digest, manifest, err := r.manifest(req.Context(), ref)
	if err != nil {
		if errors.Is(err, errNotFound) {
			writeError(writer, http.StatusNotFound, "MANIFEST_UNKNOWN", "manifest unknown")

			return
		}

		if clientGone(req.Context()) {
			writer.WriteHeader(statusClientClosedRequest)

			return
		}

		r.logger.WarnContext(req.Context(), "upstream manifest fetch failed", "ref", ref, "error", err)
		writeError(writer, http.StatusBadGateway, "UNAVAILABLE", "upstream registry unavailable")

		return
	}

	firstPull := r.lastPull.Swap(time.Now().UnixNano()) == 0

	if r.store != nil {
		r.notePull(req.Context())
	}

	// A version asked by tag (an agent pinned to another release) may be
	// cached too, in the background. The current one is cached by Run once
	// the registry is in use, and right away on the first pull.
	if r.store != nil && !digestPattern.MatchString(ref) {
		if ref != r.currentVersion() {
			r.useVersion(req.Context(), ref, digest, manifest)
		} else if firstPull && !r.touchVersion(req.Context(), ref) {
			r.cacheVersionInBackground(req.Context(), ref, digest, manifest)
		}
	}

	header := writer.Header()
	header.Set("Content-Type", manifest.contentType)
	header.Set("Docker-Content-Digest", digest)
	header.Set("Content-Length", strconv.Itoa(len(manifest.body)))
	writer.WriteHeader(http.StatusOK)

	if req.Method == http.MethodGet {
		_, _ = writer.Write(manifest.body)
	}
}

// serveBlob answers a blob with a 307 to the upstream's signed URL.
func (r *Registry) serveBlob(writer http.ResponseWriter, req *http.Request, digest string) {
	if !digestPattern.MatchString(digest) {
		writeError(writer, http.StatusNotFound, "BLOB_UNKNOWN", "blob unknown to registry")

		return
	}

	if r.serveCachedBlob(writer, req, digest) {
		return
	}

	// The fallback below is for a client still waiting for the layer.
	if clientGone(req.Context()) {
		writer.WriteHeader(statusClientClosedRequest)

		return
	}

	location, err := r.blobLocation(req.Context(), digest)
	if err != nil {
		if errors.Is(err, errNotFound) {
			writeError(writer, http.StatusNotFound, "BLOB_UNKNOWN", "blob unknown to registry")

			return
		}

		if clientGone(req.Context()) {
			writer.WriteHeader(statusClientClosedRequest)

			return
		}

		r.logger.WarnContext(req.Context(), "upstream blob redirect failed", "digest", digest, "error", err)
		writeError(writer, http.StatusBadGateway, "UNAVAILABLE", "upstream registry unavailable")

		return
	}

	writer.Header().Set("Location", location)
	writer.WriteHeader(http.StatusTemporaryRedirect)
}

// clientGone reports whether the request was canceled: the client closed the
// connection, so there is nobody left to answer.
func clientGone(ctx context.Context) bool {
	return errors.Is(ctx.Err(), context.Canceled)
}

// warnFailure logs a failure at WARN, except one that is only the echo of a
// canceled context: a client that went away is not a server fault.
func (r *Registry) warnFailure(ctx context.Context, msg string, err error, args ...any) {
	if ctxerr.CallerCanceled(ctx, err) {
		return
	}

	r.logger.WarnContext(ctx, msg, append(args, "error", err)...)
}

// currentVersion is the server's version, or "" on an untagged build.
func (r *Registry) currentVersion() string {
	if r.version == nil {
		return ""
	}

	v := strings.TrimPrefix(r.version(), "v")
	if v == "" || v == "dev" {
		return ""
	}

	return v
}

// manifest resolves ref (tag or digest) through the caches, then upstream.
func (r *Registry) manifest(ctx context.Context, ref string) (string, cachedManifest, error) {
	isDigest := digestPattern.MatchString(ref)

	if digest, cached, ok := r.cachedManifest(ref, isDigest); ok {
		return digest, cached, nil
	}

	// A digest is immutable: one the store holds needs no upstream call.
	if isDigest {
		if stored, ok := r.storedManifest(ctx, ref); ok {
			return ref, stored, nil
		}
	}

	digest, fetched, err := r.fetchManifest(ctx, ref)
	if err != nil {
		// Our caller went away: that says nothing about the upstream.
		if clientGone(ctx) {
			return "", cachedManifest{}, err
		}

		// A release tag is immutable: once resolved, its last digest stays
		// right. When the upstream fails (but did not say "not found"), serve
		// it rather than a 502, so a kubelet re-pulling the agent image on a
		// pod restart keeps working through a ghcr.io outage.
		if staleDigest, stale, ok := r.staleTag(ctx, ref, isDigest); ok && !errors.Is(err, errNotFound) {
			r.logger.WarnContext(ctx, "upstream unavailable, serving the cached manifest",
				"ref", ref, "digest", staleDigest, "error", err)

			return staleDigest, stale, nil
		}

		return "", cachedManifest{}, err
	}

	if isDigest && digest != ref {
		return "", cachedManifest{}, fmt.Errorf("%w: asked %s, got %s", errUpstreamDigest, ref, digest)
	}

	if !r.cacheManifest(ref, isDigest, digest, fetched) {
		r.storeManifest(ctx, ref, digest, fetched)
	}

	return digest, fetched, nil
}

// cachedManifest looks ref up in memory: a digest, or a tag not yet expired.
func (r *Registry) cachedManifest(ref string, isDigest bool) (string, cachedManifest, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	digest := ref

	if !isDigest {
		tag, ok := r.tags[ref]
		if !ok || !time.Now().Before(tag.expiresAt) {
			return "", cachedManifest{}, false
		}

		digest = tag.digest
	}

	cached, ok := r.manifests[digest]

	return digest, cached, ok
}

// cacheManifest puts a fetched manifest in memory. It reports whether it was
// already known (same digest, and same tag mapping for a tag), in which case
// the store holds it already.
func (r *Registry) cacheManifest(ref string, isDigest bool, digest string, fetched cachedManifest) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	_, known := r.manifests[digest]
	if !isDigest && r.tags[ref].digest != digest {
		known = false
	}

	if len(r.manifests) >= maxCachedManifests {
		clear(r.manifests)
	}

	r.manifests[digest] = fetched

	if !isDigest {
		if len(r.tags) >= maxCachedTags {
			clear(r.tags)
		}

		r.tags[ref] = cachedTag{digest: digest, expiresAt: time.Now().Add(r.tagTTL)}
	}

	return known
}

// staleTag returns the last manifest a tag resolved to, even past its TTL:
// from memory, else from the store (a server restarted during an outage).
func (r *Registry) staleTag(ctx context.Context, ref string, isDigest bool) (string, cachedManifest, bool) {
	if isDigest {
		return "", cachedManifest{}, false
	}

	r.mu.Lock()
	tag, ok := r.tags[ref]
	cached, cachedOK := r.manifests[tag.digest]
	r.mu.Unlock()

	if ok && cachedOK {
		return tag.digest, cached, true
	}

	digest, ok := r.storedTag(ctx, ref)
	if !ok {
		return "", cachedManifest{}, false
	}

	stored, ok := r.storedManifest(ctx, digest)

	return digest, stored, ok
}

// Run keeps the manifests of the server's own version cached until ctx is
// done: the index behind `current` and the per-platform manifests it lists,
// fetched at boot and refreshed every tag TTL. An agent pulling `current`
// is then answered from memory, without a token or manifest request to the
// upstream on its path, and still answered if the upstream goes down later.
// It does nothing on an untagged build. Layers are not cached: they are only
// pulled when an agent installs or upgrades, from ghcr's CDN.
func (r *Registry) Run(ctx context.Context) {
	ticker := time.NewTicker(r.tagTTL)
	defer ticker.Stop()

	if r.store != nil {
		r.sweepOrphans(ctx)
	}

	for {
		r.warm(ctx)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// warm fetches the current version's index and per-platform manifests into
// the caches. Failures are left to the request path, which retries and
// serves what is cached.
func (r *Registry) warm(ctx context.Context) {
	version := r.currentVersion()
	if version == "" {
		return
	}

	// Refresh the tag even when it has not expired yet, so requests keep
	// hitting the cache. Expire it rather than delete it: if the upstream
	// fails now, the stale entry is still served.
	r.mu.Lock()
	if tag, ok := r.tags[version]; ok {
		tag.expiresAt = time.Time{}
		r.tags[version] = tag
	}
	r.mu.Unlock()

	digest, index, err := r.manifest(ctx, version)
	if err != nil {
		r.logger.DebugContext(ctx, "could not warm the current manifest", "ref", version, "error", err)

		return
	}

	r.cacheVersion(ctx, version, digest, index)
}

// fetchManifest reads one manifest from the upstream and checks its digest.
func (r *Registry) fetchManifest(ctx context.Context, ref string) (string, cachedManifest, error) {
	resp, err := r.upstreamGet(ctx, "/manifests/"+ref, manifestAccept)
	if err != nil {
		return "", cachedManifest{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return "", cachedManifest{}, errNotFound
	case resp.StatusCode != http.StatusOK:
		return "", cachedManifest{}, fmt.Errorf("%w: manifest %s: %d", errUpstreamStatus, ref, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes+1))
	if err != nil {
		return "", cachedManifest{}, fmt.Errorf("read upstream manifest: %w", err)
	}

	if len(body) > maxManifestBytes {
		return "", cachedManifest{}, errUpstreamTooLarge
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		return "", cachedManifest{}, errUpstreamNoType
	}

	sum := sha256.Sum256(body)
	computed := "sha256:" + hex.EncodeToString(sum[:])

	if announced := resp.Header.Get("Docker-Content-Digest"); announced != "" && announced != computed {
		return "", cachedManifest{}, fmt.Errorf("%w: announced %s, body is %s", errUpstreamDigest, announced, computed)
	}

	return computed, cachedManifest{body: body, contentType: contentType}, nil
}

// blobLocation asks the upstream for a blob and returns where it redirects.
func (r *Registry) blobLocation(ctx context.Context, digest string) (string, error) {
	resp, err := r.upstreamGet(ctx, "/blobs/"+digest, "")
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusNotFound:
		return "", errNotFound
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		return "", fmt.Errorf("%w: %d", errUpstreamRedirect, resp.StatusCode)
	}

	location, err := resp.Location()
	if err != nil {
		return "", fmt.Errorf("%w: %w", errUpstreamRedirect, err)
	}

	return location.String(), nil
}

// upstreamGet performs an authenticated GET on the upstream repository. A
// network failure (on the token or on the request itself) is retried once
// after upstreamRetryDelay: an intermittent TLS handshake timeout to the
// upstream would otherwise reach the client as a 502.
func (r *Registry) upstreamGet(ctx context.Context, suffix, accept string) (*http.Response, error) {
	resp, err := r.upstreamGetOnce(ctx, suffix, accept)
	if err == nil || !errors.Is(err, errUpstreamNetwork) {
		return resp, err
	}

	r.logger.DebugContext(ctx, "upstream unreachable, retrying once", "path", suffix, "error", err)

	timer := time.NewTimer(upstreamRetryDelay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return nil, err
	case <-timer.C:
	}

	return r.upstreamGetOnce(ctx, suffix, accept)
}

// upstreamGetOnce performs an authenticated GET on the upstream repository,
// refreshing the anonymous token once on a 401.
func (r *Registry) upstreamGetOnce(ctx context.Context, suffix, accept string) (*http.Response, error) {
	target := r.upstream + "/v2/" + r.repository + suffix

	for attempt := 0; ; attempt++ {
		token, err := r.pullToken(ctx, attempt > 0)
		if err != nil {
			return nil, err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, fmt.Errorf("build upstream request: %w", err)
		}

		req.Header.Set("Authorization", "Bearer "+token)

		if accept != "" {
			req.Header.Set("Accept", accept)
		}

		resp, err := r.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("%w: upstream request: %w", errUpstreamNetwork, err)
		}

		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()

			continue
		}

		return resp, nil
	}
}

// pullToken returns an anonymous pull token for the upstream repository.
func (r *Registry) pullToken(ctx context.Context, refresh bool) (string, error) {
	r.mu.Lock()
	if !refresh && r.token != "" && time.Now().Before(r.tokenExp) {
		token := r.token
		r.mu.Unlock()

		return token, nil
	}
	r.mu.Unlock()

	host := r.upstream
	if parsed, err := url.Parse(r.upstream); err == nil {
		host = parsed.Host
	}

	query := url.Values{
		"scope":   []string{"repository:" + r.repository + ":pull"},
		"service": []string{host},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.upstream+"/token?"+query.Encode(), nil)
	if err != nil {
		return "", fmt.Errorf("build token request: %w", err)
	}

	resp, err := r.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: upstream token: %w", errUpstreamNetwork, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: token: %d", errUpstreamStatus, resp.StatusCode)
	}

	var payload struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"` //nolint:tagliatelle // the registry token API's own field name
	}

	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&payload); err != nil {
		return "", fmt.Errorf("decode upstream token: %w", err)
	}

	token := payload.Token
	if token == "" {
		token = payload.AccessToken
	}

	if token == "" {
		return "", errUpstreamNoToken
	}

	r.mu.Lock()
	r.token = token
	r.tokenExp = time.Now().Add(tokenTTL)
	r.mu.Unlock()

	return token, nil
}

// registryError is one entry of the registry error shape.
type registryError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// registryErrors is the registry error body.
type registryErrors struct {
	Errors []registryError `json:"errors"`
}

// writeError writes the registry error shape.
func writeError(writer http.ResponseWriter, status int, code, message string) {
	body, err := json.Marshal(registryErrors{Errors: []registryError{{Code: code, Message: message}}})
	if err != nil {
		body = []byte(`{"errors":[]}`)
	}

	writer.Header().Set("Content-Type", "application/json")
	writer.Header().Set("Content-Length", strconv.Itoa(len(body)))
	writer.WriteHeader(status)
	_, _ = writer.Write(body)
}
