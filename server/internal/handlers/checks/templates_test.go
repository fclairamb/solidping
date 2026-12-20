package checks_test

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/checkversion"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/checkrunnow"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/handlers/labels"
	"github.com/fclairamb/solidping/server/internal/handlers/manifestapply"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/mcp"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/testsupport"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
)

// Check templates (spec 2026-12-17-30), on both engines.

const portTemplatesPG = 15993

type templateFixture struct {
	svc   *checks.Service
	db    db.Service
	org   *models.Organization
	other *models.Organization
	ctx   context.Context //nolint:containedctx // the caller's identity, for the whole suite
	user  *models.User
	ent   *entcore.Service
	creds credentials.Service
}

func newTemplateFixture(t *testing.T, dbSvc db.Service) *templateFixture {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	other := models.NewOrganization("acme-other", "Acme Other")
	r.NoError(dbSvc.CreateOrganization(ctx, other))

	user := models.NewUser("alice@acme.com")
	r.NoError(dbSvc.CreateUser(ctx, user))
	r.NoError(dbSvc.CreateOrganizationMember(ctx, models.NewOrganizationMember(org.UID, user.UID, models.MemberRoleAdmin)))

	creds, err := credentials.NewService(newKEK(t), newMemDEKStore())
	r.NoError(err)

	ent := entcore.NewService(dbSvc, entcore.DefaultsFor(config.DeploymentModeSelfHosted), 0)

	callerCtx := context.WithValue(ctx, base.ContextKeyClaims, &auth.Claims{UserUID: user.UID})
	callerCtx = audit.WithUser(callerCtx, user.UID, models.ActorTypeUser)

	return &templateFixture{
		svc: checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), creds, ent),
		db:  dbSvc, org: org, other: other, ctx: callerCtx, user: user, ent: ent, creds: creds,
	}
}

func (f *templateFixture) createJS(t *testing.T, slug string) checks.CheckResponse {
	t.Helper()

	created, err := f.svc.CreateCheck(f.ctx, f.org.Slug, checks.CreateCheckRequest{
		Name: "Keycloak login", Slug: slug, Type: "js", Period: strPtr("00:05:00"),
		Config: map[string]any{
			"script":  "const r = http.get(env.BASE_URL); return { status: 'up' };",
			"env":     map[string]any{"BASE_URL": "https://sso.acme.com", "REALM": "main"},
			"secrets": map[string]any{"PASSWORD": "js-secret"},
		},
		Labels: map[string]string{"team": "sso"},
	})
	require.NoError(t, err)

	return created
}

func (f *templateFixture) createSSH(t *testing.T, slug string) checks.CheckResponse {
	t.Helper()

	created, err := f.svc.CreateCheck(f.ctx, f.org.Slug, checks.CreateCheckRequest{
		Name: "SSH box", Slug: slug, Type: "ssh",
		Config: map[string]any{"host": "a.acme.com", "username": "alice", "password": "ssh-secret"},
	})
	require.NoError(t, err)

	return created
}

func runTemplateSuite(t *testing.T, dbSvc db.Service) {
	t.Helper()

	f := newTemplateFixture(t, dbSvc)

	t.Run("save as template copies no secret", func(t *testing.T) { testSaveAsTemplate(t, f) })
	t.Run("a template never runs", func(t *testing.T) { testTemplateCannotRun(t, f) })
	t.Run("templates are left out", func(t *testing.T) { testTemplatesLeftOut(t, f) })
	t.Run("reserved label guard", func(t *testing.T) { testReservedLabelGuard(t, f) })
	t.Run("create from template", func(t *testing.T) { testCreateFromTemplate(t, f) })
	t.Run("rename rewrites references", func(t *testing.T) { testRenameRewritesRefs(t, f) })
	t.Run("rename and its references share a transaction", func(t *testing.T) { testRenameSameTransaction(t, f) })
}

func testSaveAsTemplate(t *testing.T, f *templateFixture) {
	t.Helper()

	r := require.New(t)

	js := f.createJS(t, "save-js")
	tmpl, err := f.svc.SaveAsTemplate(f.ctx, f.org.Slug, js.UID, &checks.SaveAsTemplateRequest{})
	r.NoError(err)
	r.Equal("save-js-template", *tmpl.Slug)
	r.Equal("Keycloak login (template)", *tmpl.Name)
	r.False(*tmpl.Enabled)
	r.NotNil(tmpl.Template)
	r.Equal(models.TemplateVisibilityPrivate, tmpl.Template.Visibility)
	r.Equal([]string{"secrets.PASSWORD"}, tmpl.Template.ExpectedSecrets)
	r.Equal("sso", tmpl.Labels["team"])

	stored, err := f.db.GetCheck(f.ctx, f.org.UID, tmpl.UID)
	r.NoError(err)
	r.False(stored.Enabled)
	r.Nil(stored.ConfigPrivate)
	r.Equal(map[string]any{"PASSWORD": ""}, stored.Config["secrets"])
	r.NotContains(mustJSON(t, stored.Config), "js-secret")

	jobs, err := f.db.ListCheckJobsByCheckUID(f.ctx, tmpl.UID)
	r.NoError(err)
	r.Empty(jobs, "no job is ever materialized for a template")

	// The source is untouched and keeps running.
	source, err := f.db.GetCheck(f.ctx, f.org.UID, js.UID)
	r.NoError(err)
	r.True(source.Enabled)
	r.NotNil(source.ConfigPrivate)

	ssh := f.createSSH(t, "save-ssh")
	sshTmpl, err := f.svc.SaveAsTemplate(f.ctx, f.org.Slug, ssh.UID, &checks.SaveAsTemplateRequest{
		Name: strPtr("SSH template"), Slug: strPtr("ssh-tmpl"), Description: strPtr("Fill in the password"),
	})
	r.NoError(err)
	r.Equal("ssh-tmpl", *sshTmpl.Slug)
	r.Equal([]string{"password"}, sshTmpl.Template.ExpectedSecrets)

	storedSSH, err := f.db.GetCheck(f.ctx, f.org.UID, sshTmpl.UID)
	r.NoError(err)
	r.Nil(storedSSH.ConfigPrivate)
	r.Empty(storedSSH.Config["password"])
	r.NotContains(mustJSON(t, storedSSH.Config), "ssh-secret")

	// Refusals: a template, a passive check.
	_, err = f.svc.SaveAsTemplate(f.ctx, f.org.Slug, tmpl.UID, nil)
	r.ErrorIs(err, checks.ErrAlreadyTemplate)

	heartbeat, err := f.svc.CreateCheck(f.ctx, f.org.Slug, checks.CreateCheckRequest{
		Slug: "save-heartbeat", Type: "heartbeat", Config: map[string]any{},
	})
	r.NoError(err)

	_, err = f.svc.SaveAsTemplate(f.ctx, f.org.Slug, heartbeat.UID, nil)
	r.ErrorIs(err, checks.ErrTemplateNotAllowed)

	_, err = f.svc.SaveAsTemplate(f.ctx, f.org.Slug, "missing", nil)
	r.ErrorIs(err, checks.ErrCheckNotFound)
}

func testTemplateCannotRun(t *testing.T, f *templateFixture) {
	t.Helper()

	r := require.New(t)

	tmpl := f.template(t, "run-js")
	enable := true

	_, err := f.svc.UpdateCheck(f.ctx, f.org.Slug, tmpl.UID, &checks.UpdateCheckRequest{Enabled: &enable})
	r.ErrorIs(err, checks.ErrTemplateCannotRun)

	bulk, err := f.svc.BulkUpdateChecks(f.ctx, f.org.Slug, &checks.BulkUpdateChecksRequest{
		CheckUIDs: []string{tmpl.UID}, Changes: json.RawMessage(`{"enabled": true}`),
	})
	r.NoError(err)
	r.Empty(bulk.Data)
	r.Len(bulk.Skipped, 1)
	r.Equal(checks.BulkUpdateSkipRejected, bulk.Skipped[0].Reason)

	_, err = f.svc.CloneCheck(f.ctx, f.org.Slug, tmpl.UID, &checks.CloneCheckRequest{Enabled: &enable})
	r.ErrorIs(err, checks.ErrTemplateCannotRun)

	clone, err := f.svc.CloneCheck(f.ctx, f.org.Slug, tmpl.UID, &checks.CloneCheckRequest{})
	r.NoError(err)
	r.False(*clone.Enabled)
	r.NotNil(clone.Template, "the clone of a template is a template")

	// A write that sets a secret on a template is refused.
	_, err = f.svc.UpdateCheck(f.ctx, f.org.Slug, tmpl.UID, &checks.UpdateCheckRequest{
		Config: &map[string]any{"script": "return {}", "secrets": map[string]any{"PASSWORD": "leak"}},
	})
	r.ErrorIs(err, checks.ErrTemplateSecret)

	// A plain edit of a template is fine, and the GET then PATCH round trip
	// of its labels too.
	name := "Renamed template"
	labels := tmpl.Labels
	updated, err := f.svc.UpdateCheck(f.ctx, f.org.Slug, tmpl.UID, &checks.UpdateCheckRequest{
		Name: &name, Labels: &labels,
	})
	r.NoError(err)
	r.Equal(name, *updated.Name)

	runNow := checkrunnow.NewService(f.db, notifier.NewLocalEventNotifier(), clock.NewFake(time.Now()))
	_, err = runNow.RunNow(f.ctx, f.org.Slug, tmpl.UID)
	r.ErrorIs(err, checkrunnow.ErrTemplateCannotRun)
}

func (f *templateFixture) template(t *testing.T, slug string) checks.CheckResponse {
	t.Helper()

	source := f.createJS(t, slug)
	tmpl, err := f.svc.SaveAsTemplate(f.ctx, f.org.Slug, source.UID, &checks.SaveAsTemplateRequest{})
	require.NoError(t, err)

	return tmpl
}

func testTemplatesLeftOut(t *testing.T, f *templateFixture) {
	t.Helper()

	r := require.New(t)

	// A fresh org so the counts are exact.
	org := models.NewOrganization("acme-counts", "Acme Counts")
	r.NoError(f.db.CreateOrganization(f.ctx, org))
	member := models.NewOrganizationMember(org.UID, f.user.UID, models.MemberRoleAdmin)
	r.NoError(f.db.CreateOrganizationMember(f.ctx, member))

	source, err := f.svc.CreateCheck(f.ctx, org.Slug, checks.CreateCheckRequest{
		Slug: "count-ssh", Type: "ssh",
		Config: map[string]any{"host": "a.acme.com", "username": "alice", "password": "x"},
	})
	r.NoError(err)

	tmpl, err := f.svc.SaveAsTemplate(f.ctx, org.Slug, source.UID, nil)
	r.NoError(err)

	list, err := f.svc.ListChecks(f.ctx, org.Slug, checks.ListChecksOptions{})
	r.NoError(err)
	r.Equal([]string{source.UID}, uidsOf(list.Data), "the default list leaves templates out")

	yes := true
	list, err = f.svc.ListChecks(f.ctx, org.Slug, checks.ListChecksOptions{Template: &yes})
	r.NoError(err)
	r.Equal([]string{tmpl.UID}, uidsOf(list.Data), "?template=true lists the templates only")

	no := false
	list, err = f.svc.ListChecks(f.ctx, org.Slug, checks.ListChecksOptions{Template: &no})
	r.NoError(err)
	r.Equal([]string{source.UID}, uidsOf(list.Data))

	all := "all"
	everything, _, err := f.db.ListChecks(f.ctx, org.UID, &models.ListChecksFilter{Internal: &all})
	r.NoError(err)
	r.Len(everything, 2, "system callers asking for every row keep the templates")

	stats, err := f.svc.GetCheckStats(f.ctx, org.Slug)
	r.NoError(err)
	r.Equal(1, stats.Total, "stats leave templates out")

	rates, err := f.db.ListOrgCheckRates(f.ctx, org.UID)
	r.NoError(err)
	r.Len(rates, 1, "the quota and the check rate leave templates out")

	r.NoError(f.ent.Set(f.ctx, org.UID, entcore.Entitlements{
		Limits: entcore.Limits{MaxChecks: entcore.Int(2)},
		Source: models.EntitlementSourceAdmin,
	}, "user:test", ""))
	r.NoError(f.ent.CheckCreateAllowed(f.ctx, org.UID), "one of two slots used: the template does not count")

	r.True(db.IsTemplateCheck(f.ctx, f.db, tmpl.UID))
	r.False(db.IsTemplateCheck(f.ctx, f.db, source.UID))
}

func uidsOf(list []checks.CheckResponse) []string {
	out := make([]string, 0, len(list))
	for i := range list {
		out = append(out, list[i].UID)
	}

	return out
}

func testReservedLabelGuard(t *testing.T, f *templateFixture) {
	t.Helper()

	tmpl := f.template(t, "guard-js")
	plain := f.createSSH(t, "guard-ssh")

	reserved := map[string]string{models.TemplateLabelKey: models.TemplateVisibilityPrivate}
	empty := map[string]string{}
	changed := map[string]string{models.TemplateLabelKey: "listed", "team": "sso"}
	linkedLabel := map[string]string{models.TemplateLinkedLabelKey: "acme/guard-js-template"}

	cases := []struct {
		name  string
		write func() error
	}{
		{"create adds solidping-template", func() error {
			_, err := f.svc.CreateCheck(f.ctx, f.org.Slug, checks.CreateCheckRequest{
				Slug: "guard-new", Type: "ssh", Labels: reserved,
				Config: map[string]any{"host": "a.acme.com", "username": "alice", "password": "x"},
			})

			return err
		}},
		{"patch adds solidping-template", func() error {
			_, err := f.svc.UpdateCheck(f.ctx, f.org.Slug, plain.UID, &checks.UpdateCheckRequest{Labels: &reserved})

			return err
		}},
		{"patch adds solidping-template-linked", func() error {
			_, err := f.svc.UpdateCheck(f.ctx, f.org.Slug, plain.UID, &checks.UpdateCheckRequest{Labels: &linkedLabel})

			return err
		}},
		{"patch removes solidping-template", func() error {
			_, err := f.svc.UpdateCheck(f.ctx, f.org.Slug, tmpl.UID, &checks.UpdateCheckRequest{Labels: &empty})

			return err
		}},
		{"patch changes solidping-template", func() error {
			_, err := f.svc.UpdateCheck(f.ctx, f.org.Slug, tmpl.UID, &checks.UpdateCheckRequest{Labels: &changed})

			return err
		}},
		{"upsert creates with solidping-template", func() error {
			_, _, err := f.svc.UpsertCheck(f.ctx, f.org.Slug, "guard-upsert", &checks.UpsertCheckRequest{
				Name: "Guard upsert", Type: "ssh", Labels: reserved,
				Config: map[string]any{"host": "a.acme.com", "username": "alice", "password": "x"},
			})

			return err
		}},
		{"upsert updates with solidping-template", func() error {
			_, _, err := f.svc.UpsertCheck(f.ctx, f.org.Slug, "guard-ssh", &checks.UpsertCheckRequest{
				Name: "SSH box", Type: "ssh", Labels: reserved,
				Config: map[string]any{"host": "a.acme.com", "username": "alice"},
			})

			return err
		}},
		{"create from template with a reserved label", func() error {
			_, err := f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
				Template:           "acme/guard-js-template",
				CreateCheckRequest: checks.CreateCheckRequest{Labels: linkedLabel},
			})

			return err
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.ErrorIs(t, tc.write(), checks.ErrReservedTemplateLabel)
		})
	}

	t.Run("bulk update refuses labels", func(t *testing.T) {
		_, err := f.svc.BulkUpdateChecks(f.ctx, f.org.Slug, &checks.BulkUpdateChecksRequest{
			CheckUIDs: []string{plain.UID}, Changes: json.RawMessage(`{"labels": {"solidping-template": "private"}}`),
		})
		require.Error(t, err)
		require.True(t, checks.IsBulkUpdateRequestError(err))
		require.False(t, db.IsTemplateCheck(f.ctx, f.db, plain.UID))
	})

	t.Run("import drops a reserved label on a new check and keeps them on a template", func(t *testing.T) {
		r := require.New(t)
		doc := &checks.ExportDocument{Version: checks.ExportVersionV1, Checks: []checks.ExportCheck{
			{
				Name: "Imported", Slug: "guard-imported", Type: "ssh", Enabled: true, Labels: reserved,
				Config: map[string]any{"host": "a.acme.com", "username": "alice", "password": "x"},
			},
			{
				Name: "Template", Slug: *tmpl.Slug, Type: "js", Enabled: false,
				Labels: map[string]string{"team": "sso"},
				Config: map[string]any{"script": "const r = http.get(env.BASE_URL); return { status: 'up' };"},
			},
		}}

		result, err := f.svc.ImportChecks(f.ctx, f.org.Slug, doc, false)
		r.NoError(err)
		r.Empty(result.Errors)
		r.Len(result.Warnings, 2)

		imported, err := f.db.GetCheckByUidOrSlug(f.ctx, f.org.UID, "guard-imported")
		r.NoError(err)
		r.False(db.IsTemplateCheck(f.ctx, f.db, imported.UID))
		r.True(db.IsTemplateCheck(f.ctx, f.db, tmpl.UID), "an import keeps the stored reserved labels")

		// A dry run that would enable a template says so.
		enabling := &checks.ExportDocument{Version: checks.ExportVersionV1, Checks: []checks.ExportCheck{{
			Name: "Template", Slug: *tmpl.Slug, Type: "js", Enabled: true,
			Config: map[string]any{"script": "const r = http.get(env.BASE_URL); return { status: 'up' };"},
		}}}
		dry, err := f.svc.ImportChecks(f.ctx, f.org.Slug, enabling, true)
		r.NoError(err)
		r.Len(dry.Errors, 1)
		r.Contains(dry.Errors[0].Error, "never runs")
	})

	t.Run("apply keeps and drops reserved labels and says so in the plan", func(t *testing.T) {
		testApplyTemplateLabels(t, f, tmpl, reserved)
	})

	t.Run("mcp tools refuse a reserved label", func(t *testing.T) {
		r := require.New(t)

		isErr, text := f.mcpCall(t, "create_check", map[string]any{
			"name": "Guard MCP", "slug": "guard-mcp", "type": "http",
			"config": map[string]any{"url": "https://acme.com"}, "labels": reserved,
		})
		r.True(isErr, "create_check with a reserved label must fail: %s", text)
		r.Contains(text, models.TemplateLabelKey)

		_, err := f.db.GetCheckByUidOrSlug(f.ctx, f.org.UID, "guard-mcp")
		r.Error(err, "the refused check is not created")

		isErr, text = f.mcpCall(t, "update_check", map[string]any{
			"identifier": plain.UID, "labels": linkedLabel,
		})
		r.True(isErr, "update_check adding a reserved label must fail: %s", text)
		r.Contains(text, models.TemplateLinkedLabelKey)
		r.False(db.IsTemplateCheck(f.ctx, f.db, plain.UID))

		isErr, text = f.mcpCall(t, "update_check", map[string]any{
			"identifier": tmpl.UID, "labels": map[string]any{},
		})
		r.True(isErr, "update_check removing a reserved label must fail: %s", text)
		r.True(db.IsTemplateCheck(f.ctx, f.db, tmpl.UID))
	})

	t.Run("label suggestions leave the reserved keys out", func(t *testing.T) {
		r := require.New(t)

		// The database does hold them: the filter is what hides them.
		raw, err := f.db.ListDistinctLabelKeys(f.ctx, f.org.UID, "", 100, nil)
		r.NoError(err)
		r.Contains(suggestionValues(raw), models.TemplateLabelKey)

		svc := labels.NewService(f.db)

		keys, err := svc.ListLabels(f.ctx, f.org.Slug, "", "", 100, nil)
		r.NoError(err)

		values := make([]string, 0, len(keys))
		for _, key := range keys {
			values = append(values, key.Value)
		}

		r.Contains(values, "team")

		for _, value := range values {
			r.False(models.IsReservedTemplateLabelKey(value), "reserved key %q suggested", value)
		}

		templateValues, err := svc.ListLabels(f.ctx, f.org.Slug, models.TemplateLabelKey, "", 100, nil)
		r.NoError(err)
		r.Empty(templateValues)
	})
}

func suggestionValues(raw []models.LabelSuggestion) []string {
	out := make([]string, 0, len(raw))
	for _, suggestion := range raw {
		out = append(out, suggestion.Value)
	}

	return out
}

// mcpCall runs one MCP tool as the fixture's caller, over the stdio
// transport, and returns whether it failed and its text.
func (f *templateFixture) mcpCall(t *testing.T, tool string, args map[string]any) (bool, string) {
	t.Helper()

	r := require.New(t)

	request, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": tool, "arguments": args},
	})
	r.NoError(err)

	handler := mcp.NewHandler(f.db, notifier.NewLocalEventNotifier(), nil, nil, f.creds, f.ent, nil, nil)
	principal := &mcp.StdioPrincipal{User: f.user, Org: f.org, Role: models.MemberRoleAdmin}

	var out bytes.Buffer
	r.NoError(handler.ServeStdio(t.Context(), bytes.NewReader(append(request, '\n')), &out, principal, ""))

	var reply struct {
		Result mcp.ToolCallResult `json:"result"`
	}
	r.NoError(json.Unmarshal(out.Bytes(), &reply), out.String())

	texts := make([]string, 0, len(reply.Result.Content))
	for _, block := range reply.Result.Content {
		texts = append(texts, block.Text)
	}

	return reply.Result.IsError, strings.Join(texts, "\n")
}

// testApplyTemplateLabels pins /checks/apply and the manifest apply: a
// document never writes a reserved label, never fails for one either, and the
// plan entry says what happened to it.
func testApplyTemplateLabels(t *testing.T, f *templateFixture, tmpl checks.CheckResponse, reserved map[string]string) {
	t.Helper()

	r := require.New(t)

	script := "const r = http.get(env.BASE_URL); return { status: 'up' };"
	newDoc := func() *checks.ExportDocument {
		return &checks.ExportDocument{Version: checks.ExportVersionV1, Checks: []checks.ExportCheck{
			{
				Name: "Applied", Slug: "guard-applied", Type: "ssh", Enabled: true, Labels: maps.Clone(reserved),
				Config: map[string]any{"host": "a.acme.com", "username": "alice", "password": "x"},
			},
			{
				Name: "Template", Slug: *tmpl.Slug, Type: "js", Enabled: false,
				Labels: map[string]string{"team": "sso"}, Config: map[string]any{"script": script},
			},
		}}
	}

	reasonOf := func(plan []checks.ApplyPlanEntry, slug string) string {
		for _, entry := range plan {
			if entry.Slug == slug {
				return entry.Reason
			}
		}

		return ""
	}

	// An existing check this manifest does not manage keeps its own reason
	// and gets the note after it.
	dryDoc := newDoc()
	dryDoc.Checks = append(dryDoc.Checks, checks.ExportCheck{
		Name: "SSH box", Slug: "guard-ssh", Type: "ssh", Enabled: true, Labels: maps.Clone(reserved),
		Config: map[string]any{"host": "a.acme.com", "username": "alice"},
	})

	dry, err := f.svc.ApplyChecks(f.ctx, f.org.Slug, dryDoc, checks.ApplyOptions{DryRun: true})
	r.NoError(err)
	r.Contains(reasonOf(dry.Plan, "guard-applied"), "dropped")
	r.Contains(reasonOf(dry.Plan, *tmpl.Slug), "kept as stored")
	r.Contains(reasonOf(dry.Plan, "guard-ssh"), "without the managed label for this manifest; reserved template labels")

	applied, err := f.svc.ApplyChecks(f.ctx, f.org.Slug, newDoc(), checks.ApplyOptions{})
	r.NoError(err)
	r.Empty(applied.Errors)
	r.Contains(reasonOf(applied.Plan, "guard-applied"), "dropped")

	created, err := f.db.GetCheckByUidOrSlug(f.ctx, f.org.UID, "guard-applied")
	r.NoError(err)
	r.False(db.IsTemplateCheck(f.ctx, f.db, created.UID), "apply never makes a template")
	r.True(db.IsTemplateCheck(f.ctx, f.db, tmpl.UID), "apply keeps the stored reserved labels")

	// The manifest apply (POST /manifest/apply) runs the same checks path.
	manifest := manifestapply.NewService(f.db, f.svc, nil, nil, nil)
	manifestRes, err := manifest.Apply(f.ctx, f.org.Slug, newDoc(), checks.ApplyOptions{DryRun: true})
	r.NoError(err)
	r.Contains(reasonOf(manifestRes.Plan, *tmpl.Slug), "kept as stored")
	r.Contains(reasonOf(manifestRes.Plan, "guard-applied"), "dropped",
		"the check apply created carries no reserved label, so the document's are dropped again")
}

func testCreateFromTemplate(t *testing.T, f *templateFixture) {
	t.Helper()

	r := require.New(t)

	tmpl := f.template(t, "from-js")
	ref := f.org.Slug + "/" + *tmpl.Slug

	stored, err := f.db.GetCheck(f.ctx, f.org.UID, tmpl.UID)
	r.NoError(err)
	wantHash, err := checkversion.TemplateHash(checkversion.Build(stored, nil))
	r.NoError(err)

	created, err := f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		Template: ref,
		CreateCheckRequest: checks.CreateCheckRequest{
			Name: "Keycloak login (prod)", Slug: "keycloak-login-prod",
			Config: map[string]any{
				"env":     map[string]any{"BASE_URL": "https://sso.prod.acme.com"},
				"secrets": map[string]any{"PASSWORD": "prod-secret"},
			},
			Labels: map[string]string{"env": "prod"},
		},
	})
	r.NoError(err)
	r.Equal("keycloak-login-prod", *created.Slug)
	r.Equal("js", *created.Type)
	r.True(*created.Enabled)
	r.Equal("00:05:00", *created.Period)
	r.Equal(ref, created.Labels[models.TemplateLinkedLabelKey], "linked by default in the same org")
	r.Equal(wantHash, created.Labels[models.TemplateHashLabelKey])
	r.Equal("prod", created.Labels["env"])
	r.NotNil(created.TemplateSource)
	r.Equal(checks.TemplateSourceKindLinked, created.TemplateSource.Kind)

	env, _ := created.Config["env"].(map[string]any)
	r.Equal("https://sso.prod.acme.com", env["BASE_URL"], "the body config is merged over the template's")
	r.Equal("main", env["REALM"], "the template keeps what the body does not override")

	versions, err := f.db.ListCheckVersions(f.ctx, created.UID, 10)
	r.NoError(err)
	r.NotEmpty(versions)
	r.NotNil(versions[len(versions)-1].Reason)
	r.Equal("created from template "+ref, *versions[len(versions)-1].Reason)

	// linked: false writes the source label.
	unlinked := false
	copied, err := f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		Template: ref, Linked: &unlinked,
	})
	r.NoError(err)
	r.Equal(ref, copied.Labels[models.TemplateSourceLabelKey])
	r.Empty(copied.Labels[models.TemplateLinkedLabelKey])

	// A template of an organization the caller is not in: 404, like a
	// missing one.
	otherSource, err := f.svc.CreateCheck(t.Context(), f.other.Slug, checks.CreateCheckRequest{
		Slug: "other-ssh", Type: "ssh",
		Config: map[string]any{"host": "a.acme.com", "username": "alice", "password": "x"},
	})
	r.NoError(err)
	otherTmpl, err := f.svc.SaveAsTemplate(t.Context(), f.other.Slug, otherSource.UID, nil)
	r.NoError(err)

	otherRef := f.other.Slug + "/" + *otherTmpl.Slug
	_, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{Template: otherRef})
	r.ErrorIs(err, checks.ErrTemplateNotFound)

	_, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{Template: "acme/nope"})
	r.ErrorIs(err, checks.ErrTemplateNotFound)

	_, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		Template: f.org.Slug + "/" + *created.Slug,
	})
	r.ErrorIs(err, checks.ErrTemplateNotFound, "a check that is not a template")

	// Once a member, the other org's template is readable, and not linked by
	// default.
	r.NoError(f.db.CreateOrganizationMember(f.ctx,
		models.NewOrganizationMember(f.other.UID, f.user.UID, models.MemberRoleViewer)))

	fromOther, err := f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		Template: otherRef,
		CreateCheckRequest: checks.CreateCheckRequest{
			Config: map[string]any{"password": "y"},
		},
	})
	r.NoError(err)
	r.Equal(otherRef, fromOther.Labels[models.TemplateSourceLabelKey])

	// linked is refused for a template that is not of this instance.
	linked := true
	_, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		Template: "https://status.acme.com/acme/x", Linked: &linked,
	})
	r.ErrorIs(err, checks.ErrTemplateLinkNotAllowed)

	_, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{Template: "no-slash"})
	r.ErrorIs(err, checks.ErrTemplateRefInvalid)

	_, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		Template: ref, CreateCheckRequest: checks.CreateCheckRequest{Type: "http"},
	})
	r.ErrorIs(err, checks.ErrInvalidCheckType)

	// The quota applies.
	list, err := f.svc.ListChecks(f.ctx, f.org.Slug, checks.ListChecksOptions{})
	r.NoError(err)
	r.NoError(f.ent.Set(f.ctx, f.org.UID, entcore.Entitlements{
		Limits: entcore.Limits{MaxChecks: entcore.Int(len(list.Data))},
		Source: models.EntitlementSourceAdmin,
	}, "user:test", ""))

	_, err = f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{Template: ref})
	r.ErrorIs(err, entcore.ErrEntitlementExceeded)

	r.NoError(f.ent.Set(f.ctx, f.org.UID, entcore.Entitlements{
		Limits: entcore.Limits{MaxChecks: entcore.Int(1000)},
		Source: models.EntitlementSourceAdmin,
	}, "user:test", ""))
}

func testRenameRewritesRefs(t *testing.T, f *templateFixture) {
	t.Helper()

	r := require.New(t)

	tmpl := f.template(t, "rename-js")
	created, err := f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		Template: f.org.Slug + "/" + *tmpl.Slug,
	})
	r.NoError(err)

	newSlug := "rename-js-renamed"
	_, err = f.svc.UpdateCheck(f.ctx, f.org.Slug, tmpl.UID, &checks.UpdateCheckRequest{Slug: &newSlug})
	r.NoError(err)

	got, err := f.svc.GetCheck(f.ctx, f.org.Slug, created.UID, checks.GetCheckOptions{})
	r.NoError(err)
	r.Equal(f.org.Slug+"/"+newSlug, got.Labels[models.TemplateLinkedLabelKey])
	r.Equal(f.org.Slug+"/"+newSlug, got.TemplateSource.Ref)

	// An organization slug change moves every reference with a prefix
	// rewrite; an existing label with the new value is reused.
	changed, err := f.db.RewriteTemplateRefLabels(f.ctx, f.org.Slug+"/", "acme-renamed/", true)
	r.NoError(err)
	r.Positive(changed)

	got, err = f.svc.GetCheck(f.ctx, f.org.Slug, created.UID, checks.GetCheckOptions{})
	r.NoError(err)
	r.Equal("acme-renamed/"+newSlug, got.Labels[models.TemplateLinkedLabelKey])

	_, err = f.db.GetOrCreateLabel(f.ctx, f.org.UID, models.TemplateLinkedLabelKey, "acme-back/"+newSlug)
	r.NoError(err)
	_, err = f.db.RewriteTemplateRefLabels(f.ctx, "acme-renamed/", "acme-back/", true)
	r.NoError(err)

	got, err = f.svc.GetCheck(f.ctx, f.org.Slug, created.UID, checks.GetCheckOptions{})
	r.NoError(err)
	r.Equal("acme-back/"+newSlug, got.Labels[models.TemplateLinkedLabelKey])
}

// testRenameSameTransaction pins that a template or organization slug change
// and the rewrite of the references to it land together or not at all.
func testRenameSameTransaction(t *testing.T, f *templateFixture) {
	t.Helper()

	r := require.New(t)

	tmpl := f.template(t, "tx-js")
	created, err := f.svc.CreateCheckFromTemplate(f.ctx, f.org.Slug, &checks.CreateFromTemplateRequest{
		Template: f.org.Slug + "/" + *tmpl.Slug,
	})
	r.NoError(err)

	refOf := func() string {
		got, getErr := f.svc.GetCheck(f.ctx, f.org.Slug, created.UID, checks.GetCheckOptions{})
		r.NoError(getErr)

		return got.Labels[models.TemplateLinkedLabelKey]
	}

	original := f.org.Slug + "/" + *tmpl.Slug
	r.Equal(original, refOf())

	// A template rename the database refuses (the slug is taken) rewrites
	// nothing.
	taken := f.createJS(t, "tx-js-taken")
	r.Error(f.db.UpdateCheck(f.ctx, tmpl.UID, &models.CheckUpdate{Slug: taken.Slug}))
	r.Equal(original, refOf())

	// A rename of a check that is not a template leaves the references alone.
	plainSlug := "tx-js-plain-renamed"
	r.NoError(f.db.UpdateCheck(f.ctx, taken.UID, &models.CheckUpdate{Slug: &plainSlug}))
	r.Equal(original, refOf())

	// Same for an organization slug change refused by the database.
	takenOrg := f.other.Slug
	r.Error(f.db.UpdateOrganization(f.ctx, f.org.UID, models.OrganizationUpdate{Slug: &takenOrg}))
	r.Equal(original, refOf())

	// An accepted organization slug change moves the references with it.
	moved := f.org.Slug + "-moved"
	r.NoError(f.db.UpdateOrganization(f.ctx, f.org.UID, models.OrganizationUpdate{Slug: &moved}))
	got, err := f.svc.GetCheck(f.ctx, moved, created.UID, checks.GetCheckOptions{})
	r.NoError(err)
	r.Equal(moved+"/"+*tmpl.Slug, got.Labels[models.TemplateLinkedLabelKey])

	back := f.org.Slug
	r.NoError(f.db.UpdateOrganization(f.ctx, f.org.UID, models.OrganizationUpdate{Slug: &back}))
	r.Equal(original, refOf())
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()

	encoded, err := json.Marshal(value)
	require.NoError(t, err)

	return string(encoded)
}

//nolint:tparallel // the subtests share one fixture and run in order
func TestCheckTemplates_SQLite(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	runTemplateSuite(t, dbSvc)
}

//nolint:tparallel // the subtests share one fixture and run in order
func TestCheckTemplates_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()

	dbSvc, err := postgres.New(ctx, &postgres.Config{Embedded: true, Port: portTemplatesPG, RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	runTemplateSuite(t, dbSvc)
}

// TestCheckTemplatesHTTP pins the wire contract: routes, status codes and
// error codes.
func TestCheckTemplatesHTTP(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	f := newTemplateFixture(t, dbSvc)
	source := f.createJS(t, "http-js")

	handler := checks.NewHandler(f.svc, &config.Config{})
	router := httpx.New()
	group := router.NewGroup("/api/v1/orgs/:org/checks")
	group.GET("", handler.ListChecks)
	group.POST("", handler.CreateCheck)
	group.POST("/from-template", handler.CreateCheckFromTemplate)
	group.PATCH("/:checkUid", handler.UpdateCheck)
	group.PUT("/:slug", handler.UpsertCheck)
	group.POST("/:checkUid/clone", handler.CloneCheck)
	group.POST("/:checkUid/template", handler.SaveAsTemplate)

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(f.ctx, method, "/api/v1/orgs/acme/checks"+path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		return rec
	}

	rec := do(http.MethodPost, "/"+source.UID+"/template", `{"slug": "http-tmpl"}`)
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"template":{"visibility":"private"`)

	var tmpl checks.CheckResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &tmpl))

	rec = do(http.MethodPost, "/"+tmpl.UID+"/template", `{}`)
	r.Equal(http.StatusConflict, rec.Code, rec.Body.String())

	rec = do(http.MethodPost, "/"+source.UID+"/template", `{`)
	r.Equal(http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	rec = do(http.MethodPatch, "/"+tmpl.UID, `{"enabled": true}`)
	r.Equal(http.StatusConflict, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), string(base.ErrorCodeTemplateCannotRun))

	rec = do(http.MethodPost, "/"+tmpl.UID+"/clone", `{"enabled": true}`)
	r.Equal(http.StatusConflict, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), string(base.ErrorCodeTemplateCannotRun))

	rec = do(http.MethodPatch, "/"+tmpl.UID, `{"config": {"script": "x", "secrets": {"PASSWORD": "leak"}}}`)
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())

	rec = do(http.MethodPost, "", `{"type": "ssh", "slug": "http-guard", `+
		`"config": {"host": "a.acme.com", "username": "u", "password": "p"}, "labels": {"solidping-template": "private"}}`)
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), "labels.solidping-template")

	rec = do(http.MethodPut, "/http-guard-put", `{"name": "Put", "type": "ssh", `+
		`"config": {"host": "a.acme.com", "username": "u", "password": "p"}, "labels": {"solidping-template-hash": "x"}}`)
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), "labels.solidping-template-hash")

	rec = do(http.MethodGet, "?template=true", "")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), tmpl.UID)

	rec = do(http.MethodGet, "", "")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.NotContains(rec.Body.String(), tmpl.UID)
	r.Contains(rec.Body.String(), source.UID)

	rec = do(http.MethodGet, "?template=maybe", "")
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())

	rec = do(http.MethodPost, "/from-template", `{"template": "acme/http-tmpl", "slug": "http-from"}`)
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"templateSource":{"kind":"linked","ref":"acme/http-tmpl"`)

	rec = do(http.MethodPost, "/from-template", `{"template": "acme-other/whatever"}`)
	r.Equal(http.StatusNotFound, rec.Code, rec.Body.String())

	rec = do(http.MethodPost, "/from-template", `{"template": "bad"}`)
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())

	rec = do(http.MethodPost, "/from-template", `{"template": "https://x/acme/y", "linked": true}`)
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"linked"`)

	rec = do(http.MethodPost, "/from-template", `{}`)
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())

	rec = do(http.MethodPost, "/from-template", `{`)
	r.Equal(http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
}
