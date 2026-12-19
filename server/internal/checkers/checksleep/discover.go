package checksleep

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

var _ checkerdef.Discoverer = (*SleepChecker)(nil)

// ErrInvalidCursor is returned for a cursor that is not the index of a thing.
var ErrInvalidCursor = errors.New("invalid cursor")

// Discover implements checkerdef.Discoverer with a synthetic source (spec
// 2026-12-19-02): discoverCount things named thing-0001 to thing-N, in pages
// of checkerdef.MaxFindingsPerPage. The cursor is the index of the next one.
// It needs no Docker, so the tests of discovery from a check can list
// thousands of things.
func (c *SleepChecker) Discover(
	_ context.Context, config checkerdef.Config, cursor string,
) (*checkerdef.Findings, error) {
	cfg, err := checkerdef.AssertConfig[*SleepConfig](config)
	if err != nil {
		return nil, err
	}

	start := 0

	if cursor != "" {
		start, err = strconv.Atoi(cursor)
		if err != nil || start < 0 {
			return nil, fmt.Errorf("%w: %q", ErrInvalidCursor, cursor)
		}
	}

	end := min(start+checkerdef.MaxFindingsPerPage, cfg.DiscoverCount)
	page := &checkerdef.Findings{Items: make([]checkerdef.Finding, 0, max(end-start, 0))}

	for i := start; i < end; i++ {
		name := fmt.Sprintf("thing-%04d", i+1)

		page.Items = append(page.Items, checkerdef.Finding{
			Key:   name,
			Label: name + cfg.DiscoverLabelSuffix,
			Facts: map[string]any{"name": name},
		})
	}

	if end < cfg.DiscoverCount {
		page.Next = strconv.Itoa(end)
	}

	return page, nil
}
