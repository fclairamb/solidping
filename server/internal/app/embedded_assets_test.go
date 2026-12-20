package app

import (
	"embed"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
)

// assetFS is a small in-memory stand-in for an embedded build output.
func assetFS() fs.FS {
	return fstest.MapFS{
		"docsres/index.html":          {Data: []byte("<html><body>docs index</body></html>")},
		"docsres/assets/app.abc.js":   {Data: []byte("console.log('hi')")},
		"docsres/llms.txt":            {Data: []byte("plain text")},
		"docsres/binary.bin":          {Data: []byte{0x00, 0x01, 0x02, 0x03}},
		"docsres/nested/index.html":   {Data: []byte("<html>nested</html>")},
		"docsres/big.js":              {Data: []byte(strings.Repeat("x", 200_000))},
		"docsres/assets/style.a1.css": {Data: []byte("body{}")},
	}
}

func TestWriteEmbeddedFileSetsTypeAndLength(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	rec := httptest.NewRecorder()

	r.NoError(writeEmbeddedFile(rec, assetFS(), "docsres/index.html", "text/html"))

	res := rec.Result()
	defer func() { _ = res.Body.Close() }()

	r.Equal(http.StatusOK, res.StatusCode)
	r.Equal("text/html", res.Header.Get("Content-Type"))
	r.Equal(strconv.Itoa(len("<html><body>docs index</body></html>")), res.Header.Get("Content-Length"))
	r.Equal("<html><body>docs index</body></html>", rec.Body.String())
}

// TestWriteEmbeddedFileSniffs pins that an unknown extension still gets a
// sniffed content type — identical to what DetectContentType produced on the
// full buffer before, since the sniffer never looks past 512 bytes anyway.
func TestWriteEmbeddedFileSniffs(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	rec := httptest.NewRecorder()

	r.NoError(writeEmbeddedFile(rec, assetFS(), "docsres/binary.bin", ""))

	r.Equal(http.DetectContentType([]byte{0x00, 0x01, 0x02, 0x03}), rec.Header().Get("Content-Type"))
	r.Equal([]byte{0x00, 0x01, 0x02, 0x03}, rec.Body.Bytes())
}

// TestWriteEmbeddedFileLargeBodyIntact is the correctness guard for streaming:
// a file larger than both the 512-byte sniff window and io.Copy's 32 KB buffer
// must arrive whole and unduplicated. An off-by-one in the sniff hand-off would
// show up here as a corrupted or repeated prefix.
func TestWriteEmbeddedFileLargeBodyIntact(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	rec := httptest.NewRecorder()

	// Sniffed (empty content type) so the head/tail hand-off is exercised.
	r.NoError(writeEmbeddedFile(rec, assetFS(), "docsres/big.js", ""))

	r.Len(rec.Body.Bytes(), 200_000)
	r.Equal(strings.Repeat("x", 200_000), rec.Body.String())
	r.Equal("200000", rec.Header().Get("Content-Length"))
}

func TestWriteEmbeddedFileMissingAndDirectory(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	rec := httptest.NewRecorder()
	r.Error(writeEmbeddedFile(rec, assetFS(), "docsres/nope.html", "text/html"))
	// A miss must not have written a status line, so the caller can still fall
	// through to the next candidate or its own 404.
	r.Empty(rec.Body.String())

	rec = httptest.NewRecorder()
	r.ErrorIs(writeEmbeddedFile(rec, assetFS(), "docsres/assets", ""), errEmbeddedIsDirectory)
}

// brokenPipeWriter accepts the status line, then fails every body write, as a
// connection whose client went away mid-response does.
type brokenPipeWriter struct {
	*httptest.ResponseRecorder
}

func (w brokenPipeWriter) Write([]byte) (int, error) {
	return 0, syscall.EPIPE
}

// TestWriteEmbeddedFileClientAbort pins that a body write failure is reported
// as a write-after-header error, and that the shared error path neither writes
// a 404 over the 200 already sent nor treats it as an open failure.
func TestWriteEmbeddedFileClientAbort(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	rec := httptest.NewRecorder()

	err := writeEmbeddedFile(brokenPipeWriter{rec}, assetFS(), "docsres/big.js", "")
	r.ErrorIs(err, errEmbeddedWriteAfterHeader)
	r.ErrorIs(err, syscall.EPIPE)

	handleEmbeddedServeError(t.Context(), rec, "dash0", err)
	r.Equal(http.StatusOK, rec.Code)
	r.Empty(rec.Body.String())

	// An open failure keeps its 404.
	missing := httptest.NewRecorder()
	err = writeEmbeddedFile(missing, assetFS(), "docsres/nope.js", "")
	r.Error(err)
	r.NotErrorIs(err, errEmbeddedWriteAfterHeader)

	handleEmbeddedServeError(t.Context(), missing, "dash0", err)
	r.Equal(http.StatusNotFound, missing.Code)
}

func TestStaticContentType(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	cases := map[string]string{
		"a/b/app.css":  contentTypeCSS,
		"a/b/app.js":   contentTypeJS,
		"a/logo.svg":   contentTypeSVG,
		"index.html":   contentTypeHTML,
		"icon.png":     contentTypePNG,
		"favicon.ico":  contentTypeICO,
		"noextension":  "",
		"data.unknown": "",
	}
	for path, want := range cases {
		r.Equal(want, staticContentType(path), path)
	}
}

// discardWriter is an http.ResponseWriter that throws the body away, so a
// benchmark measures the serving path's allocations and not the recorder's
// buffer growth.
type discardWriter struct{ header http.Header }

func (w *discardWriter) Header() http.Header {
	if w.header == nil {
		w.header = http.Header{}
	}

	return w.header
}
func (w *discardWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *discardWriter) WriteHeader(int)             {}

// largestEmbeddedDoc finds the biggest file in the embedded dashboard, which is what
// makes the two strategies differ: the cost of ReadFile is the file's size.
func largestEmbeddedDoc(tb testing.TB) (string, int64) {
	tb.Helper()

	var (
		biggest string
		size    int64
	)

	err := fs.WalkDir(dash0Files, "dash0res", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err //nolint:wrapcheck // walk callback
		}

		info, statErr := entry.Info()
		if statErr != nil {
			return statErr //nolint:wrapcheck // walk callback
		}

		if info.Size() > size {
			biggest, size = path, info.Size()
		}

		return nil
	})
	if err != nil {
		tb.Fatalf("walk embedded dashboard: %v", err)
	}

	if biggest == "" {
		tb.Skip("no embedded dashboard in this build")
	}

	return biggest, size
}

// BenchmarkServeEmbeddedStreamed and BenchmarkServeEmbeddedReadFile are the
// measurement behind the switch to streaming. The bench harness in
// cmd/membench measures resident memory, which cannot see this: the allocation
// is short-lived, and whether it shows up in RSS depends on whether a GC
// happened to run. Allocated bytes per request is the honest metric, and it is
// the one that scales with file size.
//
// Run: `go test ./internal/app -run=XXX -bench='ServeEmbedded' -benchmem`.
func BenchmarkServeEmbeddedStreamed(b *testing.B) {
	name, size := largestEmbeddedDoc(b)
	b.ReportMetric(float64(size), "filebytes")
	b.ResetTimer()

	for range b.N {
		writer := &discardWriter{}
		if err := writeEmbeddedFile(writer, dash0Files, name, "text/html"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkServeEmbeddedReadFile(b *testing.B) {
	name, size := largestEmbeddedDoc(b)
	b.ReportMetric(float64(size), "filebytes")
	b.ResetTimer()

	for range b.N {
		writer := &discardWriter{}

		// The pattern this change replaced: embed.FS.ReadFile is []byte(string),
		// a fresh heap allocation the size of the file, per request.
		data, err := dash0Files.ReadFile(name)
		if err != nil {
			b.Fatal(err)
		}

		writer.Header().Set("Content-Type", "text/html")
		writer.Header().Set("Content-Length", strconv.Itoa(len(data)))
		writer.WriteHeader(http.StatusOK)

		if _, err := writer.Write(data); err != nil {
			b.Fatal(err)
		}
	}
}

// TestEmbeddedFileExistsRejectsDirectories is the regression guard for a real
// bug this change introduced and a smoke test caught: fs.Stat succeeds on a
// directory, so treating "path exists" as "file to serve" made the bare
// /d/ and /s/ requests 404 instead of falling back to the SPA shell.
// Request paths land on directories routinely ("/" maps to "dash0res"), so
// this is the common case, not an edge one.
func TestEmbeddedFileExistsRejectsDirectories(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	fsys := assetFS()

	r.True(embeddedFileExists(fsys, "docsres/index.html"))
	r.False(embeddedFileExists(fsys, "docsres"), "a directory is not a file to serve")
	r.False(embeddedFileExists(fsys, "docsres/assets"), "a nested directory is not a file to serve")
	r.False(embeddedFileExists(fsys, "docsres/missing.html"))
}

// TestSPARootsServeTheShell pins the fallback end to end for both embedded
// SPAs: a bare app root and a client-side route must both return the index
// shell with the short cache, not a 404.
func TestSPARootsServeTheShell(t *testing.T) {
	t.Parallel()

	srv := &Server{}

	// The two shells differ in ONE way, deliberately: status0 is a public
	// status-page surface and takes its directive from statuspagecache, which
	// carries stale-while-revalidate (spec 2026-09-22-09). dash0 is the
	// authenticated dashboard and carries none. Both still refuse the hashed
	// assets' year-long entry, which is what this test is really about.
	const dashShellCache = "public, max-age=60"
	const statusShellCache = "public, max-age=60, stale-while-revalidate=30"

	tests := []struct {
		name      string
		path      string
		shell     string
		wantCache string
		files     embed.FS
		handler   func(http.ResponseWriter, *http.Request) error
	}{
		{"dash0 root", "/d/", "dash0res/index.html", dashShellCache, dash0Files, srv.serveDash0Static},
		{
			"dash0 client route", "/d/orgs/acme/checks", "dash0res/index.html",
			dashShellCache, dash0Files, srv.serveDash0Static,
		},
		{"status0 root", "/s/", "status0res/index.html", statusShellCache, status0Files, srv.serveStatus0Static},
		{
			"status0 client route", "/s/acme/status", "status0res/index.html",
			statusShellCache, status0Files, srv.serveStatus0Static,
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testCase.path, nil)
			rec := httptest.NewRecorder()

			r.NoError(testCase.handler(rec, req))
			r.Equal(http.StatusOK, rec.Code, "the SPA shell must be served, not a 404")
			r.Contains(rec.Header().Get("Content-Type"), "text/html")
			r.Equal(testCase.wantCache, rec.Header().Get("Cache-Control"),
				"the shell must not inherit the hashed assets' year-long cache")

			// Compare against whatever the embedded FS actually holds rather
			// than looking for a doctype. CI's backend job never builds the
			// frontends - it writes a one-line placeholder into each embed dir
			// - so asserting on real Vite output would pin the test to a
			// developer's working tree. Byte-equality with the embedded shell
			// pins the regression more tightly anyway: the bug served a 404,
			// not a different body.
			shell, err := testCase.files.ReadFile(testCase.shell)
			r.NoError(err, "the embedded shell must exist for this test to mean anything")
			r.Equal(string(shell), rec.Body.String(), "the handler must serve the shell verbatim")
		})
	}
}
