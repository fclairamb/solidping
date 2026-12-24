package manifestapply_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
	"github.com/fclairamb/solidping/server/internal/handlers/maintenancewindows"
	"github.com/fclairamb/solidping/server/internal/handlers/manifestapply"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspages"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/paramkeys"
	"github.com/fclairamb/solidping/server/internal/secretref"
)

const orgSlug = "acme"

type env struct {
	svc *manifestapply.Service
	db  db.Service
	org *models.Organization
}

func setup(t *testing.T) *env {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization(orgSlug, "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	creds, err := credentials.NewService(nil, credentials.NewParamStore(dbSvc))
	r.NoError(err)

	cfg := &config.Config{}
	ent := entcore.NewService(dbSvc, entcore.DefaultsFor(config.DeploymentModeSelfHosted), 0)
	checksSvc := checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), creds, ent)
	checksSvc.SetEnvRefAllow(secretref.AllowEnvNames("ACME_NTFY_TOKEN", "ACME_WEBHOOK_URL"))

	svc := manifestapply.NewService(dbSvc, checksSvc,
		integrations.NewService(dbSvc, creds, nil, cfg),
		maintenancewindows.NewService(dbSvc),
		statuspages.NewService(dbSvc, cfg, ent))

	return &env{svc: svc, db: dbSvc, org: org}
}

func check(slug string) checks.ExportCheck {
	return checks.ExportCheck{
		Name: slug, Slug: slug, Type: "http", Enabled: true,
		Config: map[string]any{"url": "https://acme.example/" + slug},
	}
}

func channel(slug string) checks.ExportChannel {
	return checks.ExportChannel{
		Slug: slug, Name: "Alerts " + slug, Type: "ntfy",
		Settings: map[string]any{"topic": slug},
	}
}

func windowStart() time.Time { return time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC) }

func window(slug string, checkSlugs ...string) checks.ExportMaintenanceWindow {
	return checks.ExportMaintenanceWindow{
		Slug: slug, Title: "Window " + slug, StartAt: windowStart(), EndAt: windowStart().Add(time.Hour),
		Checks: checkSlugs,
	}
}

func page(slug string, sections ...checks.ExportStatusPageSection) checks.ExportStatusPage {
	return checks.ExportStatusPage{Slug: slug, Name: "Page " + slug, Visibility: "public", Sections: sections}
}

func manifest(name string) *checks.ExportDocument {
	return &checks.ExportDocument{Version: 2, Organization: name}
}

func (e *env) apply(t *testing.T, doc *checks.ExportDocument, opts checks.ApplyOptions) (*checks.ApplyResult, error) {
	t.Helper()

	return e.svc.Apply(t.Context(), orgSlug, doc, opts)
}

func (e *env) mustApply(t *testing.T, doc *checks.ExportDocument, opts checks.ApplyOptions) *checks.ApplyResult {
	t.Helper()

	res, err := e.apply(t, doc, opts)
	require.NoError(t, err)
	require.Empty(t, res.Errors)

	return res
}

func actions(res *checks.ApplyResult, kind string) map[string]string {
	out := map[string]string{}
	for _, entry := range res.Plan {
		if entry.Kind == kind {
			out[entry.Slug] = entry.Action
		}
	}

	return out
}

func (e *env) channels(t *testing.T) []*models.Integration {
	t.Helper()

	rows, err := e.db.ListChannels(t.Context(), &models.ListIntegrationsFilter{OrganizationUID: e.org.UID})
	require.NoError(t, err)

	return rows
}

func (e *env) windows(t *testing.T) []*models.MaintenanceWindow {
	t.Helper()

	rows, err := e.db.ListMaintenanceWindows(t.Context(), e.org.UID, models.ListMaintenanceWindowsFilter{})
	require.NoError(t, err)

	return rows
}

func (e *env) pages(t *testing.T) []*models.StatusPage {
	t.Helper()

	rows, err := e.db.ListStatusPages(t.Context(), e.org.UID)
	require.NoError(t, err)

	return rows
}

// kindCase drives the shared create/update/idempotency/prune checks for each kind.
type kindCase struct {
	name  string
	kind  string
	add   func(doc *checks.ExportDocument, slug string)
	edit  func(doc *checks.ExportDocument)
	count func(t *testing.T, e *env) int
	owner func(t *testing.T, e *env, slug string) *string
}

func kindCases() []kindCase {
	return []kindCase{
		{
			name: "channels", kind: checks.KindChannel,
			add: func(doc *checks.ExportDocument, slug string) { doc.Channels = append(doc.Channels, channel(slug)) },
			edit: func(doc *checks.ExportDocument) {
				doc.Channels[0].Name = "Renamed"
			},
			count: func(t *testing.T, e *env) int {
				t.Helper()

				return len(e.channels(t))
			},
			owner: func(t *testing.T, e *env, slug string) *string {
				t.Helper()

				for _, row := range e.channels(t) {
					if row.Slug != nil && *row.Slug == slug {
						return row.ManagedBy
					}
				}

				return nil
			},
		},
		{
			name: "maintenance windows", kind: checks.KindMaintenanceWindow,
			add: func(doc *checks.ExportDocument, slug string) {
				doc.MaintenanceWindows = append(doc.MaintenanceWindows, window(slug))
			},
			edit: func(doc *checks.ExportDocument) {
				doc.MaintenanceWindows[0].EndAt = windowStart().Add(2 * time.Hour)
			},
			count: func(t *testing.T, e *env) int {
				t.Helper()

				return len(e.windows(t))
			},
			owner: func(t *testing.T, e *env, slug string) *string {
				t.Helper()

				for _, row := range e.windows(t) {
					if row.Slug != nil && *row.Slug == slug {
						return row.ManagedBy
					}
				}

				return nil
			},
		},
		{
			name: "status pages", kind: checks.KindStatusPage,
			add: func(doc *checks.ExportDocument, slug string) {
				doc.StatusPages = append(doc.StatusPages, page(slug))
			},
			edit: func(doc *checks.ExportDocument) {
				doc.StatusPages[0].Name = "Renamed"
			},
			count: func(t *testing.T, e *env) int {
				t.Helper()

				return len(e.pages(t))
			},
			owner: func(t *testing.T, e *env, slug string) *string {
				t.Helper()

				for _, row := range e.pages(t) {
					if row.Slug == slug {
						return row.ManagedBy
					}
				}

				return nil
			},
		},
	}
}

func TestApplyPerKind(t *testing.T) {
	t.Parallel()

	for _, kc := range kindCases() {
		t.Run(kc.name+"/create update unchanged and managed marker", func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			e := setup(t)

			doc := manifest("prod")
			kc.add(doc, "one")

			res := e.mustApply(t, doc, checks.ApplyOptions{})
			r.Equal(1, res.Created)
			r.Equal(map[string]string{"one": checks.ApplyActionCreate}, actions(res, kc.kind))
			r.Equal(1, kc.count(t, e))
			owner := kc.owner(t, e, "one")
			r.NotNil(owner, "managed marker stamped")
			r.Equal("prod", *owner)

			// Idempotent second apply.
			res = e.mustApply(t, doc, checks.ApplyOptions{})
			r.Zero(res.Created)
			r.Zero(res.Updated)
			r.Equal(1, res.Unchanged)
			r.Equal(map[string]string{"one": checks.ApplyActionUnchanged}, actions(res, kc.kind))

			// Edit -> update.
			kc.edit(doc)
			res = e.mustApply(t, doc, checks.ApplyOptions{})
			r.Equal(1, res.Updated)
			r.Equal(map[string]string{"one": checks.ApplyActionUpdate}, actions(res, kc.kind))
			r.Equal(1, kc.count(t, e))
		})

		t.Run(kc.name+"/dry run mutates nothing", func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			e := setup(t)

			doc := manifest("prod")
			kc.add(doc, "one")

			res := e.mustApply(t, doc, checks.ApplyOptions{DryRun: true})
			r.Equal(1, res.Created)
			r.True(res.DryRun)
			r.Zero(kc.count(t, e))
		})

		t.Run(kc.name+"/prune needs the flag and never touches unmanaged", func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			e := setup(t)

			// Owned by "prod": one, two. Owned by another manifest: other.
			doc := manifest("prod")
			kc.add(doc, "one")
			kc.add(doc, "two")
			e.mustApply(t, doc, checks.ApplyOptions{})

			foreign := manifest("staging")
			kc.add(foreign, "other")
			e.mustApply(t, foreign, checks.ApplyOptions{})
			r.Equal(3, kc.count(t, e))

			// "two" dropped from the manifest: without prune it stays.
			doc2 := manifest("prod")
			kc.add(doc2, "one")

			res := e.mustApply(t, doc2, checks.ApplyOptions{})
			r.Zero(res.Deleted)
			r.Equal(3, kc.count(t, e))

			// Dry-run prune reports, writes nothing.
			res = e.mustApply(t, doc2, checks.ApplyOptions{Prune: true, DryRun: true})
			r.Equal(1, res.Deleted)
			r.Equal(checks.ApplyActionDelete, actions(res, kc.kind)["two"])
			r.Equal(3, kc.count(t, e))

			// Real prune deletes only the manifest's own absent row.
			res = e.mustApply(t, doc2, checks.ApplyOptions{Prune: true})
			r.Equal(1, res.Deleted)
			r.Equal(2, kc.count(t, e))
			r.Nil(kc.owner(t, e, "two"))
			r.NotNil(kc.owner(t, e, "other"), "another manifest's row survives")
		})

		t.Run(kc.name+"/deletion cap", func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			e := setup(t)

			doc := manifest("prod")
			kc.add(doc, "keep")
			for _, slug := range []string{"aaa", "bbb", "ccc"} {
				kc.add(doc, slug)
			}
			e.mustApply(t, doc, checks.ApplyOptions{})

			small := manifest("prod")
			kc.add(small, "keep")

			_, err := e.apply(t, small, checks.ApplyOptions{Prune: true, DeletionCap: 2})
			r.ErrorIs(err, checks.ErrDeletionCapExceeded)
			r.Equal(4, kc.count(t, e))

			e.mustApply(t, small, checks.ApplyOptions{Prune: true, DeletionCap: 2, Force: true})
			r.Equal(1, kc.count(t, e))
		})
	}
}

func TestApplyUnmanagedSlugIsReportedThenAdopted(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)

	a := manifest("one")
	a.Channels = []checks.ExportChannel{channel("alerts")}
	e.mustApply(t, a, checks.ApplyOptions{})

	b := manifest("two")
	b.Channels = []checks.ExportChannel{channel("alerts")}
	b.Channels[0].Name = "Taken over"

	res := e.mustApply(t, b, checks.ApplyOptions{DryRun: true})
	r.Equal(map[string]string{"alerts": checks.ApplyActionUnmanaged}, actions(res, checks.KindChannel))
	r.Equal(1, res.Unmanaged)
}

func TestApplyAdoptsSlugLessRowByName(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)
	ctx := t.Context()

	win := models.NewMaintenanceWindow(e.org.UID, "Window nightly", windowStart(), windowStart().Add(time.Hour))
	r.NoError(e.db.CreateMaintenanceWindow(ctx, win))

	doc := manifest("prod")
	doc.MaintenanceWindows = []checks.ExportMaintenanceWindow{window("nightly")}
	doc.MaintenanceWindows[0].Title = "Window nightly"

	e.mustApply(t, doc, checks.ApplyOptions{})
	r.Len(e.windows(t), 1, "no duplicate was created")
	r.Equal("nightly", *e.windows(t)[0].Slug)

	// A row with no slug and a name nobody names is never touched, even by prune.
	other := models.NewMaintenanceWindow(e.org.UID, "Untouched", windowStart(), windowStart().Add(time.Hour))
	r.NoError(e.db.CreateMaintenanceWindow(ctx, other))
	e.mustApply(t, doc, checks.ApplyOptions{Prune: true})
	r.Len(e.windows(t), 2)
}

func TestApplyEmptyAndNonCheckManifests(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)

	_, err := e.apply(t, manifest("prod"), checks.ApplyOptions{})
	r.ErrorIs(err, checks.ErrEmptyChecksArray)

	doc := manifest("prod")
	doc.StatusPages = []checks.ExportStatusPage{page("status")}
	e.mustApply(t, doc, checks.ApplyOptions{})
	r.Len(e.pages(t), 1)
}

func TestApplyCrossKindManifest(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)

	doc := manifest("prod")
	doc.Checks = []checks.ExportCheck{check("web"), check("api")}
	doc.Channels = []checks.ExportChannel{channel("alerts")}
	doc.MaintenanceWindows = []checks.ExportMaintenanceWindow{window("nightly", "web")}
	doc.StatusPages = []checks.ExportStatusPage{page("public",
		checks.ExportStatusPageSection{Slug: "core", Name: "Core", Checks: []string{"web", "api"}})}

	// Dry run first: the references to checks that do not exist yet resolve.
	res := e.mustApply(t, doc, checks.ApplyOptions{DryRun: true})
	r.Equal(2+1+1+1, res.Created)

	res = e.mustApply(t, doc, checks.ApplyOptions{})
	r.Equal(5, res.Created)

	// Plan is grouped per kind and every entry carries one.
	for _, entry := range res.Plan {
		r.NotEmpty(entry.Kind)
	}

	windows := e.windows(t)
	r.Len(windows, 1)

	assocs, err := e.db.ListMaintenanceWindowChecks(t.Context(), windows[0].UID)
	r.NoError(err)
	r.Len(assocs, 1)

	pageRow, err := e.db.GetStatusPageBySlug(t.Context(), e.org.UID, "public")
	r.NoError(err)

	sections, err := e.db.ListStatusPageSections(t.Context(), pageRow.UID)
	r.NoError(err)
	r.Len(sections, 1, "the default section is replaced by the manifest's")
	r.Equal("core", sections[0].Slug)

	resources, err := e.db.ListStatusPageResources(t.Context(), sections[0].UID)
	r.NoError(err)
	r.Len(resources, 2)

	// Second apply is a no-op on every kind.
	res = e.mustApply(t, doc, checks.ApplyOptions{})
	r.Zero(res.Created)
	r.Zero(res.Updated)
	r.Equal(5, res.Unchanged)

	// Dropping a check from the section is an update that removes the resource.
	doc.StatusPages[0].Sections[0].Checks = []string{"api"}
	res = e.mustApply(t, doc, checks.ApplyOptions{})
	r.Equal(map[string]string{"public": checks.ApplyActionUpdate}, actions(res, checks.KindStatusPage))

	resources, err = e.db.ListStatusPageResources(t.Context(), sections[0].UID)
	r.NoError(err)
	r.Len(resources, 1)
}

func TestApplyRejectsUnknownCheckReference(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)

	doc := manifest("prod")
	doc.Channels = []checks.ExportChannel{channel("alerts")}
	doc.MaintenanceWindows = []checks.ExportMaintenanceWindow{window("nightly", "ghost")}

	_, err := e.apply(t, doc, checks.ApplyOptions{})
	r.ErrorIs(err, manifestapply.ErrUnknownCheckRef)
	r.Empty(e.channels(t), "nothing is written when a reference is unknown")
}

func TestApplyValidatesKeys(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)

	doc := manifest("prod")
	doc.Channels = []checks.ExportChannel{channel("Bad Slug")}
	_, err := e.apply(t, doc, checks.ApplyOptions{})
	r.ErrorIs(err, manifestapply.ErrInvalidManifest)

	doc = manifest("prod")
	doc.Channels = []checks.ExportChannel{channel("dup"), channel("dup")}
	_, err = e.apply(t, doc, checks.ApplyOptions{})
	r.ErrorIs(err, manifestapply.ErrInvalidManifest)
}

// TestApplyChannelSecretReferences is not parallel: it sets an environment variable.
func TestApplyChannelSecretReferences(t *testing.T) {
	r := require.New(t)
	e := setup(t)

	t.Setenv("ACME_NTFY_TOKEN", "tk_super_secret_value")

	doc := manifest("prod")
	ch := channel("alerts")
	ch.Settings["auth_token"] = "${env:ACME_NTFY_TOKEN}"
	doc.Channels = []checks.ExportChannel{ch}

	res := e.mustApply(t, doc, checks.ApplyOptions{})
	r.Equal(1, res.Created)

	rows := e.channels(t)
	r.Len(rows, 1)

	// The secret reaches the encrypted private column, never the public one.
	for _, value := range rows[0].Settings {
		r.NotEqual("tk_super_secret_value", value)
	}
	r.NotNil(rows[0].SettingsPrivate)

	// A second apply recognizes the stored secret: nothing to do.
	res = e.mustApply(t, doc, checks.ApplyOptions{})
	r.Equal(map[string]string{"alerts": checks.ApplyActionUnchanged}, actions(res, checks.KindChannel))

	// A rotated secret is an update whose plan never prints either value.
	t.Setenv("ACME_NTFY_TOKEN", "tk_rotated_value")

	res = e.mustApply(t, doc, checks.ApplyOptions{DryRun: true})
	r.Equal(map[string]string{"alerts": checks.ApplyActionUpdate}, actions(res, checks.KindChannel))

	for _, entry := range res.Plan {
		for _, change := range entry.Changes {
			r.NotContains(change.From+change.To, "tk_")
		}
	}

	// A reference that does not resolve fails before any write.
	doc.Channels[0].Settings["auth_token"] = "${env:NOT_ALLOWED}"
	_, err := e.apply(t, doc, checks.ApplyOptions{})
	r.ErrorIs(err, checks.ErrUnresolvedSecretRef)
}

// TestApplyChannelRefusesReferenceInPublicKey: a reference to a secret org
// parameter under a key the type does not declare secret would land, resolved,
// in the public settings column. Both the dry run and the apply refuse it,
// without echoing the value, and nothing is written.
func TestApplyChannelRefusesReferenceInPublicKey(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)
	ctx := t.Context()

	const leaked = "ps_leaked_value"

	r.NoError(e.db.SetOrgParameter(ctx, e.org.UID, paramkeys.StorageKey("acme_secret"), leaked, true))

	// Create path: an extra, undeclared key.
	doc := manifest("prod")
	ch := channel("alerts")
	ch.Settings["extra"] = "prefix-${param:acme_secret}"
	doc.Channels = []checks.ExportChannel{ch}

	for _, dry := range []bool{true, false} {
		_, err := e.apply(t, doc, checks.ApplyOptions{DryRun: dry})
		r.ErrorIs(err, manifestapply.ErrInvalidManifest)
		r.NotContains(err.Error(), leaked)
		r.Contains(err.Error(), "extra")
		r.Contains(err.Error(), "auth_token", "the error names the keys that take secrets")
	}

	r.Empty(e.channels(t))

	// Update path: a declared-public key of an existing channel.
	doc.Channels = []checks.ExportChannel{channel("alerts")}
	e.mustApply(t, doc, checks.ApplyOptions{})

	doc.Channels[0].Settings["topic"] = "${param:acme_secret}"

	for _, dry := range []bool{true, false} {
		res, err := e.apply(t, doc, checks.ApplyOptions{DryRun: dry})
		r.ErrorIs(err, manifestapply.ErrInvalidManifest)
		r.NotContains(err.Error(), leaked)
		r.Nil(res)
	}

	rows := e.channels(t)
	r.Len(rows, 1)
	r.Equal("alerts", rows[0].Settings["topic"])

	raw, err := json.Marshal(rows[0].Settings)
	r.NoError(err)
	r.NotContains(string(raw), leaked)
}

// TestApplyChannelPlainChangeStaysVisible: the masking does not hide an
// ordinary change of a non-secret key.
func TestApplyChannelPlainChangeStaysVisible(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)

	doc := manifest("prod")
	doc.Channels = []checks.ExportChannel{channel("alerts")}
	e.mustApply(t, doc, checks.ApplyOptions{})

	doc.Channels[0].Settings["topic"] = "ops-2"
	res := e.mustApply(t, doc, checks.ApplyOptions{DryRun: true})

	var found bool

	for _, entry := range res.Plan {
		for _, change := range entry.Changes {
			if change.Field == "settings.topic" {
				found = true

				r.Equal("alerts", change.From)
				r.Equal("ops-2", change.To)
			}
		}
	}

	r.True(found, "the topic change is in the plan")
}

// TestExportOmitsChannelSecretReference: after an apply with a reference under
// a declared secret key, the export carries neither the value nor the key.
func TestExportOmitsChannelSecretReference(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)
	ctx := t.Context()

	const secret = "ps_export_secret"

	r.NoError(e.db.SetOrgParameter(ctx, e.org.UID, paramkeys.StorageKey("ntfy_token"), secret, true))

	doc := manifest("prod")
	ch := channel("alerts")
	ch.Settings["auth_token"] = "${param:ntfy_token}"
	doc.Channels = []checks.ExportChannel{ch}
	e.mustApply(t, doc, checks.ApplyOptions{})

	exported, err := e.svc.Export(ctx, orgSlug)
	r.NoError(err)
	r.Len(exported.Channels, 1)
	r.NotContains(exported.Channels[0].Settings, "auth_token")

	raw, err := json.Marshal(exported)
	r.NoError(err)
	r.NotContains(string(raw), secret)
	r.NotContains(string(raw), "auth_token")
}

func TestExportBootstrapRoundTrip(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)
	ctx := context.Background()

	// A live org: a check, a channel and a window made without apply, plus a page.
	_, err := e.svc.Export(ctx, "missing")
	r.Error(err)

	doc := manifest("seed")
	doc.Checks = []checks.ExportCheck{check("web")}
	doc.StatusPages = []checks.ExportStatusPage{page("public",
		checks.ExportStatusPageSection{Slug: "core", Name: "Core", Checks: []string{"web"}})}
	e.mustApply(t, doc, checks.ApplyOptions{})

	conn := models.NewIntegration(e.org.UID, models.ConnectionTypeNtfy, "Ops Alerts")
	conn.Settings = models.JSONMap{"topic": "ops"}
	r.NoError(e.db.CreateChannel(ctx, conn))

	win := models.NewMaintenanceWindow(e.org.UID, "Nightly Patching", windowStart(), windowStart().Add(time.Hour))
	r.NoError(e.db.CreateMaintenanceWindow(ctx, win))

	exported, err := e.svc.Export(ctx, orgSlug)
	r.NoError(err)
	r.Len(exported.Channels, 1)
	r.Equal("ops-alerts", exported.Channels[0].Slug)
	r.Len(exported.MaintenanceWindows, 1)
	r.Equal("nightly-patching", exported.MaintenanceWindows[0].Slug)
	r.Len(exported.StatusPages, 1)

	// The exported manifest applies back without creating duplicates.
	exported.Version = 2
	exported.Organization = "bootstrap"

	res := e.mustApply(t, exported, checks.ApplyOptions{})
	r.Zero(res.Created, "bootstrap manifest adopts what exists")
	r.Len(e.channels(t), 1)
	r.Len(e.windows(t), 1)
	r.Len(e.pages(t), 1)

	// And once adopted it is idempotent.
	exported2, err := e.svc.Export(ctx, orgSlug)
	r.NoError(err)

	exported2.Organization = "bootstrap"
	res = e.mustApply(t, exported2, checks.ApplyOptions{})
	r.Zero(res.Created)
	r.Zero(res.Updated)
}

// TestApplyPublishesWindowOnManifestPage covers spec 2026-12-01-03: a window
// names the pages it is published on by slug (a page created by the same
// manifest included), the export round-trips them, and an unknown slug is
// refused.
func TestApplyPublishesWindowOnManifestPage(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)

	doc := manifest("prod")
	win := window("nightly")
	win.StatusPages = []string{"public"}
	doc.MaintenanceWindows = []checks.ExportMaintenanceWindow{win}
	pg := page("public")
	days := 14
	pg.MaintenancePastDays = &days
	doc.StatusPages = []checks.ExportStatusPage{pg}

	res := e.mustApply(t, doc, checks.ApplyOptions{})
	r.Empty(res.Errors)

	windows := e.windows(t)
	r.Len(windows, 1)

	pageUIDs, err := e.db.ListMaintenanceWindowStatusPageUIDs(t.Context(), windows[0].UID)
	r.NoError(err)
	r.Len(pageUIDs, 1)
	r.Equal(14, e.pages(t)[0].MaintenancePastDays)

	exported, err := e.svc.Export(t.Context(), orgSlug)
	r.NoError(err)
	r.Equal([]string{"public"}, exported.MaintenanceWindows[0].StatusPages)
	r.Equal(14, *exported.StatusPages[0].MaintenancePastDays)

	// Re-applying the same manifest changes nothing.
	again := e.mustApply(t, doc, checks.ApplyOptions{})
	r.Zero(again.Created)
	r.Zero(again.Updated)

	// A non-nil empty list unpublishes.
	doc.MaintenanceWindows[0].StatusPages = []string{}
	e.mustApply(t, doc, checks.ApplyOptions{})

	pageUIDs, err = e.db.ListMaintenanceWindowStatusPageUIDs(t.Context(), windows[0].UID)
	r.NoError(err)
	r.Empty(pageUIDs)

	doc.MaintenanceWindows[0].StatusPages = []string{"nope"}
	_, err = e.apply(t, doc, checks.ApplyOptions{})
	r.Error(err)
}

// TestApplySectionColumnsRoundTrip covers spec 2026-12-03-04: settings.columns
// survives apply then export then re-import, a section without settings keeps
// the default, and an import without settings leaves a stored value alone.
func TestApplySectionColumnsRoundTrip(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)
	ctx := context.Background()

	three := 3
	doc := manifest("cols")
	doc.Checks = []checks.ExportCheck{check("web")}
	doc.StatusPages = []checks.ExportStatusPage{page("public",
		checks.ExportStatusPageSection{
			Slug: "wide", Name: "Wide", Checks: []string{"web"},
			Settings: &checks.ExportSectionSettings{Columns: &three},
		},
		checks.ExportStatusPageSection{Slug: "plain", Name: "Plain"})}
	e.mustApply(t, doc, checks.ApplyOptions{})

	pageRow, err := e.db.GetStatusPageBySlug(ctx, e.org.UID, "public")
	r.NoError(err)

	stored := func() map[string]int {
		sections, errList := e.db.ListStatusPageSections(ctx, pageRow.UID)
		r.NoError(errList)

		out := map[string]int{}
		for _, section := range sections {
			out[section.Slug] = section.Settings.EffectiveColumns()
		}

		return out
	}

	r.Equal(map[string]int{"wide": 3, "plain": 1}, stored())

	exported, err := e.svc.Export(ctx, orgSlug)
	r.NoError(err)
	r.Len(exported.StatusPages, 1)
	r.Len(exported.StatusPages[0].Sections, 2)
	r.Equal(&checks.ExportSectionSettings{Columns: &three}, exported.StatusPages[0].Sections[0].Settings)
	r.Nil(exported.StatusPages[0].Sections[1].Settings, "an unset section exports no settings")

	exported.Organization = "cols"
	res := e.mustApply(t, exported, checks.ApplyOptions{})
	r.Zero(res.Created)
	r.Zero(res.Updated, "the exported manifest is a no-op")

	// A change of columns is an update; leaving settings out keeps the value.
	two := 2
	exported.StatusPages[0].Sections[0].Settings = &checks.ExportSectionSettings{Columns: &two}
	e.mustApply(t, exported, checks.ApplyOptions{})
	r.Equal(2, stored()["wide"])

	exported.StatusPages[0].Sections[0].Settings = nil
	e.mustApply(t, exported, checks.ApplyOptions{})
	r.Equal(2, stored()["wide"], "no settings in the manifest leaves the stored value")
}

// TestApplySectionCollapsedRoundTrip covers spec 2026-12-03-05: the collapsed
// state travels inside settings, in both directions.
func TestApplySectionCollapsedRoundTrip(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)
	ctx := context.Background()

	yes := true
	doc := manifest("fold")
	doc.StatusPages = []checks.ExportStatusPage{page("public",
		checks.ExportStatusPageSection{
			Slug: "folded", Name: "Folded", Settings: &checks.ExportSectionSettings{CollapsedByDefault: &yes},
		},
		checks.ExportStatusPageSection{Slug: "plain", Name: "Plain"})}
	e.mustApply(t, doc, checks.ApplyOptions{})

	pageRow, err := e.db.GetStatusPageBySlug(ctx, e.org.UID, "public")
	r.NoError(err)

	sections, err := e.db.ListStatusPageSections(ctx, pageRow.UID)
	r.NoError(err)

	collapsed := map[string]bool{}
	for _, section := range sections {
		collapsed[section.Slug] = section.IsCollapsedByDefault()
	}

	r.Equal(map[string]bool{"folded": true, "plain": false}, collapsed)

	exported, err := e.svc.Export(ctx, orgSlug)
	r.NoError(err)
	r.Equal(&checks.ExportSectionSettings{CollapsedByDefault: &yes}, exported.StatusPages[0].Sections[0].Settings)
	r.Nil(exported.StatusPages[0].Sections[1].Settings)

	exported.Organization = "fold"
	res := e.mustApply(t, exported, checks.ApplyOptions{})
	r.Zero(res.Created)
	r.Zero(res.Updated, "the exported manifest is a no-op")

	// Opening a folded section is a change: a dry run reports it and writes
	// nothing, the real apply stores it.
	no := false
	exported.StatusPages[0].Sections[0].Settings = &checks.ExportSectionSettings{CollapsedByDefault: &no}

	res = e.mustApply(t, exported, checks.ApplyOptions{DryRun: true})
	r.NotZero(res.Updated, "a dry run reports the change")

	sections, err = e.db.ListStatusPageSections(ctx, pageRow.UID)
	r.NoError(err)
	r.True(sections[0].IsCollapsedByDefault(), "a dry run mutates nothing")

	e.mustApply(t, exported, checks.ApplyOptions{})

	sections, err = e.db.ListStatusPageSections(ctx, pageRow.UID)
	r.NoError(err)

	for _, section := range sections {
		r.False(section.IsCollapsedByDefault(), section.Slug)
	}
}

// TestApplyLeavesAggregateResourcesAlone covers spec 2026-12-06-02: an
// aggregate component is not described by the manifest, so applying it (and
// exporting the page) leaves the aggregate and its members untouched, as it
// does group resources.
func TestApplyLeavesAggregateResourcesAlone(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)
	ctx := context.Background()

	doc := manifest("agg")
	doc.Checks = []checks.ExportCheck{check("web"), check("api")}
	doc.StatusPages = []checks.ExportStatusPage{page("public",
		checks.ExportStatusPageSection{Slug: "core", Name: "Core", Checks: []string{"web"}})}
	e.mustApply(t, doc, checks.ApplyOptions{})

	pageRow, err := e.db.GetStatusPageBySlug(ctx, e.org.UID, "public")
	r.NoError(err)

	sections, err := e.db.ListStatusPageSections(ctx, pageRow.UID)
	r.NoError(err)
	r.Len(sections, 1)

	api, err := e.db.GetCheckByUidOrSlug(ctx, e.org.UID, "api")
	r.NoError(err)

	name := "Core services"
	aggregate := models.NewStatusPageAggregateResource(sections[0].UID,
		&models.ResourceSelector{CheckUIDs: []string{api.UID}}, 9)
	aggregate.PublicName = &name
	r.NoError(e.db.CreateStatusPageResource(ctx, aggregate))
	r.NoError(e.db.UpdateStatusPageResourceMembers(ctx, aggregate.UID, []string{api.UID}, nil))

	e.mustApply(t, doc, checks.ApplyOptions{})

	stored, err := e.db.GetStatusPageResource(ctx, sections[0].UID, aggregate.UID)
	r.NoError(err)
	r.True(stored.IsAggregate())
	r.Equal(name, *stored.PublicName)

	members, err := e.db.ListStatusPageResourceMembers(ctx, []string{aggregate.UID}, false)
	r.NoError(err)
	r.Equal([]string{api.UID}, members[aggregate.UID])

	exported, err := e.svc.Export(ctx, orgSlug)
	r.NoError(err)
	r.Len(exported.StatusPages, 1)
	r.Equal([]string{"web"}, exported.StatusPages[0].Sections[0].Checks)
}

// TestApplyRefreshInterval covers spec 2026-12-12-01: a manifest sets a page's
// refresh interval on create and on update, the export carries it, and omits it
// when it is the default (30).
func TestApplyRefreshInterval(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)

	doc := manifest("prod")
	pg := page("public")
	off := 0
	pg.RefreshIntervalSeconds = &off
	doc.StatusPages = []checks.ExportStatusPage{pg}

	res := e.mustApply(t, doc, checks.ApplyOptions{})
	r.Empty(res.Errors)
	r.Zero(e.pages(t)[0].RefreshIntervalSeconds)

	exported, err := e.svc.Export(t.Context(), orgSlug)
	r.NoError(err)
	r.NotNil(exported.StatusPages[0].RefreshIntervalSeconds)
	r.Zero(*exported.StatusPages[0].RefreshIntervalSeconds)

	// Update to 300, then back to the default: the export omits the default.
	five := 300
	doc.StatusPages[0].RefreshIntervalSeconds = &five
	res = e.mustApply(t, doc, checks.ApplyOptions{})
	r.Empty(res.Errors)
	r.Equal(300, e.pages(t)[0].RefreshIntervalSeconds)

	def := 30
	doc.StatusPages[0].RefreshIntervalSeconds = &def
	res = e.mustApply(t, doc, checks.ApplyOptions{})
	r.Empty(res.Errors)

	exported, err = e.svc.Export(t.Context(), orgSlug)
	r.NoError(err)
	r.Nil(exported.StatusPages[0].RefreshIntervalSeconds)
}

// TestApplyChannelAuditStream covers channels[].auditStream (spec
// 2026-12-16-02): a manifest enabling a stream, a second apply is a no-op, a
// change of categories is planned like any field, the export round-trips,
// and secretHeaders take a reference.
func TestApplyChannelAuditStream(t *testing.T) {
	r := require.New(t)
	e := setup(t)
	ctx := t.Context()

	t.Setenv("ACME_NTFY_TOKEN", "Splunk tk_collector")

	doc := manifest("siem")
	doc.Channels = []checks.ExportChannel{{
		Slug: "siem", Name: "SIEM", Type: "webhook",
		Settings: map[string]any{
			"url":           "https://siem.acme.example/hook",
			"secretHeaders": map[string]any{"Authorization": "${env:ACME_NTFY_TOKEN}"},
		},
		AuditStream: &checks.ExportAuditStream{Enabled: true, Categories: []string{"member", "auth"}},
	}}

	res := e.mustApply(t, doc, checks.ApplyOptions{})
	r.Equal(1, res.Created)

	rows := e.channels(t)
	r.Len(rows, 1)

	stream, err := e.db.GetAuditStreamByIntegration(ctx, rows[0].UID)
	r.NoError(err)
	r.True(stream.Enabled)
	r.Equal([]string{"auth", "member"}, stream.Categories)
	r.NotContains(rows[0].Settings, "secretHeaders")

	res = e.mustApply(t, doc, checks.ApplyOptions{})
	r.Equal(map[string]string{"siem": checks.ApplyActionUnchanged}, actions(res, checks.KindChannel))

	doc.Channels[0].AuditStream.Categories = []string{"auth"}
	res = e.mustApply(t, doc, checks.ApplyOptions{DryRun: true})
	r.Equal(map[string]string{"siem": checks.ApplyActionUpdate}, actions(res, checks.KindChannel))

	var fields []string
	for _, entry := range res.Plan {
		for _, change := range entry.Changes {
			fields = append(fields, change.Field)
		}
	}

	r.Equal([]string{"auditStream.categories"}, fields)

	exported, err := e.svc.Export(ctx, orgSlug)
	r.NoError(err)
	r.Len(exported.Channels, 1)
	r.Equal(&checks.ExportAuditStream{Enabled: true, Categories: []string{"auth", "member"}},
		exported.Channels[0].AuditStream)
	r.NotContains(exported.Channels[0].Settings, "secretHeaders")

	// Disabling through the manifest, then the same manifest again.
	doc.Channels[0].AuditStream = &checks.ExportAuditStream{Enabled: false}
	res = e.mustApply(t, doc, checks.ApplyOptions{})
	r.Equal(1, res.Updated)

	res = e.mustApply(t, doc, checks.ApplyOptions{})
	r.Equal(map[string]string{"siem": checks.ApplyActionUnchanged}, actions(res, checks.KindChannel))
}

// TestApplyChannelOTLPLogs: sp apply accepts an otlp-logs channel (spec
// 2026-12-16-05 §1), it streams with the default categories, a second apply
// is a no-op and the export round-trips without the sealed header.
func TestApplyChannelOTLPLogs(t *testing.T) {
	r := require.New(t)
	e := setup(t)
	ctx := t.Context()

	t.Setenv("ACME_NTFY_TOKEN", "Api-Token tk_collector")

	doc := manifest("collector")
	doc.Channels = []checks.ExportChannel{{
		Slug: "collector", Name: "Collector", Type: "otlp-logs",
		Settings: map[string]any{
			"url":           "https://otel.acme.example/v1/logs",
			"secretHeaders": map[string]any{"Authorization": "${env:ACME_NTFY_TOKEN}"},
		},
	}}

	res := e.mustApply(t, doc, checks.ApplyOptions{})
	r.Equal(1, res.Created)

	rows := e.channels(t)
	r.Len(rows, 1)
	r.Equal(models.ConnectionTypeOTLPLogs, rows[0].Type)
	r.NotContains(rows[0].Settings, "secretHeaders")

	stream, err := e.db.GetAuditStreamByIntegration(ctx, rows[0].UID)
	r.NoError(err)
	r.True(stream.Enabled)

	res = e.mustApply(t, doc, checks.ApplyOptions{})
	r.Equal(map[string]string{"collector": checks.ApplyActionUnchanged}, actions(res, checks.KindChannel))

	exported, err := e.svc.Export(ctx, orgSlug)
	r.NoError(err)
	r.Len(exported.Channels, 1)
	r.Equal("otlp-logs", exported.Channels[0].Type)
	r.NotContains(exported.Channels[0].Settings, "secretHeaders")
	r.NotNil(exported.Channels[0].AuditStream)
	r.True(exported.Channels[0].AuditStream.Enabled)
}

// TestApplyChannelSyslog: sp apply accepts a syslog channel (spec 2026-12-16-06
// §1), it streams with the default categories and the export round-trips
// without the sealed client key.
func TestApplyChannelSyslog(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)
	ctx := t.Context()

	doc := manifest("siem")
	doc.Channels = []checks.ExportChannel{{
		Slug: "siem", Name: "SIEM", Type: "syslog",
		Settings: map[string]any{"host": "siem.acme.example", "transport": "tcp", "facility": "local4"},
	}}

	res := e.mustApply(t, doc, checks.ApplyOptions{})
	r.Equal(1, res.Created)

	rows := e.channels(t)
	r.Len(rows, 1)
	r.Equal(models.ConnectionTypeSyslog, rows[0].Type)

	stream, err := e.db.GetAuditStreamByIntegration(ctx, rows[0].UID)
	r.NoError(err)
	r.True(stream.Enabled)

	res = e.mustApply(t, doc, checks.ApplyOptions{})
	r.Equal(map[string]string{"siem": checks.ApplyActionUnchanged}, actions(res, checks.KindChannel))

	exported, err := e.svc.Export(ctx, orgSlug)
	r.NoError(err)
	r.Len(exported.Channels, 1)
	r.Equal("syslog", exported.Channels[0].Type)
	r.Equal("local4", exported.Channels[0].Settings["facility"])
}

// webhookChannel builds a generic-webhook channel entry with a credential URL
// (its path and query carry the token).
func webhookChannel(url string) checks.ExportChannel {
	return checks.ExportChannel{
		Slug: "hooks", Name: "Hooks hooks", Type: "webhook",
		Settings: map[string]any{"url": url},
	}
}

// TestExportMasksCredentialWebhookURL: the export shows only the scheme and
// host of a credential webhook URL, never its token-bearing path or query.
func TestExportMasksCredentialWebhookURL(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)
	ctx := t.Context()

	const url = "https://hooks.internal.example/api/v1/ingest?token=super_secret_token"

	doc := manifest("prod")
	doc.Channels = []checks.ExportChannel{webhookChannel(url)}
	e.mustApply(t, doc, checks.ApplyOptions{})

	exported, err := e.svc.Export(ctx, orgSlug)
	r.NoError(err)
	r.Len(exported.Channels, 1)
	r.Equal("https://hooks.internal.example/…", exported.Channels[0].Settings["url"])

	raw, err := json.Marshal(exported)
	r.NoError(err)
	r.NotContains(string(raw), "super_secret_token")
}

// TestExportMasksDiscordWebhookURL: the same masking applies to the
// webhook_url key of the chat types.
func TestExportMasksDiscordWebhookURL(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)
	ctx := t.Context()

	// Insert the channel directly: a Discord URL is validated against the
	// Discord host at apply time, which is not what is under test here.
	conn := models.NewIntegration(e.org.UID, models.ConnectionTypeDiscord, "Pings")
	conn.Settings = models.JSONMap{"webhook_url": "https://discord.com/api/webhooks/12345/abc_secret_suffix"}
	r.NoError(e.db.CreateChannel(ctx, conn))

	exported, err := e.svc.Export(ctx, orgSlug)
	r.NoError(err)
	r.Len(exported.Channels, 1)
	r.Equal("https://discord.com/…", exported.Channels[0].Settings["webhook_url"])
	r.NotContains(exported.Channels[0].Settings["webhook_url"], "abc_secret_suffix")
}

// TestExportWebhookURLRoundTrip: applying the exported manifest back is a
// no-op — the masked URL stands for the stored one, it is not a change.
func TestExportWebhookURLRoundTrip(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)
	ctx := t.Context()

	const url = "https://hooks.internal.example/api/v1/ingest?token=super_secret_token"

	doc := manifest("prod")
	doc.Channels = []checks.ExportChannel{webhookChannel(url)}
	e.mustApply(t, doc, checks.ApplyOptions{})

	exported, err := e.svc.Export(ctx, orgSlug)
	r.NoError(err)
	exported.Organization = "prod"

	res := e.mustApply(t, exported, checks.ApplyOptions{})
	r.Equal(map[string]string{"hooks": checks.ApplyActionUnchanged}, actions(res, checks.KindChannel))
	r.Zero(res.Created)
	r.Zero(res.Updated)

	rows := e.channels(t)
	r.Len(rows, 1)
	r.Equal(url, rows[0].Settings["url"], "the stored URL keeps its token")
}

// TestApplyWebhookURLRef: a ${env:} reference under the credential URL key is
// accepted and stores the resolved URL; a later export masks it again.
func TestApplyWebhookURLRef(t *testing.T) {
	r := require.New(t)
	e := setup(t)

	// setup allows ACME_NTFY_TOKEN; a webhook URL key needs its own allow.
	t.Setenv("ACME_WEBHOOK_URL", "https://hooks.internal.example/from-env?token=abc")

	doc := manifest("prod")
	ch := webhookChannel("${env:ACME_WEBHOOK_URL}")
	doc.Channels = []checks.ExportChannel{ch}

	// The env allow-list in setup() permits ACME_WEBHOOK_URL, so the
	// reference resolves and the create succeeds.
	res, err := e.apply(t, doc, checks.ApplyOptions{})
	r.NoError(err)
	r.Equal(1, res.Created)

	rows := e.channels(t)
	r.Len(rows, 1)
	r.Equal("https://hooks.internal.example/from-env?token=abc", rows[0].Settings["url"])

	exported, err := e.svc.Export(t.Context(), orgSlug)
	r.NoError(err)
	r.Equal("https://hooks.internal.example/…", exported.Channels[0].Settings["url"])
}

// TestApplyRejectsMaskedURLOnCreate: a fresh org cannot bootstrap a channel
// from the masked literal; the error names the key and points at references.
func TestApplyRejectsMaskedURLOnCreate(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setup(t)

	doc := manifest("prod")
	doc.Channels = []checks.ExportChannel{webhookChannel("https://hooks.internal.example/…")}

	_, err := e.apply(t, doc, checks.ApplyOptions{DryRun: true})
	r.ErrorIs(err, manifestapply.ErrInvalidManifest)
	r.Contains(err.Error(), "settings.url")
	r.Contains(err.Error(), "${env:}")

	_, err = e.apply(t, doc, checks.ApplyOptions{})
	r.ErrorIs(err, manifestapply.ErrInvalidManifest)
	r.Empty(e.channels(t))
}

const (
	headerAuthorization = "Authorization"
	headerSource        = "X-Source"
	storedAuthorization = "Bearer stored-credential"
	maskedHeader        = "…"
)

// headersChannel builds a generic-webhook channel entry with plain headers.
func headersChannel(headers map[string]any) checks.ExportChannel {
	ch := webhookChannel("https://hooks.internal.example/ingest")
	ch.Settings["headers"] = headers

	return ch
}

// setupHeaders applies a webhook with two plain headers under manifest "prod".
func setupHeaders(t *testing.T) *env {
	t.Helper()

	e := setup(t)
	doc := manifest("prod")
	doc.Channels = []checks.ExportChannel{headersChannel(map[string]any{
		headerAuthorization: storedAuthorization, headerSource: "solidping",
	})}
	e.mustApply(t, doc, checks.ApplyOptions{})

	return e
}

func (e *env) storedHeaders(t *testing.T) any {
	t.Helper()

	rows := e.channels(t)
	require.Len(t, rows, 1)

	return rows[0].Settings["headers"]
}

// TestExportMasksWebhookHeaderValues: regression for spec 2026-12-24-02. The
// plain headers of a webhook can carry an Authorization: the export keeps the
// names and never the values, and leaves the other settings as stored.
func TestExportMasksWebhookHeaderValues(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setupHeaders(t)
	ctx := t.Context()

	conn := models.NewIntegration(e.org.UID, models.ConnectionTypeNtfy, "Plain")
	conn.Settings = models.JSONMap{"topic": "ops-visible"}
	r.NoError(e.db.CreateChannel(ctx, conn))

	exported, err := e.svc.Export(ctx, orgSlug)
	r.NoError(err)

	raw, err := json.Marshal(exported)
	r.NoError(err)
	r.Contains(string(raw), headerAuthorization)
	r.NotContains(string(raw), "stored-credential")
	r.Contains(string(raw), "ops-visible", "a setting that is not a credential is exported as stored")

	for _, ch := range exported.Channels {
		if ch.Type == "webhook" {
			r.Equal(map[string]any{headerAuthorization: maskedHeader, headerSource: maskedHeader},
				ch.Settings["headers"])
		}
	}
}

// TestApplyPlanMasksWebhookHeaderValues: regression for spec 2026-12-24-02. A
// plan never prints the old nor the new value of a header; the real apply
// stores the new one.
func TestApplyPlanMasksWebhookHeaderValues(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setupHeaders(t)

	doc := manifest("prod")
	doc.Channels = []checks.ExportChannel{headersChannel(map[string]any{headerAuthorization: "Bearer next-credential"})}

	res := e.mustApply(t, doc, checks.ApplyOptions{DryRun: true})
	r.Len(res.Plan, 1)
	r.Equal([]checks.CheckFieldChange{{Field: "settings.headers", From: "***", To: "***"}}, res.Plan[0].Changes)

	raw, err := json.Marshal(res)
	r.NoError(err)
	r.NotContains(string(raw), "-credential")

	e.mustApply(t, doc, checks.ApplyOptions{})
	r.Equal(map[string]any{headerAuthorization: "Bearer next-credential"}, e.storedHeaders(t))
}

// TestExportWebhookHeadersRoundTrip: applying an export back is a no-op.
func TestExportWebhookHeadersRoundTrip(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := setupHeaders(t)
	before := e.storedHeaders(t)

	exported, err := e.svc.Export(t.Context(), orgSlug)
	r.NoError(err)

	exported.Organization = "prod"

	res := e.mustApply(t, exported, checks.ApplyOptions{})
	r.Equal(map[string]string{"hooks": checks.ApplyActionUnchanged}, actions(res, checks.KindChannel))
	r.Equal(before, e.storedHeaders(t))
}

// TestApplyMixesMaskedAndRealHeaders: the mask is resolved per header, and
// without regard to the case of the name.
func TestApplyMixesMaskedAndRealHeaders(t *testing.T) {
	t.Parallel()

	for _, name := range []string{headerAuthorization, "authorization"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			e := setupHeaders(t)

			doc := manifest("prod")
			doc.Channels = []checks.ExportChannel{headersChannel(map[string]any{
				name: maskedHeader, headerSource: "acme",
			})}

			res := e.mustApply(t, doc, checks.ApplyOptions{})
			r.Equal(1, res.Updated)
			r.Equal(map[string]any{name: storedAuthorization, headerSource: "acme"}, e.storedHeaders(t))
		})
	}
}

// TestApplyRefusesMaskedHeaderWithoutStoredValue: the mask is never written,
// neither on a create nor on an update.
func TestApplyRefusesMaskedHeaderWithoutStoredValue(t *testing.T) {
	t.Parallel()

	refused := func(t *testing.T, e *env, ch checks.ExportChannel, setting string) {
		t.Helper()
		r := require.New(t)

		doc := manifest("prod")
		doc.Channels = []checks.ExportChannel{ch}

		for _, dry := range []bool{true, false} {
			_, err := e.apply(t, doc, checks.ApplyOptions{DryRun: dry})
			r.ErrorIs(err, manifestapply.ErrInvalidManifest)
			r.ErrorContains(err, setting)
			r.ErrorContains(err, "give a real value")
			r.ErrorContains(err, "secretHeaders")
		}
	}

	t.Run("create", func(t *testing.T) {
		t.Parallel()
		e := setup(t)

		refused(t, e, headersChannel(map[string]any{headerAuthorization: maskedHeader}),
			"settings.headers.Authorization")
		require.Empty(t, e.channels(t))
	})

	t.Run("update", func(t *testing.T) {
		t.Parallel()
		e := setupHeaders(t)
		before := e.storedHeaders(t)

		refused(t, e, headersChannel(map[string]any{headerSource: "acme", "X-Api-Key": maskedHeader}),
			"settings.headers.X-Api-Key")
		require.Equal(t, before, e.storedHeaders(t))
	})

	// The masked line of an export, moved by hand to secretHeaders.
	t.Run("moved to secretHeaders", func(t *testing.T) {
		t.Parallel()
		e := setupHeaders(t)
		before := e.storedHeaders(t)
		sealed := e.channels(t)[0].SettingsPrivate

		ch := webhookChannel("https://hooks.internal.example/ingest")
		ch.Settings["secretHeaders"] = map[string]any{headerAuthorization: maskedHeader}

		refused(t, e, ch, "settings.secretHeaders.Authorization")
		require.Equal(t, before, e.storedHeaders(t))
		require.Equal(t, sealed, e.channels(t)[0].SettingsPrivate)
	})
}

// TestApplyRefusesReferenceInPlainHeader: a reference belongs in
// secretHeaders, and the error says so.
func TestApplyRefusesReferenceInPlainHeader(t *testing.T) {
	r := require.New(t)
	e := setup(t)

	t.Setenv("ACME_NTFY_TOKEN", "tk_header_value")

	doc := manifest("prod")
	doc.Channels = []checks.ExportChannel{headersChannel(map[string]any{headerAuthorization: "${env:ACME_NTFY_TOKEN}"})}

	_, err := e.apply(t, doc, checks.ApplyOptions{})
	r.ErrorIs(err, manifestapply.ErrInvalidManifest)
	r.ErrorContains(err, "move a header that takes a reference from headers to secretHeaders")
	r.NotContains(err.Error(), "tk_header_value")
	r.Empty(e.channels(t))
}
