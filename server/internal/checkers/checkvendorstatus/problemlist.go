package checkvendorstatus

import (
	"fmt"
	"slices"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// openProblem is one open event of a page that lists problems instead of
// components (Google Cloud, AWS). A product that no open problem concerns is
// healthy, so such a page has no "missing component".
type openProblem struct {
	// Status is in the Statuspage vocabulary; an unknown value is kept as is so
	// that it ends up an error.
	Status string
	// Title and Link name the event in the result message.
	Title string
	Link  string
	// Updated is the time of the last update, as the page spells it.
	Updated string
	// Matches reports whether the problem concerns a component id.
	Matches func(id string) bool
}

// judgeProblemList fills result from the open problems of a problem-list page:
// the worst one that concerns a selected component (any one when none is
// selected) decides.
func judgeProblemList(cfg *VendorStatusConfig, sum *summary, result *checkerdef.Result) {
	relevant := make([]openProblem, 0, len(sum.Problems))

	for i := range sum.Problems {
		problem := &sum.Problems[i]
		if len(cfg.Components) == 0 || slices.ContainsFunc(cfg.Components, problem.Matches) {
			relevant = append(relevant, *problem)
		}
	}

	slices.SortStableFunc(relevant, func(a, b openProblem) int {
		return statusSeverity(b.Status) - statusSeverity(a.Status)
	})

	result.Output[outputKeyComponents] = []map[string]any{}

	incidents := make([]map[string]any, 0, min(len(relevant), maxOutputIncidents))

	for i := range relevant {
		if len(incidents) >= maxOutputIncidents {
			break
		}

		incidents = append(incidents, map[string]any{
			keyName: relevant[i].Title, "impact": relevant[i].Status, keyStatus: "open",
			"shortlink": relevant[i].Link, "updatedAt": relevant[i].Updated,
		})
	}

	result.Output[outputKeyIncidents] = incidents
	result.Status = checkerdef.StatusUp

	if len(relevant) == 0 {
		return
	}

	worst := relevant[0]

	status, known := componentStatus(worst.Status)
	if !known {
		result.Status = checkerdef.StatusError
		result.Output[checkerdef.OutputKeyError] = fmt.Sprintf(
			"%s: unknown status %q on %q", pageName(sum), worst.Status, worst.Title)

		return
	}

	result.Status = status

	if status == checkerdef.StatusUp {
		return
	}

	parts := []string{fmt.Sprintf("%s: %q", pageName(sum), worst.Title), "(" + worst.Status + ")"}
	if worst.Link != "" {
		parts = append(parts, worst.Link)
	}

	result.Output[checkerdef.OutputKeyError] = strings.Join(parts, " ")
}
