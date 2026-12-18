package checks

import (
	"encoding/json"
	"maps"
	"reflect"
	"sort"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/configregistry"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

// The three-way merge of a template update (spec 2026-12-17-31). A template
// owns its type, config and period; everything else belongs to each check.
// Updating a linked check merges, per leaf path of the config, what the
// template changed since the check was last updated from it into the check:
//
//	base → theirs   base → ours            result
//	unchanged       any                    keep ours
//	changed         unchanged              take theirs
//	changed         changed, same value    keep it
//	changed         changed, other value   keep ours, report a conflict
//
// Objects are walked, arrays and scalars are leaves. A removed path is
// removed, an added path is added. Secrets are never part of the merge.

// TemplateChange is one path an update from a template changes on a check.
// Values are rendered as JSON (masked where they reference a secret); an
// absent value renders as "".
type TemplateChange struct {
	Path string `json:"path"`
	From string `json:"from"`
	To   string `json:"to"`
}

// TemplateConflict is a path both the template and the check changed, to
// different values. The check keeps its own value.
type TemplateConflict struct {
	Path   string `json:"path"`
	Ours   string `json:"ours"`
	Theirs string `json:"theirs"`
}

// Merge path roots.
const (
	templatePathConfig = "config"
	templatePathPeriod = "period"
)

// templateMergeInput is the three sides of a merge. Configs are secret-free:
// the keys in Hidden are dropped from the result whatever the sides hold, so
// the write keeps the check's own secrets.
type templateMergeInput struct {
	Base, Theirs, Ours                   map[string]any
	BasePeriod, TheirsPeriod, OursPeriod string
	Hidden                               map[string]struct{}
}

// templateMergeOutput is the merged config and period, with the conflicts.
type templateMergeOutput struct {
	Config    map[string]any
	Period    string
	Conflicts []TemplateConflict
}

// mergeTemplate runs the three-way merge on config and period.
func mergeTemplate(input *templateMergeInput) templateMergeOutput {
	var conflicts []TemplateConflict

	base := withoutHidden(normalizedConfig(input.Base), input.Hidden)
	theirs := withoutHidden(normalizedConfig(input.Theirs), input.Hidden)
	ours := withoutHidden(normalizedConfig(input.Ours), input.Hidden)

	config := mergeObjects(templatePathConfig, base, theirs, ours, &conflicts)

	period, _ := mergeValue(templatePathPeriod,
		side{input.BasePeriod, true}, side{input.TheirsPeriod, true}, side{input.OursPeriod, true}, &conflicts)

	periodText, _ := period.value.(string)

	return templateMergeOutput{Config: config, Period: periodText, Conflicts: conflicts}
}

// side is one side of a merge at a path: its value, and whether the path is
// there at all.
type side struct {
	value   any
	present bool
}

func (a side) equal(b side) bool {
	if a.present != b.present {
		return false
	}

	return !a.present || reflect.DeepEqual(a.value, b.value)
}

// mergeValue merges one path. The second result is false when the path is
// absent from the result.
func mergeValue(path string, base, theirs, ours side, conflicts *[]TemplateConflict) (side, bool) {
	switch {
	case base.equal(theirs):
		return ours, ours.present
	case base.equal(ours):
		return theirs, theirs.present
	case theirs.equal(ours):
		return ours, ours.present
	}

	theirsMap, theirsIsMap := theirs.value.(map[string]any)
	oursMap, oursIsMap := ours.value.(map[string]any)
	baseMap, baseIsMap := base.value.(map[string]any)

	if theirs.present && ours.present && theirsIsMap && oursIsMap && (baseIsMap || !base.present) {
		return side{mergeObjects(path, baseMap, theirsMap, oursMap, conflicts), true}, true
	}

	*conflicts = append(*conflicts, TemplateConflict{
		Path:   path,
		Ours:   renderTemplateValue(ours),
		Theirs: renderTemplateValue(theirs),
	})

	return ours, ours.present
}

// mergeObjects merges three objects key by key.
func mergeObjects(path string, base, theirs, ours map[string]any, conflicts *[]TemplateConflict) map[string]any {
	out := map[string]any{}

	for _, key := range templateUnionKeys(base, theirs, ours) {
		baseValue, inBase := base[key]
		theirsValue, inTheirs := theirs[key]
		oursValue, inOurs := ours[key]

		merged, present := mergeValue(path+"."+key,
			side{baseValue, inBase}, side{theirsValue, inTheirs}, side{oursValue, inOurs}, conflicts)
		if present {
			out[key] = merged.value
		}
	}

	return out
}

// forceTemplate is the update of a check whose base is not found (needs
// review): the template's value on every path, except the check's target
// fields and, for a JavaScript check, the `env` entries the check already
// has. Secrets are dropped like in the merge, so the write keeps them.
func forceTemplate(checkType string, theirs, ours map[string]any, hidden map[string]struct{}) map[string]any {
	theirs = withoutHidden(normalizedConfig(theirs), hidden)
	ours = withoutHidden(normalizedConfig(ours), hidden)

	out := maps.Clone(theirs)

	for _, key := range templateTargetFieldsFor(checkType) {
		if value, ok := ours[key]; ok {
			out[key] = value
		}
	}

	if checkType == jsCheckType {
		oursEnv, _ := ours[jsEnvKey].(map[string]any)
		if len(oursEnv) > 0 {
			env := map[string]any{}
			if theirsEnv, ok := theirs[jsEnvKey].(map[string]any); ok {
				maps.Copy(env, theirsEnv)
			}

			maps.Copy(env, oursEnv)
			out[jsEnvKey] = env
		}
	}

	return out
}

// fallbackTemplateTargetFields name what a check watches when its type does
// not declare its target fields (credentials.TargetFielder): the keys
// checkerdef.ExtractTargetHost reads, plus the domain and the port.
//
//nolint:gochecknoglobals // read-only list
var fallbackTemplateTargetFields = []string{"domain", "host", "port", "target", "url"}

// templateTargetFieldsFor returns the config fields that name what a check of
// this type watches: a needs-review update never replaces them with the
// template's example. They are the type's declared target fields (the keys
// its sealed secrets are bound to, tunnel included), or the fallback list for
// a type that declares none. A JavaScript check's script is the template's
// content, not its target, and its `env` is merged entry by entry.
func templateTargetFieldsFor(checkType string) []string {
	if checkType == jsCheckType {
		return []string{credentials.TunnelConfigKey}
	}

	cfg, _ := configregistry.ParseConfig(checkerdef.CheckType(checkType))
	if declared, ok := cfg.(credentials.TargetFielder); ok {
		return credentials.TargetFieldsFor(declared)
	}

	return append([]string{credentials.TunnelConfigKey}, fallbackTemplateTargetFields...)
}

const (
	jsCheckType = "js"
	jsEnvKey    = "env"
)

// diffTemplateConfig lists the leaf paths that differ between two configs.
func diffTemplateConfig(path string, from, to map[string]any) []TemplateChange {
	var changes []TemplateChange

	for _, key := range templateUnionKeys(from, to) {
		fromValue, inFrom := from[key]
		toValue, inTo := to[key]
		childPath := path + "." + key

		fromMap, fromIsMap := fromValue.(map[string]any)
		toMap, toIsMap := toValue.(map[string]any)

		switch {
		case inFrom && inTo && fromIsMap && toIsMap:
			changes = append(changes, diffTemplateConfig(childPath, fromMap, toMap)...)
		case !(side{fromValue, inFrom}).equal(side{toValue, inTo}):
			changes = append(changes, TemplateChange{
				Path: childPath,
				From: renderTemplateValue(side{fromValue, inFrom}),
				To:   renderTemplateValue(side{toValue, inTo}),
			})
		}
	}

	return changes
}

// renderTemplateValue renders a value the way a config-as-code plan does:
// JSON, with the secret references masked.
func renderTemplateValue(value side) string {
	if !value.present {
		return ""
	}

	return maskReferences(canonicalConfigValue(value.value))
}

// normalizedConfig round-trips a config through JSON, so a YAML integer and
// a JSON float meaning the same number compare equal.
func normalizedConfig(config map[string]any) map[string]any {
	out := map[string]any{}
	if len(config) == 0 {
		return out
	}

	encoded, err := json.Marshal(config)
	if err == nil {
		err = json.Unmarshal(encoded, &out)
	}

	if err != nil {
		return maps.Clone(config)
	}

	return out
}

func withoutHidden(config map[string]any, hidden map[string]struct{}) map[string]any {
	for key := range hidden {
		delete(config, key)
	}

	return config
}

func templateUnionKeys(sets ...map[string]any) []string {
	seen := map[string]struct{}{}

	for _, set := range sets {
		for key := range set {
			seen[key] = struct{}{}
		}
	}

	out := make([]string, 0, len(seen))
	for key := range seen {
		out = append(out, key)
	}

	sort.Strings(out)

	return out
}
