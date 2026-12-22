package checks_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

func setupDiscoveryService(t *testing.T) (*checks.Service, db.Service, *models.Organization) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("acme-discovery", "acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	return checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), disabledCreds(t), nil), dbSvc, org
}

func listingDockerReq(slug string, discovery any) checks.CreateCheckRequest {
	cfg := map[string]any{"containerName": "acme-web", "host": "tcp://10.0.0.5:2375"}
	if discovery != nil {
		cfg[checkerdef.DiscoveryConfigKey] = discovery
	}

	return checks.CreateCheckRequest{Type: "docker", Slug: slug, Config: cfg}
}

func stateCount(t *testing.T, dbSvc db.Service, checkUID string) int {
	t.Helper()

	n, err := dbSvc.DB().NewSelect().Model((*models.CheckDiscoveryState)(nil)).
		Where("check_uid = ?", checkUID).Count(t.Context())
	require.NoError(t, err)

	return n
}

// The admin gate: a user cannot add, change or remove the key, and a save by
// a user with the key unchanged keeps it.
func TestDiscoveryAdminGate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, _, org := setupDiscoveryService(t)
	user := checks.WithDiscoveryEditor(t.Context(), false)
	admin := checks.WithDiscoveryEditor(t.Context(), true)

	_, err := svc.CreateCheck(user, org.Slug, listingDockerReq("by-user", map[string]any{}))
	r.ErrorIs(err, checks.ErrDiscoveryAdminOnly)

	plain, err := svc.CreateCheck(user, org.Slug, listingDockerReq("plain", nil))
	r.NoError(err)

	added := map[string]any{"containerName": "acme-web", "host": "tcp://10.0.0.5:2375", "discovery": map[string]any{}}
	_, err = svc.UpdateCheck(user, org.Slug, plain.UID, &checks.UpdateCheckRequest{Config: &added})
	r.ErrorIs(err, checks.ErrDiscoveryAdminOnly)

	listing, err := svc.CreateCheck(admin, org.Slug, listingDockerReq("listing", map[string]any{"period": "30m"}))
	r.NoError(err)

	// Unchanged settings, written another way: kept.
	same := map[string]any{
		"containerName": "acme-db", "host": "tcp://10.0.0.5:2375",
		"discovery": map[string]any{"enabled": true, "period": "30m"},
	}
	_, err = svc.UpdateCheck(user, org.Slug, listing.UID, &checks.UpdateCheckRequest{Config: &same})
	r.NoError(err)

	changed := map[string]any{
		"containerName": "acme-db", "host": "tcp://10.0.0.5:2375", "discovery": map[string]any{"period": "1h"},
	}
	_, err = svc.UpdateCheck(user, org.Slug, listing.UID, &checks.UpdateCheckRequest{Config: &changed})
	r.ErrorIs(err, checks.ErrDiscoveryAdminOnly)

	removed := map[string]any{"containerName": "acme-db", "host": "tcp://10.0.0.5:2375"}
	_, err = svc.UpdateCheck(user, org.Slug, listing.UID, &checks.UpdateCheckRequest{Config: &removed})
	r.ErrorIs(err, checks.ErrDiscoveryAdminOnly)

	// A context without a mark may not (spec 2026-12-20-01); a system path may.
	_, err = svc.UpdateCheck(context.Background(), org.Slug, listing.UID, &checks.UpdateCheckRequest{Config: &changed})
	r.ErrorIs(err, checks.ErrDiscoveryAdminOnly)

	system := checks.WithDiscoverySystem(context.Background())
	_, err = svc.UpdateCheck(system, org.Slug, listing.UID, &checks.UpdateCheckRequest{Config: &changed})
	r.NoError(err)
}

func TestDiscoveryValidation(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, _, org := setupDiscoveryService(t)

	_, err := svc.CreateCheck(t.Context(), org.Slug, listingDockerReq("too-fast", map[string]any{"period": "1m"}))

	var cfgErr *checkerdef.ConfigError
	r.ErrorAs(err, &cfgErr)
	r.Equal(checkerdef.DiscoveryConfigKey, cfgErr.Parameter)

	_, err = svc.CreateCheck(t.Context(), org.Slug, checks.CreateCheckRequest{
		Type: "http", Config: map[string]any{"url": "https://acme.example", "discovery": map[string]any{}},
	})
	r.ErrorAs(err, &cfgErr)
	r.Equal(checkerdef.DiscoveryConfigKey, cfgErr.Parameter)
}

// The listing states follow the check, and turning discovery off releases
// its suggestions.
func TestDiscoveryStatesFollowTheCheck(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := checks.WithDiscoveryEditor(t.Context(), true)
	svc, dbSvc, org := setupDiscoveryService(t)

	check, err := svc.CreateCheck(ctx, org.Slug, listingDockerReq("source", map[string]any{}))
	r.NoError(err)
	r.Equal(1, stateCount(t, dbSvc, check.UID))

	row := listedRow(org.UID, check.UID, "name:acme-web", models.DiscoveryRelationDepends, nil)
	_, err = dbSvc.DB().NewInsert().Model(row).Exec(ctx)
	r.NoError(err)

	off := map[string]any{"containerName": "acme-web", "host": "tcp://10.0.0.5:2375"}
	_, err = svc.UpdateCheck(ctx, org.Slug, check.UID, &checks.UpdateCheckRequest{Config: &off})
	r.NoError(err)
	r.Zero(stateCount(t, dbSvc, check.UID))

	live, err := dbSvc.DB().NewSelect().Model((*models.DiscoveredCheck)(nil)).
		Where("source_check_uid = ?", check.UID).Count(ctx)
	r.NoError(err)
	r.Zero(live)

	on := map[string]any{"containerName": "acme-web", "host": "tcp://10.0.0.5:2375", "discovery": map[string]any{}}
	_, err = svc.UpdateCheck(ctx, org.Slug, check.UID, &checks.UpdateCheckRequest{Config: &on})
	r.NoError(err)
	r.Equal(1, stateCount(t, dbSvc, check.UID))
}

func listedRow(orgUID, sourceUID, key, relation string, promotedTo *string) *models.DiscoveredCheck {
	row := models.NewDiscoveredCheck(orgUID, "", models.DiscoverySourceContainer, key, key, key, "acme-web",
		"docker", []byte(`{}`), nil, "")
	row.SourceCheckUID = &sourceUID
	row.ItemKey = "docker"
	row.Relation = &relation
	row.PromotedToCheckUID = promotedTo

	return row
}

// Deleting a source a live check runs through is refused; deleting a
// promoted check dismisses its row; deleting a source removes its rows.
func TestDeleteDiscoverySource(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	svc, dbSvc, org := setupDiscoveryService(t)

	source, err := svc.CreateCheck(
		checks.WithDiscoveryEditor(ctx, true), org.Slug, listingDockerReq("source", map[string]any{}))
	r.NoError(err)

	promoted, err := svc.CreateCheck(ctx, org.Slug, listingDockerReq("promoted", nil))
	r.NoError(err)

	through := listedRow(org.UID, source.UID, "name:acme-web", models.DiscoveryRelationThrough, &promoted.UID)
	_, err = dbSvc.DB().NewInsert().Model(through).Exec(ctx)
	r.NoError(err)

	r.ErrorIs(svc.DeleteCheck(ctx, org.Slug, source.UID), checks.ErrDiscoverySourceInUse)

	// The promoted check deleted: its row is dismissed and forgets it.
	r.NoError(svc.DeleteCheck(ctx, org.Slug, promoted.UID))

	stored := new(models.DiscoveredCheck)
	r.NoError(dbSvc.DB().NewSelect().Model(stored).Where("uid = ?", through.UID).Scan(ctx))
	r.Nil(stored.PromotedToCheckUID)
	r.NotNil(stored.DismissedAt)

	// Nothing runs through the source any more: it goes, with its rows.
	r.NoError(svc.DeleteCheck(ctx, org.Slug, source.UID))
	r.Zero(stateCount(t, dbSvc, source.UID))

	live, err := dbSvc.DB().NewSelect().Model((*models.DiscoveredCheck)(nil)).
		Where("source_check_uid = ?", source.UID).Count(ctx)
	r.NoError(err)
	r.Zero(live)
}

// The REST answers: 403 for a caller below admin who sets the key, 409 for
// a source a check runs through.
func TestDiscoveryHandlerAnswers(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	router, dbSvc := newFullChecksRouterWithDB(t)

	body := `{"type":"docker","slug":"%s","config":{"containerName":"acme-web","host":"tcp://10.0.0.5:2375"%s}}`
	listing := `,"discovery":{}`

	rec := checksCall(t, router, http.MethodPost, "/orgs/acme/checks", fmt.Sprintf(body, "abc", listing))
	r.Equal(http.StatusForbidden, rec.Code, rec.Body.String())

	rec = checksCall(t, router, http.MethodPut, "/orgs/acme/checks/by-slug/abc", fmt.Sprintf(body, "abc", listing))
	r.Equal(http.StatusForbidden, rec.Code, rec.Body.String())

	rec = checksCall(t, router, http.MethodPost, "/orgs/acme/checks", fmt.Sprintf(body, "source", ""))
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())

	var source checks.CheckResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &source))

	rec = checksCall(t, router, http.MethodPatch, "/orgs/acme/checks/"+source.UID,
		`{"config":{"containerName":"acme-web","host":"tcp://10.0.0.5:2375","discovery":{}}}`)
	r.Equal(http.StatusForbidden, rec.Code, rec.Body.String())

	rec = checksCall(t, router, http.MethodPost, "/orgs/acme/checks", fmt.Sprintf(body, "promoted", ""))
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())

	var promoted checks.CheckResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &promoted))

	org, err := dbSvc.GetOrganizationBySlug(ctx, "acme")
	r.NoError(err)

	row := listedRow(org.UID, source.UID, "name:acme-web", models.DiscoveryRelationThrough, &promoted.UID)
	_, err = dbSvc.DB().NewInsert().Model(row).Exec(ctx)
	r.NoError(err)

	rec = checksCall(t, router, http.MethodDelete, "/orgs/acme/checks/"+source.UID, "")
	r.Equal(http.StatusConflict, rec.Code, rec.Body.String())
}

// autoCreate and address are admin settings, and automatic creation needs a
// check that runs in one region (spec 2026-12-22-01).
func TestDiscoveryAutoCreateGateAndRegions(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, _, org := setupDiscoveryService(t)
	admin := checks.WithDiscoveryEditor(t.Context(), true)
	user := checks.WithDiscoveryEditor(t.Context(), false)

	listing, err := svc.CreateCheck(admin, org.Slug, listingDockerReq("auto", map[string]any{"autoCreate": "labeled"}))
	r.NoError(err)

	config := func(settings map[string]any) *checks.UpdateCheckRequest {
		return &checks.UpdateCheckRequest{Config: &map[string]any{
			"containerName": "acme-web", "host": "tcp://10.0.0.5:2375", "discovery": settings,
		}}
	}

	for _, settings := range []map[string]any{
		{"autoCreate": "all"}, {}, {"autoCreate": "labeled", "address": "192.168.1.10"},
	} {
		_, err = svc.UpdateCheck(user, org.Slug, listing.UID, config(settings))
		r.ErrorIs(err, checks.ErrDiscoveryAdminOnly)
	}

	name := "renamed by a member"
	kept := config(map[string]any{"autoCreate": "labeled"})
	kept.Name = &name
	_, err = svc.UpdateCheck(user, org.Slug, listing.UID, kept)
	r.NoError(err)

	refused := func(err error) {
		var cfgErr *checkerdef.ConfigError

		r.ErrorAs(err, &cfgErr)
		r.Equal(checkerdef.DiscoveryConfigKey, cfgErr.Parameter)
		r.Contains(cfgErr.Message, "one region")
	}

	two := []string{"eu", "us"}
	req := listingDockerReq("auto-two", map[string]any{"autoCreate": "all"})
	req.Regions = two
	_, err = svc.CreateCheck(admin, org.Slug, req)
	refused(err)

	_, err = svc.UpdateCheck(admin, org.Slug, listing.UID, &checks.UpdateCheckRequest{Regions: &two})
	refused(err)

	// Positive control: without automatic creation, two regions are fine.
	req = listingDockerReq("suggest-two", map[string]any{})
	req.Regions = two
	_, err = svc.CreateCheck(admin, org.Slug, req)
	r.NoError(err)
}
