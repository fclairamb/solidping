// Package discovery provides HTTP handlers for network discovery operations.
package discovery

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/dbctx"
	"github.com/fclairamb/solidping/server/internal/db/models"
	disc "github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/checkdependencies"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/listingtask"
	"github.com/fclairamb/solidping/server/internal/regions"
)

var (
	// ErrCheckNotFound is returned when a discovered check is not found.
	ErrCheckNotFound = errors.New("discovered check not found")
	// ErrAlreadyPromoted is returned when a check has already been promoted.
	ErrAlreadyPromoted = errors.New("discovered check already promoted")
	// ErrRegionUnavailable means the private region a row was found from no longer exists.
	ErrRegionUnavailable = errors.New("discovery region no longer available")
	// ErrInvalidRelation is a relation override promotion refuses.
	ErrInvalidRelation = errors.New("invalid relation override")
	// ErrNotDismissed is a restore of a row that is not dismissed.
	ErrNotDismissed = errors.New("discovered check is not dismissed")
	// ErrSourceNotFound is a check that does not exist.
	ErrSourceNotFound = errors.New("check not found")
	// ErrListingsUnavailable means this server does not run listings.
	ErrListingsUnavailable = errors.New("listings are not served")
	// ErrInvalidState is an unknown state filter.
	ErrInvalidState = errors.New("invalid state filter")
	// ErrInvalidJobUID is a jobUid filter that is not a uid.
	ErrInvalidJobUID = errors.New("jobUid must be a uid")
)

// ListChecksOptions configures which discovered checks to return.
type ListChecksOptions struct {
	JobUID string
	// SourceCheck selects the rows a check found, by uid or slug (spec
	// 2026-12-19-02).
	SourceCheck string
	// FromScans keeps the rows of past scans, found by no check (spec
	// 2026-12-19-05).
	FromScans bool
	Group     string
	Promoted  *bool
	Sources   []models.DiscoverySource
	// States keeps the rows in these states (new, promoted, dismissed, gone).
	// Empty: DefaultStates, so a dismissed row stays hidden.
	States []string
	Limit  int
	Offset int
}

// DefaultStates are the states a list returns when none is asked.
//
//nolint:gochecknoglobals // a constant list
var DefaultStates = []string{models.DiscoveredStateNew, models.DiscoveredStatePromoted, models.DiscoveredStateGone}

// PromoteOverrides carries optional adjustments applied to every check created
// in a promote call (the row already carries name/slug/config).
type PromoteOverrides struct {
	Name   string  `json:"name,omitempty"`
	Period *string `json:"period,omitempty"`
}

// PromoteRequest is the request body for promoting one or more discovered checks
// into real checks in a single call.
type PromoteRequest struct {
	UIDs      []string         `json:"uids"`
	Overrides PromoteOverrides `json:"overrides,omitempty"`
	// Relations overrides, per row uid, the relation promotion applies:
	// only "autonomous", over a "depends" row (spec 2026-12-19-02).
	Relations map[string]string `json:"relations,omitempty"`
}

// Service provides business logic for network discovery operations.
type Service struct {
	db         *bun.DB
	dbSvc      db.Service
	checksSvc  *checks.Service
	regionsSvc *regions.Service
	// listings starts the listings of checks with discovery on ("Discover
	// now", spec 2026-12-19-02). Nil: not served.
	listings *listingtask.Server
}

// NewService creates a new discovery service.
//
// The discovery scans were removed (spec 2026-12-19-05): rows they found stay
// listed, promotable and dismissable, without their job.
func NewService(bunDB *bun.DB, dbSvc db.Service, checksSvc *checks.Service) *Service {
	return &Service{
		db:         bunDB,
		dbSvc:      dbSvc,
		checksSvc:  checksSvc,
		regionsSvc: regions.NewService(dbSvc),
	}
}

// SetListings installs the server side of the listings. Set once at startup.
func (s *Service) SetListings(listings *listingtask.Server) {
	s.listings = listings
}

// canonicalUID returns the canonical form of a uid, and false when value is not
// one. Postgres refuses to compare a uuid column with anything else, and
// uuid.Parse accepts spellings Postgres does not (urn:uuid:…).
func canonicalUID(value string) (string, bool) {
	parsed, err := uuid.Parse(value)
	if err != nil {
		return "", false
	}

	return parsed.String(), true
}

// jobUIDFilter returns the canonical form of a jobUid filter.
func jobUIDFilter(jobUID string) (string, error) {
	uid, ok := canonicalUID(jobUID)
	if !ok {
		return "", ErrInvalidJobUID
	}

	return uid, nil
}

// resolveSourceUID returns the uid of a check of the org named by its uid or
// slug, ErrSourceNotFound when there is none.
func (s *Service) resolveSourceUID(ctx context.Context, orgUID, identifier string) (string, error) {
	if uid, ok := canonicalUID(identifier); ok {
		identifier = uid
	}

	check, err := s.dbSvc.GetCheckByUidOrSlug(ctx, orgUID, identifier)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrSourceNotFound
	} else if err != nil {
		return "", fmt.Errorf("get source check: %w", err)
	}

	return check.UID, nil
}

// whereOrigin keeps the rows of the scan or the check opts names.
func (s *Service) whereOrigin(
	ctx context.Context, query *bun.SelectQuery, orgUID string, opts *ListChecksOptions,
) (*bun.SelectQuery, error) {
	if opts.JobUID != "" {
		jobUID, err := jobUIDFilter(opts.JobUID)
		if err != nil {
			return nil, err
		}

		query = query.Where("job_uid = ?", jobUID)
	}

	if opts.SourceCheck != "" {
		sourceUID, err := s.resolveSourceUID(ctx, orgUID, opts.SourceCheck)
		if err != nil {
			return nil, err
		}

		query = query.Where("source_check_uid = ?", sourceUID)
	}

	if opts.FromScans {
		query = query.Where("source_check_uid IS NULL")
	}

	return query, nil
}

// ListDiscoveredChecks returns discovered checks for an org with optional
// filters. Rows are ordered by group then slug so the frontend can group them.
func (s *Service) ListDiscoveredChecks(
	ctx context.Context, orgUID string, opts *ListChecksOptions,
) ([]*models.DiscoveredCheck, error) {
	var rows []*models.DiscoveredCheck

	query := s.db.NewSelect().
		Model(&rows).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Order("group_label ASC", "slug ASC")

	query, err := s.whereOrigin(ctx, query, orgUID, opts)
	if err != nil {
		return nil, err
	}

	states := opts.States
	if len(states) == 0 {
		states = DefaultStates
	}

	stateQuery, err := whereStates(states)
	if err != nil {
		return nil, err
	}

	query = query.WhereGroup(" AND ", stateQuery)

	if opts.Group != "" {
		query = query.Where("group_key = ?", opts.Group)
	}

	if opts.Promoted != nil {
		if *opts.Promoted {
			query = query.Where("promoted_to_check_uid IS NOT NULL")
		} else {
			query = query.Where("promoted_to_check_uid IS NULL")
		}
	}

	if len(opts.Sources) > 0 {
		sources := make([]string, 0, len(opts.Sources))
		for _, src := range opts.Sources {
			sources = append(sources, string(src))
		}

		query = query.Where("source IN (?)", bun.List(sources))
	}

	if opts.Limit > 0 {
		query = query.Limit(opts.Limit)
	}

	if opts.Offset > 0 {
		query = query.Offset(opts.Offset)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, fmt.Errorf("list discovered checks: %w", err)
	}

	return rows, nil
}

// stateConditions are the SQL conditions of each state, mirroring
// models.DiscoveredCheck.State.
//
//nolint:gochecknoglobals // a constant table
var stateConditions = map[string]string{
	models.DiscoveredStateNew: "(dismissed_at IS NULL AND gone_at IS NULL AND promoted_to_check_uid IS NULL)",
	models.DiscoveredStatePromoted: "(dismissed_at IS NULL AND gone_at IS NULL " +
		"AND promoted_to_check_uid IS NOT NULL)",
	models.DiscoveredStateDismissed: "(dismissed_at IS NOT NULL)",
	models.DiscoveredStateGone:      "(dismissed_at IS NULL AND gone_at IS NOT NULL)",
}

// whereStates is the condition keeping the rows in one of states.
func whereStates(states []string) (func(*bun.SelectQuery) *bun.SelectQuery, error) {
	conditions := make([]string, 0, len(states))

	for _, state := range states {
		condition, ok := stateConditions[state]
		if !ok {
			return nil, fmt.Errorf("%w: %q", ErrInvalidState, state)
		}

		conditions = append(conditions, condition)
	}

	return func(q *bun.SelectQuery) *bun.SelectQuery {
		for _, condition := range conditions {
			q = q.WhereOr(condition)
		}

		return q
	}, nil
}

// getChecks loads the active, unpromoted discovered checks for the given UIDs,
// scoped to the org. It errors with ErrCheckNotFound when any UID is missing and
// ErrAlreadyPromoted when any is already promoted.
func (s *Service) getChecks(ctx context.Context, orgUID string, uids []string) ([]*models.DiscoveredCheck, error) {
	rowUIDs := make([]string, 0, len(uids))

	for _, value := range uids {
		uid, ok := canonicalUID(value)
		if !ok {
			return nil, ErrCheckNotFound
		}

		rowUIDs = append(rowUIDs, uid)
	}

	var rows []*models.DiscoveredCheck

	err := s.db.NewSelect().
		Model(&rows).
		Where("organization_uid = ?", orgUID).
		Where("uid IN (?)", bun.List(rowUIDs)).
		Where("deleted_at IS NULL").
		Where("dismissed_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("load discovered checks: %w", err)
	}

	if len(rows) != len(uids) {
		return nil, ErrCheckNotFound
	}

	for _, row := range rows {
		if row.PromotedToCheckUID != nil {
			return nil, ErrAlreadyPromoted
		}
	}

	return rows, nil
}

// PromoteChecks creates one real Check per referenced discovered-check row
// (config/name/slug already on the row; overrides may adjust name/period) and
// marks each row promoted. Created checks carry the auto-discovery +
// discovery-job labels. Check creation is fail-fast: if a later CreateCheck
// errors, earlier checks persist and the error is returned.
func (s *Service) PromoteChecks(
	ctx context.Context, orgUID, orgSlug string, req PromoteRequest,
) ([]checks.CheckResponse, error) {
	rows, err := s.getChecks(ctx, orgUID, req.UIDs)
	if err != nil {
		return nil, err
	}

	// Validate every region and relation first so a refusal creates nothing.
	if err = s.checkRegionsOwned(ctx, orgUID, rows); err != nil {
		return nil, err
	}

	relations, err := promoteRelations(rows, req.Relations)
	if err != nil {
		return nil, err
	}

	created := make([]checks.CheckResponse, 0, len(rows))

	for _, row := range rows {
		checkResp, promoteErr := s.promoteRow(ctx, orgSlug, row, relations[row.UID], &promotion{overrides: req.Overrides})
		if promoteErr != nil {
			return nil, promoteErr
		}

		created = append(created, checkResp)
	}

	return created, nil
}

// promotion is how one row becomes a check: by hand with overrides, or
// automatically (spec 2026-12-22-01).
type promotion struct {
	overrides PromoteOverrides
	automatic bool
	// groupUID is the check group of the created check, nil for none.
	groupUID *string
}

// promoteRow turns one row into a check: it creates the check, or adopts the
// one a promotion interrupted before the row was marked already created, then
// adds the dependency on the source, then marks the row. The row is marked last,
// so whatever interrupts it is finished by the next promotion of the row.
func (s *Service) promoteRow(
	ctx context.Context, orgSlug string, row *models.DiscoveredCheck, relation string, how *promotion,
) (checks.CheckResponse, error) {
	checkResp, applied, err := s.adoptOne(ctx, orgSlug, row)
	if err != nil {
		return checks.CheckResponse{}, err
	}

	if checkResp.UID == "" {
		if checkResp, applied, err = s.promoteOne(ctx, orgSlug, row, how); err != nil {
			return checks.CheckResponse{}, err
		}
	}

	if err := s.dependOnSource(ctx, orgSlug, row, relation, checkResp.UID); err != nil {
		return checks.CheckResponse{}, err
	}

	if how.automatic {
		applied = disc.MarkAutomatic(applied)
	}

	s.markPromoted(ctx, row.OrganizationUID, row.UID, checkResp.UID, applied)

	return checkResp, nil
}

// PromoteAutomatically implements listingtask.Promoter: the promotion of one
// row by its source, as a system change. The check goes in the check group of
// the source.
func (s *Service) PromoteAutomatically(
	ctx context.Context, source *models.Check, row *models.DiscoveredCheck,
) error {
	org, err := s.dbSvc.GetOrganization(ctx, source.OrganizationUID)
	if err != nil {
		return fmt.Errorf("load the organization of the source: %w", err)
	}

	if err = s.checkRegionsOwned(ctx, org.UID, []*models.DiscoveredCheck{row}); err != nil {
		return err
	}

	ctx = dbctx.WithChange(ctx, &dbctx.ChangeSource{
		Origin: string(models.CheckVersionOriginSystem),
		Reason: disc.CreationReason(source),
	})

	relation := ""
	if row.Relation != nil {
		relation = *row.Relation
	}

	_, err = s.promoteRow(ctx, org.Slug, row, relation, &promotion{automatic: true, groupUID: source.CheckGroupUID})
	if errors.Is(err, entitlements.ErrEntitlementExceeded) {
		return fmt.Errorf("%w: %w", listingtask.ErrCheckQuotaReached, err)
	}

	return err
}

// adoptOne returns the live check an interrupted promotion of the row created,
// with the owned values it holds as the applied ones. An empty response: none.
func (s *Service) adoptOne(
	ctx context.Context, orgSlug string, row *models.DiscoveredCheck,
) (checks.CheckResponse, map[string]any, error) {
	var uids []string

	if err := s.db.NewSelect().TableExpr("checks AS c").
		ColumnExpr("c.uid").
		Join("JOIN check_labels AS cl ON cl.check_uid = c.uid").
		Join("JOIN labels AS l ON l.uid = cl.label_uid").
		Where("c.organization_uid = ?", row.OrganizationUID).
		Where("c.deleted_at IS NULL").
		Where("c.type = ?", normalizeCheckType(row.Type)).
		Where("l.key = ?", disc.ItemLabelKey).
		Where("l.value = ?", row.UID).
		OrderExpr("c.created_at ASC").
		Limit(1).
		Scan(ctx, &uids); err != nil {
		return checks.CheckResponse{}, nil, fmt.Errorf("look for the check of a listed row: %w", err)
	}

	if len(uids) == 0 {
		return checks.CheckResponse{}, nil, nil
	}

	check, err := s.dbSvc.GetCheck(ctx, row.OrganizationUID, uids[0])
	if err != nil {
		return checks.CheckResponse{}, nil, fmt.Errorf("load the check of a listed row: %w", err)
	}

	resp, err := s.checksSvc.GetCheck(ctx, orgSlug, uids[0], checks.GetCheckOptions{})
	if err != nil {
		return checks.CheckResponse{}, nil, fmt.Errorf("load the check of a listed row: %w", err)
	}

	// What the check holds is what the interrupted promotion applied: a source
	// that changed since then updates it like any other.
	return resp, appliedValues(row, derefString(check.Name), check.Config), nil
}

// checkRegionsOwned refuses rows found from a private region the org no longer
// has. A row a check listed from a cloud region (the server's "default", say)
// names no private region: there is nothing to own (spec 2026-12-19-04).
func (s *Service) checkRegionsOwned(ctx context.Context, orgUID string, rows []*models.DiscoveredCheck) error {
	for _, row := range rows {
		if !regions.IsPrivateRegion(row.Region) {
			continue
		}

		owned, err := s.regionsSvc.OwnsPrivateRegion(ctx, orgUID, row.Region)
		if err != nil {
			return fmt.Errorf("check discovery region: %w", err)
		}

		if !owned {
			return fmt.Errorf("%w: %s", ErrRegionUnavailable, row.Region)
		}
	}

	return nil
}

// promoteRelations resolves the relation each row is promoted with: its own,
// or "autonomous" over a "depends" row when asked. Any other override is
// refused.
func promoteRelations(rows []*models.DiscoveredCheck, overrides map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(rows))
	known := make(map[string]bool, len(rows))

	for _, row := range rows {
		known[row.UID] = true

		relation := ""
		if row.Relation != nil {
			relation = *row.Relation
		}

		if override, ok := overrides[row.UID]; ok {
			if override != models.DiscoveryRelationAutonomous || relation != models.DiscoveryRelationDepends {
				return nil, fmt.Errorf("%w: %q over %q", ErrInvalidRelation, override, relation)
			}

			relation = override
		}

		out[row.UID] = relation
	}

	for uid := range overrides {
		if !known[uid] {
			return nil, fmt.Errorf("%w: %s is not promoted in this call", ErrInvalidRelation, uid)
		}
	}

	return out, nil
}

// dependOnSource adds the hard dependency of a promoted check on the check
// that found it, for the relations through and depends. After promotion the
// edge is an ordinary dependency.
func (s *Service) dependOnSource(
	ctx context.Context, orgSlug string, row *models.DiscoveredCheck, relation, createdUID string,
) error {
	if row.SourceCheckUID == nil ||
		(relation != models.DiscoveryRelationDepends && relation != models.DiscoveryRelationThrough) {
		return nil
	}

	_, err := checkdependencies.NewService(s.dbSvc, 0).Create(ctx, orgSlug, createdUID,
		checkdependencies.CreateDependencyRequest{
			ParentCheckUID: *row.SourceCheckUID,
			Kind:           string(models.CheckDependencyKindHard),
		})
	if err != nil && !errors.Is(err, checkdependencies.ErrDuplicate) {
		return fmt.Errorf("add the dependency on the source check: %w", err)
	}

	return nil
}

// appliedValues are the owned values discovery suggested for the check: the
// base of the reconciliation of spec 2026-12-19-03. name is the suggested
// name, not an override.
func appliedValues(row *models.DiscoveredCheck, name string, config map[string]any) map[string]any {
	owned := disc.OwnedFields(row.Metadata)
	if len(owned) == 0 {
		return nil
	}

	applied := map[string]any{}
	appliedConfig := map[string]any{}

	for _, field := range owned {
		if field == "name" {
			applied["name"] = name

			continue
		}

		if key, ok := strings.CutPrefix(field, "config."); ok {
			if value, present := config[key]; present {
				appliedConfig[key] = value
			}
		}
	}

	applied["config"] = appliedConfig

	return applied
}

// promoteOne creates a single real check from a discovered-check row, and
// returns the owned values it applied.
func (s *Service) promoteOne(
	ctx context.Context, orgSlug string, row *models.DiscoveredCheck, how *promotion,
) (checks.CheckResponse, map[string]any, error) {
	config := map[string]any{}
	if len(row.Config) > 0 {
		if err := json.Unmarshal(row.Config, &config); err != nil {
			return checks.CheckResponse{}, nil, fmt.Errorf("parse discovered check config: %w", err)
		}
	}

	// The suggested name is what discovery applied: a name overridden here is
	// a hand edit from the first day, never overwritten (spec 2026-12-19-03).
	suggestedName := row.Name
	if suggestedName == "" {
		suggestedName = row.GroupLabel
	}

	name := suggestedName
	if how.overrides.Name != "" {
		name = how.overrides.Name
	}

	// The period the thing asks for applies at creation, unless a person
	// chose another one.
	period := how.overrides.Period
	if asked := disc.RowPeriod(row); asked != "" && (period == nil || *period == "") {
		period = &asked
	}

	if how.automatic {
		for key, value := range disc.AutoConfig(row) {
			config[key] = value
		}
	}

	createReq := checks.CreateCheckRequest{
		Type:          normalizeCheckType(row.Type),
		Name:          name,
		Slug:          row.Slug,
		Period:        period,
		Config:        config,
		Labels:        promotionLabels(row),
		CheckGroupUID: how.groupUID,
	}

	if err := s.inheritSecrets(ctx, row, createReq.Type, config); err != nil {
		return checks.CheckResponse{}, nil, err
	}

	// A check found from a private region always runs from that region.
	if row.Region != "" {
		createReq.Regions = []string{row.Region}
	}

	// A listing never decides whether the check it promotes lists: only an
	// admin turns that on (spec 2026-12-20-01).
	delete(config, checkerdef.DiscoveryConfigKey)

	ctx = checks.WithDiscoverySystem(ctx)

	checkResp, err := s.checksSvc.CreateCheck(ctx, orgSlug, createReq)
	if how.automatic && errors.Is(err, checks.ErrSlugConflict) {
		// Two hosts can both have a container named web.
		createReq.Slug = suffixedSlug(row.Slug, row.UID)
		checkResp, err = s.checksSvc.CreateCheck(ctx, orgSlug, createReq)
	}

	if err != nil {
		return checks.CheckResponse{}, nil, fmt.Errorf("create check: %w", err)
	}

	return checkResp, appliedValues(row, suggestedName, config), nil
}

// inheritSecrets gives a check that talks to the same target as its source with
// the same credentials (a server of a Pterodactyl panel) the secrets of the
// source: the suggestion never carries one.
func (s *Service) inheritSecrets(
	ctx context.Context, row *models.DiscoveredCheck, checkType string, config map[string]any,
) error {
	if row.SourceCheckUID == nil {
		return nil
	}

	return s.checksSvc.InheritSourceSecrets(ctx, row.OrganizationUID, *row.SourceCheckUID, checkType, config)
}

// promotionLabels are the labels of a check created from a row: where it was
// found, and the row itself, which finds the check of an interrupted promotion.
func promotionLabels(row *models.DiscoveredCheck) map[string]string {
	labels := map[string]string{
		"auto-discovery":  queryTrue,
		disc.ItemLabelKey: row.UID,
	}

	if row.JobUID != "" {
		labels["discovery-job"] = row.JobUID
	}

	if row.SourceCheckUID != nil {
		labels["discovery-source"] = *row.SourceCheckUID
	}

	return labels
}

// suffixedSlug makes a slug unique with the start of the uid of its row, within
// the length a check slug may have.
func suffixedSlug(slug, rowUID string) string {
	const (
		maxSlugLen = 50
		suffixLen  = 8
	)

	suffix := rowUID
	if len(suffix) > suffixLen {
		suffix = suffix[:suffixLen]
	}

	if limit := maxSlugLen - len(suffix) - 1; len(slug) > limit {
		slug = slug[:limit]
	}

	return strings.TrimRight(slug, "-") + "-" + suffix
}

// markPromoted points a discovered check's promoted_to_check_uid at the created
// check. A failure here is non-fatal (the check exists) — it is logged.
func (s *Service) markPromoted(ctx context.Context, orgUID, checkUID, createdUID string, applied map[string]any) {
	var appliedJSON any
	if applied != nil {
		raw, err := json.Marshal(applied)
		if err == nil {
			appliedJSON = string(raw)
		}
	}

	_, err := s.db.NewUpdate().
		TableExpr("discovered_checks").
		Set("promoted_to_check_uid = ?", createdUID).
		Set("applied = ?", appliedJSON).
		Set("reconcile_error = NULL").
		Set("updated_at = ?", time.Now()).
		Where("uid = ?", checkUID).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Exec(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "failed to mark discovered check as promoted (check was created)",
			"discovered_check_uid", checkUID, "check_uid", createdUID, "error", err)
	}
}

// SoftDeleteCheck dismisses a single discovered check: the row stays, with
// dismissed_at, so the next scan or listing does not suggest it again (spec
// 2026-12-19-02). Restore brings it back.
func (s *Service) SoftDeleteCheck(ctx context.Context, orgUID, uid string) error {
	uid, ok := canonicalUID(uid)
	if !ok {
		return ErrCheckNotFound
	}

	now := time.Now().UTC()

	result, err := s.db.NewUpdate().
		TableExpr("discovered_checks").
		Set("dismissed_at = ?", now).
		Set("updated_at = ?", now).
		Where("uid = ?", uid).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Where("dismissed_at IS NULL").
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("soft delete discovered check: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}

	if rows == 0 {
		return ErrCheckNotFound
	}

	return nil
}

// SoftDeleteGroup dismisses every active discovered check in a group for a
// scan (dismiss a whole group) found from region ("" = the server itself). It
// returns the number of rows dismissed.
func (s *Service) SoftDeleteGroup(ctx context.Context, orgUID, jobUID, group, region string) (int, error) {
	now := time.Now().UTC()

	query := s.db.NewUpdate().
		TableExpr("discovered_checks").
		Set("dismissed_at = ?", now).
		Set("updated_at = ?", now).
		Where("organization_uid = ?", orgUID).
		Where("group_key = ?", group).
		Where("region = ?", region).
		Where("deleted_at IS NULL").
		Where("dismissed_at IS NULL")

	if jobUID != "" {
		uid, err := jobUIDFilter(jobUID)
		if err != nil {
			return 0, err
		}

		query = query.Where("job_uid = ?", uid)
	}

	result, err := query.Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("soft delete discovered group: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("rows affected: %w", err)
	}

	if rows == 0 {
		return 0, ErrCheckNotFound
	}

	return int(rows), nil
}

// RestoreCheck clears the dismissal of a discovered check.
func (s *Service) RestoreCheck(ctx context.Context, orgUID, uid string) (*models.DiscoveredCheck, error) {
	row, err := s.GetCheck(ctx, orgUID, uid)
	if err != nil {
		return nil, err
	}

	if row.DismissedAt == nil {
		return nil, ErrNotDismissed
	}

	now := time.Now().UTC()

	if _, err := s.db.NewUpdate().
		TableExpr("discovered_checks").
		Set("dismissed_at = NULL").
		Set("updated_at = ?", now).
		Where("uid = ?", row.UID).
		Where("organization_uid = ?", orgUID).
		Exec(ctx); err != nil {
		return nil, fmt.Errorf("restore discovered check: %w", err)
	}

	row.DismissedAt = nil
	row.UpdatedAt = now

	return row, nil
}

// GetCheck returns a single discovered check by UID (scoped to org).
func (s *Service) GetCheck(ctx context.Context, orgUID, uid string) (*models.DiscoveredCheck, error) {
	uid, ok := canonicalUID(uid)
	if !ok {
		return nil, ErrCheckNotFound
	}

	var row models.DiscoveredCheck

	err := s.db.NewSelect().
		Model(&row).
		Where("uid = ?", uid).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCheckNotFound
	} else if err != nil {
		return nil, fmt.Errorf("get discovered check: %w", err)
	}

	return &row, nil
}

// normalizeCheckType maps the discovery scan engine's check-type aliases to the
// registered check types accepted by the checks service. The suggest engine emits
// "ping" (matching the urlparse alias), which the registry knows only as "icmp".
// docker/kubernetes pass through unchanged.
func normalizeCheckType(checkType string) string {
	if checkType == "ping" {
		return "icmp"
	}

	return checkType
}

// SourceCheck names a check with discovery on.
type SourceCheck struct {
	UID  string `json:"uid"`
	Slug string `json:"slug"`
	Name string `json:"name"`
	Type string `json:"type"`
	// Schedule is "periodic" or "manual" (spec 2026-12-19-05).
	Schedule string `json:"schedule"`
}

// SourceRegion is the listing state of a source in one region, and the count
// of its rows by state.
type SourceRegion struct {
	Region          string         `json:"region"`
	LastStartedAt   *time.Time     `json:"lastStartedAt,omitempty"`
	LastSucceededAt *time.Time     `json:"lastSucceededAt,omitempty"`
	Error           *string        `json:"error,omitempty"`
	ItemCount       *int           `json:"itemCount,omitempty"`
	Complete        *bool          `json:"complete,omitempty"`
	Counts          map[string]int `json:"counts"`
}

// Source is a check with discovery on and its listing state per region.
type Source struct {
	Check   SourceCheck    `json:"check"`
	Regions []SourceRegion `json:"regions"`
}

// stateCaseExpr computes the state of a row, as models.DiscoveredCheck.State.
const stateCaseExpr = "CASE WHEN dismissed_at IS NOT NULL THEN 'dismissed' " +
	"WHEN gone_at IS NOT NULL THEN 'gone' " +
	"WHEN promoted_to_check_uid IS NOT NULL THEN 'promoted' ELSE 'new' END"

// ListSources returns the checks of the org with discovery on (one check when
// checkIdent, a uid or slug, is set), with their listing state per region and
// the counts of their rows by state.
func (s *Service) ListSources(ctx context.Context, orgUID, checkIdent string) ([]Source, error) {
	var states []*models.CheckDiscoveryState

	query := s.db.NewSelect().Model(&states).
		Where("organization_uid = ?", orgUID).
		Order("check_uid ASC", "region ASC")

	if checkIdent != "" {
		checkUID, err := s.resolveSourceUID(ctx, orgUID, checkIdent)
		if err != nil {
			return nil, err
		}

		query = query.Where("check_uid = ?", checkUID)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, fmt.Errorf("list listing states: %w", err)
	}

	if len(states) == 0 {
		return []Source{}, nil
	}

	counts, err := s.sourceCounts(ctx, states)
	if err != nil {
		return nil, err
	}

	out := make([]Source, 0)
	index := map[string]int{}

	for _, state := range states {
		pos, seen := index[state.CheckUID]
		if !seen {
			check, getErr := s.dbSvc.GetCheck(ctx, orgUID, state.CheckUID)
			if getErr != nil || check == nil {
				continue
			}

			pos = len(out)
			index[state.CheckUID] = pos
			out = append(out, Source{Check: SourceCheck{
				UID: check.UID, Slug: derefString(check.Slug), Name: derefString(check.Name), Type: check.Type,
				Schedule: scheduleOf(check),
			}})
		}

		regionCounts := counts[state.CheckUID+"\x00"+state.Region]
		if regionCounts == nil {
			regionCounts = map[string]int{}
		}

		out[pos].Regions = append(out[pos].Regions, SourceRegion{
			Region:          state.Region,
			LastStartedAt:   state.LastStartedAt,
			LastSucceededAt: state.LastSucceededAt,
			Error:           state.Error,
			ItemCount:       state.ItemCount,
			Complete:        state.Complete,
			Counts:          regionCounts,
		})
	}

	return out, nil
}

// sourceCounts counts the live rows of the sources by region and state.
func (s *Service) sourceCounts(
	ctx context.Context, states []*models.CheckDiscoveryState,
) (map[string]map[string]int, error) {
	uids := make([]string, 0, len(states))
	for _, state := range states {
		uids = append(uids, state.CheckUID)
	}

	var rows []struct {
		SourceCheckUID string `bun:"source_check_uid"`
		Region         string `bun:"region"`
		State          string `bun:"state"`
		Count          int    `bun:"count"`
	}

	if err := s.db.NewSelect().TableExpr("discovered_checks").
		ColumnExpr("source_check_uid, region").
		ColumnExpr(stateCaseExpr+" AS state").
		ColumnExpr("count(*) AS count").
		Where("source_check_uid IN (?)", bun.List(uids)).
		Where("deleted_at IS NULL").
		GroupExpr("source_check_uid, region, "+stateCaseExpr).
		Scan(ctx, &rows); err != nil {
		return nil, fmt.Errorf("count discovered checks by source: %w", err)
	}

	out := map[string]map[string]int{}

	for i := range rows {
		row := &rows[i]
		key := row.SourceCheckUID + "\x00" + row.Region
		if out[key] == nil {
			out[key] = map[string]int{}
		}

		out[key][row.State] = row.Count
	}

	return out, nil
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

// RunListing starts a listing of a check now ("Discover now"), in every
// region of the check or the one named.
func (s *Service) RunListing(
	ctx context.Context, orgUID, checkIdent, region string,
) ([]listingtask.RunOutcome, error) {
	if s.listings == nil {
		return nil, ErrListingsUnavailable
	}

	check, err := s.dbSvc.GetCheckByUidOrSlug(ctx, orgUID, checkIdent)
	if err != nil || check == nil {
		return nil, ErrSourceNotFound
	}

	return s.listings.RunNow(ctx, check, region)
}

// scheduleOf is the discovery schedule of a source check, periodic when its
// settings cannot be read.
func scheduleOf(check *models.Check) string {
	settings, err := checkerdef.DiscoverySettingsFrom(check.Config)
	if err != nil || settings.Schedule == "" {
		return checkerdef.DiscoverySchedulePeriodic
	}

	return settings.Schedule
}
