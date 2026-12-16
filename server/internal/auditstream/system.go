package auditstream

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// SystemSinkResolver returns the sink and the target of a server-wide stream
// (spec 2026-12-16-07), false when the sink is not configured in this
// process: the stream then waits, its cursor kept.
type SystemSinkResolver func(sink string) (Sink, *Target, bool)

// SystemSinkMetricName is the sink label of a server-wide stream in the
// Prometheus series: "system-otlp", "system-syslog".
func SystemSinkMetricName(sink string) string {
	return "system-" + sink
}

// ReadEvents reads the trail of a stream: its organization's events, or
// every organization's for a server-wide stream.
func ReadEvents(
	ctx context.Context, database db.Service, stream *models.AuditStream, filter *models.ListEventsFilter,
) ([]*models.Event, error) {
	if stream.SystemSink != nil {
		return database.ListEventsAcrossOrganizations(ctx, filter)
	}

	return database.ListEvents(ctx, filter)
}

// loadSystem resolves the sink of a server-wide stream. There is no
// integration and no organization: no pause, no stop, no last word.
func (r *run) loadSystem(ctx context.Context) bool {
	eng := r.engine
	name := *r.stream.SystemSink

	if eng.SystemSinks == nil {
		return false
	}

	sink, target, ok := eng.SystemSinks(name)
	if !ok {
		return false
	}

	r.sink = sink
	r.target = target
	r.sinkName = SystemSinkMetricName(name)
	r.orgs = map[string]*models.Organization{}

	r.applyRetention(ctx)

	return true
}

// buildWire renders rows for the sink. A server-wide stream renders each
// run of consecutive rows of one organization with that organization, so
// the global (created_at, uid) order is kept.
func (r *run) buildWire(ctx context.Context, rows []*models.Event) []WireEvent {
	if r.stream.SystemSink == nil {
		return BuildWireEvents(ctx, r.engine.Renderer, r.org, rows)
	}

	out := make([]WireEvent, 0, len(rows))

	for start := 0; start < len(rows); {
		end := start + 1
		for end < len(rows) && rows[end].OrganizationUID == rows[start].OrganizationUID {
			end++
		}

		out = append(out, BuildWireEvents(ctx, r.engine.Renderer, r.organization(ctx, rows[start].OrganizationUID),
			rows[start:end])...)
		start = end
	}

	return out
}

// organization resolves an organization once per run. One that cannot be
// read (deleted meanwhile) is named by its uid alone.
func (r *run) organization(ctx context.Context, uid string) *models.Organization {
	if org, ok := r.orgs[uid]; ok {
		return org
	}

	org, err := r.engine.DB.GetOrganization(ctx, uid)
	if err != nil || org == nil {
		org = &models.Organization{UID: uid}
	}

	r.orgs[uid] = org

	return org
}

// SystemStreamSpec is the configured state of one server-wide sink.
type SystemStreamSpec struct {
	Sink       string
	Enabled    bool
	Categories []string
}

// ReconcileSystemStreams brings the server-wide stream rows in line with the
// configuration, at startup (spec 2026-12-16-07 §1):
//
//   - turned on for the first time: the row is created with its cursor at
//     now, no backfill;
//   - still on: the cursor is kept, so a restart loses nothing; the
//     categories follow the configuration;
//   - turned off: the row is disabled;
//   - turned on again: it restarts from now.
//
// Turning a stream on or off is logged at WARN with its sink and categories.
func ReconcileSystemStreams(
	ctx context.Context, database db.Service, specs []SystemStreamSpec, now time.Time, logger *slog.Logger,
) error {
	if logger == nil {
		logger = slog.Default()
	}

	for i := range specs {
		if err := reconcileSystemStream(ctx, database, &specs[i], now, logger); err != nil {
			return fmt.Errorf("reconcile the %s audit stream: %w", specs[i].Sink, err)
		}
	}

	return nil
}

func reconcileSystemStream(
	ctx context.Context, database db.Service, spec *SystemStreamSpec, now time.Time, logger *slog.Logger,
) error {
	stream, err := database.GetAuditStreamBySystemSink(ctx, spec.Sink)
	if err != nil {
		return err
	}

	categories := NormalizeCategories(spec.Categories)

	switch {
	case !spec.Enabled:
		if stream == nil || !stream.Enabled {
			return nil
		}

		disabled := false
		if err := database.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{
			Enabled: &disabled,
		}); err != nil {
			return err
		}

		logger.WarnContext(ctx, "Server-wide audit stream turned off", "sink", spec.Sink)
	case stream == nil:
		if err := database.CreateAuditStream(ctx, models.NewSystemAuditStream(spec.Sink, categories, now)); err != nil {
			// Another replica starting at the same time created it.
			if again, getErr := database.GetAuditStreamBySystemSink(ctx, spec.Sink); getErr == nil && again != nil {
				return nil
			}

			return err
		}

		logger.WarnContext(ctx, "Server-wide audit stream turned on", "sink", spec.Sink, "categories", categories)
	case !stream.Enabled:
		enabled := true
		if err := database.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{
			Enabled: &enabled, Categories: categories, Restart: true, CursorAt: now, NextAttemptAt: &now,
		}); err != nil {
			return err
		}

		logger.WarnContext(ctx, "Server-wide audit stream turned on", "sink", spec.Sink, "categories", categories)
	case !slices.Equal(NormalizeCategories(stream.Categories), categories):
		if err := database.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{
			Categories: categories,
		}); err != nil {
			return err
		}

		logger.WarnContext(ctx, "Server-wide audit stream categories changed", "sink", spec.Sink,
			"categories", categories)
	}

	return nil
}
