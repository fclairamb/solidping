package evidencepack

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"time"

	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer/html"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/incidentinsights"
)

// pageStyle is the inline CSS of the pack's pages: the look of the uptime
// report email, printable, loading nothing.
const pageStyle = `
body{font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Helvetica,Arial,sans-serif;color:#0f172a;
background:#f8fafc;margin:0;padding:24px;line-height:1.5}
main{max-width:860px;margin:0 auto;background:#fff;border:1px solid #e2e8f0;border-radius:8px;padding:24px 32px}
h1{font-size:24px;margin:0 0 4px}h2{font-size:18px;margin:28px 0 8px;border-bottom:1px solid #e2e8f0;padding-bottom:4px}
h3{font-size:15px;margin:20px 0 6px}.meta{color:#64748b;font-size:13px}
table{border-collapse:collapse;width:100%;font-size:13px;margin:8px 0}
th,td{text-align:left;border-bottom:1px solid #e2e8f0;padding:6px 8px;vertical-align:top}
th{color:#64748b;font-weight:600}code{background:#f1f5f9;padding:1px 4px;border-radius:3px;font-size:12px}
.incident{page-break-inside:avoid;margin-bottom:24px}
.postmortem{background:#f8fafc;border-left:3px solid #cbd5e1;padding:4px 16px}
.warning{background:#fef3c7;border-left:3px solid #d97706;padding:8px 12px}
@media print{body{background:#fff;padding:0}main{border:0;padding:0}}`

// fileDescription is a README line: what a file holds, the ISO 27001:2022
// Annex A controls and the SOC 2 Trust Services Criteria it gives evidence for.
type fileDescription struct {
	Name     string
	Content  string
	Controls string
	Criteria string
}

//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var packFiles = []fileDescription{
	{fileREADME, "This page.", "", ""},
	{
		fileAvailability,
		"Availability of every check over the period: per-check availability, SLO attainment and error budgets, " +
			"incident summary.",
		"5.30 ICT readiness, 8.16 Monitoring",
		"CC7.2, A1.1, A1.2",
	},
	{
		fileIncidentsCSV,
		"One row per incident overlapping the period: who acknowledged and resolved it, time to acknowledge, " +
			"time to resolve.",
		"5.24 to 5.27 Incident management",
		"CC7.3, CC7.4, CC7.5",
	},
	{
		fileIncidentsHTM,
		"Period insights (count, median time to acknowledge and to resolve), then each incident with its timeline " +
			"and its post-mortem.",
		"5.24 to 5.27 Incident management",
		"CC7.3, CC7.4, CC7.5",
	},
	{
		filePostmortems,
		"Each post-mortem as stored, in markdown, with a short header.",
		"5.27 Learning from information security incidents",
		"CC7.5",
	},
	{
		fileAuditLog,
		"The audit log of the period, the same CSV as the audit log export.",
		"8.15 Logging",
		"CC7.2",
	},
	{
		fileChanges,
		"Check versions created during the period (with their origin) and the maintenance windows overlapping it.",
		"8.32 Change management",
		"CC8.1",
	},
	{
		fileInventory,
		"The checks as they are at generation time: type, target (credentials removed), interval, regions, labels, " +
			"alert routing. Never the configuration.",
		"5.30 ICT readiness, 8.16 Monitoring",
		"CC7.2, A1.1",
	},
	{
		fileAccessReview,
		"The access review as it is at generation time (members, sign-in methods, two-factor status, tokens), with the " +
			"date and author of the last completed review.",
		"5.18 Access rights",
		"CC6.1, CC6.2, CC6.3",
	},
	{
		fileCoverage,
		"Monitoring coverage: how every enabled check is routed (paged, channel only, or nobody), the gaps of every " +
			"escalation policy and the members no policy reaches, as at generation time; and each interval a check " +
			"stayed disabled during the period.",
		"5.24 Incident management planning, 8.16 Monitoring",
		"CC7.2, CC7.3",
	},
	{
		fileManifest,
		"Period, generation time and author, product version, the audit log retention, and the size and SHA-256 of " +
			"every other file.",
		"Integrity of this pack",
		"",
	},
}

//nolint:gochecknoglobals // parsed once, immutable
var readmeTemplate = template.Must(template.New("readme").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Evidence pack - {{.OrgName}}</title>
<style>` + pageStyle + `</style></head><body><main>
<h1>Evidence pack</h1>
<p class="meta">{{.OrgName}} ({{.OrgSlug}}) &middot; {{.Period}}</p>
<p>This archive gathers, for one period, the evidence an auditor usually asks for: availability, incident
handling, changes, logs and access. Generated {{.GeneratedAt}} by {{.GeneratedBy}}. Every file is listed in
<code>manifest.json</code> with its size and its SHA-256.</p>
<p><strong>The inventory, the access review and the coverage routing are a snapshot taken at generation
time</strong>, not at the end of the period. Everything else covers the period: from {{.From}} (included) to
{{.To}} (excluded). CSV timestamps are UTC, RFC 3339.</p>
<h2>Audit log retention</h2>
{{if .Retention.KeptForever}}<p>This server keeps audit events for ever: <code>audit-log.csv</code> covers the whole
period.</p>{{else}}{{if .Retention.CoversPeriod}}<p>Audit events are kept {{.Retention.Days}} days
({{.RetentionSource}}): <code>audit-log.csv</code> covers the whole period.</p>{{else}}<p class="warning"
data-testid="audit-retention-warning"><strong>Part of the period's audit log has already been deleted.</strong>
Audit events are kept {{.Retention.Days}} days ({{.RetentionSource}}), so nothing older than {{.Horizon}} is
left: <code>audit-log.csv</code> starts at that date,
not at the start of the period.</p>{{end}}{{end}}
<p>This is the retention at generation time. A change of retention during the period is in
<code>audit-log.csv</code> as an <code>org.audit_retention.changed</code> row, with the number of days before and
after.</p>
<h2>Monitoring coverage</h2>
<p>{{.Coverage.Checks}} enabled checks: {{.Coverage.ChecksPaged}} page a person, {{.Coverage.ChecksChannelOnly}} only
reach a shared channel, {{.Coverage.ChecksUnrouted}} alert nobody. {{.Coverage.Policies}} escalation policies,
{{.Coverage.PoliciesWithGaps}} with gaps, {{.Coverage.PoliciesReachingNobody}} reaching nobody.
{{.Coverage.Members}} members, {{.Coverage.MembersUnreached}} reached by no policy. {{.Coverage.ChecksDisabledInPeriod}}
checks were disabled during the period, {{.DisabledTime}} in total. The routing, the policies and the members in
<code>coverage.csv</code> are a snapshot taken when the pack was generated; the disabled intervals cover the period.</p>
<h2>Files</h2>
<table><thead><tr><th>File</th><th>Content</th><th>ISO 27001 Annex A</th><th>SOC 2 criteria</th></tr></thead><tbody>
{{range .Files}}<tr><td><code>{{.Name}}</code></td><td>{{.Content}}</td><td>{{.Controls}}</td>
<td>{{.Criteria}}</td></tr>
{{end}}</tbody></table>
</main></body></html>
`))

func (s *Service) writeREADME(archive *packWriter, pack *Pack) error {
	loc := pack.Params.Location
	stamp := func(value time.Time) string { return value.In(loc).Format("2006-01-02 15:04 MST") }

	var buf bytes.Buffer

	err := readmeTemplate.Execute(&buf, map[string]any{
		"OrgName": pack.Org.DisplayName(), "OrgSlug": pack.Org.Slug, "Files": packFiles,
		"Period":       stamp(pack.Params.From) + " to " + stamp(pack.Params.To) + " (" + pack.Params.Timezone + ")",
		"From":         stamp(pack.Params.From),
		"To":           stamp(pack.Params.To),
		"GeneratedAt":  stamp(pack.GeneratedAt),
		"GeneratedBy":  pack.User.Email,
		"Coverage":     pack.coverage.Summary,
		"DisabledTime": (time.Duration(pack.coverage.Summary.DisabledSecondsTotal) * time.Second).String(),
		"Retention":    pack.retention,
		"Horizon":      stamp(pack.retention.horizon),
		"RetentionSource": map[string]string{
			audit.RetentionSourceOrganization: "set by the organization",
			audit.RetentionSourceServer:       "the server's retention",
		}[pack.retention.Source],
	})
	if err != nil {
		return fmt.Errorf("render readme: %w", err)
	}

	return archive.addBytes(fileREADME, buf.Bytes())
}

type timelineLine struct {
	Time  string
	Event string
	Actor string
}

type incidentView struct {
	Title        string
	Number       int64
	UID          string
	Check        string
	State        string
	Opened       string
	Acknowledged string
	Resolved     string
	Timeline     []timelineLine
	Postmortem   template.HTML
}

//nolint:gochecknoglobals // parsed once, immutable
var incidentsTemplate = template.Must(template.New("incidents").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Incidents - {{.OrgName}}</title>
<style>` + pageStyle + `</style></head><body><main>
<h1>Incidents</h1>
<p class="meta">{{.OrgName}} &middot; {{.Period}}</p>
<h2>Insights</h2>
<table><tbody>
<tr><th>Incidents</th><td>{{.Count}}</td></tr>
<tr><th>Acknowledged</th><td>{{.Acknowledged}} of {{.Paged}}</td></tr>
<tr><th>Time to acknowledge</th><td>{{.MTTA}}</td></tr>
<tr><th>Time to resolve</th><td>{{.MTTR}}</td></tr>
</tbody></table>
<h2>Incident list</h2>
{{range .Incidents}}<div class="incident">
<h3>#{{.Number}} {{.Title}}</h3>
<p class="meta"><code>{{.UID}}</code> &middot; {{.Check}} &middot; {{.State}}</p>
<table><tbody>
<tr><th>Opened</th><td>{{.Opened}}</td></tr>
<tr><th>Acknowledged</th><td>{{.Acknowledged}}</td></tr>
<tr><th>Resolved</th><td>{{.Resolved}}</td></tr>
</tbody></table>
{{if .Timeline}}<table><thead><tr><th>Time</th><th>Event</th><th>Actor</th></tr></thead><tbody>
{{range .Timeline}}<tr><td>{{.Time}}</td><td>{{.Event}}</td><td>{{.Actor}}</td></tr>
{{end}}</tbody></table>{{end}}
{{if .Postmortem}}<div class="postmortem">{{.Postmortem}}</div>{{end}}
</div>
{{else}}<p>No incident overlaps this period.</p>
{{end}}</main></body></html>
`))

// timelineLimit caps the events listed per incident, as the post-mortem draft does.
const timelineLimit = 1000

func (s *Service) writeIncidentsHTML(
	ctx context.Context, archive *packWriter, dir *directory, pack *Pack, incidents []*models.Incident,
) error {
	loc := pack.Params.Location
	stamp := func(value *time.Time) string {
		if value == nil {
			return "-"
		}

		return value.In(loc).Format("2006-01-02 15:04:05 MST")
	}

	views := make([]incidentView, 0, len(incidents))

	for _, incident := range incidents {
		view := incidentView{
			Title: incidentTitle(incident), Number: incident.Number, UID: incident.UID,
			Check: dir.checkName(ctx, incident.CheckUID), State: stateName(incident),
			Opened: stamp(&incident.StartedAt), Acknowledged: stamp(incident.AcknowledgedAt),
			Resolved: stamp(incident.ResolvedAt),
		}

		if hasPostmortem(incident) {
			var rendered bytes.Buffer

			source := []byte(*incident.Postmortem)
			// goldmark's default renderer (no html.WithUnsafe) drops raw HTML
			// and unsafe link schemes.
			if err := html.New().Render(&rendered, source, parser.New().Parse(source)); err != nil {
				return fmt.Errorf("render post-mortem of %s: %w", incident.UID, err)
			}

			view.Postmortem = template.HTML(rendered.String()) // sanitized by goldmark
		}

		timeline, err := s.timeline(ctx, dir, incident, stamp)
		if err != nil {
			return err
		}

		view.Timeline = timeline
		views = append(views, view)
	}

	insights := incidentinsights.Compute(incidents, pack.Params.From, pack.Params.To, pack.GeneratedAt)

	var buf bytes.Buffer

	err := incidentsTemplate.Execute(&buf, map[string]any{
		"OrgName": pack.Org.DisplayName(),
		"Period": pack.Params.From.In(loc).Format("2006-01-02") + " to " +
			pack.Params.To.In(loc).Format("2006-01-02") + " (" + pack.Params.Timezone + ")",
		"Count":        insights.Summary.IncidentCount,
		"Acknowledged": insights.Summary.AcknowledgedCount,
		"Paged":        insights.Summary.PagedCount,
		"MTTA":         describeStats(insights.Summary.TimeToAcknowledge),
		"MTTR":         describeStats(insights.Summary.TimeToResolve),
		"Incidents":    views,
	})
	if err != nil {
		return fmt.Errorf("render incidents: %w", err)
	}

	return archive.addBytes(fileIncidentsHTM, buf.Bytes())
}

func (s *Service) timeline(
	ctx context.Context, dir *directory, incident *models.Incident, stamp func(*time.Time) string,
) ([]timelineLine, error) {
	incidentUID := incident.UID

	items, err := s.db.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: dir.orgUID, IncidentUID: &incidentUID, Ascending: true, Limit: timelineLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("list events of incident %s: %w", incident.UID, err)
	}

	lines := make([]timelineLine, 0, len(items))

	for _, item := range items {
		created := item.CreatedAt
		lines = append(lines, timelineLine{
			Time: stamp(&created), Event: string(item.EventType), Actor: dir.user(ctx, item.ActorUID),
		})
	}

	return lines, nil
}

// describeStats phrases a median and p90 sample, or says there is none.
func describeStats(stats incidentinsights.DurationStats) string {
	if stats.MedianSeconds == nil {
		return "no sample"
	}

	text := "median " + (time.Duration(*stats.MedianSeconds) * time.Second).String()
	if stats.P90Seconds != nil {
		text += ", p90 " + (time.Duration(*stats.P90Seconds) * time.Second).String()
	}

	return fmt.Sprintf("%s (%d incidents)", text, stats.SampleCount)
}
