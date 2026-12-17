package mcp

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/incidentpublications"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspages"
)

type coverEnv struct {
	handler  *Handler
	org      *models.Organization
	check    *models.Check
	incident *models.Incident
}

func newCoverEnv(t *testing.T) *coverEnv {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("covorg", "Acme Cover Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "acme-api", "http")
	r.NoError(dbSvc.CreateCheck(ctx, check))

	incident := models.NewIncident(org.UID, check.UID, time.Now(), "acme api down")
	r.NoError(dbSvc.CreateIncident(ctx, incident))

	handler := &Handler{dbService: dbSvc}
	handler.statusPagesSvc = statuspages.NewService(dbSvc, nil, nil)
	handler.publicationsSvc = incidentpublications.NewService(dbSvc, nil, nil)

	return &coverEnv{handler: handler, org: org, check: check, incident: incident}
}

func decodeResult(t *testing.T, res ToolCallResult) map[string]any {
	t.Helper()
	r := require.New(t)
	r.False(res.IsError, "unexpected error: %v", res.Content)
	r.NotEmpty(res.Content)
	var out map[string]any
	r.NoError(json.Unmarshal([]byte(res.Content[0].Text), &out))
	return out
}

func TestStatusPageToolsLifecycle(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	env := newCoverEnv(t)
	ctx := t.Context()
	h := env.handler
	org := env.org.Slug

	created := decodeResult(t, h.toolCreateStatusPage(ctx, org, map[string]any{
		"name": "Acme Status", "slug": "acme", "description": "d", "visibility": "public",
		propHistoryDays: float64(30), propLanguage: "en", propCustomCSS: "",
		propAutoPublish: true, propAutoPublishDelay: float64(60), propAutoResolve: "always",
		propShowAvailability: true, propShowResponseTime: true, propIsDefault: true,
		propRefreshInterval: float64(15),
	}))
	r.Equal("acme", created["slug"])
	r.InDelta(15, created["refreshIntervalSeconds"], 0)

	list := decodeResult(t, h.toolListStatusPages(ctx, org, nil))
	r.Len(list["data"], 1)

	got := decodeResult(t, h.toolGetStatusPage(ctx, org, map[string]any{propIdentifier: "acme", propWith: "sections"}))
	r.Equal("acme", got["slug"])

	upd := decodeResult(t, h.toolUpdateStatusPage(ctx, org, map[string]any{
		propIdentifier: "acme", "name": "Acme Status 2", propRefreshInterval: float64(300),
	}))
	r.Equal("Acme Status 2", upd["name"])
	r.InDelta(300, upd["refreshIntervalSeconds"], 0)

	// sections
	sec := decodeResult(t, h.toolCreateStatusPageSection(ctx, org, map[string]any{
		propPageIdentifier: "acme", "name": "API", "slug": "api", propPosition: float64(1),
	}))
	r.Equal("api", sec["slug"])

	secs := decodeResult(t, h.toolListStatusPageSections(ctx, org, map[string]any{propPageIdentifier: "acme"}))
	r.Len(secs["data"], 2)

	secUpd := decodeResult(t, h.toolUpdateStatusPageSection(ctx, org, map[string]any{
		propPageIdentifier: "acme", propSectionIdentifier: "api",
		"name": "API 2", "slug": "api2", propPosition: float64(2),
	}))
	r.Equal("API 2", secUpd["name"])

	// resources
	res := decodeResult(t, h.toolCreateStatusPageResource(ctx, org, map[string]any{
		propPageIdentifier: "acme", propSectionIdentifier: "api2",
		propCheckUID: env.check.UID, propPublicName: "Public API",
		propExplanation: "main api", propPosition: float64(1),
	}))
	resUID, ok := res["uid"].(string)
	r.True(ok)

	resList := decodeResult(t, h.toolListStatusPageResources(ctx, org, map[string]any{
		propPageIdentifier: "acme", propSectionIdentifier: "api2",
	}))
	r.Len(resList["data"], 1)

	resUpd := decodeResult(t, h.toolUpdateStatusPageResource(ctx, org, map[string]any{
		propPageIdentifier: "acme", propSectionIdentifier: "api2", propResourceUID: resUID,
		propPublicName: "Renamed", propExplanation: "x", propPosition: float64(3),
	}))
	r.Equal("Renamed", resUpd["publicName"])

	del := decodeResult(t, h.toolDeleteStatusPageResource(ctx, org, map[string]any{
		propPageIdentifier: "acme", propSectionIdentifier: "api2", propResourceUID: resUID,
	}))
	r.Equal(true, del["deleted"])

	delSec := decodeResult(t, h.toolDeleteStatusPageSection(ctx, org, map[string]any{
		propPageIdentifier: "acme", propSectionIdentifier: "api2",
	}))
	r.Equal(true, delSec["deleted"])

	delPage := decodeResult(t, h.toolDeleteStatusPage(ctx, org, map[string]any{propIdentifier: "acme"}))
	r.Equal(true, delPage["deleted"])
}

func TestStatusPageToolsServiceErrors(t *testing.T) {
	t.Parallel()
	env := newCoverEnv(t)
	h := env.handler
	org := env.org.Slug

	tests := []struct {
		name string
		tool toolFunc
		args map[string]any
	}{
		{"get missing page", h.toolGetStatusPage, map[string]any{propIdentifier: "nope"}},
		{"update missing page", h.toolUpdateStatusPage, map[string]any{propIdentifier: "nope", "name": "x"}},
		{"delete missing page", h.toolDeleteStatusPage, map[string]any{propIdentifier: "nope"}},
		{"list sections missing page", h.toolListStatusPageSections, map[string]any{propPageIdentifier: "nope"}},
		{
			"create section missing page", h.toolCreateStatusPageSection,
			map[string]any{propPageIdentifier: "nope", "name": "a", "slug": "a"},
		},
		{
			"update section missing page", h.toolUpdateStatusPageSection,
			map[string]any{propPageIdentifier: "nope", propSectionIdentifier: "a"},
		},
		{
			"delete section missing page", h.toolDeleteStatusPageSection,
			map[string]any{propPageIdentifier: "nope", propSectionIdentifier: "a"},
		},
		{
			"list resources missing page", h.toolListStatusPageResources,
			map[string]any{propPageIdentifier: "nope", propSectionIdentifier: "a"},
		},
		{
			"create resource missing page", h.toolCreateStatusPageResource,
			map[string]any{propPageIdentifier: "nope", propSectionIdentifier: "a", propCheckUID: "c"},
		},
		{
			"create resource both targets", h.toolCreateStatusPageResource,
			map[string]any{propPageIdentifier: "p", propSectionIdentifier: "a", propCheckUID: "c", propCheckGroupUID: "g"},
		},
		{"create resource missing page/section", h.toolCreateStatusPageResource, map[string]any{}},
		{
			"update resource missing page", h.toolUpdateStatusPageResource,
			map[string]any{propPageIdentifier: "nope", propSectionIdentifier: "a", propResourceUID: "r"},
		},
		{"update resource missing args", h.toolUpdateStatusPageResource, map[string]any{}},
		{
			"delete resource missing page", h.toolDeleteStatusPageResource,
			map[string]any{propPageIdentifier: "nope", propSectionIdentifier: "a", propResourceUID: "r"},
		},
		{"delete resource missing args", h.toolDeleteStatusPageResource, map[string]any{}},
		{"create page invalid slug", h.toolCreateStatusPage, map[string]any{"name": "x", "slug": "Bad Slug!"}},
		{"update section missing args", h.toolUpdateStatusPageSection, map[string]any{}},
		{"delete section missing args", h.toolDeleteStatusPageSection, map[string]any{}},
		{"list resources missing args", h.toolListStatusPageResources, map[string]any{}},
		{"create section missing args", h.toolCreateStatusPageSection, map[string]any{}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			res := tc.tool(context.Background(), org, tc.args)
			r.True(res.IsError)
			r.NotEmpty(res.Content)
		})
	}
}

func TestIncidentPublicationToolsLifecycle(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	env := newCoverEnv(t)
	ctx := t.Context()
	h := env.handler
	org := env.org.Slug

	r.NoError(h.dbService.CreateStatusPage(ctx, models.NewStatusPage(env.org.UID, "Public", "public")))
	r.NoError(h.dbService.CreateStatusPage(ctx, models.NewStatusPage(env.org.UID, "Second", "second")))

	pub := decodeResult(t, h.toolCreateStatusPageIncident(ctx, org, map[string]any{
		propPageIdentifier: "public", propTitle: "Acme outage", propState: "investigating",
		propSeverity: "major", propBodyMarkdown: "looking",
	}))
	pubUID, ok := pub["uid"].(string)
	r.True(ok)

	upd := decodeResult(t, h.toolUpdateStatusPageIncident(ctx, org, map[string]any{
		propPageIdentifier: "public", propPublicationUID: pubUID,
		propTitle: "Acme outage 2", propState: "identified", propSeverity: "critical",
	}))
	r.Equal("Acme outage 2", upd["title"])

	au := decodeResult(t, h.toolCreateStatusPageIncidentUpdate(ctx, org, map[string]any{
		propPageIdentifier: "public", propPublicationUID: pubUID,
		propKind: "monitoring", propBodyMarkdown: "fix deployed", propTitle: "Fix",
	}))
	r.Equal("monitoring", au["kind"])

	list := decodeResult(t, h.toolListStatusPageIncidents(ctx, org, map[string]any{
		propPageIdentifier: "public", propActive: true, propState: "monitoring",
	}))
	r.Len(list["data"], 1)

	linked := decodeResult(t, h.toolCreateIncidentPublication(ctx, org, map[string]any{
		propIncidentUID: env.incident.UID, propPageIdentifier: "second",
		propTitle: "Linked", propSeverity: "minor",
	}))
	linkedUID, ok := linked["uid"].(string)
	r.True(ok)

	dup := h.toolCreateIncidentPublication(ctx, org, map[string]any{
		propIncidentUID: env.incident.UID, propPageIdentifier: "second",
	})
	r.True(dup.IsError)

	del := decodeResult(t, h.toolDeleteIncidentPublication(ctx, org, map[string]any{
		propIncidentUID: env.incident.UID, propPublicationUID: linkedUID,
	}))
	r.Equal(true, del["unpublished"])
}

func TestIncidentPublicationToolsErrors(t *testing.T) {
	t.Parallel()
	env := newCoverEnv(t)
	h := env.handler
	org := env.org.Slug

	tests := []struct {
		name string
		tool toolFunc
		args map[string]any
	}{
		{"list missing page arg", h.toolListStatusPageIncidents, map[string]any{}},
		{"list unknown page", h.toolListStatusPageIncidents, map[string]any{propPageIdentifier: "nope"}},
		{"create missing args", h.toolCreateStatusPageIncident, map[string]any{}},
		{
			"create unknown page", h.toolCreateStatusPageIncident,
			map[string]any{propPageIdentifier: "nope", propTitle: "t"},
		},
		{
			"create with unknown incident", h.toolCreateStatusPageIncident,
			map[string]any{propPageIdentifier: "nope", propTitle: "t", propIncidentUID: "x"},
		},
		{"update missing args", h.toolUpdateStatusPageIncident, map[string]any{}},
		{
			"update unknown page", h.toolUpdateStatusPageIncident,
			map[string]any{propPageIdentifier: "nope", propPublicationUID: "u"},
		},
		{
			"update with severity unknown page", h.toolUpdateStatusPageIncident,
			map[string]any{propPageIdentifier: "nope", propPublicationUID: "u", propSeverity: ""},
		},
		{"append missing args", h.toolCreateStatusPageIncidentUpdate, map[string]any{}},
		{
			"append unknown page", h.toolCreateStatusPageIncidentUpdate,
			map[string]any{propPageIdentifier: "nope", propPublicationUID: "u", propKind: "info", propBodyMarkdown: "b"},
		},
		{"publish missing args", h.toolCreateIncidentPublication, map[string]any{}},
		{
			"publish unknown incident", h.toolCreateIncidentPublication,
			map[string]any{propIncidentUID: "nope", propPageIdentifier: "p"},
		},
		{"unpublish missing args", h.toolDeleteIncidentPublication, map[string]any{}},
		{
			"unpublish unknown incident", h.toolDeleteIncidentPublication,
			map[string]any{propIncidentUID: "nope", propPublicationUID: "u"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			res := tc.tool(context.Background(), org, tc.args)
			r.True(res.IsError)
			r.NotEmpty(res.Content)
		})
	}
}

func TestStatusPageToolsTheme(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	env := newCoverEnv(t)
	ctx := t.Context()
	h := env.handler
	org := env.org.Slug

	themeOf := func(page map[string]any) any {
		settings, ok := page["settings"].(map[string]any)
		r.True(ok)

		return settings["theme"]
	}

	created := decodeResult(t, h.toolCreateStatusPage(ctx, org, map[string]any{
		"name": "Themed", "slug": "themed",
		propTheme: map[string]any{"radius": float64(4), "light": map[string]any{"brand": "#ABCDEF"}},
	}))
	r.NotNil(themeOf(created))

	got := decodeResult(t, h.toolGetStatusPage(ctx, org, map[string]any{propIdentifier: "themed"}))
	theme, ok := themeOf(got).(map[string]any)
	r.True(ok, "get echoes the theme")
	r.InDelta(4.0, theme["radius"], 0.001)

	// The object replaces the theme as a whole.
	upd := decodeResult(t, h.toolUpdateStatusPage(ctx, org, map[string]any{
		propIdentifier: "themed",
		propTheme:      map[string]any{"dark": map[string]any{"card": "#000000"}},
	}))
	theme, ok = themeOf(upd).(map[string]any)
	r.True(ok)
	r.NotContains(theme, "radius")
	r.Contains(theme, "dark")

	// Unknown keys and bad colors are rejected.
	r.True(h.toolUpdateStatusPage(ctx, org, map[string]any{
		propIdentifier: "themed", propTheme: map[string]any{"bogus": 1},
	}).IsError)
	r.True(h.toolUpdateStatusPage(ctx, org, map[string]any{
		propIdentifier: "themed", propTheme: map[string]any{"light": map[string]any{"brand": "red"}},
	}).IsError)

	// null resets.
	reset := decodeResult(t, h.toolUpdateStatusPage(ctx, org, map[string]any{
		propIdentifier: "themed", propTheme: nil,
	}))
	r.Nil(themeOf(reset))
}

func TestStatusPageToolsHideSubscriptions(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	env := newCoverEnv(t)
	ctx := t.Context()
	h := env.handler
	org := env.org.Slug

	hiddenOf := func(page map[string]any) any {
		settings, ok := page["settings"].(map[string]any)
		r.True(ok)
		section, ok := settings["subscriptions"].(map[string]any)
		r.True(ok)

		return section["hidden"]
	}

	// Theme and hideSubscriptions combine into one settings input.
	created := decodeResult(t, h.toolCreateStatusPage(ctx, org, map[string]any{
		"name": "Quiet", "slug": "quiet",
		propTheme:             map[string]any{"radius": float64(4)},
		propHideSubscriptions: true,
	}))
	r.Equal(true, hiddenOf(created))

	settings, ok := created["settings"].(map[string]any)
	r.True(ok)
	r.NotNil(settings["theme"])

	// hideSubscriptions alone, on update.
	upd := decodeResult(t, h.toolUpdateStatusPage(ctx, org, map[string]any{
		propIdentifier: "quiet", propHideSubscriptions: false,
	}))
	r.Nil(hiddenOf(upd), "hidden=false is omitted on the wire")

	// Absent: no settings input.
	absent, err := applySettingsArgs(map[string]any{})
	r.NoError(err)
	r.Nil(absent)

	_, err = applySettingsArgs(map[string]any{propTheme: map[string]any{"bogus": 1}})
	r.ErrorContains(err, "invalid theme")
}

func TestStatusPageToolsHideHistorySections(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	env := newCoverEnv(t)
	ctx := t.Context()
	h := env.handler
	org := env.org.Slug

	hiddenOf := func(page map[string]any, section string) any {
		settings, ok := page["settings"].(map[string]any)
		r.True(ok)
		part, ok := settings[section].(map[string]any)
		r.True(ok, "expected settings.%s", section)

		return part["hidden"]
	}

	created := decodeResult(t, h.toolCreateStatusPage(ctx, org, map[string]any{
		"name": "Quiet II", "slug": "quiet-ii",
		propHideRecentUpdates: true,
		propHidePastIncidents: true,
	}))
	r.Equal(true, hiddenOf(created, "recentUpdates"))
	r.Equal(true, hiddenOf(created, "pastIncidents"))

	upd := decodeResult(t, h.toolUpdateStatusPage(ctx, org, map[string]any{
		propIdentifier:        "quiet-ii",
		propHideRecentUpdates: false,
		propHidePastIncidents: true,
	}))
	r.Nil(hiddenOf(upd, "recentUpdates"), "hidden=false is omitted on the wire")
	r.Equal(true, hiddenOf(upd, "pastIncidents"))

	input, err := applySettingsArgs(map[string]any{propHidePastIncidents: true})
	r.NoError(err)
	r.True(input.PastIncidentsSet)
	r.True(input.PastIncidents.Hidden)
	r.False(input.RecentUpdatesSet)
}

func TestStatusPageToolsThemeRoundTrip(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	env := newCoverEnv(t)
	ctx := t.Context()
	h := env.handler
	org := env.org.Slug

	created := decodeResult(t, h.toolCreateStatusPage(ctx, org, map[string]any{
		"name": "Themed", "slug": "themed",
		propTheme: map[string]any{"radius": float64(6), "light": map[string]any{"brand": "#112233"}},
	}))
	settings, ok := created["settings"].(map[string]any)
	r.True(ok)
	theme, ok := settings["theme"].(map[string]any)
	r.True(ok)
	r.InDelta(6, theme["radius"], 0)

	upd := decodeResult(t, h.toolUpdateStatusPage(ctx, org, map[string]any{
		propIdentifier: "themed", propTheme: map[string]any{"radius": float64(2)},
	}))
	updSettings, ok := upd["settings"].(map[string]any)
	r.True(ok)
	updTheme, ok := updSettings["theme"].(map[string]any)
	r.True(ok)
	r.InDelta(2, updTheme["radius"], 0)

	// null resets the theme.
	reset := decodeResult(t, h.toolUpdateStatusPage(ctx, org, map[string]any{
		propIdentifier: "themed", propTheme: nil,
	}))
	if resetSettings, isMap := reset["settings"].(map[string]any); isMap {
		r.Nil(resetSettings["theme"])
	}

	// Invalid inputs are reported as tool errors.
	unknownKey := map[string]any{propTheme: map[string]any{"bogus": 1}}
	res := h.toolCreateStatusPage(ctx, org, map[string]any{"name": "X", "slug": "x", propTheme: unknownKey[propTheme]})
	r.True(res.IsError)
	r.Contains(res.Content[0].Text, "invalid theme")

	res = h.toolUpdateStatusPage(ctx, org, map[string]any{propIdentifier: "themed", propTheme: unknownKey[propTheme]})
	r.True(res.IsError)
	r.Contains(res.Content[0].Text, "invalid theme")

	_, err := applyThemeArg(map[string]any{propTheme: make(chan int)})
	r.ErrorContains(err, "invalid theme")

	absent, err := applyThemeArg(map[string]any{})
	r.NoError(err)
	r.Nil(absent)

	// A color the service rejects surfaces as a tool error too.
	res = h.toolUpdateStatusPage(ctx, org, map[string]any{
		propIdentifier: "themed", propTheme: map[string]any{"light": map[string]any{"brand": "red"}},
	})
	r.True(res.IsError)
}
