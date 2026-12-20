package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

const (
	packSecretPassword = "hunter2-basic-auth-password"
	packSecretToken    = "TOKENSECRET-9f8e7d"
	packSecretPrivate  = "PRIVATESECRET-private-config"
	packSecretSealed   = "SEALEDSECRET-sealed-blob"
)

type packEnv struct {
	*membersRouteEnv
	from, to time.Time
}

// seedPack fills an organization with one of everything the pack reads.
func seedPack(t *testing.T) *packEnv {
	t.Helper()

	r := require.New(t)
	env := &packEnv{membersRouteEnv: newMembersRouteEnv(t)}
	ctx := t.Context()
	dbSvc := env.server.dbService
	now := time.Now().UTC()

	env.from = now.Add(-72 * time.Hour).Truncate(time.Second)
	env.to = now.Add(time.Hour) // clamped to now by the endpoint

	check := models.NewCheck(env.orgUID, "pack-http", "http")
	name := "Pack HTTP"
	check.Name = &name
	check.Config = models.JSONMap{
		"url": "https://bob:" + packSecretPassword + "@example.com/path?token=" + packSecretToken,
	}
	private := packSecretPrivate
	check.ConfigPrivate = &private
	sealed := packSecretSealed
	check.ConfigSealed = &sealed
	r.NoError(dbSvc.CreateCheck(ctx, check))

	other := models.NewCheck(env.orgUID, "pack-tcp", "tcp")
	other.Config = models.JSONMap{"host": "db.example.com", "port": float64(5432)}
	r.NoError(dbSvc.CreateCheck(ctx, other))

	admin, err := dbSvc.GetUserByEmail(ctx, "admin@members-route.example")
	r.NoError(err)

	incident := models.NewIncident(env.orgUID, check.UID, now.Add(-5*time.Hour), "Pack outage")
	r.NoError(dbSvc.CreateIncident(ctx, incident))

	acked, resolved := now.Add(-4*time.Hour), now.Add(-3*time.Hour)
	state := models.IncidentStateResolved
	postmortem := "# Root cause\n\nA bad deploy. <script>alert(1)</script>\n"
	r.NoError(dbSvc.UpdateIncident(ctx, incident.UID, &models.IncidentUpdate{
		State: &state, AcknowledgedAt: &acked, AcknowledgedBy: &admin.UID,
		ResolvedAt: &resolved, ResolvedBy: &admin.UID,
		Postmortem: &postmortem, PostmortemUpdatedAt: &resolved, PostmortemUpdatedBy: &admin.UID,
	}))

	window := models.NewMaintenanceWindow(env.orgUID, "Pack DB upgrade", now.Add(-2*time.Hour), now.Add(-time.Hour))
	window.CreatedBy = &admin.UID
	r.NoError(dbSvc.CreateMaintenanceWindow(ctx, window))
	r.NoError(dbSvc.SetMaintenanceWindowChecks(ctx, window.UID, []string{check.UID}, nil))

	event := models.NewEvent(env.orgUID, models.EventTypeOrgSettingsUpdated, models.ActorTypeUser)
	event.ActorUID = &admin.UID
	event.CreatedAt = now.Add(-2 * time.Hour)
	r.NoError(dbSvc.CreateEvent(ctx, event))

	// A policy whose name a spreadsheet would read as a formula (coverage.csv).
	r.NoError(dbSvc.CreateEscalationPolicy(ctx, models.NewEscalationPolicy(env.orgUID, "=SUM(1+1)")))

	// A check disabled during the period (coverage.csv, check_disabled).
	disabled := false
	r.NoError(dbSvc.UpdateCheck(ctx, other.UID, &models.CheckUpdate{Enabled: &disabled}))

	// The pack's end is the current second, truncated: what was just created
	// (the checks' first versions) belongs to the period once that second is over.
	time.Sleep(1100 * time.Millisecond)

	return env
}

func (e *packEnv) packPath(extra string) string {
	query := url.Values{"from": {e.from.Format(time.RFC3339)}, "to": {e.to.Format(time.RFC3339)}}

	return "/api/v1/orgs/" + e.orgSlug + "/evidence-pack?" + query.Encode() + extra
}

func (e *packEnv) download(t *testing.T) map[string][]byte {
	t.Helper()

	resp := e.do(http.MethodGet, e.packPath(""), e.jwts[models.MemberRoleAdmin], "", nil)
	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "application/zip", resp.Header.Get("Content-Type"))
	require.Contains(t, resp.Header.Get("Content-Disposition"), "solidping-evidence-"+e.orgSlug)

	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	require.NoError(t, err)

	files := map[string][]byte{}

	for _, entry := range reader.File {
		handle, openErr := entry.Open()
		require.NoError(t, openErr)

		content, readErr := io.ReadAll(handle)
		require.NoError(t, readErr)
		require.NoError(t, handle.Close())

		files[entry.Name] = content
	}

	return files
}

func csvOf(t *testing.T, content []byte) [][]string {
	t.Helper()

	rows, err := csv.NewReader(bytes.NewReader(content)).ReadAll()
	require.NoError(t, err)

	return rows
}

// TestEvidencePackRoutes covers the access matrix and the validation.
func TestEvidencePackRoutes(t *testing.T) {
	t.Parallel()

	env := newMembersRouteEnv(t)
	path := "/api/v1/orgs/" + env.orgSlug + "/evidence-pack"
	day := "2026-01-01T00:00:00Z"

	for _, role := range []models.MemberRole{models.MemberRoleUser, models.MemberRoleViewer} {
		resp := env.do(http.MethodGet, path+"?from="+day+"&to=2026-02-01T00:00:00Z", env.jwts[role], "", nil)
		require.Equal(t, http.StatusForbidden, resp.StatusCode, role)
		require.Equal(t, base.ErrorCodeForbidden, decodeErrorCode(t, resp))
		_ = resp.Body.Close()
	}

	resp := env.do(http.MethodGet, path+"?from="+day+"&to=2026-02-01T00:00:00Z", "", "", nil)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	_ = resp.Body.Close()

	for name, query := range map[string]string{
		"from missing":     "?to=2026-02-01",
		"to missing":       "?from=2026-01-01",
		"inverted":         "?from=2026-02-01&to=2026-01-01",
		"empty":            "?from=2026-01-01&to=2026-01-01",
		"more than a year": "?from=2024-01-01&to=2026-01-01",
		"bad date":         "?from=yesterday&to=2026-01-01",
		"bad timezone":     "?from=2026-01-01&to=2026-02-01&timezone=Mars/Base",
		"all in future":    "?from=2999-01-01&to=2999-02-01",
	} {
		resp = env.do(http.MethodGet, path+query, env.jwts[models.MemberRoleAdmin], "", nil)
		require.Equal(t, http.StatusBadRequest, resp.StatusCode, name)
		require.Equal(t, base.ErrorCodeValidationError, decodeErrorCode(t, resp), name)
		_ = resp.Body.Close()
	}

	resp = env.do(http.MethodGet, "/api/v1/orgs/nope-"+env.orgSlug+"/evidence-pack?from=2026-01-01&to=2026-02-01",
		env.jwts[models.MemberRoleOwner], "", nil)
	require.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, resp.StatusCode)
	_ = resp.Body.Close()
}

// TestEvidencePackContent downloads a pack and checks every requirement of the
// spec that is about its content.
func TestEvidencePackContent(t *testing.T) {
	t.Parallel()

	env := seedPack(t)
	files := env.download(t)

	wantFiles := []string{
		"README.html", "availability.html", "incidents.csv", "incidents.html", "audit-log.csv",
		"changes.csv", "inventory.csv", "access-review.csv", "coverage.csv", "manifest.json",
	}
	for _, name := range wantFiles {
		require.Contains(t, files, name)
	}

	// Manifest: every other file, with its size and SHA-256.
	var manifest struct {
		Period struct {
			From     string `json:"from"`
			To       string `json:"to"`
			Timezone string `json:"timezone"`
		} `json:"period"`
		GeneratedBy struct {
			Email string `json:"email"`
		} `json:"generatedBy"`
		Organization struct {
			Slug string `json:"slug"`
		} `json:"organization"`
		Files []struct {
			Name   string `json:"name"`
			Bytes  int    `json:"bytes"`
			SHA256 string `json:"sha256"`
		} `json:"files"`
		SolidpingVersion string `json:"solidpingVersion"`
	}

	require.NoError(t, json.Unmarshal(files["manifest.json"], &manifest))
	require.Equal(t, "UTC", manifest.Period.Timezone)
	require.Equal(t, env.orgSlug, manifest.Organization.Slug)
	require.Equal(t, "admin@members-route.example", manifest.GeneratedBy.Email)
	require.NotEmpty(t, manifest.SolidpingVersion)
	require.Len(t, manifest.Files, len(files)-1)

	for _, file := range manifest.Files {
		sum := sha256.Sum256(files[file.Name])
		require.Equal(t, hex.EncodeToString(sum[:]), file.SHA256, file.Name)
		require.Len(t, files[file.Name], file.Bytes, file.Name)
	}

	// Incidents: actors, durations, post-mortem flag; the post-mortem file and page.
	incidents := csvOf(t, files["incidents.csv"])
	require.Len(t, incidents, 2)
	row := map[string]string{}

	for i, column := range incidents[0] {
		row[column] = incidents[1][i]
	}

	require.Equal(t, "Pack HTTP", row["check"])
	require.Equal(t, "admin@members-route.example", row["acknowledged_by"])
	require.Equal(t, "admin@members-route.example", row["resolved_by"])
	require.Equal(t, "3600", row["time_to_acknowledge_seconds"])
	require.Equal(t, "7200", row["time_to_resolve_seconds"])
	require.Equal(t, "true", row["has_postmortem"])

	postmortem := files["postmortems/"+row["uid"]+".md"]
	require.Contains(t, string(postmortem), "# Root cause")
	require.Contains(t, string(postmortem), "Last edited by: admin@members-route.example")
	require.Contains(t, string(files["incidents.html"]), "Root cause")
	require.NotContains(t, string(files["incidents.html"]), "<script>")
	require.Contains(t, string(files["incidents.html"]), "median 1h0m0s")

	// Changes: the versions of the checks (with origin) and the maintenance window.
	changes := string(files["changes.csv"])
	require.Contains(t, changes, "check_version,")
	require.Contains(t, changes, "maintenance_window,")
	require.Contains(t, changes, "Pack DB upgrade")
	require.Contains(t, changes, "check:Pack HTTP")

	// Inventory: both checks, sanitized targets, no config.
	inventory := string(files["inventory.csv"])
	require.Contains(t, inventory, "https://example.com/path?token=REDACTED")
	require.Contains(t, inventory, "db.example.com:5432")

	// Access review with its extra columns.
	review := csvOf(t, files["access-review.csv"])
	require.Equal(t, []string{"last_review_at", "last_review_by"}, review[0][len(review[0])-2:])

	// Monitoring coverage: every enabled check routed, the policy gap with its
	// formula neutralized, the members, the disabled interval; the README sums it up.
	coverage := csvOf(t, files["coverage.csv"])
	require.Equal(t, []string{
		"kind", "subject_uid", "subject_name", "status", "detail", "from", "to", "seconds", "actor",
	}, coverage[0])

	kinds := map[string][]string{}
	for _, line := range coverage[1:] {
		kinds[line[0]] = append(kinds[line[0]], line[2]+"|"+line[3])
	}

	require.Equal(t, []string{"Pack HTTP|none"}, kinds["check_routing"])
	require.Equal(t, []string{"'=SUM(1+1)|no_steps"}, kinds["policy_gap"])
	require.NotEmpty(t, kinds["member"])
	require.Equal(t, []string{"pack-tcp|disabled"}, kinds["check_disabled"])
	require.NotContains(t, string(files["coverage.csv"]), "\n=SUM")
	require.Contains(t, string(files["README.html"]), "Monitoring coverage")
	require.Contains(t, string(files["README.html"]), "1 alert nobody")

	// Audit log: the settings event, and none of the export bookkeeping.
	require.Contains(t, string(files["audit-log.csv"]), "org.settings_updated")

	// No secret anywhere.
	for name, content := range files {
		for _, secret := range []string{packSecretPassword, packSecretToken, packSecretPrivate, packSecretSealed} {
			require.NotContains(t, string(content), secret, name)
		}
	}

	// The HTML loads and links nothing.
	external := regexp.MustCompile(`(?i)(src|href)\s*=\s*["']?\s*(https?:)?//`)
	for _, name := range []string{"README.html", "availability.html", "incidents.html"} {
		require.NotRegexp(t, external, string(files[name]), name)
		require.NotContains(t, string(files[name]), "<script", name)
		require.NotContains(t, string(files[name]), "unsubscribe", name)
	}

	require.Contains(t, string(files["availability.html"]), "Availability")

	// The generation is audited, with the hashes of the files.
	events, err := env.server.dbService.ListEvents(t.Context(), &models.ListEventsFilter{
		OrganizationUID: env.orgUID,
		EventTypes:      []models.EventType{models.EventTypeOrgEvidencePackGenerated},
		Limit:           10,
	})
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Contains(t, toJSON(t, events[0].Payload), manifest.Files[0].SHA256)
}

func toJSON(t *testing.T, value any) string {
	t.Helper()

	raw, err := json.Marshal(value)
	require.NoError(t, err)

	return string(raw)
}

// TestEvidencePackAuditLogMatchesExport: audit-log.csv is the audit log export
// of the same range, byte for byte.
func TestEvidencePackAuditLogMatchesExport(t *testing.T) {
	t.Parallel()

	env := seedPack(t)
	files := env.download(t)

	var manifest struct {
		Period struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"period"`
	}

	require.NoError(t, json.Unmarshal(files["manifest.json"], &manifest))

	query := url.Values{"since": {manifest.Period.From}, "until": {manifest.Period.To}, "format": {"csv"}}
	resp := env.do(http.MethodGet, "/api/v1/orgs/"+env.orgSlug+"/events/export?"+query.Encode(),
		env.jwts[models.MemberRoleAdmin], "", nil)

	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	exported, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, string(exported), string(files["audit-log.csv"]))
	require.True(t, strings.HasPrefix(string(exported), "time,event_type"))
}
