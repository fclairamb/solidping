package jobtypes

import (
	"maps"
	"reflect"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// commonOutput returns the output a rollup keeps: the top-level keys that hold
// the same value in every probe of the bucket. A bucket of one probe therefore
// keeps its output unchanged, and a value that varied is dropped rather than
// represented by one arbitrary probe.
//
// Values are compared and kept whole: half of a nested value (an assertion
// tree, a certificate chain) would read as something no probe ever reported.
//
// The same rule holds at every tier. A source without output (a rollup written
// before outputs were kept, or one whose probes had nothing in common) leaves
// nothing provably common, so the result is nil and never a value only some of
// the probes had. Sources that count no probe at all are ignored, as they are
// in total_checks.
func commonOutput(results []*models.Result) models.JSONMap {
	var common models.JSONMap

	for _, result := range results {
		if !countsProbes(result) {
			continue
		}

		if common == nil {
			common = maps.Clone(result.Output)
		} else {
			maps.DeleteFunc(common, func(key string, value any) bool {
				other, ok := result.Output[key]

				return !ok || !reflect.DeepEqual(value, other)
			})
		}

		if len(common) == 0 {
			return nil
		}
	}

	return common
}

// countsProbes reports whether a source row contributes to total_checks: not a
// lifecycle marker or an abandoned raw row, nor a rollup made only of those.
func countsProbes(result *models.Result) bool {
	if result.ExcludedFromAvailability() {
		return false
	}

	return result.TotalChecks == nil || *result.TotalChecks > 0
}
