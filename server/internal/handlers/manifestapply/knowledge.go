package manifestapply

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	knowledgehandlers "github.com/fclairamb/solidping/server/internal/handlers/knowledge"
	"github.com/fclairamb/solidping/server/internal/knowledge"
)

// Knowledge in a manifest (spec 2026-12-11-11): a `knowledge` block per check
// and per existing group, upserted by (scope, kind, title). An entry absent
// from the manifest is left alone.

const kindKnowledge = "knowledge"

// knowledgeTarget is one scope of the manifest with its desired knowledge.
type knowledgeTarget struct {
	scopeType string
	slug      string
	uid       string // "" for a check this apply creates
	desired   *checks.ExportKnowledge
}

func (s *Service) planKnowledge(
	ctx context.Context, org *models.Organization, doc *checks.ExportDocument,
) (*kindPlan, error) {
	plan := &kindPlan{}

	targets, err := s.knowledgeTargets(ctx, org.UID, doc)
	if err != nil {
		return nil, err
	}

	for i := range targets {
		target := &targets[i]
		existing := map[string]*models.KnowledgeEntry{}

		if target.uid != "" {
			entries, errList := s.db.ListKnowledgeEntries(ctx, &models.KnowledgeFilter{
				OrganizationUID: org.UID, Scopes: []models.KnowledgeScopeFilter{scopeFilter(target)},
			})
			if errList != nil {
				return nil, fmt.Errorf("list knowledge: %w", errList)
			}

			for _, entry := range entries {
				existing[knowledgeKey(entry.Kind, entry.Title)] = entry
			}
		}

		if ctxEntry := target.desired.Context; ctxEntry != nil {
			title := ""
			plan.upserts = append(plan.upserts, s.knowledgeOp(org, target, models.KnowledgeKindContext,
				&title, ctxEntry.Body, ctxEntry.Fields, false, existing[knowledgeKey(models.KnowledgeKindContext, nil)]))
		}

		for j := range target.desired.Notes {
			note := &target.desired.Notes[j]
			if note.Title == "" {
				return nil, invalidf("%s %s: a knowledge note needs a title", target.scopeType, target.slug)
			}

			title := note.Title
			plan.upserts = append(plan.upserts, s.knowledgeOp(org, target, models.KnowledgeKindNote,
				&title, note.Body, nil, note.Archived, existing[knowledgeKey(models.KnowledgeKindNote, &title)]))
		}
	}

	return plan, nil
}

func scopeFilter(target *knowledgeTarget) models.KnowledgeScopeFilter {
	uid := target.uid
	if target.scopeType == knowledge.ScopeGroup {
		return models.KnowledgeScopeFilter{CheckGroupUID: &uid}
	}

	return models.KnowledgeScopeFilter{CheckUID: &uid}
}

func knowledgeKey(kind models.KnowledgeKind, title *string) string {
	if kind == models.KnowledgeKindContext || title == nil {
		return string(kind)
	}

	return string(kind) + ":" + *title
}

// knowledgeTargets lists the scopes of the manifest that carry knowledge. A
// group must exist; a check may be created by this apply.
func (s *Service) knowledgeTargets(
	ctx context.Context, orgUID string, doc *checks.ExportDocument,
) ([]knowledgeTarget, error) {
	targets := []knowledgeTarget{}

	for i := range doc.Groups {
		group := &doc.Groups[i]
		if group.Knowledge == nil {
			continue
		}

		found, err := s.db.GetCheckGroupBySlug(ctx, orgUID, group.Slug)
		if err != nil || found == nil {
			return nil, invalidf("groups: unknown check group %q (apply does not create groups)", group.Slug)
		}

		targets = append(targets, knowledgeTarget{
			scopeType: knowledge.ScopeGroup, slug: group.Slug, uid: found.UID, desired: group.Knowledge,
		})
	}

	for i := range doc.Checks {
		check := &doc.Checks[i]
		if check.Knowledge == nil {
			continue
		}

		target := knowledgeTarget{scopeType: knowledge.ScopeCheck, slug: check.Slug, desired: check.Knowledge}
		if found, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, check.Slug); err == nil && found != nil {
			target.uid = found.UID
		}

		targets = append(targets, target)
	}

	return targets, nil
}

// knowledgeOp plans one entry: create, update or unchanged.
func (s *Service) knowledgeOp(
	org *models.Organization, target *knowledgeTarget, kind models.KnowledgeKind,
	title *string, body string, fields map[string]string, archived bool, current *models.KnowledgeEntry,
) op {
	label := target.scopeType + ":" + target.slug + "/" + string(kind)
	if kind == models.KnowledgeKindNote {
		label += ":" + *title
	}

	entry := checks.ApplyPlanEntry{Kind: kindKnowledge, Slug: label}

	anyFields := map[string]any{}
	for key, value := range fields {
		anyFields[key] = value
	}

	status := string(models.KnowledgeStatusActive)
	if archived {
		status = string(models.KnowledgeStatusArchived)
	}

	if kind == models.KnowledgeKindContext {
		title = nil
	}

	if current == nil {
		entry.Action = checks.ApplyActionCreate

		return op{entry: entry, do: func(ctx context.Context) error {
			created, err := s.knowledge.Create(ctx, org.Slug, &knowledgehandlers.CreateRequest{
				ScopeType: target.scopeType, ScopeUID: target.slug, Kind: string(kind),
				Title: title, Body: body, Fields: anyFields,
			})
			if err != nil || !archived {
				return err
			}

			_, err = s.knowledge.Update(ctx, org.Slug, created.UID, &knowledgehandlers.UpdateRequest{Status: &status})

			return err
		}}
	}

	if current.Body == body && string(current.Status) == status && sameFields(current.Fields, fields) {
		entry.Action = checks.ApplyActionUnchanged

		return op{entry: entry}
	}

	entry.Action = checks.ApplyActionUpdate

	return op{entry: entry, do: func(ctx context.Context) error {
		_, err := s.knowledge.Update(ctx, org.Slug, current.UID, &knowledgehandlers.UpdateRequest{
			Body: &body, Fields: &anyFields, Status: &status,
		})

		return err
	}}
}

func sameFields(current models.JSONMap, desired map[string]string) bool {
	if len(current) != len(desired) {
		return false
	}

	for key, value := range desired {
		if current[key] != value {
			return false
		}
	}

	return true
}

// exportKnowledge adds the knowledge of the checks and groups to the document.
func (s *Service) exportKnowledge(ctx context.Context, org *models.Organization, doc *checks.ExportDocument) error {
	entries, err := s.db.ListKnowledgeEntries(ctx, &models.KnowledgeFilter{OrganizationUID: org.UID})
	if err != nil {
		return fmt.Errorf("list knowledge: %w", err)
	}

	// Oldest first, so an export is stable.
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].CreatedAt.Before(entries[j].CreatedAt) })

	byCheck := map[string]*checks.ExportKnowledge{}
	byGroup := map[string]*checks.ExportKnowledge{}

	for _, entry := range entries {
		// Runbooks have no place in a manifest yet, and a note no person has
		// validated is an AI agent's hint, not configuration (spec 2026-12-11-12).
		if entry.Kind == models.KnowledgeKindRunbook || entry.IsUnverifiedAgentNote() {
			continue
		}

		var bucket map[string]*checks.ExportKnowledge

		var uid string

		switch {
		case entry.CheckUID != nil:
			bucket, uid = byCheck, *entry.CheckUID
		case entry.CheckGroupUID != nil:
			bucket, uid = byGroup, *entry.CheckGroupUID
		default:
			continue // The org's own knowledge has no place in a manifest yet.
		}

		block := bucket[uid]
		if block == nil {
			block = &checks.ExportKnowledge{}
			bucket[uid] = block
		}

		addToExport(block, entry)
	}

	for i := range doc.Checks {
		check, errGet := s.db.GetCheckByUidOrSlug(ctx, org.UID, doc.Checks[i].Slug)
		if errGet == nil && check != nil {
			doc.Checks[i].Knowledge = byCheck[check.UID]
		}
	}

	for _, uid := range slices.Sorted(maps.Keys(byGroup)) {
		group, errGet := s.db.GetCheckGroup(ctx, org.UID, uid)
		if errGet != nil || group == nil {
			continue
		}

		doc.Groups = append(doc.Groups, checks.ExportGroupKnowledge{Slug: group.Slug, Knowledge: byGroup[uid]})
	}

	sort.SliceStable(doc.Groups, func(i, j int) bool { return doc.Groups[i].Slug < doc.Groups[j].Slug })

	return nil
}

func addToExport(block *checks.ExportKnowledge, entry *models.KnowledgeEntry) {
	if entry.Kind == models.KnowledgeKindContext {
		fields := map[string]string{}

		for key, value := range entry.Fields {
			if text, ok := value.(string); ok {
				fields[key] = text
			}
		}

		if len(fields) == 0 {
			fields = nil
		}

		block.Context = &checks.ExportKnowledgeContext{Body: entry.Body, Fields: fields}

		return
	}

	title := ""
	if entry.Title != nil {
		title = *entry.Title
	}

	block.Notes = append(block.Notes, checks.ExportKnowledgeNote{
		Title: title, Body: entry.Body, Archived: entry.Status == models.KnowledgeStatusArchived,
	})
}
