package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func glanceRowsFromMe(t *testing.T, f *coverFixture) float64 {
	t.Helper()

	rec := f.do(t, coverCall{fn: f.h.Me, claims: f.admin})
	require.Equal(t, http.StatusOK, rec.Code)

	var payload struct {
		User struct {
			Preferences map[string]any `json:"preferences"`
		} `json:"user"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload))

	value, ok := payload.User.Preferences["glanceRows"]
	if !ok {
		return 0
	}

	number, isNumber := value.(float64)
	require.True(t, isNumber)

	return number
}

func TestUpdateMeGlanceRows(t *testing.T) {
	t.Parallel()
	f := newCoverFixture(t)

	patch := func(body string) *httptest.ResponseRecorder {
		return f.do(t, coverCall{fn: f.h.UpdateMe, claims: f.admin, body: body})
	}

	rec := patch(`{"preferences":{"glanceRows":25}}`)
	require.Equal(t, http.StatusOK, rec.Code)
	require.InDelta(t, 25, glanceRowsFromMe(t, f), 0)

	for _, bad := range []string{"7", "1000"} {
		rec = patch(`{"preferences":{"glanceRows":` + bad + `}}`)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Equal(t, "VALIDATION_ERROR", decodeErrorCode(t, rec))
		require.InDelta(t, 25, glanceRowsFromMe(t, f), 0)
	}

	rec = patch(`{"preferences":{"glanceRows":0}}`)
	require.Equal(t, http.StatusOK, rec.Code)
	require.InDelta(t, 0, glanceRowsFromMe(t, f), 0)
}
