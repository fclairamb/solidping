package notifications

import (
	"fmt"
	"strings"
)

// maxTargetsListed is how many targets a notification body names before it
// says "and N more" (spec 2026-12-07-01). The webhook carries them all.
const maxTargetsListed = 10

// IncidentTarget is one check or check group a declared incident covers,
// named for a notification (spec 2026-12-07-01). Exactly one of CheckUID /
// CheckGroupUID is set.
type IncidentTarget struct {
	CheckUID      string `json:"checkUid,omitempty"`
	CheckGroupUID string `json:"checkGroupUid,omitempty"`
	Slug          string `json:"slug,omitempty"`
	Name          string `json:"name"`
}

// TargetsText lists the payload's targets by name, at most maxTargetsListed
// then "and N more". Empty when the payload names none.
func TargetsText(payload *Payload) string {
	if payload == nil || len(payload.Targets) == 0 {
		return ""
	}

	names := make([]string, 0, min(len(payload.Targets), maxTargetsListed))

	for i := range payload.Targets {
		if i == maxTargetsListed {
			break
		}

		target := &payload.Targets[i]

		name := target.Name
		if target.CheckGroupUID != "" {
			name += " (group)"
		}

		names = append(names, name)
	}

	text := strings.Join(names, ", ")
	if extra := len(payload.Targets) - len(names); extra > 0 {
		text += fmt.Sprintf(" and %d more", extra)
	}

	return text
}

// TargetsLine is the whole line, `Affects: <targets>`, or "" when the payload
// names none. For senders that render plain lines.
func TargetsLine(payload *Payload) string {
	text := TargetsText(payload)
	if text == "" {
		return ""
	}

	return targetsLabel + ": " + text
}

// targetsLabel titles the targets field.
const targetsLabel = "Affects"
