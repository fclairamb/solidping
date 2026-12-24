package statuspages

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
)

// TestUpdateStatusPageHandler_Language drives the raw request body: the three
// states of `language` (value, null or "", omitted) only exist there.
func TestUpdateStatusPageHandler_Language(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		body string
		want string // "" means unset
	}{
		{name: "null clears", body: `{"language": null}`},
		{name: "empty string clears", body: `{"language": ""}`},
		{name: "a value replaces", body: `{"language": "pt-BR"}`, want: "pt-BR"},
		{name: "omitted leaves it", body: `{"name": "x"}`, want: "fr"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			ctx, svc, org := setupStatusPagesTest(t)
			router := newCoverRouter(NewHandler(svc, &config.Config{}))

			french := "fr"
			created, err := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{
				Name: "Public", Slug: testPublicSlug, Language: &french,
			})
			r.NoError(err)

			req := httptest.NewRequestWithContext(ctx, http.MethodPatch,
				"/orgs/"+org.Slug+"/status-pages/"+created.UID, strings.NewReader(testCase.body))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			r.Equal(http.StatusOK, rec.Code, rec.Body.String())

			var response map[string]any
			r.NoError(json.Unmarshal(rec.Body.Bytes(), &response))

			stored, err := svc.db.GetStatusPage(ctx, org.UID, created.UID)
			r.NoError(err)

			if testCase.want == "" {
				r.NotContains(response, "language")
				r.Nil(stored.Language)

				return
			}

			r.Equal(testCase.want, response["language"])
			r.NotNil(stored.Language)
			r.Equal(testCase.want, *stored.Language)
		})
	}
}

// TestCreateStatusPage_EmptyLanguage: "" on create is "no language".
func TestCreateStatusPage_EmptyLanguage(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ctx, svc, org := setupStatusPagesTest(t)

	empty := ""
	created, err := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{
		Name: "Public", Slug: testPublicSlug, Language: &empty,
	})
	r.NoError(err)
	r.Nil(created.Language)

	stored, err := svc.db.GetStatusPage(ctx, org.UID, created.UID)
	r.NoError(err)
	r.Nil(stored.Language)
}
