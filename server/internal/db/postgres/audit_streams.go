package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// CreateAuditStream inserts a new audit stream (spec 2026-12-16-02).
func (s *Service) CreateAuditStream(ctx context.Context, stream *models.AuditStream) error {
	if _, err := s.db.NewInsert().Model(stream).Exec(ctx); err != nil {
		return fmt.Errorf("create audit stream: %w", err)
	}

	return nil
}

// GetAuditStream returns one stream, or nil when there is none.
func (s *Service) GetAuditStream(ctx context.Context, uid string) (*models.AuditStream, error) {
	stream := new(models.AuditStream)

	err := s.db.NewSelect().Model(stream).Where("uid = ?", uid).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // no stream is not an error
	}

	if err != nil {
		return nil, fmt.Errorf("get audit stream: %w", err)
	}

	return stream, nil
}

// GetAuditStreamByIntegration returns the stream of an integration, or nil.
func (s *Service) GetAuditStreamByIntegration(ctx context.Context, integrationUID string) (*models.AuditStream, error) {
	stream := new(models.AuditStream)

	err := s.db.NewSelect().Model(stream).Where("integration_uid = ?", integrationUID).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // no stream is not an error
	}

	if err != nil {
		return nil, fmt.Errorf("get audit stream by integration: %w", err)
	}

	return stream, nil
}

// ListAuditStreamsByOrganization returns every stream of an organization.
func (s *Service) ListAuditStreamsByOrganization(ctx context.Context, orgUID string) ([]*models.AuditStream, error) {
	var streams []*models.AuditStream

	err := s.db.NewSelect().
		Model(&streams).
		Where("organization_uid = ?", orgUID).
		OrderExpr("created_at ASC, uid ASC").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("list audit streams: %w", err)
	}

	return streams, nil
}

// GetAuditStreamBySystemSink returns the server-wide stream of a sink, or nil.
func (s *Service) GetAuditStreamBySystemSink(ctx context.Context, sink string) (*models.AuditStream, error) {
	stream := new(models.AuditStream)

	err := s.db.NewSelect().Model(stream).Where("system_sink = ?", sink).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // no stream is not an error
	}

	if err != nil {
		return nil, fmt.Errorf("get audit stream by system sink: %w", err)
	}

	return stream, nil
}

// ListSystemAuditStreams returns every server-wide stream, enabled or not,
// ordered by sink.
func (s *Service) ListSystemAuditStreams(ctx context.Context) ([]*models.AuditStream, error) {
	var streams []*models.AuditStream

	err := s.db.NewSelect().
		Model(&streams).
		Where("system_sink IS NOT NULL").
		OrderExpr("system_sink ASC").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("list system audit streams: %w", err)
	}

	return streams, nil
}

// UpdateAuditStreamConfig applies an admin-side change. It never touches the
// lease, and moves the cursor only on Restart.
func (s *Service) UpdateAuditStreamConfig(
	ctx context.Context, uid string, update *models.AuditStreamConfigUpdate,
) error {
	query := s.db.NewUpdate().
		Model((*models.AuditStream)(nil)).
		Set("updated_at = ?", time.Now()).
		Where("uid = ?", uid)

	if update.Enabled != nil {
		query = query.Set("enabled = ?", *update.Enabled)
	}

	if update.Categories != nil {
		query = query.Set("categories = ?", jsonText(update.Categories))
	}

	// Turning the stream off or restarting it ends the run of failures
	// without a recovery notice (spec 2026-12-16-04).
	if update.Restart || (update.Enabled != nil && !*update.Enabled) {
		query = query.Set("first_notice_at = NULL").Set("last_notice_at = NULL").Set("notice_count = 0")
	}

	if update.Restart {
		query = query.
			Set("cursor_at = ?", update.CursorAt).
			Set("cursor_uid = ''").
			Set("fold_state = '{}'").
			Set("consecutive_failures = 0").
			Set("failing_since = NULL").
			Set("last_error = NULL").
			Set("last_error_at = NULL").
			Set("last_error_status = NULL").
			Set("last_error_event_uid = NULL").
			Set("last_error_event_type = NULL")
	}

	if update.SetStop {
		query = query.Set("stop_after_at = ?", update.StopAfterAt).Set("stop_reason = ?", update.StopReason)
	}

	if update.ClearStop {
		query = query.Set("stop_after_at = NULL").Set("stop_reason = NULL")
	}

	if update.NextAttemptAt != nil {
		query = query.Set("next_attempt_at = ?", *update.NextAttemptAt)
	}

	if _, err := query.Exec(ctx); err != nil {
		return fmt.Errorf("update audit stream: %w", err)
	}

	return nil
}

// DeleteAuditStream removes a stream row.
func (s *Service) DeleteAuditStream(ctx context.Context, uid string) error {
	if _, err := s.db.NewDelete().Model((*models.AuditStream)(nil)).Where("uid = ?", uid).Exec(ctx); err != nil {
		return fmt.Errorf("delete audit stream: %w", err)
	}

	return nil
}

// ListDueAuditStreams returns the enabled streams whose next attempt is due
// and that no delivery job holds, oldest due first.
func (s *Service) ListDueAuditStreams(ctx context.Context, now time.Time, limit int) ([]*models.AuditStream, error) {
	var streams []*models.AuditStream

	err := s.db.NewSelect().
		Model(&streams).
		Where("enabled = ?", true).
		Where("next_attempt_at <= ?", now).
		Where("(lease_until IS NULL OR lease_until < ?)", now).
		OrderExpr("next_attempt_at ASC, uid ASC").
		Limit(limit).
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("list due audit streams: %w", err)
	}

	return streams, nil
}

// CountFailingAuditStreams counts the enabled streams with a failure since
// their last success.
func (s *Service) CountFailingAuditStreams(ctx context.Context) (int, error) {
	count, err := s.db.NewSelect().
		Model((*models.AuditStream)(nil)).
		Where("enabled = ?", true).
		Where("consecutive_failures > 0").
		Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count failing audit streams: %w", err)
	}

	return count, nil
}

// ListFailingAuditStreams returns the enabled org streams that are failing
// and not stopping: the candidates of a failing notice (spec 2026-12-16-04).
func (s *Service) ListFailingAuditStreams(ctx context.Context, limit int) ([]*models.AuditStream, error) {
	var streams []*models.AuditStream

	err := s.db.NewSelect().
		Model(&streams).
		Where("enabled = ?", true).
		Where("organization_uid IS NOT NULL").
		Where("integration_uid IS NOT NULL").
		Where("consecutive_failures > 0").
		Where("failing_since IS NOT NULL").
		Where("stop_after_at IS NULL").
		OrderExpr("failing_since ASC, uid ASC").
		Limit(limit).
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("list failing audit streams: %w", err)
	}

	return streams, nil
}

// ClaimAuditStreamNotice records that a failing notice is being sent. One
// guarded statement on the notice count read and on the stream still failing:
// two replicas cannot both send the same notice.
func (s *Service) ClaimAuditStreamNotice(ctx context.Context, uid string, seenCount int, now time.Time) (bool, error) {
	res, err := s.db.NewUpdate().
		Model((*models.AuditStream)(nil)).
		Set("first_notice_at = COALESCE(first_notice_at, ?)", now).
		Set("last_notice_at = ?", now).
		Set("notice_count = notice_count + 1").
		Where("uid = ?", uid).
		Where("notice_count = ?", seenCount).
		Where("consecutive_failures > 0").
		Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("claim audit stream notice: %w", err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("claim audit stream notice: %w", err)
	}

	return affected == 1, nil
}

// ClearAuditStreamNotice clears the notice fields of a stream that was told
// failing. It reports whether there was a notice to clear: the caller then
// sends the recovery notice, once.
func (s *Service) ClearAuditStreamNotice(ctx context.Context, uid string) (bool, error) {
	res, err := s.db.NewUpdate().
		Model((*models.AuditStream)(nil)).
		Set("first_notice_at = NULL").
		Set("last_notice_at = NULL").
		Set("notice_count = 0").
		Where("uid = ?", uid).
		Where("first_notice_at IS NOT NULL").
		Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("clear audit stream notice: %w", err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("clear audit stream notice: %w", err)
	}

	return affected == 1, nil
}

// ClaimAuditStreamLease takes the delivery lease of a stream when it is free
// or expired. One guarded statement: two replicas cannot both win.
func (s *Service) ClaimAuditStreamLease(
	ctx context.Context, uid, owner string, until, now time.Time,
) (bool, error) {
	res, err := s.db.NewUpdate().
		Model((*models.AuditStream)(nil)).
		Set("lease_owner = ?", owner).
		Set("lease_until = ?", until).
		Where("uid = ?", uid).
		Where("(lease_until IS NULL OR lease_until < ?)", now).
		Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("claim audit stream lease: %w", err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("claim audit stream lease: %w", err)
	}

	return affected == 1, nil
}

// SaveAuditStreamProgress persists the cursor and the fold state, renews the
// lease and, on a delivery, resets the failure fields. It is a no-op when the
// caller no longer holds the lease.
func (s *Service) SaveAuditStreamProgress(ctx context.Context, progress *models.AuditStreamProgress) error {
	query := s.db.NewUpdate().
		Model((*models.AuditStream)(nil)).
		Set("cursor_at = ?", progress.CursorAt).
		Set("cursor_uid = ?", progress.CursorUID).
		Set("fold_state = ?", jsonText(progress.FoldState)).
		Set("lease_until = ?", progress.LeaseUntil).
		Set("updated_at = ?", progress.At).
		Where("uid = ?", progress.UID).
		Where("lease_owner = ?", progress.LeaseOwner)

	if progress.Delivered {
		query = query.
			Set("last_success_at = ?", progress.At).
			Set("consecutive_failures = 0").
			Set("failing_since = NULL").
			Set("last_error = NULL").
			Set("last_error_at = NULL").
			Set("last_error_status = NULL").
			Set("last_error_event_uid = NULL").
			Set("last_error_event_type = NULL")
	}

	if _, err := query.Exec(ctx); err != nil {
		return fmt.Errorf("save audit stream progress: %w", err)
	}

	return nil
}

// SaveAuditStreamFailure records a failed attempt, schedules the next one and
// releases the lease.
func (s *Service) SaveAuditStreamFailure(ctx context.Context, failure *models.AuditStreamFailure) error {
	_, err := s.db.NewUpdate().
		Model((*models.AuditStream)(nil)).
		Set("consecutive_failures = ?", failure.ConsecutiveFailures).
		Set("failing_since = ?", failure.FailingSince).
		Set("last_error = ?", failure.Error).
		Set("last_error_at = ?", failure.At).
		Set("last_error_status = ?", failure.Status).
		Set("last_error_event_uid = NULLIF(?, '')", failure.EventUID).
		Set("last_error_event_type = NULLIF(?, '')", failure.EventType).
		Set("next_attempt_at = ?", failure.NextAttemptAt).
		Set("lease_owner = NULL").
		Set("lease_until = NULL").
		Set("updated_at = ?", failure.At).
		Where("uid = ?", failure.UID).
		Where("lease_owner = ?", failure.LeaseOwner).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("save audit stream failure: %w", err)
	}

	return nil
}

// ReleaseAuditStreamLease ends a delivery run: the lease is freed and the
// stream is due again at nextAttemptAt.
func (s *Service) ReleaseAuditStreamLease(ctx context.Context, uid, owner string, nextAttemptAt time.Time) error {
	_, err := s.db.NewUpdate().
		Model((*models.AuditStream)(nil)).
		Set("next_attempt_at = ?", nextAttemptAt).
		Set("lease_owner = NULL").
		Set("lease_until = NULL").
		Where("uid = ?", uid).
		Where("lease_owner = ?", owner).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("release audit stream lease: %w", err)
	}

	return nil
}

// GetChannelIncludingDeleted returns an integration even once soft-deleted:
// a stopping audit stream still delivers its last word through it.
func (s *Service) GetChannelIncludingDeleted(ctx context.Context, uid string) (*models.Integration, error) {
	conn := new(models.Integration)

	if err := s.db.NewSelect().Model(conn).Where("uid = ?", uid).Scan(ctx); err != nil {
		return nil, err
	}

	return conn, nil
}

// jsonText renders a value for a JSON column written through Set: bun inlines
// the argument as a string literal, which both engines store as JSON. The
// inputs are plain slices and maps, so marshaling cannot fail.
func jsonText(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return "null"
	}

	return string(raw)
}
