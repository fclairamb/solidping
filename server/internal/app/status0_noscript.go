package app

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspages"
	"github.com/fclairamb/solidping/server/internal/i18n"
	"github.com/fclairamb/solidping/server/internal/uptimebar"
)

// The no-JS snapshot of a public status page (issue #1296).
//
// status0 is a single-page app: with JavaScript off, a visitor used to get a
// blank page. The server already rewrites the status0 shell per page (title
// and Open Graph tags), so it also renders, inside <noscript>, a plain HTML
// snapshot of what the page shows: the overall status, every resource with its
// current status, open incidents and maintenance. A meta refresh, also inside
// <noscript>, reloads it every minute. A browser with JavaScript ignores both
// blocks, so the SPA is unaffected.
//
// It is an experiment: a 1x1 pixel inside the snapshot counts the visitors who
// see it (status_page_viewed_without_js), and that count decides whether it
// stays. Uptime bars, charts, history and the subscribe form are out of scope.
//
// Only a page that is enabled and `public` gets a snapshot. A password or
// private page keeps the bare shell, so the snapshot never shows what the
// unlock screen hides.

// noScriptRefreshSeconds is the snapshot's minimum reload period: the snapshot
// is a full HTML render, so a page's faster interval is floored here.
const noScriptRefreshSeconds = 60

// noScriptRefresh returns the snapshot's reload period for a page interval:
// the interval floored at noScriptRefreshSeconds, or 0 (no meta refresh) when
// the page's refresh is off.
func noScriptRefresh(intervalSeconds int) int {
	if intervalSeconds <= 0 {
		return 0
	}

	return max(intervalSeconds, noScriptRefreshSeconds)
}

// The public check statuses a resource can carry (statuspages.publicCheckStatus).
const (
	publicCheckUp       = "up"
	publicCheckDown     = "down"
	publicCheckDegraded = "degraded"
	publicCheckWarning  = "warning"
)

// noScriptTimeLayout formats times in the snapshot. UTC, since the server
// cannot know the visitor's zone without JavaScript.
const noScriptTimeLayout = "2006-01-02 15:04 UTC"

// noScriptStrings are the snapshot's labels (status0_noscript_locales.json).
type noScriptStrings struct {
	Operational         string `json:"operational"`
	Degraded            string `json:"degraded"`
	Partial             string `json:"partial"`
	Down                string `json:"down"`
	Maintenance         string `json:"maintenance"`
	Unknown             string `json:"unknown"`
	AllOperational      string `json:"allOperational"`
	SomeDegraded        string `json:"someDegraded"`
	PartialOutage       string `json:"partialOutage"`
	SystemOutage        string `json:"systemOutage"`
	UnderMaintenance    string `json:"underMaintenance"`
	StatusUnknown       string `json:"statusUnknown"`
	ActiveIncidents     string `json:"activeIncidents"`
	MaintenanceOngoing  string `json:"maintenanceOngoing"`
	MaintenanceUpcoming string `json:"maintenanceUpcoming"`
	Ends                string `json:"ends"`
	NoJSNote            string `json:"noJsNote"`
	Feed                string `json:"feed"`
	PoweredBy           string `json:"poweredBy"`
	UpdatedAt           string `json:"updatedAt"`
	Uptime              string `json:"uptime"`
	DaysAgo             string `json:"daysAgo"`
	HoursAgo            string `json:"hoursAgo"`
	Today               string `json:"today"`
	NoData              string `json:"noData"`
	DisabledLastStatus  string `json:"disabledLastStatus"`
	Legend              string `json:"legend"`
}

// noScriptLanguage picks the snapshot language from the page's own setting,
// resolved region-aware ("pt-BR" stays "pt-BR", bare "pt" lands on "pt-PT").
// Not from Accept-Language: the shell is shared-cacheable per URL, so it must
// not vary per visitor.
func noScriptLanguage(page *statuspages.StatusPageResponse) string {
	if page.Language != nil {
		if lang := i18n.Normalize(*page.Language); lang != "" {
			if _, ok := noScriptLocales()[lang]; ok {
				return lang
			}
		}
	}

	return "en"
}

func (l *noScriptStrings) status(status string) string {
	switch models.PageStatus(status) {
	case models.PageStatusOperational:
		return l.Operational
	case models.PageStatusDegraded:
		return l.Degraded
	case models.PageStatusPartial:
		return l.Partial
	case models.PageStatusDown:
		return l.Down
	case models.PageStatusMaintenance:
		return l.Maintenance
	case models.PageStatusUnknown:
		return l.Unknown
	default:
		return l.Unknown
	}
}

func (l *noScriptStrings) overall(status string) string {
	switch models.PageStatus(status) {
	case models.PageStatusOperational:
		return l.AllOperational
	case models.PageStatusDegraded:
		return l.SomeDegraded
	case models.PageStatusPartial:
		return l.PartialOutage
	case models.PageStatusDown:
		return l.SystemOutage
	case models.PageStatusMaintenance:
		return l.UnderMaintenance
	case models.PageStatusUnknown:
		return l.StatusUnknown
	default:
		return l.StatusUnknown
	}
}

// noScriptResourceStatus mirrors models.resourcePageStatus on the public
// payload: maintenance, then a declared incident impact, then the live status.
func noScriptResourceStatus(resource *statuspages.StatusPageResourceResponse) models.PageStatus {
	switch {
	case resource.Check == nil:
		return models.PageStatusUnknown
	case resource.Check.InMaintenance:
		return models.PageStatusMaintenance
	case resource.Impact != nil && resource.Impact.Rank() > 0:
		return resource.Impact.PageStatus()
	}

	switch resource.Check.Status {
	case publicCheckUp:
		return models.PageStatusOperational
	case publicCheckDown:
		return models.PageStatusDown
	case publicCheckDegraded, publicCheckWarning:
		return models.PageStatusDegraded
	default:
		return models.PageStatusUnknown
	}
}

// noScriptDisabled grays out a disabled check (issue #1729): its status is the
// last one it had, maintenance included, and the tooltip says so. An impact an
// open incident declares is not a frozen probe result, so it stays as is.
func noScriptDisabled(
	item *noScriptItem, resource *statuspages.StatusPageResourceResponse, labels *noScriptStrings,
) {
	if resource.Check == nil || !resource.Check.Disabled ||
		(resource.Impact != nil && resource.Impact.Rank() > 0) {
		return
	}

	last := *resource
	check := *resource.Check
	check.InMaintenance = false
	last.Check = &check

	item.Status = labels.status(string(noScriptResourceStatus(&last)))
	item.Class = noScriptStatusClass(models.PageStatusUnknown)
	item.Title = strings.ReplaceAll(labels.DisabledLastStatus, "{{status}}", item.Status)
}

func noScriptResourceName(resource *statuspages.StatusPageResourceResponse) string {
	if resource.PublicName != nil && strings.TrimSpace(*resource.PublicName) != "" {
		return *resource.PublicName
	}

	if resource.Check != nil && resource.Check.Name != nil {
		return *resource.Check.Name
	}

	return ""
}

type noScriptItem struct {
	Name, Status, Class string
	// Title is the status's native tooltip, set only on a disabled check.
	Title string
	// Uptime is the resource's availability over the page's history period,
	// formatted like status0 ("99.982%"), or "" when the page hides it.
	Uptime string
	// Bars are the period's buckets, oldest first, colored like status0's bar.
	Bars []noScriptBar
	// From and To label the two ends of the bar ("90 days ago", "Today").
	From, To string
}

// noScriptBar is one bucket of the uptime bar. Title is its native tooltip,
// which works without JavaScript.
type noScriptBar struct {
	Class, Title string
}

type noScriptSection struct {
	Name      string
	Resources []noScriptItem
}

type noScriptIncident struct {
	Title, Started, Update string
}

type noScriptMaintenance struct {
	Title, When string
}

type noScriptView struct {
	Lang        string
	L           noScriptStrings
	Name        string
	Logo        string
	Overall     string
	Uptime      string
	Class       string
	Updated     string
	Sections    []noScriptSection
	Incidents   []noScriptIncident
	Ongoing     []noScriptMaintenance
	Upcoming    []noScriptMaintenance
	FeedURL     string
	PixelURL    string
	ShowBrand   bool
	Description string
	// HasBars reports whether any resource rendered uptime bars, so the
	// template renders the status colour legend once for the whole snapshot
	// instead of repeating it under every check.
	HasBars bool
}

// noScriptStatusClass maps a status to the snapshot's CSS modifier.
func noScriptStatusClass(status models.PageStatus) string {
	switch status {
	case models.PageStatusOperational:
		return "ok"
	case models.PageStatusDegraded, models.PageStatusPartial:
		return "warn"
	case models.PageStatusDown:
		return "down"
	case models.PageStatusMaintenance:
		return "maint"
	case models.PageStatusUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}

func noScriptIncidentTitle(incident *statuspages.PublicIncident, lang string) string {
	if tr, ok := incident.Translations[lang]; ok && tr.Title != "" {
		return tr.Title
	}

	return incident.Title
}

func noScriptLatestUpdate(incident *statuspages.PublicIncident, lang string) string {
	if len(incident.Updates) == 0 {
		return ""
	}

	latest := incident.Updates[0]
	for i := range incident.Updates {
		if incident.Updates[i].PublishedAt.After(latest.PublishedAt) {
			latest = incident.Updates[i]
		}
	}

	if tr, ok := latest.Translations[lang]; ok && tr.Body != "" {
		return tr.Body
	}

	return latest.BodyMarkdown
}

func noScriptMaintenances(
	windows []statuspages.PublicMaintenance, labels *noScriptStrings, ongoing bool,
) []noScriptMaintenance {
	out := make([]noScriptMaintenance, 0, len(windows))

	for i := range windows {
		when := windows[i].StartsAt.UTC().Format(noScriptTimeLayout) + " → " +
			windows[i].EndsAt.UTC().Format(noScriptTimeLayout)
		if ongoing {
			when = labels.Ends + " " + windows[i].EndsAt.UTC().Format(noScriptTimeLayout)
		}

		out = append(out, noScriptMaintenance{Title: windows[i].Title, When: when})
	}

	return out
}

// noScriptPct formats an availability like status0 does (three decimals).
func noScriptPct(pct *float64) string {
	if pct == nil {
		return ""
	}

	return strconv.FormatFloat(*pct, 'f', 3, 64) + "%"
}

// noScriptBarClass maps an uptime bucket status (uptimebar vocabulary) to the
// snapshot's CSS modifier: green, amber, red, gray for no data.
func noScriptBarClass(status string) string {
	switch status {
	case uptimebar.StatusUp:
		return "ok"
	case uptimebar.StatusDegraded:
		return "warn"
	case uptimebar.StatusDown:
		return "down"
	case uptimebar.StatusMaintenance:
		return "maint"
	default:
		return "none"
	}
}

// noScriptAvailability fills the uptime percentage and the bar of an item.
func noScriptAvailability(item *noScriptItem, data *statuspages.ResourceAvailabilityData, labels *noScriptStrings) {
	if data == nil {
		return
	}

	item.Uptime = noScriptPct(data.OverallAvailabilityPct)

	for i := range data.DailyAvailability {
		point := &data.DailyAvailability[i]
		label := point.Date
		if data.BucketUnit == "hour" && point.Time != "" {
			if at, err := time.Parse(time.RFC3339, point.Time); err == nil {
				label = at.UTC().Format(noScriptTimeLayout)
			}
		}

		title := label + ": " + labels.NoData

		switch point.Status {
		case uptimebar.StatusNoData:
			// Keeps the "no data" title.
		case uptimebar.StatusMaintenance:
			title = label + ": " + labels.Maintenance
		default:
			title = label + ": " + strconv.FormatFloat(point.AvailabilityPct, 'f', 2, 64) + "% " + labels.Uptime
		}

		item.Bars = append(item.Bars, noScriptBar{Class: noScriptBarClass(point.Status), Title: title})
	}

	if count := len(data.DailyAvailability); count > 0 {
		item.To = labels.Today

		item.From = strings.ReplaceAll(labels.DaysAgo, "{{count}}", strconv.Itoa(count))
		if data.BucketUnit == "hour" {
			item.From = strings.ReplaceAll(labels.HoursAgo, "{{count}}", strconv.Itoa(count))
		}
	}
}

// buildNoScriptView turns the public page payload into what the template
// renders. orgSlug and pageSlug build the feed and pixel URLs, which are
// first-party API paths and so work on a custom domain too.
func buildNoScriptView(page *statuspages.StatusPageResponse, orgSlug string, now time.Time) noScriptView {
	lang := noScriptLanguage(page)
	labels := noScriptLocales()[lang]
	apiBase := "/api/v1/status-pages/" + url.PathEscape(orgSlug) + "/" + url.PathEscape(page.Slug)

	view := noScriptView{
		Lang:      lang,
		L:         labels,
		Name:      page.Name,
		Overall:   labels.overall(page.OverallStatus),
		Uptime:    noScriptPct(page.OverallAvailabilityPct),
		Class:     noScriptStatusClass(models.PageStatus(page.OverallStatus)),
		Updated:   now.UTC().Format(noScriptTimeLayout),
		PixelURL:  apiBase + "/nojs.gif",
		ShowBrand: !page.HideBranding,
	}

	if page.Description != nil {
		view.Description = strings.TrimSpace(*page.Description)
	}

	if page.LogoURL != nil && strings.HasPrefix(*page.LogoURL, "/") {
		view.Logo = *page.LogoURL
	}

	if page.Settings == nil || page.Settings.Subscriptions == nil || !page.Settings.Subscriptions.Hidden {
		view.FeedURL = apiBase + "/feed.xml"
	}

	for i := range page.Sections {
		section := noScriptSection{Name: page.Sections[i].Name}

		for j := range page.Sections[i].Resources {
			resource := &page.Sections[i].Resources[j]

			name := noScriptResourceName(resource)
			if name == "" {
				continue
			}

			status := noScriptResourceStatus(resource)
			item := noScriptItem{
				Name:   name,
				Status: labels.status(string(status)),
				Class:  noScriptStatusClass(status),
			}
			noScriptDisabled(&item, resource, &labels)
			noScriptAvailability(&item, resource.Availability, &labels)
			if len(item.Bars) > 0 {
				view.HasBars = true
			}
			section.Resources = append(section.Resources, item)
		}

		if len(section.Resources) > 0 {
			view.Sections = append(view.Sections, section)
		}
	}

	for i := range page.ActiveIncidents {
		incident := &page.ActiveIncidents[i]
		view.Incidents = append(view.Incidents, noScriptIncident{
			Title:   noScriptIncidentTitle(incident, lang),
			Started: incident.StartedAt.UTC().Format(noScriptTimeLayout),
			Update:  noScriptLatestUpdate(incident, lang),
		})
	}

	if page.Maintenance != nil {
		view.Ongoing = noScriptMaintenances(page.Maintenance.Ongoing, &labels, true)
		view.Upcoming = noScriptMaintenances(page.Maintenance.Upcoming, &labels, false)
	}

	return view
}

// noScriptTemplates parses status0_noscript.tmpl, which defines "head" (the
// refresh and the styles, before </head>) and "body" (the snapshot, right
// after <body>). Plain CSS with a dark variant: the page theme and custom CSS
// target the SPA and are not applied. The background is forced because the
// SPA's stylesheet still loads and paints the light body, while the inline
// script that would switch it to dark does not run.
//
//go:embed status0_noscript.tmpl
var noScriptTemplateSource string

// noScriptLocalesSource holds the snapshot's labels, keyed by language. They
// come from the status0 locales (web/status0/src/locales/*/status.json) so both
// renderings use the same words. Only the dashboard languages exist;
// anything else gets English.
//
//go:embed status0_noscript_locales.json
var noScriptLocalesSource []byte

//nolint:gochecknoglobals // parsed once from the embedded file
var noScriptTemplates = sync.OnceValue(func() *template.Template {
	return template.Must(template.New("nojs").Parse(noScriptTemplateSource))
})

//nolint:gochecknoglobals // parsed once from the embedded file
var noScriptLocales = sync.OnceValue(func() map[string]noScriptStrings {
	var locales map[string]noScriptStrings
	if err := json.Unmarshal(noScriptLocalesSource, &locales); err != nil {
		panic("invalid status0_noscript_locales.json: " + err.Error())
	}

	return locales
})

// injectStatus0NoScript adds the snapshot to the status0 shell. It returns
// the document unchanged when the page is not enabled and public, or when the
// shell has no </head> or <body> to anchor on.
func injectStatus0NoScript(
	req *http.Request, htmlDoc string, page *statuspages.StatusPageResponse, orgSlug string,
) string {
	if page == nil || !page.Enabled || page.Visibility != models.StatusPageVisibilityPublic {
		return htmlDoc
	}

	headIdx := strings.LastIndex(htmlDoc, "</head>")
	bodyIdx := strings.Index(htmlDoc, "<body>")

	if headIdx == -1 || bodyIdx == -1 || bodyIdx < headIdx {
		return htmlDoc
	}

	view := buildNoScriptView(page, orgSlug, time.Now())

	var head, body bytes.Buffer

	headData := map[string]int{"Refresh": noScriptRefresh(page.RefreshIntervalSeconds)}
	if err := noScriptTemplates().ExecuteTemplate(&head, "head", headData); err != nil {
		slog.WarnContext(req.Context(), "Rendering the no-JS status page head failed", "error", err)

		return htmlDoc
	}

	if err := noScriptTemplates().ExecuteTemplate(&body, "body", view); err != nil {
		slog.WarnContext(req.Context(), "Rendering the no-JS status page snapshot failed", "error", err)

		return htmlDoc
	}

	bodyEnd := bodyIdx + len("<body>")

	return htmlDoc[:headIdx] + head.String() + htmlDoc[headIdx:bodyEnd] + "\n" + body.String() + htmlDoc[bodyEnd:]
}
