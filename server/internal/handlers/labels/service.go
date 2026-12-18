// Package labels powers the label autocomplete API. It exposes distinct keys
// (or distinct values for a given key) used by checks in an organization,
// together with usage counts so the dashboard can sort suggestions by
// popularity.
package labels

import (
	"context"
	"errors"
	"fmt"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// ErrOrganizationNotFound is returned when the org slug doesn't resolve.
var ErrOrganizationNotFound = errors.New("organization not found")

// SuggestionResponse is the JSON-shaped row returned to the API.
type SuggestionResponse struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

// Service wraps DB calls for label suggestions.
type Service struct {
	db db.Service
}

// NewService builds a Service.
func NewService(dbService db.Service) *Service {
	return &Service{db: dbService}
}

// ListLabels returns either distinct keys (when key == "") or distinct values
// for that key. The caller is expected to have already passed limit through
// any clamping logic; we trust it here.
func (s *Service) ListLabels(
	ctx context.Context, orgSlug, key, query string, limit int, filter *models.ListChecksFilter,
) ([]SuggestionResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return nil, ErrOrganizationNotFound
	}

	var (
		raw     []models.LabelSuggestion
		listErr error
	)

	if key == "" {
		raw, listErr = s.db.ListDistinctLabelKeys(ctx, org.UID, query, limit, filter)
	} else {
		raw, listErr = s.db.ListDistinctLabelValues(ctx, org.UID, key, query, limit, withoutLabel(filter, key))
	}

	if listErr != nil {
		return nil, fmt.Errorf("list label suggestions: %w", listErr)
	}

	// The reserved template labels are written by the server only and carry
	// one value per template version: never a suggestion nor a facet (spec
	// 2026-12-17-30).
	if models.IsReservedTemplateLabelKey(key) {
		return []SuggestionResponse{}, nil
	}

	out := make([]SuggestionResponse, 0, len(raw))
	for _, r := range raw {
		if key == "" && models.IsReservedTemplateLabelKey(r.Value) {
			continue
		}

		out = append(out, SuggestionResponse{Value: r.Value, Count: r.Count})
	}

	return out, nil
}

// withoutLabel returns filter minus its constraint on the label key being
// listed, so a value's count answers "how many checks would match if I picked
// it". The input is left untouched.
func withoutLabel(filter *models.ListChecksFilter, key string) *models.ListChecksFilter {
	if filter == nil {
		return nil
	}

	scoped := *filter
	scoped.Labels = make(map[string]string, len(filter.Labels))

	for k, v := range filter.Labels {
		if k != key {
			scoped.Labels[k] = v
		}
	}

	return &scoped
}
