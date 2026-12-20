package review

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// LastStateKey is the global state entry holding the outcome of the last
// daily review, read by the dashboard banner without running a review.
const LastStateKey = "scheduling.review.last"

// StateStore is the part of db.Service the last review needs.
type StateStore interface {
	GetStateEntry(ctx context.Context, orgUID *string, key string) (*models.StateEntry, error)
	SetStateEntry(ctx context.Context, orgUID *string, key string, value *models.JSONMap, ttl *time.Duration) error
}

// LastRegion is the verdict of one region at the last daily review.
type LastRegion struct {
	Region string `json:"region"`
	// Organization is the slug of a private region's organization.
	Organization string     `json:"organization,omitempty"`
	Verdict      Verdict    `json:"verdict"`
	AdviceCode   AdviceCode `json:"adviceCode"`
	Advice       string     `json:"advice"`
}

// Last is the outcome of the last daily review.
type Last struct {
	At      time.Time    `json:"at"`
	Regions []LastRegion `json:"regions"`
}

// SaveLast stores the verdicts of report as the last daily review.
func SaveLast(ctx context.Context, store StateStore, report *Report) error {
	last := Last{At: report.At, Regions: make([]LastRegion, 0, len(report.Sizing))}

	for i := range report.Sizing {
		sizing := &report.Sizing[i]
		last.Regions = append(last.Regions, LastRegion{
			Region:       sizing.Region,
			Organization: sizing.Organization,
			Verdict:      sizing.Verdict,
			AdviceCode:   sizing.AdviceCode,
			Advice:       sizing.Advice,
		})
	}

	raw, err := json.Marshal(last)
	if err != nil {
		return fmt.Errorf("encode last review: %w", err)
	}

	value := models.JSONMap{}
	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("encode last review: %w", err)
	}

	if err := store.SetStateEntry(ctx, nil, LastStateKey, &value, nil); err != nil {
		return fmt.Errorf("store last review: %w", err)
	}

	return nil
}

// LoadLast reads the last daily review, nil when none ran yet.
func LoadLast(ctx context.Context, store StateStore) (*Last, error) {
	entry, err := store.GetStateEntry(ctx, nil, LastStateKey)
	if err != nil {
		return nil, fmt.Errorf("load last review: %w", err)
	}

	if entry == nil || entry.Value == nil {
		return nil, nil //nolint:nilnil // no review yet is not an error
	}

	raw, err := json.Marshal(*entry.Value)
	if err != nil {
		return nil, fmt.Errorf("decode last review: %w", err)
	}

	var last Last
	if err := json.Unmarshal(raw, &last); err != nil {
		return nil, fmt.Errorf("decode last review: %w", err)
	}

	return &last, nil
}
