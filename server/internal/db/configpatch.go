package db

import "reflect"

// ConfigPatchURLKey is the key of a check-result config patch that carries the
// URL the run used. It is a guard, never a value written: the patch only
// applies when the stored config still has that URL.
const ConfigPatchURLKey = "url"

// MergeConfigPatch returns stored with the patch's keys added when they are
// absent from stored, and whether anything was added. The patch is a no-op
// (false) when its "url" guard does not match stored["url"], so a run cannot
// overwrite an edit made while it was running. Keys already set are never
// overwritten, and the guard key itself is never written.
func MergeConfigPatch(stored, patch map[string]any) (map[string]any, bool) {
	if len(patch) == 0 {
		return stored, false
	}

	if guard, ok := patch[ConfigPatchURLKey]; !ok || !reflect.DeepEqual(guard, stored[ConfigPatchURLKey]) {
		return stored, false
	}

	merged := make(map[string]any, len(stored)+len(patch))
	for key, value := range stored {
		merged[key] = value
	}

	changed := false

	for key, value := range patch {
		if key == ConfigPatchURLKey {
			continue
		}

		if _, present := merged[key]; present {
			continue
		}

		merged[key] = value
		changed = true
	}

	return merged, changed
}
