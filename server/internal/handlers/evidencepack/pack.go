package evidencepack

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"time"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/handlers/accessreview"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
	"github.com/fclairamb/solidping/server/internal/i18n/recipient"
	"github.com/fclairamb/solidping/server/internal/monitoringcoverage"
	"github.com/fclairamb/solidping/server/internal/slo"
	"github.com/fclairamb/solidping/server/internal/uptimereport"
	"github.com/fclairamb/solidping/server/internal/version"
)

// File names of the pack.
const (
	fileREADME       = "README.html"
	fileAvailability = "availability.html"
	fileIncidentsCSV = "incidents.csv"
	fileIncidentsHTM = "incidents.html"
	filePostmortems  = "postmortems/"
	fileAuditLog     = "audit-log.csv"
	fileChanges      = "changes.csv"
	fileInventory    = "inventory.csv"
	fileAccessReview = "access-review.csv"
	fileCoverage     = "coverage.csv"
	fileManifest     = "manifest.json"
)

// ErrOrganizationNotFound is returned when the organization does not exist.
var ErrOrganizationNotFound = errors.New("organization not found")

// Service builds evidence packs.
type Service struct {
	db        db.Service
	events    *events.Service
	access    *accessreview.Service
	builder   *uptimereport.Builder
	formatter *email.TemplateFormatter
	cfg       *config.Config
	now       func() time.Time
}

// WithConfig sets the configuration the audit retention is resolved with
// (spec 2026-12-16-32). Without it the built-in defaults apply.
func (s *Service) WithConfig(cfg *config.Config) *Service {
	s.cfg = cfg

	return s
}

// NewService creates the evidence pack service.
func NewService(
	dbService db.Service, eventsService *events.Service, accessService *accessreview.Service,
	builder *uptimereport.Builder,
) *Service {
	// No base URL: the pack must not point at, or load from, any server.
	// NewFormatter only applies its options and never fails.
	formatter, _ := email.NewFormatter()

	return &Service{
		db: dbService, events: eventsService, access: accessService, builder: builder,
		formatter: formatter, now: time.Now,
	}
}

// Now returns the service's clock (the handler clamps "to" with it).
func (s *Service) Now() time.Time { return s.now() }

// Pack is a pack ready to be streamed: everything that can fail before the
// first byte has been done.
type Pack struct {
	Org         *models.Organization
	Params      *Params
	User        *models.User
	GeneratedAt time.Time

	availability []byte
	coverage     *monitoringcoverage.Report
	retention    manifestRetention
}

// Prepare resolves the organization and builds the availability report, so
// that the failures a client should see as a JSON error happen before the
// first byte of the zip.
func (s *Service) Prepare(
	ctx context.Context, orgSlug string, params *Params, user *models.User,
) (*Pack, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return nil, ErrOrganizationNotFound
	}

	now := s.now().UTC()

	data, err := s.builder.BuildWindow(ctx, org, slo.Window{Start: params.From, End: params.To}, params.Timezone, now)
	if err != nil {
		return nil, fmt.Errorf("build availability report: %w", err)
	}

	written, loc := data.ForReader(ctx, org.UID, user.Email, recipient.HintFromUser(user))

	_, html, _, err := s.formatter.Format(uptimereport.TemplateName, loc, &written)
	if err != nil {
		return nil, fmt.Errorf("render availability report: %w", err)
	}

	coverage, err := monitoringcoverage.Build(ctx, s.db, org.UID,
		monitoringcoverage.Period{From: params.From, To: params.To}, now)
	if err != nil {
		return nil, fmt.Errorf("build monitoring coverage: %w", err)
	}

	return &Pack{
		Org: org, Params: params, User: user, GeneratedAt: now, availability: []byte(html), coverage: coverage,
		retention: retentionOf(audit.EffectiveRetention(ctx, s.db, s.cfg, org.UID), params.From, now),
	}, nil
}

// fileEntry is a manifest line.
type fileEntry struct {
	Name   string `json:"name"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// packWriter writes zip entries, hashing and counting each as it goes.
type packWriter struct {
	zip      *zip.Writer
	modified time.Time
	files    []fileEntry

	current *entryWriter
}

type entryWriter struct {
	name  string
	out   io.Writer
	hash  hash.Hash
	bytes int64
}

func (e *entryWriter) Write(data []byte) (int, error) {
	written, err := e.out.Write(data)
	e.bytes += int64(written)
	_, _ = e.hash.Write(data[:written])

	return written, err //nolint:wrapcheck // the zip writer's error is the answer
}

func newPackWriter(out io.Writer, modified time.Time) *packWriter {
	return &packWriter{zip: zip.NewWriter(out), modified: modified}
}

// open starts an entry; the previous one is finished first.
func (p *packWriter) open(name string) (io.Writer, error) {
	if err := p.closeEntry(); err != nil {
		return nil, err
	}

	out, err := p.zip.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: p.modified})
	if err != nil {
		return nil, fmt.Errorf("create %s: %w", name, err)
	}

	p.current = &entryWriter{name: name, out: out, hash: sha256.New()}

	return p.current, nil
}

// closeEntry records the manifest line of the entry being written.
func (p *packWriter) closeEntry() error {
	if p.current == nil {
		return nil
	}

	p.files = append(p.files, fileEntry{
		Name: p.current.name, Bytes: p.current.bytes, SHA256: hex.EncodeToString(p.current.hash.Sum(nil)),
	})
	p.current = nil

	return nil
}

// add writes a whole entry through fill.
func (p *packWriter) add(name string, fill func(io.Writer) error) error {
	out, err := p.open(name)
	if err != nil {
		return err
	}

	if err = fill(out); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}

	return p.closeEntry()
}

func (p *packWriter) addBytes(name string, content []byte) error {
	return p.add(name, func(out io.Writer) error {
		_, err := out.Write(content)

		return err //nolint:wrapcheck // wrapped by add
	})
}

// Write streams the zip: every file, then the manifest. The audit event is
// recorded once every file has been hashed and before the manifest, so it
// carries the hashes the manifest carries.
func (s *Service) Write(ctx context.Context, out io.Writer, pack *Pack) error {
	archive := newPackWriter(out, pack.GeneratedAt)

	dir := newDirectory(s.db, pack.Org.UID)

	incidents, err := s.loadIncidents(ctx, pack.Org.UID, pack.Params)
	if err != nil {
		return err
	}

	steps := []func() error{
		func() error { return s.writeREADME(archive, pack) },
		func() error { return archive.addBytes(fileAvailability, pack.availability) },
		func() error { return s.writeIncidentsCSV(ctx, archive, dir, incidents) },
		func() error { return s.writeIncidentsHTML(ctx, archive, dir, pack, incidents) },
		func() error { return s.writePostmortems(ctx, archive, dir, incidents) },
		func() error { return s.writeAuditLog(ctx, archive, pack) },
		func() error { return s.writeChanges(ctx, archive, dir, pack) },
		func() error { return s.writeInventory(ctx, archive, dir) },
		func() error { return s.writeAccessReview(ctx, archive, pack) },
		func() error { return s.writeCoverage(archive, pack) },
	}

	for _, step := range steps {
		if err = step(); err != nil {
			return err
		}
	}

	if err = archive.closeEntry(); err != nil {
		return err
	}

	s.recordGenerated(ctx, pack, archive.files)

	if err = s.writeManifest(archive, pack); err != nil {
		return err
	}

	if err = archive.zip.Close(); err != nil {
		return fmt.Errorf("finish zip: %w", err)
	}

	return nil
}

func (s *Service) recordGenerated(ctx context.Context, pack *Pack, files []fileEntry) {
	hashes := make([]any, 0, len(files))
	for i := range files {
		hashes = append(hashes, map[string]any{"name": files[i].Name, "sha256": files[i].SHA256})
	}

	audit.Record(ctx, s.db, pack.Org.UID, models.EventTypeOrgEvidencePackGenerated,
		audit.Target{Type: "organization", UID: pack.Org.UID, Name: pack.Org.Slug},
		models.JSONMap{
			"from":  pack.Params.From.Format(time.RFC3339),
			"to":    pack.Params.To.Format(time.RFC3339),
			"files": hashes,
		})
}

type manifest struct {
	Period           manifestPeriod       `json:"period"`
	AuditRetention   manifestRetention    `json:"auditRetention"`
	GeneratedAt      string               `json:"generatedAt"`
	GeneratedBy      manifestUser         `json:"generatedBy"`
	Organization     manifestOrganization `json:"organization"`
	SolidpingVersion string               `json:"solidpingVersion"`
	Commit           string               `json:"commit"`
	Files            []fileEntry          `json:"files"`
}

// manifestRetention is the audit retention at generation time (spec
// 2026-12-16-32). Horizon is generatedAt minus days, null when kept for ever.
// CoversPeriod is false when the period starts before the horizon: part of
// its audit log was already deleted.
type manifestRetention struct {
	Days         int     `json:"days"`
	Source       string  `json:"source"`
	KeptForever  bool    `json:"keptForever"`
	Horizon      *string `json:"horizon"`
	CoversPeriod bool    `json:"coversPeriod"`

	horizon time.Time
}

func retentionOf(retention audit.Retention, from, generatedAt time.Time) manifestRetention {
	out := manifestRetention{
		Days: retention.Days, Source: retention.Source, KeptForever: retention.KeptForever(), CoversPeriod: true,
	}

	if horizon, ok := retention.Horizon(generatedAt); ok {
		formatted := horizon.Format(time.RFC3339)
		out.Horizon = &formatted
		out.horizon = horizon
		out.CoversPeriod = !from.Before(horizon)
	}

	return out
}

type manifestPeriod struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Timezone string `json:"timezone"`
}

type manifestUser struct {
	UID   string `json:"uid"`
	Email string `json:"email"`
}

type manifestOrganization struct {
	UID  string `json:"uid"`
	Slug string `json:"slug"`
}

func (s *Service) writeManifest(archive *packWriter, pack *Pack) error {
	files := archive.files
	if files == nil {
		files = []fileEntry{}
	}

	content, err := json.MarshalIndent(manifest{
		Period: manifestPeriod{
			From:     pack.Params.From.Format(time.RFC3339),
			To:       pack.Params.To.Format(time.RFC3339),
			Timezone: pack.Params.Timezone,
		},
		AuditRetention:   pack.retention,
		GeneratedAt:      pack.GeneratedAt.Format(time.RFC3339),
		GeneratedBy:      manifestUser{UID: pack.User.UID, Email: pack.User.Email},
		Organization:     manifestOrganization{UID: pack.Org.UID, Slug: pack.Org.Slug},
		SolidpingVersion: version.Get().Version,
		Commit:           version.Get().Commit,
		Files:            files,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal manifest: %w", err)
	}

	header := &zip.FileHeader{Name: fileManifest, Method: zip.Deflate, Modified: archive.modified}

	out, err := archive.zip.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("create manifest: %w", err)
	}

	if _, err = out.Write(append(content, '\n')); err != nil {
		return fmt.Errorf("write manifest: %w", err)
	}

	return nil
}
