package app

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspages"
	"github.com/fclairamb/solidping/server/internal/i18n"
)

func noScriptTestRequest(t *testing.T) *http.Request {
	t.Helper()

	req, err := http.NewRequestWithContext(
		context.Background(), http.MethodGet, "http://status.example.com/s/acme/public", nil)
	require.NoError(t, err)

	return req
}

func floatPtr(f float64) *float64 { return &f }

func noScriptTestPage() statuspages.StatusPageResponse {
	degraded := models.ComponentImpact("partial_outage")

	return statuspages.StatusPageResponse{
		Name:                   "Acme <Status>",
		Slug:                   "public",
		Visibility:             models.StatusPageVisibilityPublic,
		RefreshIntervalSeconds: 30,
		Enabled:                true,
		OverallStatus:          string(models.PageStatusDown),
		OverallAvailabilityPct: floatPtr(97.25),
		Sections: []statuspages.StatusPageSectionResponse{{
			Name: "API",
			Resources: []statuspages.StatusPageResourceResponse{
				{
					PublicName: strPtr("Public API"),
					Check:      &statuspages.ResourceCheckInfo{Status: "up"},
					Availability: &statuspages.ResourceAvailabilityData{
						OverallAvailabilityPct: floatPtr(99.5),
						BucketUnit:             "day",
						DailyAvailability: []statuspages.AvailabilityPoint{
							{Date: "2026-12-05", AvailabilityPct: 100, Status: "up"},
							{Date: "2026-12-06", AvailabilityPct: 98.5, Status: "down"},
							{Date: "2026-12-07", Status: "noData"},
						},
					},
				},
				{PublicName: strPtr("Billing"), Check: &statuspages.ResourceCheckInfo{Status: "down"}},
				{PublicName: strPtr("Search"), Check: &statuspages.ResourceCheckInfo{Status: "up", InMaintenance: true}},
				{PublicName: strPtr("Exports"), Check: &statuspages.ResourceCheckInfo{Status: "up"}, Impact: &degraded},
			},
		}},
		ActiveIncidents: []statuspages.PublicIncident{{
			Title:     "Billing <script>alert(1)</script> down",
			StartedAt: time.Date(2026, 12, 7, 23, 40, 0, 0, time.UTC),
		}},
	}
}

func TestInjectStatus0NoScript_RendersSnapshot(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	page := noScriptTestPage()
	out := injectStatus0NoScript(noScriptTestRequest(t), status0MetaGenericDoc, &page, "acme")

	head, body, found := strings.Cut(out, "</head>")
	r.True(found)

	// The refresh and the styles sit in a head <noscript>, the snapshot right
	// after <body>, before the SPA root.
	r.Contains(head, `<noscript><meta http-equiv="refresh" content="60" />`)
	r.Less(strings.Index(body, `class="sp-nojs"`), strings.Index(body, `<div id="root">`))

	r.Contains(body, "System Outage")
	r.Contains(body, `<span>Public API</span><span class="pct">99.500%</span><span class="st ok">Operational</span>`)
	r.Contains(body, `<span>System Outage</span><span>97.250% uptime</span>`)
	r.Contains(body, `<span class="ok" title="2026-12-05: 100.00% uptime">`+
		`<span class="sr">2026-12-05: 100.00% uptime</span></span>`)
	r.Contains(body, `<span class="down" title="2026-12-06: 98.50% uptime">`+
		`<span class="sr">2026-12-06: 98.50% uptime</span></span>`)
	r.Contains(body, `<span class="none" title="2026-12-07: No data"><span class="sr">2026-12-07: No data</span></span>`)
	// The snapshot carries one page-level legend with the status words and is
	// a landmark.
	r.Contains(body, `<main class="sp-nojs" lang="en">`)
	r.Equal(1, strings.Count(body, `<div class="legend">`))
	r.Contains(body, `<div class="legend"><span class="legend-title">Legend:</span>`)
	r.Contains(body, `<span><span class="sw ok"></span>Operational</span>`)
	r.Contains(body, `<span><span class="sw warn"></span>Degraded</span>`)
	r.Contains(body, `<span><span class="sw down"></span>Outage</span>`)
	r.Contains(body, `<span><span class="sw maint"></span>Maintenance</span>`)
	r.Contains(body, `<span>3 days ago</span><span>Today</span>`)
	r.Contains(body, `<span>Billing</span><span class="st down">Outage</span>`)
	r.Contains(body, `<span>Search</span><span class="st maint">Maintenance</span>`)
	r.Contains(body, `<span>Exports</span><span class="st warn">Partial outage</span>`)
	r.Contains(body, "2026-12-07 23:40 UTC")
	r.Contains(body, `href="/api/v1/status-pages/acme/public/feed.xml"`)
	r.Contains(body, `src="/api/v1/status-pages/acme/public/nojs.gif"`)
	r.Contains(body, "Powered by SolidPing")

	// Operator text is escaped.
	r.Contains(body, "Acme &lt;Status&gt;")
	r.NotContains(body, "<script>alert(1)</script>")
}

func TestInjectStatus0NoScript_LegendRenderedOnceForManyBars(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	page := noScriptTestPage()
	avail := &statuspages.ResourceAvailabilityData{
		OverallAvailabilityPct: floatPtr(100),
		BucketUnit:             "day",
		DailyAvailability: []statuspages.AvailabilityPoint{
			{Date: "2026-12-06", AvailabilityPct: 100, Status: "up"},
		},
	}
	for i := range page.Sections[0].Resources {
		page.Sections[0].Resources[i].Availability = avail
	}
	page.Sections = append(page.Sections, statuspages.StatusPageSectionResponse{
		Name: "Billing",
		Resources: []statuspages.StatusPageResourceResponse{{
			PublicName:   strPtr("Invoices"),
			Check:        &statuspages.ResourceCheckInfo{Status: "up"},
			Availability: avail,
		}},
	})

	view := buildNoScriptView(&page, "acme", time.Now())
	r.True(view.HasBars)
	out := injectStatus0NoScript(noScriptTestRequest(t), status0MetaGenericDoc, &page, "acme")

	_, body, found := strings.Cut(out, "</head>")
	r.True(found)
	r.Equal(1, strings.Count(body, `<div class="legend">`))
	r.Greater(strings.Count(body, `class="bars"`), 1)
	r.Less(strings.Index(body, `class="legend"`), strings.Index(body, `class="bars"`))
}

func TestInjectStatus0NoScript_OnlyPublicEnabledPages(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		mutate func(*statuspages.StatusPageResponse)
	}{
		{name: "password page", mutate: func(p *statuspages.StatusPageResponse) { p.Visibility = "password" }},
		{name: "private page", mutate: func(p *statuspages.StatusPageResponse) { p.Visibility = "private" }},
		{name: "disabled page", mutate: func(p *statuspages.StatusPageResponse) { p.Enabled = false }},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			page := noScriptTestPage()
			testCase.mutate(&page)

			out := injectStatus0NoScript(noScriptTestRequest(t), status0MetaGenericDoc, &page, "acme")
			r.Equal(status0MetaGenericDoc, out)
		})
	}

	t.Run("nil page", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, status0MetaGenericDoc,
			injectStatus0NoScript(noScriptTestRequest(t), status0MetaGenericDoc, nil, "acme"))
	})

	t.Run("shell without anchors", func(t *testing.T) {
		t.Parallel()

		page := noScriptTestPage()
		doc := "<html><div id=\"root\"></div></html>"
		require.Equal(t, doc, injectStatus0NoScript(noScriptTestRequest(t), doc, &page, "acme"))
	})
}

func TestInjectStatus0NoScript_Options(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	page := noScriptTestPage()
	page.Language = strPtr("fr-FR")
	page.HideBranding = true
	page.Settings = &statuspages.SettingsResponse{
		Subscriptions: &models.SubscriptionsSettings{Hidden: true},
	}

	out := injectStatus0NoScript(noScriptTestRequest(t), status0MetaGenericDoc, &page, "acme")

	r.Contains(out, `lang="fr"`)
	r.Contains(out, "Panne système")
	r.Contains(out, "Incidents en cours")
	r.NotContains(out, "Propulsé par SolidPing")
	r.NotContains(out, "feed.xml")
	// The pixel stays: it is what measures usage.
	r.Contains(out, "nojs.gif")
}

func TestNoScriptLanguage_FallsBackToEnglish(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	for _, lang := range []*string{nil, strPtr(""), strPtr("sv"), strPtr("tlh")} {
		r.Equal("en", noScriptLanguage(&statuspages.StatusPageResponse{Language: lang}))
	}

	r.Equal("zh", noScriptLanguage(&statuspages.StatusPageResponse{Language: strPtr("zh_CN")}))
}

func TestNoScriptLanguage_RegionAware(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	cases := map[string]string{
		"pt-BR": "pt-BR",
		"pt_BR": "pt-BR",
		"pt":    "pt-PT",
		"pt_PT": "pt-PT",
		"pt-AO": "pt-PT",
		"fr-FR": "fr",
		"uk":    "uk",
		"uk-UA": "uk",
		"UK":    "uk",
	}

	for in, want := range cases {
		r.Equal(want, noScriptLanguage(&statuspages.StatusPageResponse{Language: strPtr(in)}), in)
	}
}

// TestStatus0PageForPath_SnapshotNoLeak drives the real public lookups, like
// the served shell: the public page gets a snapshot, a password, private or
// disabled page keeps the generic shell byte for byte.
func TestStatus0PageForPath_SnapshotNoLeak(t *testing.T) {
	t.Parallel()

	cases := []struct {
		reqPath string
		want    bool
	}{
		{reqPath: "/acme/public", want: true},
		{reqPath: "/acme", want: true},
		{reqPath: "/acme/locked", want: false},
		{reqPath: "/acme/private", want: false},
		{reqPath: "/acme/disabled", want: false},
		{reqPath: "/acme/nope", want: false},
	}

	for _, testCase := range cases {
		t.Run(testCase.reqPath, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			ctx, srv := setupStatus0MetaServer(t)

			req, err := http.NewRequestWithContext(
				ctx, http.MethodGet, "http://status.example.com/s"+testCase.reqPath, nil)
			r.NoError(err)

			served := status0MetaGenericDoc
			if page, orgSlug, ok := srv.status0PageForPath(req, testCase.reqPath); ok {
				served = injectStatus0NoScript(req, served, &page, orgSlug)
			}

			if testCase.want {
				r.Contains(served, `class="sp-nojs"`)
				r.Contains(served, status0MetaPublicPageName)
			} else {
				r.Equal(status0MetaGenericDoc, served)
			}
		})
	}
}

// TestNoScriptLanguage_ClearedRendersEnglish: a page set to French, then
// cleared through the update path, renders its snapshot in English.
func TestNoScriptLanguage_ClearedRendersEnglish(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ctx, srv := setupStatus0MetaServer(t)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://status.example.com/s/acme/public", nil)
	r.NoError(err)

	render := func(language *string) string {
		_, updateErr := srv.statusPagesService.UpdateStatusPage(ctx, "acme", "public",
			&statuspages.UpdateStatusPageRequest{Language: language, LanguageSet: true})
		r.NoError(updateErr)

		page, orgSlug, ok := srv.status0PageForPath(req, "/acme/public")
		r.True(ok)

		return injectStatus0NoScript(req, status0MetaGenericDoc, &page, orgSlug)
	}

	french := "fr"
	r.Contains(render(&french), `lang="fr"`)

	cleared := render(nil)
	r.Contains(cleared, `lang="en"`)
	r.NotContains(cleared, `lang="fr"`)
}

// TestNoScriptLocales_Complete pins that every language has every label: a
// missing key would render an empty string in the snapshot.
func TestNoScriptLocales_Complete(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	locales := noScriptLocales()
	r.ElementsMatch(i18n.Supported(), mapsKeys(locales))

	for lang, labels := range locales {
		value := reflect.ValueOf(labels)
		for i := range value.NumField() {
			r.NotEmpty(value.Field(i).String(), "%s: %s", lang, value.Type().Field(i).Name)
		}
	}
}

// TestNoScriptLocales_MatchStatus0Catalogs pins the no-JS snapshot to the copy
// the JavaScript status page shows for the same key. A divergence means a reader
// gets different words depending on whether JavaScript ran, which is invisible
// to the structural test above (it only checks that every label is non-empty).
func TestNoScriptLocales_MatchStatus0Catalogs(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// The snapshot's "partialOutage" is the page-level overall status ("Partial
	// System Outage"); the status page's key of that name is the component-level
	// label ("Partial outage"). That one divergence is by design.
	allowed := map[string]bool{"partialOutage": true}
	status0Locales := filepath.Join("..", "..", "..", "web", "status0", "src", "locales")

	for lang, labels := range noScriptLocales() {
		raw, err := os.ReadFile(filepath.Join(status0Locales, lang, "status.json"))
		r.NoError(err, "%s: reading the status0 catalog", lang)

		var catalog map[string]any
		r.NoError(json.Unmarshal(raw, &catalog), "%s: parsing the status0 catalog", lang)

		encoded, err := json.Marshal(labels)
		r.NoError(err)

		var snapshot map[string]string
		r.NoError(json.Unmarshal(encoded, &snapshot), "%s: flattening the snapshot", lang)

		for key, value := range snapshot {
			if allowed[key] {
				continue
			}

			want, ok := catalog[key].(string)
			if !ok {
				continue
			}

			r.Equal(want, value,
				"%s: the no-JS snapshot says %q but web/status0/src/locales/%s/status.json says %q",
				lang, value, lang, want)
		}
	}
}

func mapsKeys(m map[string]noScriptStrings) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}

	return keys
}

// TestNoScriptContrast pins the snapshot's status colors to WCAG AA (4.5:1).
// The colors live in status0_noscript.tmpl; this helper is the arithmetic that
// keeps a future tweak from silently dropping below the threshold. The old
// colors are the negative control: they were 3.19–3.75:1 in light mode.
func TestNoScriptContrast(t *testing.T) {
	t.Parallel()

	// relativeLuminance implements the WCAG 2.x relative luminance formula.
	relativeLuminance := func(hex string) float64 {
		parse := func(s string) float64 {
			v, err := strconv.ParseInt(s, 16, 32)
			require.NoError(t, err, hex)

			c := float64(v) / 255
			if c <= 0.04045 {
				return c / 12.92
			}

			return math.Pow((c+0.055)/1.055, 2.4)
		}

		return 0.2126*parse(hex[1:3]) + 0.7152*parse(hex[3:5]) + 0.0722*parse(hex[5:7])
	}

	contrast := func(a, b string) float64 {
		la, lb := relativeLuminance(a), relativeLuminance(b)
		lighter, darker := max(la, lb), min(la, lb)

		return (lighter + 0.05) / (darker + 0.05)
	}

	white, cardDark := "#ffffff", "#0f172a"

	// Old (fail-before) light-mode status colors: banner background under white
	// text and .st text on a white card were both below AA. (The old red and
	// blue, #dc2626 and #2563eb, sat at 4.8–5.2 with white text and passed;
	// the green and amber were the failures, at 3.19–3.30.)
	oldLight := map[string]string{
		"ok": "#16a34a", "warn": "#d97706",
	}
	newLight := map[string]string{
		"ok": "#15803d", "warn": "#b45309", "down": "#b91c1c", "maint": "#1d4ed8",
		"unknown": "#475569",
	}
	newDark := map[string]string{
		"ok": "#4ade80", "warn": "#fbbf24", "down": "#f87171", "maint": "#60a5fa",
		"unknown": "#94a3b8",
	}

	for name, hex := range oldLight {
		require.Lessf(t, contrast(white, hex), 4.5, "old light %s (%s)", name, hex)
	}

	for name, hex := range newLight {
		require.GreaterOrEqualf(t, contrast(white, hex), 4.5, "light %s (%s)", name, hex)
	}

	for name, hex := range newDark {
		require.GreaterOrEqualf(t, contrast(hex, cardDark), 4.5, "dark %s (%s)", name, hex)
	}
}

func TestNoScriptLabels_EveryStatus(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	labels := noScriptLocales()["en"]

	cases := []struct {
		status, label, overall, class string
	}{
		{"operational", "Operational", "All Systems Operational", "ok"},
		{"degraded", "Degraded", "Some Systems Degraded", "warn"},
		{"partial", "Partial outage", "Partial System Outage", "warn"},
		{"down", "Outage", "System Outage", "down"},
		{"maintenance", "Maintenance", "Under Maintenance", "maint"},
		{"unknown", "Unknown", "Status Unknown", "unknown"},
		{"bogus", "Unknown", "Status Unknown", "unknown"},
	}

	for _, testCase := range cases {
		r.Equal(testCase.label, labels.status(testCase.status), testCase.status)
		r.Equal(testCase.overall, labels.overall(testCase.status), testCase.status)
		r.Equal(testCase.class, noScriptStatusClass(models.PageStatus(testCase.status)), testCase.status)
	}
}

func TestNoScriptResourceStatus(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	major := models.ComponentImpactMajor

	cases := []struct {
		resource statuspages.StatusPageResourceResponse
		want     models.PageStatus
	}{
		{statuspages.StatusPageResourceResponse{}, models.PageStatusUnknown},
		{
			statuspages.StatusPageResourceResponse{Check: &statuspages.ResourceCheckInfo{Status: "up"}},
			models.PageStatusOperational,
		},
		{
			statuspages.StatusPageResourceResponse{Check: &statuspages.ResourceCheckInfo{Status: "warning"}},
			models.PageStatusDegraded,
		},
		{
			statuspages.StatusPageResourceResponse{Check: &statuspages.ResourceCheckInfo{Status: "degraded"}},
			models.PageStatusDegraded,
		},
		{
			statuspages.StatusPageResourceResponse{Check: &statuspages.ResourceCheckInfo{Status: "stale"}},
			models.PageStatusUnknown,
		},
		{
			statuspages.StatusPageResourceResponse{Check: &statuspages.ResourceCheckInfo{Status: "up"}, Impact: &major},
			models.PageStatusDown,
		},
	}

	for i := range cases {
		r.Equal(cases[i].want, noScriptResourceStatus(&cases[i].resource), i)
	}
}

// TestBuildNoScriptView_DisabledCheck pins that a disabled check is gray and
// says so, keeping its last known status as the label (issue #1729). An impact
// declared by an open incident still wins.
func TestBuildNoScriptView_DisabledCheck(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	major := models.ComponentImpactMajor
	down := func(disabled bool) *statuspages.ResourceCheckInfo {
		return &statuspages.ResourceCheckInfo{Name: strPtr("API"), Status: "down", Disabled: disabled}
	}
	maintained := down(true)
	maintained.InMaintenance = true

	page := statuspages.StatusPageResponse{
		Name: "Acme", Slug: "public", Visibility: "public", Enabled: true,
		Sections: []statuspages.StatusPageSectionResponse{{
			Name: "Core",
			Resources: []statuspages.StatusPageResourceResponse{
				{Check: down(false)},
				{Check: down(true)},
				{Check: maintained},
				{Check: down(true), Impact: &major},
			},
		}},
	}

	const title = "Disabled, last status: Outage"

	view := buildNoScriptView(&page, "acme", time.Now())
	r.Equal([]noScriptItem{
		{Name: "API", Status: "Outage", Class: "down"},
		{Name: "API", Status: "Outage", Class: "unknown", Title: title},
		{Name: "API", Status: "Outage", Class: "unknown", Title: title},
		{Name: "API", Status: "Outage", Class: "down"},
	}, view.Sections[0].Resources)

	out := injectStatus0NoScript(noScriptTestRequest(t), status0MetaGenericDoc, &page, "acme")
	r.Contains(out, `<span class="st unknown" title="`+title+`">Outage</span>`)
	r.Contains(out, `<span class="st down">Outage</span>`)
}

func TestBuildNoScriptView_Details(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	start := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	page := statuspages.StatusPageResponse{
		Name:          "Acme",
		Slug:          "public",
		Description:   strPtr("  Our services  "),
		LogoURL:       strPtr("/pub/status-page-assets/logo"),
		Language:      strPtr("fr"),
		OverallStatus: "maintenance",
		Sections: []statuspages.StatusPageSectionResponse{{
			Name: "Core",
			Resources: []statuspages.StatusPageResourceResponse{
				// No public name: the check name is used.
				{
					Check: &statuspages.ResourceCheckInfo{Name: strPtr("Database"), Status: "up"},
					Availability: &statuspages.ResourceAvailabilityData{
						BucketUnit: "hour",
						DailyAvailability: []statuspages.AvailabilityPoint{
							{Date: "2026-12-08", Time: "2026-12-08T01:00:00Z", AvailabilityPct: 99, Status: "degraded"},
						},
					},
				},
				// No name at all: skipped.
				{Check: &statuspages.ResourceCheckInfo{Status: "up"}},
			},
		}, {Name: "Empty"}},
		ActiveIncidents: []statuspages.PublicIncident{{
			Title:        "Database slow",
			Translations: models.Translations{"fr": {Title: "Base de données lente"}},
			Updates: []statuspages.PublicIncidentUpdate{
				{BodyMarkdown: "first", PublishedAt: start},
				{
					BodyMarkdown: "latest", PublishedAt: start.Add(time.Hour),
					Translations: models.Translations{"fr": {Title: "t", Body: "dernière"}},
				},
				{BodyMarkdown: "middle", PublishedAt: start.Add(time.Minute)},
			},
		}},
		Maintenance: &statuspages.PublicMaintenanceBlocks{
			Ongoing:  []statuspages.PublicMaintenance{{Title: "Upgrade", StartsAt: start, EndsAt: start.Add(time.Hour)}},
			Upcoming: []statuspages.PublicMaintenance{{Title: "Migration", StartsAt: start, EndsAt: start.Add(2 * time.Hour)}},
		},
	}

	view := buildNoScriptView(&page, "acme", start)

	r.Equal("Our services", view.Description)
	r.Equal("/pub/status-page-assets/logo", view.Logo)
	r.Equal("En maintenance", view.Overall)
	r.Len(view.Sections, 1)
	r.Len(view.Sections[0].Resources, 1)

	item := view.Sections[0].Resources[0]
	r.Equal("Database", item.Name)
	r.Equal("il y a 1 h", item.From)
	r.Equal("Aujourd'hui", item.To)
	r.Equal([]noScriptBar{{Class: "warn", Title: "2026-12-08 01:00 UTC: 99.00% de disponibilité"}}, item.Bars)

	r.Equal([]noScriptIncident{{
		Title: "Base de données lente", Started: "0001-01-01 00:00 UTC", Update: "dernière",
	}}, view.Incidents)
	r.Equal([]noScriptMaintenance{{Title: "Upgrade", When: "Fin 2026-12-08 02:00 UTC"}}, view.Ongoing)
	r.Equal([]noScriptMaintenance{
		{Title: "Migration", When: "2026-12-08 01:00 UTC → 2026-12-08 03:00 UTC"},
	}, view.Upcoming)

	// A logo that is not first-party is not rendered (img-src 'self').
	page.LogoURL = strPtr("https://cdn.acme.com/logo.png")
	r.Empty(buildNoScriptView(&page, "acme", start).Logo)
}

// TestServeStatus0IndexForCustomHost_NoScript checks the custom-domain shell:
// the public page gets the snapshot, the password page does not.
func TestServeStatus0IndexForCustomHost_NoScript(t *testing.T) {
	t.Parallel()

	cases := []struct {
		slug, visibility string
		want             bool
	}{
		{slug: "public", visibility: models.StatusPageVisibilityPublic, want: true},
		{slug: "locked", visibility: "password", want: false},
	}

	for _, testCase := range cases {
		t.Run(testCase.slug, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			ctx, srv := setupStatus0MetaServer(t)
			srv.status0FS = fstest.MapFS{"status0res/index.html": {Data: []byte(status0MetaGenericDoc)}}

			req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
			req.Host = "status.acme.com"
			rec := httptest.NewRecorder()

			srv.serveStatus0IndexForCustomHost(rec, req, &resolvedCustomDomain{
				OrgSlug: "acme", Slug: testCase.slug, Name: "Acme", Visibility: testCase.visibility,
			})

			r.Equal(http.StatusOK, rec.Code)
			r.Equal(testCase.want, strings.Contains(rec.Body.String(), `class="sp-nojs"`))
		})
	}
}

// TestNoScriptAvailability_MaintenanceBar pins the no-JS rendering of a bar that
// failed only during planned maintenance (spec 2026-12-08-06): the blue "maint"
// class and the maintenance label, never a percentage. The up bar beside it is
// the positive control.
func TestNoScriptAvailability_MaintenanceBar(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	labels := noScriptLocales()["en"]
	item := &noScriptItem{}
	noScriptAvailability(item, &statuspages.ResourceAvailabilityData{
		DailyAvailability: []statuspages.AvailabilityPoint{
			{Date: "2026-12-07", Status: "maintenance", AvailabilityPct: 80},
			{Date: "2026-12-08", Status: "up", AvailabilityPct: 100},
		},
	}, &labels)

	r.Len(item.Bars, 2)
	r.Equal("maint", item.Bars[0].Class)
	r.Equal("2026-12-07: "+labels.Maintenance, item.Bars[0].Title)
	r.Equal("ok", item.Bars[1].Class)
	r.Contains(item.Bars[1].Title, "100.00%")
}

func TestInjectStatus0NoScript_RefreshFollowsThePage(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		interval int
		want     string
	}{
		{0, ``},
		{15, `content="60"`},
		{300, `content="300"`},
	}

	for _, testCase := range testCases {
		r := require.New(t)
		page := noScriptTestPage()
		page.RefreshIntervalSeconds = testCase.interval

		out := injectStatus0NoScript(noScriptTestRequest(t), status0MetaGenericDoc, &page, "acme")
		head, _, _ := strings.Cut(out, "</head>")

		if testCase.want == "" {
			r.NotContains(head, `http-equiv="refresh"`)
		} else {
			r.Contains(head, `http-equiv="refresh" `+testCase.want)
		}
	}
}
