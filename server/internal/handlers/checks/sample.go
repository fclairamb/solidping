package checks

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// errSampleNotSettable refuses `"sample": true` on a PATCH (spec 2026-12-16-21).
var errSampleNotSettable = errors.New("a check cannot be turned into a sample")

// sampleFieldName is the request field errSampleNotSettable names.
const sampleFieldName = "sample"

// planSampleUpdate decides what a PATCH does to the check's sample marker
// (spec 2026-12-16-21):
//
//   - `"sample": false`, or a change of the stored public config, makes it an
//     ordinary check (NULL);
//   - enabling an unavailable sample sets it back to pending, for a full new
//     grace period ("try again");
//   - anything else keeps it, a rename and a disable included.
func planSampleUpdate(
	check *models.Check, req *UpdateCheckRequest, configBefore models.JSONMap, update *models.CheckUpdate,
) error {
	if req.Sample != nil && *req.Sample {
		return errSampleNotSettable
	}

	if !check.IsSample() {
		return nil
	}

	if (req.Sample != nil && !*req.Sample) || (req.Config != nil && !sameConfig(configBefore, check.Config)) {
		update.ClearSampleState = true

		return nil
	}

	if req.Enabled != nil && *req.Enabled && *check.SampleState == models.SampleStateUnavailable {
		pending := models.SampleStatePending
		update.SampleState = &pending
	}

	return nil
}

// sameConfig compares two stored configs by their JSON form, so an int and
// the float64 the database hands back for the same number compare equal.
func sameConfig(before, after models.JSONMap) bool {
	left, errLeft := json.Marshal(before)
	right, errRight := json.Marshal(after)

	return errLeft == nil && errRight == nil && bytes.Equal(left, right)
}

// errInvalidSampleFilter refuses a `?sample=` other than true or false.
var errInvalidSampleFilter = errors.New("invalid sample filter: expected true or false")

// parseSampleFilter reads the `?sample=` list filter.
func parseSampleFilter(raw string) (bool, error) {
	switch raw {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}

	return false, errInvalidSampleFilter
}

// parseOptionalBoolFilter reads an optional `true`/`false` list filter: nil
// when the parameter is absent.
func parseOptionalBoolFilter(raw string) (*bool, error) {
	if raw == "" {
		return nil, nil //nolint:nilnil // absent filter
	}

	value, err := parseSampleFilter(raw)
	if err != nil {
		return nil, err
	}

	return &value, nil
}

// errInvalidGoneFromSource refuses a `?goneFromSource=` other than true or
// false.
var errInvalidGoneFromSource = errors.New("invalid goneFromSource filter: expected true or false")

// parseGoneFromSource reads the `?goneFromSource=` list filter (spec
// 2026-12-19-03): false when absent.
func parseGoneFromSource(raw string) (bool, error) {
	switch raw {
	case "", "false":
		return false, nil
	case "true":
		return true, nil
	}

	return false, errInvalidGoneFromSource
}
