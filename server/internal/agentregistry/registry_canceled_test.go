package agentregistry_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agentregistry"
)

// clientClosedRequest is the status recorded for a client that went away.
const clientClosedRequest = 499

var errStoreRead = errors.New("storage unavailable")

// contextStore is a memStore that honors the context, as the file storage does.
// onRead, when set, runs before each read and can fail it.
type contextStore struct {
	*memStore

	onRead func(key string) error
}

func (s *contextStore) Read(ctx context.Context, key string) (io.ReadCloser, error) {
	if s.onRead != nil {
		if err := s.onRead(key); err != nil {
			return nil, err
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return s.memStore.Read(ctx, key)
}

// newCanceledFixture returns a registry whose store holds the image of 1.2.3,
// and the buffer it logs warnings to.
func newCanceledFixture(t *testing.T) (*agentregistry.Registry, *imageUpstream, *contextStore, *bytes.Buffer) {
	t.Helper()

	up := newImageUpstream(t, "1.2.3")
	store := &contextStore{memStore: newMemStore()}
	logs := &bytes.Buffer{}

	reg := agentregistry.New(&agentregistry.Config{
		Upstream:           up.server.URL,
		UpstreamRepository: "acme/solidping",
		Version:            func() string { return "1.2.3" },
		TagTTL:             time.Hour,
		Store:              store,
		Logger:             slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})),
	})
	warmOnce(t, reg)
	require.True(t, store.hasBlob(up.image("1.2.3").layerDigest))

	return reg, up, store, logs
}

func getWith(ctx context.Context, handler http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil))

	return rec
}

// A client that goes away while its layer is read from the store is not a
// storage fault, and the upstream is not asked for a layer nobody waits for.
func TestCanceledLayerRequest(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		// cancelAt is the store read, counted from 1, that the client leaves at.
		cancelAt int
	}{
		{"before the layer is looked up", 1},
		{"before the layer is checked again", 2},
		{"before the layer is opened", 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			reg, up, store, logs := newCanceledFixture(t)
			upstreamCalls := up.blobCalls.Load()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			reads := 0
			store.onRead = func(string) error {
				reads++
				if reads == tt.cancelAt {
					cancel()
				}

				return nil
			}

			rec := getWith(ctx, reg, "/v2/solidping/blobs/"+up.image("1.2.3").layerDigest)
			r.Equal(clientClosedRequest, rec.Code)
			r.GreaterOrEqual(reads, tt.cancelAt)
			r.Equal(upstreamCalls, up.blobCalls.Load(), "no upstream call for a client that is gone")
			r.Empty(logs.String())
		})
	}
}

// A storage failure on a live request still warns and falls back.
func TestStorageFailureStillFallsBack(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	reg, up, store, logs := newCanceledFixture(t)

	reads := 0
	store.onRead = func(string) error {
		reads++
		if reads == 3 {
			return errStoreRead
		}

		return nil
	}

	rec := getWith(t.Context(), reg, "/v2/solidping/blobs/"+up.image("1.2.3").layerDigest)
	r.Equal(http.StatusTemporaryRedirect, rec.Code)
	r.Contains(logs.String(), "could not serve a cached agent image layer")
}

// The upstream paths: a manifest or a layer that is not cached.
func TestCanceledUpstreamRequest(t *testing.T) {
	t.Parallel()

	for _, path := range []string{
		"/v2/solidping/manifests/1.2.2",
		"/v2/solidping/blobs/" + digestOf([]byte("not cached")),
	} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			reg, _, _, logs := newCanceledFixture(t)

			ctx, cancel := context.WithCancel(t.Context())
			cancel()

			r.Equal(clientClosedRequest, getWith(ctx, reg, path).Code)
			r.Empty(logs.String())
		})
	}
}
