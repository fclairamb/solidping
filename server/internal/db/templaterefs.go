package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Template references (spec 2026-12-17-30). A check made from a template
// carries the template's address `<org>/<slug>` in its
// `solidping-template-linked` or `solidping-template-source` label. Both
// engines delegate here, inside the transaction of the write that renames the
// template or its organization, so the references never point at a slug that
// no longer exists.

// RewriteTemplateRefLabels rewrites the template reference held by the
// reference labels of every organization: a value equal to oldRef becomes
// newRef, or, when prefix is set, a value starting with oldRef gets newRef as
// its new prefix (an organization slug change). When the organization already
// has a label with the new value, its checks are moved onto it and the old
// label is soft-deleted. It runs on idb, which the caller makes a transaction.
// Returns how many labels changed.
func RewriteTemplateRefLabels(ctx context.Context, idb bun.IDB, oldRef, newRef string, prefix bool) (int, error) {
	var labels []*models.Label
	if err := idb.NewSelect().
		Model(&labels).
		Where("key IN (?)", bun.List([]string{models.TemplateLinkedLabelKey, models.TemplateSourceLabelKey})).
		Where("deleted_at IS NULL").
		Scan(ctx); err != nil {
		return 0, fmt.Errorf("list template reference labels: %w", err)
	}

	changed := 0

	for _, label := range labels {
		matches := label.Value == oldRef || (prefix && strings.HasPrefix(label.Value, oldRef))
		if !matches {
			continue
		}

		newValue := newRef + strings.TrimPrefix(label.Value, oldRef)
		if newValue == label.Value {
			continue
		}

		if err := moveTemplateRefLabel(ctx, idb, label, newValue); err != nil {
			return changed, err
		}

		changed++
	}

	return changed, nil
}

// moveTemplateRefLabel gives label the value newValue, or moves its checks
// onto the organization's live label that already has it.
func moveTemplateRefLabel(ctx context.Context, idb bun.IDB, label *models.Label, newValue string) error {
	existing := new(models.Label)
	findErr := idb.NewSelect().
		Model(existing).
		Where("organization_uid = ?", label.OrganizationUID).
		Where("key = ?", label.Key).
		Where("value = ?", newValue).
		Where("deleted_at IS NULL").
		Scan(ctx)

	switch {
	case findErr == nil:
		if _, err := idb.NewUpdate().
			Table("check_labels").
			Set("label_uid = ?", existing.UID).
			Where("label_uid = ?", label.UID).
			Exec(ctx); err != nil {
			return fmt.Errorf("move template reference label: %w", err)
		}

		if _, err := idb.NewUpdate().
			Model((*models.Label)(nil)).
			Set("deleted_at = ?", time.Now()).
			Where("uid = ?", label.UID).
			Exec(ctx); err != nil {
			return fmt.Errorf("retire template reference label: %w", err)
		}
	case errors.Is(findErr, sql.ErrNoRows):
		if _, err := idb.NewUpdate().
			Model((*models.Label)(nil)).
			Set("value = ?", newValue).
			Where("uid = ?", label.UID).
			Exec(ctx); err != nil {
			return fmt.Errorf("rewrite template reference label: %w", err)
		}
	default:
		return fmt.Errorf("find template reference label: %w", findErr)
	}

	return nil
}

// FollowTemplateRename rewrites the references to the check checkUID when it
// is a template whose slug becomes newSlug. Called before the check row is
// updated, in the same transaction.
func FollowTemplateRename(ctx context.Context, idb bun.IDB, checkUID, newSlug string) error {
	check := new(models.Check)
	if err := idb.NewSelect().
		Model(check).
		Column("uid", "organization_uid", "slug").
		Where("uid = ?", checkUID).
		Where("deleted_at IS NULL").
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		return fmt.Errorf("load renamed check: %w", err)
	}

	if check.Slug == nil || *check.Slug == "" || *check.Slug == newSlug {
		return nil
	}

	isTemplate, err := idb.NewSelect().
		Table("check_labels").
		Join("JOIN labels AS label ON label.uid = check_labels.label_uid").
		Where("check_labels.check_uid = ?", checkUID).
		Where("label.key = ?", models.TemplateLabelKey).
		Where("label.deleted_at IS NULL").
		Exists(ctx)
	if err != nil {
		return fmt.Errorf("check template label: %w", err)
	}

	if !isTemplate {
		return nil
	}

	org := new(models.Organization)
	if err := idb.NewSelect().
		Model(org).
		Column("uid", "slug").
		Where("uid = ?", check.OrganizationUID).
		Scan(ctx); err != nil {
		return fmt.Errorf("load template organization: %w", err)
	}

	if _, err := RewriteTemplateRefLabels(ctx, idb,
		org.Slug+"/"+*check.Slug, org.Slug+"/"+newSlug, false); err != nil {
		return err
	}

	return nil
}

// FollowOrganizationRename rewrites the references to the templates of the
// organization orgUID when its slug becomes newSlug. Called before the
// organization row is updated, in the same transaction.
func FollowOrganizationRename(ctx context.Context, idb bun.IDB, orgUID, newSlug string) error {
	org := new(models.Organization)
	if err := idb.NewSelect().
		Model(org).
		Column("uid", "slug").
		Where("uid = ?", orgUID).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		return fmt.Errorf("load renamed organization: %w", err)
	}

	if org.Slug == "" || org.Slug == newSlug {
		return nil
	}

	if _, err := RewriteTemplateRefLabels(ctx, idb, org.Slug+"/", newSlug+"/", true); err != nil {
		return err
	}

	return nil
}

// ListChecksWithLabel returns the live checks of every organization that carry
// the live label key=value, ordered by organization then slug. The template
// endpoints use it to find the checks linked to a template, wherever they are
// (spec 2026-12-17-31).
func ListChecksWithLabel(ctx context.Context, idb bun.IDB, key, value string) ([]*models.Check, error) {
	labelled := idb.NewSelect().
		Table("check_labels").
		Column("check_labels.check_uid").
		Join("JOIN labels AS label ON label.uid = check_labels.label_uid").
		Where("label.key = ?", key).
		Where("label.value = ?", value).
		Where("label.deleted_at IS NULL")

	var checks []*models.Check
	if err := idb.NewSelect().
		Model(&checks).
		Where("uid IN (?)", labelled).
		Where("deleted_at IS NULL").
		Order("organization_uid ASC", "slug ASC").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("list checks with label %s: %w", key, err)
	}

	return checks, nil
}
