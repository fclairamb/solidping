package checks_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

// TestMalformedDurationFieldIsAValidationError pins issue #1440: a period or
// regionSpread that is not a duration at all ("1.00:00:00", a .NET TimeSpan)
// is a 400 VALIDATION_ERROR naming the field on create, update and upsert,
// never a 500 INTERNAL_ERROR.
func TestMalformedDurationFieldIsAValidationError(t *testing.T) {
	t.Parallel()

	httpConfig := map[string]any{"url": "https://example.com"}

	tests := []struct {
		name      string
		method    string // POST (create), PATCH (update) or PUT (upsert)
		slug      string // PUT only: the slug upserted
		body      map[string]any
		wantField string
	}{
		{
			name:      "create with a malformed period",
			method:    http.MethodPost,
			body:      map[string]any{"type": "http", "period": "1.00:00:00", "config": httpConfig},
			wantField: "period",
		},
		{
			name:      "create with a malformed regionSpread",
			method:    http.MethodPost,
			body:      map[string]any{"type": "http", "regionSpread": "soon", "config": httpConfig},
			wantField: "regionSpread",
		},
		{
			name:      "update with a malformed period",
			method:    http.MethodPatch,
			body:      map[string]any{"period": "1.00:00:00"},
			wantField: "period",
		},
		{
			name:      "update with a malformed regionSpread",
			method:    http.MethodPatch,
			body:      map[string]any{"regionSpread": "soon"},
			wantField: "regionSpread",
		},
		{
			name:      "upsert of a new check with a malformed period",
			method:    http.MethodPut,
			slug:      "fresh-check",
			body:      map[string]any{"type": "http", "period": "1.00:00:00", "config": httpConfig},
			wantField: "period",
		},
		{
			name:      "upsert of an existing check with a malformed period",
			method:    http.MethodPut,
			slug:      "existing",
			body:      map[string]any{"type": "http", "period": "every day", "config": httpConfig},
			wantField: "period",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			router, orgSlug := newCheckHandlerRouter(t)

			// Positive control: the same check with a well-formed period is
			// created, so the rejection below is the duration and nothing else.
			created := postCheck(t, router, orgSlug, map[string]any{
				"type": "http", "slug": "existing", "period": "00:05:00", "config": httpConfig,
			})
			r.Equal(http.StatusCreated, created.Code, created.Body.String())

			var check map[string]any
			r.NoError(json.Unmarshal(created.Body.Bytes(), &check))
			uid, _ := check["uid"].(string)
			r.NotEmpty(uid)

			path := "/api/v1/orgs/" + orgSlug + "/checks"
			switch tt.method {
			case http.MethodPatch:
				path += "/" + uid
			case http.MethodPut:
				path += "/" + tt.slug
			}

			payload, err := json.Marshal(tt.body)
			r.NoError(err)
			req := httptest.NewRequestWithContext(t.Context(), tt.method, path, bytes.NewBuffer(payload))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())

			var errBody base.ValidationError
			r.NoError(json.Unmarshal(rec.Body.Bytes(), &errBody))
			r.Equal(string(base.ErrorCodeValidationError), errBody.Code)
			r.Equal("Invalid "+tt.wantField, errBody.Title)
			r.Len(errBody.Fields, 1)
			r.Equal(tt.wantField, errBody.Fields[0].Name)
			r.Contains(errBody.Fields[0].Message, `expected a duration such as "5m"`)
		})
	}
}
