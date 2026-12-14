package checks_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

// sendCheckJSON marshals body and sends it with method to path on router.
func sendCheckJSON(
	t *testing.T, router *httpx.Router, method, path string, body map[string]any,
) *httptest.ResponseRecorder {
	t.Helper()

	payload, err := json.Marshal(body)
	require.NoError(t, err)

	req := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewBuffer(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

// requireDurationFieldError pins the response a malformed duration must get:
// a 400 VALIDATION_ERROR naming the offending field, never a 500.
func requireDurationFieldError(t *testing.T, rec *httptest.ResponseRecorder, field, code string) {
	t.Helper()
	r := require.New(t)

	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())

	var body base.ValidationError
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &body))
	r.Equal(string(base.ErrorCodeValidationError), body.Code)
	r.Equal("Invalid "+field, body.Title)
	r.Len(body.Fields, 1, rec.Body.String())
	r.Equal(field, body.Fields[0].Name)
	r.Equal(code, body.Fields[0].Code)
}

// TestMalformedDurationsAreValidationErrors is the regression test for issue
// #1440: a malformed period ("1.00:00:00") or regionSpread used to reach the
// handlers as a bare timeutils parse error and come back as a 500
// INTERNAL_ERROR. Create, PATCH and PUT must all answer a 400 on the field
// (PUT carries no regionSpread, so only its period is covered).
func TestMalformedDurationsAreValidationErrors(t *testing.T) {
	t.Parallel()

	const malformed = "1.00:00:00"

	httpConfig := map[string]any{"url": "https://example.com"}

	t.Run("create with a malformed period", func(t *testing.T) {
		t.Parallel()
		router, orgSlug := newCheckHandlerRouter(t)

		rec := postCheck(t, router, orgSlug, map[string]any{
			"type": "http", "period": malformed, "config": httpConfig,
		})
		requireDurationFieldError(t, rec, "period", checks.CodeInvalidPeriod)
	})

	t.Run("create with a malformed regionSpread", func(t *testing.T) {
		t.Parallel()
		router, orgSlug := newCheckHandlerRouter(t)

		rec := postCheck(t, router, orgSlug, map[string]any{
			"type": "http", "period": "00:05:00", "regionSpread": malformed, "config": httpConfig,
		})
		requireDurationFieldError(t, rec, "regionSpread", checks.CodeInvalidRegionSpread)
	})

	t.Run("patch with a malformed period or regionSpread", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		router, orgSlug := newCheckHandlerRouter(t)

		rec := postCheck(t, router, orgSlug, map[string]any{
			"type": "http", "slug": "period-patch", "period": "00:05:00", "config": httpConfig,
		})
		r.Equal(http.StatusCreated, rec.Code, rec.Body.String())

		var created map[string]any
		r.NoError(json.Unmarshal(rec.Body.Bytes(), &created))
		uid, _ := created["uid"].(string)
		r.NotEmpty(uid)

		path := "/api/v1/orgs/" + orgSlug + "/checks/" + uid
		requireDurationFieldError(t,
			sendCheckJSON(t, router, http.MethodPatch, path, map[string]any{"period": malformed}),
			"period", checks.CodeInvalidPeriod)
		requireDurationFieldError(t,
			sendCheckJSON(t, router, http.MethodPatch, path, map[string]any{"regionSpread": malformed}),
			"regionSpread", checks.CodeInvalidRegionSpread)
	})

	t.Run("put with a malformed period", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		router, orgSlug := newCheckHandlerRouter(t)

		path := "/api/v1/orgs/" + orgSlug + "/checks/period-put"

		// Insert path (the check does not exist yet).
		requireDurationFieldError(t,
			sendCheckJSON(t, router, http.MethodPut, path, map[string]any{
				"type": "http", "period": malformed, "config": httpConfig,
			}),
			"period", checks.CodeInvalidPeriod)

		// Update path (the check exists).
		rec := sendCheckJSON(t, router, http.MethodPut, path, map[string]any{
			"type": "http", "period": "00:05:00", "config": httpConfig,
		})
		r.Less(rec.Code, 300, rec.Body.String())

		requireDurationFieldError(t,
			sendCheckJSON(t, router, http.MethodPut, path, map[string]any{
				"type": "http", "period": malformed, "config": httpConfig,
			}),
			"period", checks.CodeInvalidPeriod)
	})
}
