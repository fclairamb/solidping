package s3fs_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage/s3fs"
)

func TestS3FS_ParseURI(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	backend := s3fs.New("bucket", "prefix", nil)
	orgUID := uuid.New()
	fileID := uuid.New().String()
	uri := "s3://" + orgUID.String() + "/reports/" + fileID

	gotOrg, gotGroup, gotFile, err := backend.ParseURI(uri)
	r.NoError(err)
	r.Equal(orgUID, gotOrg)
	r.Equal(filestorage.GroupTypeReports, gotGroup)
	r.Equal(fileID, gotFile)

	_, _, _, err = backend.ParseURI("file://" + orgUID.String() + "/reports/" + fileID) //nolint:dogsled // 4 returns
	r.ErrorIs(err, filestorage.ErrInvalidURI)
}

func TestBuildClientOptions(t *testing.T) {
	t.Parallel()

	t.Run("aws default: no endpoint, no static creds", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		loadOpts, s3Opts := s3fs.BuildClientOptions(&filestorage.Config{S3Region: "us-east-1"})
		// Region is always present; no static-credential option appended.
		r.Len(loadOpts, 1)
		r.Empty(s3Opts)
	})

	t.Run("minio: endpoint set applies BaseEndpoint + UsePathStyle", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		_, s3Opts := s3fs.BuildClientOptions(&filestorage.Config{
			S3Endpoint:     "https://minio.local:9000",
			S3UsePathStyle: true,
		})
		r.Len(s3Opts, 1)

		var o s3.Options
		s3Opts[0](&o)
		r.NotNil(o.BaseEndpoint)
		r.Equal("https://minio.local:9000", *o.BaseEndpoint)
		r.True(o.UsePathStyle)
	})

	t.Run("endpoint without path-style leaves UsePathStyle false", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		_, s3Opts := s3fs.BuildClientOptions(&filestorage.Config{
			S3Endpoint: "https://r2.example.com",
		})
		r.Len(s3Opts, 1)

		var o s3.Options
		s3Opts[0](&o)
		r.Equal("https://r2.example.com", *o.BaseEndpoint)
		r.False(o.UsePathStyle)
	})

	t.Run("static creds: both keys present appends a load option", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		loadOpts, _ := s3fs.BuildClientOptions(&filestorage.Config{
			S3Region:    "us-east-1",
			S3AccessKey: "AKIA",
			S3SecretKey: "secret",
		})
		// Region option + static-credentials option.
		r.Len(loadOpts, 2)
	})

	t.Run("static creds: only one key present is ignored", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		loadOpts, _ := s3fs.BuildClientOptions(&filestorage.Config{
			S3Region:    "us-east-1",
			S3AccessKey: "AKIA",
		})
		// Only the region option — incomplete creds fall back to the AWS chain.
		r.Len(loadOpts, 1)
	})
}

// newStubBackend returns a backend whose store answers each PutObject with the
// next status of the list (the last one repeats), and the number of calls made.
func newStubBackend(t *testing.T, code string, statuses ...int) (*s3fs.Backend, *atomic.Int32) {
	t.Helper()

	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		idx := min(int(calls.Add(1)), len(statuses)) - 1
		status := statuses[idx]

		if status == http.StatusOK {
			w.WriteHeader(status)

			return
		}

		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>`+
			`<Error><Code>%s</Code><Message>refused</Message></Error>`, code)
	}))
	t.Cleanup(srv.Close)

	loadOpts, s3Opts := s3fs.BuildClientOptions(&filestorage.Config{
		S3Region: "us-east-1", S3AccessKey: "key", S3SecretKey: "secret",
		S3Endpoint: srv.URL, S3UsePathStyle: true,
	})

	awsCfg, err := awsconfig.LoadDefaultConfig(t.Context(), loadOpts...)
	require.NoError(t, err)

	return s3fs.New("bucket", "", s3.NewFromConfig(awsCfg, s3Opts...)), &calls
}

func TestS3FS_WriteFile_InvalidRequest(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, backend *s3fs.Backend) error {
		t.Helper()

		_, err := backend.WriteFile(t.Context(), uuid.New(), filestorage.GroupTypeReports, uuid.New().String(),
			strings.NewReader("data"), filestorage.FileMetadata{MimeType: "text/plain"})

		return err
	}

	t.Run("retried once, then succeeds", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		backend, calls := newStubBackend(t, "InvalidRequest", http.StatusBadRequest, http.StatusOK)

		r.NoError(write(t, backend))
		r.Equal(int32(2), calls.Load())
	})

	t.Run("not retried a second time", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		backend, calls := newStubBackend(t, "InvalidRequest", http.StatusBadRequest)

		r.ErrorContains(write(t, backend), "InvalidRequest")
		r.Equal(int32(2), calls.Load())
	})

	t.Run("other refusals are not retried", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		backend, calls := newStubBackend(t, "AccessDenied", http.StatusForbidden)

		r.ErrorContains(write(t, backend), "AccessDenied")
		r.Equal(int32(1), calls.Load())
	})
}

// TestS3FS_DeletePrefix checks the prefix delete lists under
// <prefix>/<orgUID>/<group>/ and sends the keys it found to DeleteObjects
// (spec 2026-11-25-01).
func TestS3FS_DeletePrefix(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	orgUID := uuid.New()
	base := "blobs/" + orgUID.String() + "/archives/"

	var (
		listPrefix atomic.Value
		deleteBody atomic.Value
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/xml")

		if req.Method == http.MethodGet {
			listPrefix.Store(req.URL.Query().Get("prefix"))
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>`+
				`<ListBucketResult><Name>bucket</Name><IsTruncated>false</IsTruncated>`+
				`<Contents><Key>%sc1/2026-11-25/10.vortex</Key></Contents>`+
				`<Contents><Key>%sc1/2026-11-25.vortex</Key></Contents>`+
				`</ListBucketResult>`, base, base)

			return
		}

		body, _ := io.ReadAll(req.Body)
		deleteBody.Store(string(body))
		_, _ = fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><DeleteResult></DeleteResult>`)
	}))
	t.Cleanup(srv.Close)

	loadOpts, s3Opts := s3fs.BuildClientOptions(&filestorage.Config{
		S3Region: "us-east-1", S3AccessKey: "key", S3SecretKey: "secret",
		S3Endpoint: srv.URL, S3UsePathStyle: true,
	})

	awsCfg, err := awsconfig.LoadDefaultConfig(t.Context(), loadOpts...)
	r.NoError(err)

	backend := s3fs.New("bucket", "blobs", s3.NewFromConfig(awsCfg, s3Opts...))

	count, err := backend.DeletePrefix(t.Context(), orgUID, filestorage.GroupTypeArchives, "")
	r.NoError(err)
	r.Equal(2, count)
	r.Equal(base, listPrefix.Load())
	r.Contains(deleteBody.Load(), base+"c1/2026-11-25/10.vortex")
	r.Contains(deleteBody.Load(), base+"c1/2026-11-25.vortex")

	_, err = backend.DeletePrefix(t.Context(), orgUID, filestorage.GroupTypeArchives, "../")
	r.ErrorIs(err, filestorage.ErrInvalidPrefix)
}

// newRecordingBackend returns a backend whose store refuses the first
// PutObject as an invalid request and accepts the next ones, recording every
// body it received.
func newRecordingBackend(t *testing.T) (*s3fs.Backend, func() [][]byte) {
	t.Helper()

	var (
		mu     sync.Mutex
		bodies [][]byte
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)

		mu.Lock()
		bodies = append(bodies, body)
		first := len(bodies) == 1
		mu.Unlock()

		if !first {
			w.WriteHeader(http.StatusOK)

			return
		}

		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?>`+
			`<Error><Code>InvalidRequest</Code><Message>refused</Message></Error>`)
	}))
	t.Cleanup(srv.Close)

	loadOpts, s3Opts := s3fs.BuildClientOptions(&filestorage.Config{
		S3Region: "us-east-1", S3AccessKey: "key", S3SecretKey: "secret",
		S3Endpoint: srv.URL, S3UsePathStyle: true,
	})

	awsCfg, err := awsconfig.LoadDefaultConfig(t.Context(), loadOpts...)
	require.NoError(t, err)

	return s3fs.New("bucket", "", s3.NewFromConfig(awsCfg, s3Opts...)), func() [][]byte {
		mu.Lock()
		defer mu.Unlock()

		return bodies
	}
}

// TestS3FS_WriteFile_Streams: a body that cannot seek is spooled to a
// temporary file (not memory) and sent whole on the retry too; a body that
// seeks is sent from where the caller left it.
func TestS3FS_WriteFile_Streams(t *testing.T) {
	t.Parallel()

	content := strings.Repeat("layer bytes ", 100_000) // ~1.2 MB

	cases := map[string]struct {
		reader func() io.Reader
		want   string
	}{
		"not seekable": {
			reader: func() io.Reader { return io.MultiReader(strings.NewReader(content)) },
			want:   content,
		},
		"seekable, part read": {
			reader: func() io.Reader {
				reader := strings.NewReader("skip" + content)
				_, _ = reader.Seek(4, io.SeekStart)

				return reader
			},
			want: content,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			backend, bodies := newRecordingBackend(t)

			_, err := backend.WriteFile(t.Context(), uuid.New(), filestorage.GroupTypeAgentImages, "blobs/abc",
				tc.reader(), filestorage.FileMetadata{})
			r.NoError(err)

			got := bodies()
			r.Len(got, 2, "refused once, then retried")

			for _, body := range got {
				r.Len(body, len(tc.want))
				r.Equal(tc.want, string(body))
			}
		})
	}
}
