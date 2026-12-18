package checks_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

type attentionListPage struct {
	Slugs  []string
	Cursor string
	Total  int64
}

// newAttentionSortFixture serves GET /checks over an org seeded with the
// sort=attention fixture of spec 2026-12-18-10 and returns a lister and the
// group UID that holds the down and the "b" checks.
func newAttentionSortFixture(t *testing.T) (func(query url.Values) (int, attentionListPage, string), string) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("sort-att-h", "Sort Attention Handler Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	group := models.NewCheckGroup(org.UID, "Edge", "edge")
	r.NoError(dbSvc.CreateCheckGroup(ctx, group))

	t1 := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	mkCheck := func(slug, name string, status models.CheckStatus, enabled bool, changedAt *time.Time, grouped bool) {
		c := models.NewCheck(org.UID, slug, "http")
		c.Name = &name
		c.Config = models.JSONMap{"url": "https://acme.example.com/" + slug}
		c.Status = status
		c.Enabled = enabled
		c.StatusChangedAt = changedAt
		c.CreatedAt = created
		created = created.Add(time.Minute)
		if grouped {
			c.CheckGroupUID = &group.UID
		}
		r.NoError(dbSvc.CreateCheck(ctx, c))
	}

	mkCheck("att-down", "Zulu down", models.CheckStatusDown, true, &t1, true)
	mkCheck("att-warning", "Yankee warning", models.CheckStatusWarning, true, &t2, false)
	mkCheck("att-up-b", "b", models.CheckStatusUp, true, &t2, true)
	mkCheck("att-up-a", "A", models.CheckStatusUp, true, &t1, false)
	mkCheck("att-created", "c", models.CheckStatusCreated, true, nil, false)
	mkCheck("att-disabled-down", "E was down", models.CheckStatusDown, false, &t2, true)
	mkCheck("att-disabled-up", "D was up", models.CheckStatusUp, false, &t1, false)

	entSvc := entcore.NewService(dbSvc, entcore.DefaultsFor(config.DeploymentModeSelfHosted), 0)
	svc := checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), disabledCreds(t), entSvc)
	handler := checks.NewHandler(svc, &config.Config{})

	router := httpx.New()
	router.NewGroup("/api/v1/orgs/:org/checks").GET("", handler.ListChecks)

	list := func(query url.Values) (int, attentionListPage, string) {
		req := httptest.NewRequestWithContext(
			ctx, http.MethodGet, "/api/v1/orgs/"+org.Slug+"/checks?"+query.Encode(), http.NoBody)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			var errBody map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
			code, _ := errBody["code"].(string)

			return rec.Code, attentionListPage{}, code
		}

		var body struct {
			Data []struct {
				Slug string `json:"slug"`
			} `json:"data"`
			Pagination struct {
				Total  int64  `json:"total"`
				Cursor string `json:"cursor"`
			} `json:"pagination"`
		}
		r.NoError(json.Unmarshal(rec.Body.Bytes(), &body))

		page := attentionListPage{Cursor: body.Pagination.Cursor, Total: body.Pagination.Total}
		for _, c := range body.Data {
			page.Slugs = append(page.Slugs, c.Slug)
		}

		return rec.Code, page, ""
	}

	return list, group.UID
}

// TestListChecksSortAttentionParam covers sort=attention through the handler:
// the order, a limit=2 walk that sees every check once, the filters combined
// with the sort, and the 400s (cursor of another sort, malformed cursor,
// unknown sort).
func TestListChecksSortAttentionParam(t *testing.T) {
	t.Parallel()

	list, groupUID := newAttentionSortFixture(t)

	want := []string{
		"att-warning", "att-down",
		"att-up-a", "att-up-b", "att-created",
		"att-disabled-up", "att-disabled-down",
	}

	t.Run("order", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		code, page, _ := list(url.Values{"sort": {"attention"}, "limit": {"100"}})
		r.Equal(http.StatusOK, code)
		r.Equal(want, page.Slugs)
		r.Empty(page.Cursor, "a complete page has no next cursor")
	})

	t.Run("walk with limit=2", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		var seen []string
		cursor := ""
		for range 20 {
			query := url.Values{"sort": {"attention"}, "limit": {"2"}}
			if cursor != "" {
				query.Set("cursor", cursor)
			}
			code, page, _ := list(query)
			r.Equal(http.StatusOK, code)
			r.Equal(int64(len(want)), page.Total)
			seen = append(seen, page.Slugs...)
			cursor = page.Cursor
			if cursor == "" {
				break
			}
		}
		r.Equal(want, seen, "every check exactly once, in the attention order")
	})

	t.Run("filters keep the order", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		code, page, _ := list(url.Values{"sort": {"attention"}, "status": {"down,up"}})
		r.Equal(http.StatusOK, code)
		r.Equal([]string{"att-down", "att-up-a", "att-up-b"}, page.Slugs)

		code, page, _ = list(url.Values{"sort": {"attention"}, "q": {"was"}})
		r.Equal(http.StatusOK, code)
		r.Equal([]string{"att-disabled-up", "att-disabled-down"}, page.Slugs)

		code, page, _ = list(url.Values{"sort": {"attention"}, "checkGroupUid": {groupUID}})
		r.Equal(http.StatusOK, code)
		r.Equal([]string{"att-down", "att-up-b", "att-disabled-down"}, page.Slugs)
	})

	t.Run("cursor of another sort is refused", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		code, page, _ := list(url.Values{"sort": {"group"}, "limit": {"2"}})
		r.Equal(http.StatusOK, code)
		r.NotEmpty(page.Cursor)

		code, _, errCode := list(url.Values{"sort": {"attention"}, "cursor": {page.Cursor}})
		r.Equal(http.StatusBadRequest, code)
		r.NotEmpty(errCode)

		code, page, _ = list(url.Values{"sort": {"targetHost"}, "limit": {"2"}})
		r.Equal(http.StatusOK, code)
		r.NotEmpty(page.Cursor)

		code, _, _ = list(url.Values{"sort": {"attention"}, "cursor": {page.Cursor}})
		r.Equal(http.StatusBadRequest, code, "the JSON targetHost cursor is not an attention cursor")

		for _, bad := range []string{
			"%%%not-base64",
			base64.URLEncoding.EncodeToString([]byte(`{"s":"attention","b":7,"u":"x"}`)),
			base64.URLEncoding.EncodeToString([]byte(`{"s":"attention","b":1}`)),
		} {
			code, _, _ = list(url.Values{"sort": {"attention"}, "cursor": {bad}})
			r.Equalf(http.StatusBadRequest, code, "cursor %q", bad)
		}
	})

	t.Run("unknown sort is a 400", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		code, _, errCode := list(url.Values{"sort": {"bogus"}})
		r.Equal(http.StatusBadRequest, code)
		r.Equal(string(base.ErrorCodeValidationError), errCode)
	})
}
