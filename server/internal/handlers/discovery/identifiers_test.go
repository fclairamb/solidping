package discovery_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/discovery"
)

// unknownUID is a well-formed uid that names nothing.
const unknownUID = "00000000-0000-4000-8000-000000000000"

func TestIdentifiers_SQLite(t *testing.T) {
	t.Parallel()

	runIdentifiers(t, newDiscoveryFixture(t))
}

// runIdentifiers checks what the discovery endpoints answer to a slug, an
// unknown identifier and a malformed one. Postgres refuses to compare a uuid
// column with anything but a uuid, so each of these was a 500 there.
func runIdentifiers(t *testing.T, base *discoveryFixture) {
	t.Helper()

	r := require.New(t)
	f := newListingFixtureOn(t, base)

	// The slug of a check of another org names nothing in this one.
	other := models.NewOrganization("acme-other", "Acme Other")
	r.NoError(f.dbSvc.CreateOrganization(t.Context(), other))
	r.NoError(f.dbSvc.CreateCheck(t.Context(), models.NewCheck(other.UID, "other-host", "docker")))

	for _, ident := range []string{f.source.UID, *f.source.Slug, "urn:uuid:" + f.source.UID} {
		rec := f.doAdminRequest(t, f.router, http.MethodGet, f.path("/discovery/checks?sourceCheckUid="+ident), nil)
		r.Equal(http.StatusOK, rec.Code, "%s: %s", ident, rec.Body.String())

		var rows listedResponse
		r.NoError(json.Unmarshal(rec.Body.Bytes(), &rows))
		r.Len(rows.Data, 3, ident)

		rec = f.doAdminRequest(t, f.router, http.MethodGet, f.path("/discovery/sources?checkUid="+ident), nil)
		r.Equal(http.StatusOK, rec.Code, "%s: %s", ident, rec.Body.String())

		var sources struct {
			Data []discovery.Source `json:"data"`
		}
		r.NoError(json.Unmarshal(rec.Body.Bytes(), &sources))
		r.Len(sources.Data, 1, ident)
		r.Equal(f.source.UID, sources.Data[0].Check.UID)
	}

	promote := func(uid string) discovery.PromoteRequest { return discovery.PromoteRequest{UIDs: []string{uid}} }

	for _, tc := range []struct {
		method, path string
		body         any
		status       int
		code         string
	}{
		{http.MethodGet, "/discovery/checks?sourceCheckUid=nope", nil, http.StatusNotFound, "CHECK_NOT_FOUND"},
		{http.MethodGet, "/discovery/checks?sourceCheckUid=other-host", nil, http.StatusNotFound, "CHECK_NOT_FOUND"},
		{http.MethodGet, "/discovery/checks?sourceCheckUid=" + unknownUID, nil, http.StatusNotFound, "CHECK_NOT_FOUND"},
		{http.MethodGet, "/discovery/sources?checkUid=nope", nil, http.StatusNotFound, "CHECK_NOT_FOUND"},
		{http.MethodGet, "/discovery/sources?checkUid=other-host", nil, http.StatusNotFound, "CHECK_NOT_FOUND"},
		{http.MethodGet, "/discovery/sources?checkUid=" + unknownUID, nil, http.StatusNotFound, "CHECK_NOT_FOUND"},
		{http.MethodGet, "/discovery/checks?jobUid=nope", nil, http.StatusBadRequest, "VALIDATION_ERROR"},
		{http.MethodGet, "/discovery/checks?jobUid=" + unknownUID, nil, http.StatusOK, ""},
		{http.MethodDelete, "/discovery/checks?group=g&jobUid=nope", nil, http.StatusBadRequest, "VALIDATION_ERROR"},
		{http.MethodDelete, "/discovery/checks/nope", nil, http.StatusNotFound, "NOT_FOUND"},
		{http.MethodDelete, "/discovery/checks/" + unknownUID, nil, http.StatusNotFound, "NOT_FOUND"},
		{http.MethodPost, "/discovery/checks/nope/restore", nil, http.StatusNotFound, "NOT_FOUND"},
		{http.MethodPost, "/discovery/checks/promote", promote("nope"), http.StatusNotFound, "NOT_FOUND"},
		{http.MethodPost, "/discovery/checks/promote", promote(unknownUID), http.StatusNotFound, "NOT_FOUND"},
	} {
		rec := f.doAdminRequest(t, f.router, tc.method, f.path(tc.path), tc.body)
		t.Logf("%s %s -> %d %s", tc.method, tc.path, rec.Code, rec.Body.String())
		r.Equal(tc.status, rec.Code, "%s %s: %s", tc.method, tc.path, rec.Body.String())

		if tc.code == "" {
			continue
		}

		var body struct {
			Code string `json:"code"`
		}
		r.NoError(json.Unmarshal(rec.Body.Bytes(), &body))
		r.Equal(tc.code, body.Code, "%s %s", tc.method, tc.path)
	}
}
