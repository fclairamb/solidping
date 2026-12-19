package discovery_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/registry"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/discovery"
)

func newSQLite(t *testing.T) db.Service {
	t.Helper()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return dbSvc
}

func dockerSource(orgUID string) *models.Check {
	check := models.NewCheck(orgUID, "docker-host", string(checkerdef.CheckTypeDocker))
	check.Config = models.JSONMap{"host": "tcp://10.0.0.9:2375", "containerName": "acme-web"}

	return check
}

func TestSuggestDockerFinding(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	source := dockerSource("org")

	suggested := discovery.SuggestDockerFinding(source, "", checkerdef.Finding{
		Key: "name:acme-web",
		Facts: map[string]any{
			"name": "acme-web", "image": "nginx:1", "state": "running", "health": "healthy",
			"ports": []any{
				map[string]any{"private": float64(80), "public": float64(8080), "protocol": "tcp", "ip": "0.0.0.0"},
				map[string]any{"private": float64(53), "public": float64(5353), "protocol": "udp"},
				map[string]any{"private": float64(9000), "public": float64(0), "protocol": "tcp"},
				map[string]any{"private": 1.5, "public": float64(1), "protocol": "tcp"},
				map[string]any{"private": float64(70000), "public": float64(1), "protocol": "tcp"},
				map[string]any{"private": float64(22), "public": float64(2222), "protocol": "sctp"},
				map[string]any{"private": "22", "public": float64(2222), "protocol": "tcp"},
				map[string]any{"private": 22, "public": 2223, "protocol": "tcp"},
				"not an object",
			},
		},
	})

	r.Len(suggested, 4)
	r.Equal(discovery.ItemKeyDocker, suggested[0].ItemKey)
	r.Equal(models.DiscoveryRelationDepends, suggested[0].Relation)
	r.Equal([]string{"name", "config.containerName"}, suggested[0].Owned)
	r.Contains(string(suggested[0].Config), "tcp://10.0.0.9:2375")

	keys := make([]string, 0, len(suggested)-1)
	for _, s := range suggested[1:] {
		keys = append(keys, s.ItemKey)
		r.Equal(models.DiscoveryRelationDepends, s.Relation)
		r.Len(s.Owned, 2)
	}

	r.Equal([]string{"port:8080/tcp", "port:5353/udp", "port:2223/tcp"}, keys)

	// Untrusted facts: a bad container name suggests nothing.
	for _, name := range []any{"", "/acme", "acme web", 12} {
		r.Empty(discovery.SuggestDockerFinding(source, "", checkerdef.Finding{
			Key: "x", Facts: map[string]any{"name": name},
		}), name)
	}
}

func TestSuggestSleepFinding(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	thing := checkerdef.Finding{Key: "thing-0001", Facts: map[string]any{"name": "thing-0001"}}
	suggested := discovery.SuggestSleepFinding(nil, "", thing)
	r.Len(suggested, 1)
	r.Equal("thing-0001", suggested[0].Name)
	r.Equal("sleep", suggested[0].ItemKey)

	r.Empty(discovery.SuggestSleepFinding(nil, "", checkerdef.Finding{Key: "x"}))
}

// Every type that supports discovery has both halves, a discoverer and a
// suggester, and only those types have a suggester.
func TestEveryDiscoveryTypeHasBothHalves(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	supported := []checkerdef.CheckType{}

	for _, meta := range checkerdef.ListCheckTypeMetas() {
		if !meta.SupportsDiscovery {
			continue
		}

		supported = append(supported, meta.Type)

		checker, ok := registry.GetChecker(meta.Type)
		r.True(ok, meta.Type)

		_, isDiscoverer := checker.(checkerdef.Discoverer)
		r.True(isDiscoverer, meta.Type)

		_, ok = discovery.SuggesterFor(meta.Type)
		r.True(ok, meta.Type)
	}

	r.ElementsMatch(supported, discovery.SuggesterTypes())
	r.Equal(models.DiscoverySourceContainer, discovery.SourceFor(checkerdef.CheckTypeDocker))
	r.Equal(models.DiscoverySource("sleep"), discovery.SourceFor(checkerdef.CheckTypeSleep))
}

func TestOwnedFields(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.Nil(discovery.OwnedFields(nil))
	r.Nil(discovery.OwnedFields(json.RawMessage(`"x"`)))
	r.Equal([]string{"name"}, discovery.OwnedFields(json.RawMessage(`{"owned":["name"]}`)))
	r.NotEmpty(discovery.PageHash(nil))
}

func TestRecordFindingsRefusals(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	dbSvc := newSQLite(t)
	sink := discovery.NewSink()
	r.Equal(discovery.DefaultInventoryCap, sink.InventoryCap)

	source := models.NewCheck("org", "web", "http")

	_, err := sink.RecordFindings(t.Context(), dbSvc.DB(), source, "", []checkerdef.Finding{{Key: "a"}})
	r.ErrorIs(err, discovery.ErrNoSuggester)

	_, err = sink.RecordFindings(t.Context(), dbSvc.DB(), source, "", []checkerdef.Finding{{Key: ""}})
	r.ErrorIs(err, discovery.ErrPageRejected)
}

// The lifecycle rules of a source (spec 2026-12-19-02, section 12).
func TestSourceLifecycle(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	dbSvc := newSQLite(t)
	idb := dbSvc.DB()

	org := models.NewOrganization("acme-lifecycle", "acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	source := dockerSource(org.UID)
	r.NoError(dbSvc.CreateCheck(ctx, source))

	promoted := models.NewCheck(org.UID, "acme-web", string(checkerdef.CheckTypeDocker))
	r.NoError(dbSvc.CreateCheck(ctx, promoted))

	finding := func(name string) checkerdef.Finding {
		return checkerdef.Finding{Key: "name:" + name, Label: name, Facts: map[string]any{"name": name}}
	}

	listed := []checkerdef.Finding{
		finding("acme-web"), finding("acme-db"), finding("acme-cache"), {Key: "bad", Facts: map[string]any{}},
	}
	outcome, err := discovery.NewSink().RecordFindings(ctx, idb, source, "", listed)
	r.NoError(err)
	r.Equal(3, outcome.Suggested)
	r.Equal(1, outcome.Skipped)

	set := func(group, column string, value any) {
		_, setErr := idb.NewUpdate().Model((*models.DiscoveredCheck)(nil)).Set(column+" = ?", value).
			Where("source_check_uid = ?", source.UID).Where("group_key = ?", group).Exec(ctx)
		r.NoError(setErr)
	}

	set("name:acme-web", "promoted_to_check_uid", promoted.UID)
	set("name:acme-web", "gone_at", time.Now())
	set("name:acme-web", "missed_listings", 3)
	set("name:acme-db", "dismissed_at", time.Now())

	live := func() map[string]*models.DiscoveredCheck {
		var rows []*models.DiscoveredCheck
		r.NoError(idb.NewSelect().Model(&rows).Where("source_check_uid = ?", source.UID).Scan(ctx))

		out := map[string]*models.DiscoveredCheck{}
		for _, row := range rows {
			out[row.GroupKey] = row
		}

		return out
	}

	// Discovery off: suggestions go, the promoted row loses its gone flag,
	// the dismissed row stays.
	r.NoError(discovery.ReleaseSource(ctx, idb, source.UID))

	rows := live()
	r.Len(rows, 2)
	r.Nil(rows["name:acme-web"].GoneAt)
	r.Zero(rows["name:acme-web"].MissedListings)
	r.NotNil(rows["name:acme-db"].DismissedAt)

	// A promoted check deleted: its row becomes dismissed and forgets it.
	r.NoError(discovery.ForgetPromoted(ctx, idb, promoted.UID))

	rows = live()
	r.Nil(rows["name:acme-web"].PromotedToCheckUID)
	r.Equal(models.DiscoveredStateDismissed, rows["name:acme-web"].State())

	// The source deleted: every row goes.
	r.NoError(discovery.DeleteSource(ctx, idb, source.UID))
	r.Empty(live())

	// Every write fails on a closed database.
	r.NoError(dbSvc.Close())
	r.Error(discovery.ReleaseSource(ctx, idb, source.UID))
	r.Error(discovery.ForgetPromoted(ctx, idb, promoted.UID))
	r.Error(discovery.DeleteSource(ctx, idb, source.UID))
	r.Error(discovery.TouchListed(ctx, idb, source.UID, ""))

	_, err = discovery.HasMissing(ctx, idb, source.UID, "")
	r.Error(err)
	_, err = discovery.CountSeen(ctx, idb, source.UID, "", time.Now())
	r.Error(err)
	_, err = discovery.CountMisses(ctx, idb, source.UID, "", time.Now(), 2)
	r.Error(err)
	_, err = discovery.NewSink().RecordFindings(ctx, idb, source, "", []checkerdef.Finding{finding("acme-web")})
	r.Error(err)
}

// Scans on the shared identity: a scan run twice gives one row per thing, and
// a dismissed thing stays dismissed after the next scan.
func TestScanOnSharedIdentity(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	dbSvc := newSQLite(t)

	org := models.NewOrganization("acme-scan", "acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	job := models.NewJob(&org.UID, "network_discovery")
	r.NoError(dbSvc.CreateJob(ctx, job))

	rows := []discovery.SuggestedCheck{{
		GroupKey: "10.0.0.5", GroupLabel: "10.0.0.5", Name: "10.0.0.5 · TCP/22", Slug: "tcp-10-0-0-5-22",
		Type: "tcp", Config: json.RawMessage(`{"host":"10.0.0.5","port":22}`),
	}}

	upsert := func() {
		r.NoError(discovery.UpsertDiscoveredChecks(
			ctx, dbSvc.DB(), org.UID, job.UID, "", models.DiscoverySourceLAN, rows, nil))
	}

	upsert()
	upsert()

	var stored []*models.DiscoveredCheck
	r.NoError(dbSvc.DB().NewSelect().Model(&stored).Where("organization_uid = ?", org.UID).Scan(ctx))
	r.Len(stored, 1)

	_, err := dbSvc.DB().NewUpdate().Model((*models.DiscoveredCheck)(nil)).Set("dismissed_at = ?", time.Now()).
		Where("uid = ?", stored[0].UID).Exec(ctx)
	r.NoError(err)

	upsert()

	stored = nil
	r.NoError(dbSvc.DB().NewSelect().Model(&stored).Where("organization_uid = ?", org.UID).Scan(ctx))
	r.Len(stored, 1)
	r.NotNil(stored[0].DismissedAt)
}
