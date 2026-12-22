package checks_test

// The `inverted` toggle over the API (issue #1732): create (absent -> false,
// explicit true -> true), PATCH (omitted leaves it, explicit false clears),
// upsert create/update, clone, and the export/import round trips (canonical
// v1 always carries it; v2 omits it when false).

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

func invertedBaseReq(slug string) checks.CreateCheckRequest {
	return checks.CreateCheckRequest{
		Name: slug, Slug: slug, Type: "http",
		Config:  map[string]any{"url": "https://acme.com/" + slug},
		Regions: []string{"default"},
	}
}

func invertedUpsertReq(slug string) checks.UpsertCheckRequest {
	return checks.UpsertCheckRequest{
		Name: slug, Type: "http",
		Config:  map[string]any{"url": "https://acme.com/" + slug},
		Regions: []string{"default"},
		Enabled: boolPtr(true),
	}
}

// TestInvertedCreateDefaultsFalse pins the always-present wire field: a check
// created without `inverted` answers inverted:false (not omitted) and stores
// false.
func TestInvertedCreateDefaultsFalse(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, dbSvc, org := setupApplyService(t, true)
	ctx := t.Context()

	created, err := svc.CreateCheck(ctx, org.Slug, invertedBaseReq("plain"))
	r.NoError(err)
	r.False(created.Inverted, "absent inverted must answer false, not be omitted")

	stored, err := dbSvc.GetCheckByUidOrSlug(ctx, org.UID, "plain")
	r.NoError(err)
	r.False(stored.Inverted)
}

// TestInvertedCreateTrueAndPatch covers create-with-true and the three PATCH
// shapes: true sets it, explicit false clears it, omitted leaves it alone.
func TestInvertedCreateTrueAndPatch(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, _, org := setupApplyService(t, true)
	ctx := t.Context()

	created, err := svc.CreateCheck(ctx, org.Slug, func() checks.CreateCheckRequest {
		req := invertedBaseReq("flipped")
		req.Inverted = boolPtr(true)
		return req
	}())
	r.NoError(err)
	r.True(created.Inverted)

	// PATCH omitted: unchanged.
	updated, err := svc.UpdateCheck(ctx, org.Slug, "flipped", &checks.UpdateCheckRequest{
		Name: strPtr("Flipped renamed"),
	})
	r.NoError(err)
	r.True(updated.Inverted, "PATCH without inverted must leave the toggle alone")

	// PATCH explicit false: clears.
	updated, err = svc.UpdateCheck(ctx, org.Slug, "flipped", &checks.UpdateCheckRequest{
		Inverted: boolPtr(false),
	})
	r.NoError(err)
	r.False(updated.Inverted, "an explicit false must clear the toggle")

	// PATCH true again.
	updated, err = svc.UpdateCheck(ctx, org.Slug, "flipped", &checks.UpdateCheckRequest{
		Inverted: boolPtr(true),
	})
	r.NoError(err)
	r.True(updated.Inverted)
}

// TestInvertedUpsert covers both PUT-by-slug branches: create carries the
// flag, update forwards it.
func TestInvertedUpsert(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, _, org := setupApplyService(t, true)
	ctx := t.Context()

	created := invertedUpsertReq("upserted")
	created.Inverted = boolPtr(true)
	check, createdFlag, err := svc.UpsertCheck(ctx, org.Slug, "upserted", &created)
	r.NoError(err)
	r.True(createdFlag)
	r.True(check.Inverted, "upsert create must forward inverted")

	updated := invertedUpsertReq("upserted")
	updated.Inverted = boolPtr(false)
	check, createdFlag, err = svc.UpsertCheck(ctx, org.Slug, "upserted", &updated)
	r.NoError(err)
	r.False(createdFlag)
	r.False(check.Inverted, "upsert update must forward inverted (explicit false clears)")

	omitted := invertedUpsertReq("upserted")
	omitted.Inverted = nil
	check, _, err = svc.UpsertCheck(ctx, org.Slug, "upserted", &omitted)
	r.NoError(err)
	r.False(check.Inverted, "omitted inverted stays untouched (still false)")
}

// TestInvertedClonePreserved pins the clone contract: the clone of an inverted
// check is inverted.
func TestInvertedClonePreserved(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, _, org := setupApplyService(t, true)
	ctx := t.Context()

	req := invertedBaseReq("source")
	req.Inverted = boolPtr(true)
	_, err := svc.CreateCheck(ctx, org.Slug, req)
	r.NoError(err)

	clone, err := svc.CloneCheck(ctx, org.Slug, "source", &checks.CloneCheckRequest{})
	r.NoError(err)
	r.True(clone.Inverted, "clone must copy the inverted flag")
}

// TestInvertedExportV1AlwaysPresent pins the canonical v1 contract: inverted
// is a plain always-present bool on ExportCheck, so a re-import of an
// explicit false survives as false, not "unset".
func TestInvertedExportV1AlwaysPresent(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, _, org := setupApplyService(t, true)
	ctx := t.Context()

	_, err := svc.CreateCheck(ctx, org.Slug, invertedBaseReq("plain"))
	r.NoError(err)

	flipped := invertedBaseReq("flipped")
	flipped.Inverted = boolPtr(true)
	_, err = svc.CreateCheck(ctx, org.Slug, flipped)
	r.NoError(err)

	doc, err := svc.ExportChecks(ctx, org.Slug, checks.ListChecksOptions{})
	r.NoError(err)
	r.Len(doc.Checks, 2)

	bySlug := map[string]checks.ExportCheck{}
	for i := range doc.Checks {
		bySlug[doc.Checks[i].Slug] = doc.Checks[i]
	}
	r.True(bySlug["flipped"].Inverted)
	r.False(bySlug["plain"].Inverted)

	// Render as canonical v1: v2 omits inverted-when-false, v1 never omits.
	doc.Version = checks.ExportVersionV1
	rendered, err := checks.MarshalExportDocument(doc)
	r.NoError(err)
	r.Contains(string(rendered), `"inverted": true`)
	r.Contains(string(rendered), `"inverted": false`,
		"canonical v1 must emit inverted on every check, including false")
}

// TestInvertedExportRoundTripUnchanged is the unchanged-roundtrip guarantee:
// export v2 -> import -> re-export is byte-identical for both an inverted and
// a plain check (v2 uses omitempty, so a non-inverted check's wire entry is
// unchanged from before the field existed).
func TestInvertedExportRoundTripUnchanged(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, dbSvc, srcOrg := setupApplyService(t, true)
	ctx := t.Context()

	_, err := svc.CreateCheck(ctx, srcOrg.Slug, invertedBaseReq("plain"))
	r.NoError(err)

	flipped := invertedBaseReq("flipped")
	flipped.Inverted = boolPtr(true)
	_, err = svc.CreateCheck(ctx, srcOrg.Slug, flipped)
	r.NoError(err)

	export1, err := svc.ExportChecks(ctx, srcOrg.Slug, checks.ListChecksOptions{})
	r.NoError(err)
	r.Equal(2, export1.Version)
	normalizeForCompare(export1)
	b1, err := checks.MarshalExportDocument(export1)
	r.NoError(err)
	r.NotContains(string(b1), `"inverted": false`,
		"v2 omits inverted when false, like degradedEnabled")

	cleanOrg := makeCleanOrg(ctx, t, dbSvc, "inverted-clean-org")
	var reimport checks.ExportDocument
	r.NoError(json.Unmarshal(b1, &reimport))
	result, err := svc.ImportChecks(ctx, cleanOrg.Slug, &reimport, false)
	r.NoError(err)
	r.Empty(result.Errors)
	r.Equal(2, result.Created)

	importedFlipped, err := dbSvc.GetCheckByUidOrSlug(ctx, cleanOrg.UID, "flipped")
	r.NoError(err)
	r.True(importedFlipped.Inverted, "the inverted flag must survive import")
	importedPlain, err := dbSvc.GetCheckByUidOrSlug(ctx, cleanOrg.UID, "plain")
	r.NoError(err)
	r.False(importedPlain.Inverted)

	export3, err := svc.ExportChecks(ctx, cleanOrg.Slug, checks.ListChecksOptions{})
	r.NoError(err)
	normalizeForCompare(export3)
	b3, err := checks.MarshalExportDocument(export3)
	r.NoError(err)
	r.Equal(string(b1), string(b3), "round-tripped v2 export must be byte-identical")
}

// TestInvertedDiffReportsChange pins the plan/diff contract: flipping inverted
// between the stored check and the manifest names the field with both values,
// and an otherwise-identical manifest entry reads as unchanged.
func TestInvertedDiffReportsChange(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, _, org := setupApplyService(t, true)
	ctx := t.Context()

	_, err := svc.CreateCheck(ctx, org.Slug, invertedBaseReq("same"))
	r.NoError(err)
	_, err = svc.CreateCheck(ctx, org.Slug, invertedBaseReq("moved"))
	r.NoError(err)

	flipped := checks.ExportCheck{
		Name: "moved", Slug: "moved", Type: "http",
		Config:          map[string]any{"url": "https://acme.com/moved"},
		Enabled:         true,
		DegradedEnabled: true,
		Inverted:        true,
	}

	plan, err := svc.ApplyChecks(ctx, org.Slug, doc("apply-org",
		checks.ExportCheck{
			Name: "same", Slug: "same", Type: "http",
			Config:          map[string]any{"url": "https://acme.com/same"},
			Enabled:         true,
			DegradedEnabled: true,
		},
		flipped,
	), checks.ApplyOptions{DryRun: true})
	r.NoError(err)

	changes := map[string][]checks.CheckFieldChange{}
	for _, e := range plan.Plan {
		changes[e.Slug] = e.Changes
	}
	r.Empty(changes["same"], "an unchanged inverted must not read as a change")
	r.Contains(changes["moved"], checks.CheckFieldChange{
		Field: "inverted", From: "false", To: "true",
	})
}
