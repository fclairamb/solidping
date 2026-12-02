package statuspageassets_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspageassets"
)

// uploadVia posts a multipart upload of size bytes through the real handler.
func uploadVia(t *testing.T, setup *assetSetup, path, field string, size int) *httptest.ResponseRecorder {
	t.Helper()

	handler := statuspageassets.NewHandler(setup.svc, &config.Config{})

	router := chi.NewRouter()
	router.Post("/orgs/{org}/status-pages/{statusPageUid}/logo", func(w http.ResponseWriter, r *http.Request) {
		_ = handler.UploadLogo(w, r)
	})
	router.Post("/orgs/{org}/status-pages/{statusPageUid}/favicon", func(w http.ResponseWriter, r *http.Request) {
		_ = handler.UploadFavicon(w, r)
	})

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)

	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", `form-data; name="`+field+`"; filename="brand.png"`)
	header.Set("Content-Type", "image/png")

	part, err := writer.CreatePart(header)
	require.NoError(t, err)
	_, err = part.Write(bytes.Repeat([]byte("A"), size))
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

// TestUploadAcceptsAFileExactlyAtTheCap pins the multipart headroom: the body
// bound counts the framing, so a file of exactly the cap used to be refused.
func TestUploadAcceptsAFileExactlyAtTheCap(t *testing.T) {
	t.Parallel()

	setup := newAssetSetup(t)
	base := "/orgs/" + setup.org.Slug + "/status-pages/" + setup.page.UID

	logoMax, faviconMax := int(statuspageassets.MaxLogoSize), int(statuspageassets.MaxFaviconSize)
	tooLarge := http.StatusRequestEntityTooLarge

	cases := []struct {
		name   string
		path   string
		field  string
		size   int
		status int
	}{
		{"logo at cap", base + "/logo", "logo", logoMax, http.StatusOK},
		{"logo over cap", base + "/logo", "logo", logoMax + 1, tooLarge},
		{"favicon at cap", base + "/favicon", "favicon", faviconMax, http.StatusOK},
		{"favicon over cap", base + "/favicon", "favicon", faviconMax + 1, tooLarge},
		{"far over cap", base + "/logo", "logo", logoMax + 200<<10, tooLarge},
	}

	for _, tc := range cases {
		t.Run(strings.ReplaceAll(tc.name, " ", "_"), func(t *testing.T) {
			t.Parallel()

			rec := uploadVia(t, setup, tc.path, tc.field, tc.size)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
		})
	}
}
