package app

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspages"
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
	r.Contains(body, `<span class="ok" title="2026-12-05: 100.00% uptime"></span>`)
	r.Contains(body, `<span class="down" title="2026-12-06: 98.50% uptime"></span>`)
	r.Contains(body, `<span class="none" title="2026-12-07: No data"></span>`)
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

	for _, lang := range []*string{nil, strPtr(""), strPtr("it"), strPtr("pt-BR")} {
		r.Equal("en", noScriptLanguage(&statuspages.StatusPageResponse{Language: lang}))
	}

	r.Equal("zh", noScriptLanguage(&statuspages.StatusPageResponse{Language: strPtr("zh_CN")}))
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

// TestNoScriptLocales_Complete pins that every language has every label: a
// missing key would render an empty string in the snapshot.
func TestNoScriptLocales_Complete(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	locales := noScriptLocales()
	r.ElementsMatch([]string{"en", "fr", "de", "es", "zh"}, mapsKeys(locales))

	for lang, labels := range locales {
		value := reflect.ValueOf(labels)
		for i := range value.NumField() {
			r.NotEmpty(value.Field(i).String(), "%s: %s", lang, value.Type().Field(i).Name)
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
