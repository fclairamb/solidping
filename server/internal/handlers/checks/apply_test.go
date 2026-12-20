package checks_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/paramkeys"
	"github.com/fclairamb/solidping/server/internal/secretref"
)

// setupApplyService builds a checks service backed by an in-memory SQLite DB.
// When withMasterKey is true the credentials service is enabled (real KEK);
// otherwise it runs in plaintext-fallback mode so the secret-ref warning path
// can be exercised.
func setupApplyService(t *testing.T, withMasterKey bool) (*checks.Service, db.Service, *models.Organization) {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("apply-org", "Apply Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	// The spec-03 leak guard. Registered AFTER the Close cleanup above so that,
	// cleanups running LIFO, it greps the database while it is still open.
	// Every test built on this helper is audited for a resolved secret sitting
	// in a public config — see leak_guard_test.go.
	registerLeakGuard(t, dbSvc, org.UID)

	var kek []byte
	if withMasterKey {
		kek = newKEK(t)
	}
	creds, err := credentials.NewService(kek, newMemDEKStore())
	r.NoError(err)

	entSvc := entcore.NewService(dbSvc, entcore.DefaultsFor(config.DeploymentModeSelfHosted), 0)
	svc := checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), creds, entSvc)

	return svc, dbSvc, org
}

// manifestCheck is a small helper to build an ExportCheck for a manifest.
func manifestCheck(slug string) checks.ExportCheck {
	return checks.ExportCheck{
		Name:    slug,
		Slug:    slug,
		Type:    "http",
		Config:  map[string]any{"url": "https://example.com/" + slug},
		Enabled: true,
	}
}

func doc(org string, cs ...checks.ExportCheck) *checks.ExportDocument {
	return &checks.ExportDocument{Version: 1, Organization: org, Checks: cs}
}

// hasManagedLabel reports whether the check identified by slug carries the
// reserved managed label with the given manifest value.
func hasManagedLabel(
	ctx context.Context, t *testing.T, dbSvc db.Service, org *models.Organization, slug, manifest string,
) bool {
	t.Helper()
	r := require.New(t)

	check, err := dbSvc.GetCheckByUidOrSlug(ctx, org.UID, slug)
	r.NoError(err)
	labels, err := dbSvc.GetLabelsForCheck(ctx, check.UID)
	r.NoError(err)
	for _, l := range labels {
		if l.Key == checks.ManagedLabelKey && l.Value == manifest {
			return true
		}
	}

	return false
}

// TestApplyPlanCreateUpdateUnmanaged covers the core plan computation: create
// (slug absent), update (slug present + managed + a field actually moves),
// unchanged (slug present + managed + nothing moves) and unmanaged (slug
// present without the managed label).
func TestApplyPlanCreateUpdateUnmanaged(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, _, org := setupApplyService(t, true)
	ctx := t.Context()

	// Pre-create a managed check ("api") and a hand-created unmanaged check ("manual").
	res, err := svc.ApplyChecks(ctx, org.Slug, doc("apply-org", manifestCheck("api")), checks.ApplyOptions{})
	r.NoError(err)
	r.Equal(1, res.Created)

	_, err = svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
		Name: "manual", Slug: "manual", Type: "http",
		Config: map[string]any{"url": "https://example.com/manual"},
	})
	r.NoError(err)

	// Now apply a manifest with: api (update — the URL moves), same (unchanged
	// — byte-identical to what was applied), web (create), manual (unmanaged).
	_, err = svc.ApplyChecks(ctx, org.Slug, doc("apply-org",
		manifestCheck("api"), manifestCheck("same")), checks.ApplyOptions{})
	r.NoError(err)

	movedAPI := manifestCheck("api")
	movedAPI.Config = map[string]any{"url": "https://example.com/api-v2"}

	plan, err := svc.ApplyChecks(ctx, org.Slug, doc("apply-org",
		movedAPI, manifestCheck("same"), manifestCheck("web"), manifestCheck("manual"),
	), checks.ApplyOptions{DryRun: true})
	r.NoError(err)

	actions := map[string]string{}
	changes := map[string][]checks.CheckFieldChange{}
	for _, e := range plan.Plan {
		actions[e.Slug] = e.Action
		changes[e.Slug] = e.Changes
	}
	r.Equal(checks.ApplyActionUpdate, actions["api"])
	r.Equal(checks.ApplyActionUnchanged, actions["same"],
		"a managed check the manifest already describes exactly must not read as an update")
	r.Equal(checks.ApplyActionCreate, actions["web"])
	r.Equal(checks.ApplyActionUnmanaged, actions["manual"])
	r.Equal(1, plan.Unmanaged)
	r.Equal(1, plan.Updated)
	r.Equal(1, plan.Unchanged)

	// The update names the field that moves, with both values — that is what
	// makes a plan reviewable instead of a count to trust.
	r.Equal([]checks.CheckFieldChange{{
		Field: "config.url",
		From:  `"https://example.com/api"`,
		To:    `"https://example.com/api-v2"`,
	}}, changes["api"])
	r.Empty(changes["same"], "an unchanged entry carries no field diff")
}

// TestApplyDryRunMutatesNothing verifies a dry-run computes the plan but never
// touches the DB.
func TestApplyDryRunMutatesNothing(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, dbSvc, org := setupApplyService(t, true)
	ctx := t.Context()

	res, err := svc.ApplyChecks(ctx, org.Slug, doc("apply-org", manifestCheck("alpha"), manifestCheck("bravo")),
		checks.ApplyOptions{DryRun: true})
	r.NoError(err)
	r.True(res.DryRun)
	r.Len(res.Plan, 2)

	// Nothing was created.
	list, _, err := dbSvc.ListChecks(ctx, org.UID, &models.ListChecksFilter{})
	r.NoError(err)
	r.Empty(list, "dry-run must not create any checks")
}

// TestApplyStampsManagedLabel verifies a real apply stamps the reserved managed
// label on every owned check so a future apply recognizes the scope.
func TestApplyStampsManagedLabel(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, dbSvc, org := setupApplyService(t, true)
	ctx := t.Context()

	_, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", manifestCheck("alpha")), checks.ApplyOptions{})
	r.NoError(err)
	r.True(hasManagedLabel(ctx, t, dbSvc, org, "alpha", "team-a"))
}

// TestApplyDeleteByAbsenceRequiresPrune verifies a managed check absent from a
// later manifest is planned for deletion but NOT deleted unless prune is set.
func TestApplyDeleteByAbsenceRequiresPrune(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, dbSvc, org := setupApplyService(t, true)
	ctx := t.Context()

	// Seed two managed checks.
	_, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", manifestCheck("alpha"), manifestCheck("bravo")),
		checks.ApplyOptions{})
	r.NoError(err)

	// Re-apply without "b". Without prune, "b" is planned-delete but kept.
	res, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", manifestCheck("alpha")), checks.ApplyOptions{})
	r.NoError(err)
	r.Equal(0, res.Deleted)

	planned := planAction(res.Plan, "bravo")
	r.Equal(checks.ApplyActionDelete, planned)

	_, err = dbSvc.GetCheckByUidOrSlug(ctx, org.UID, "bravo")
	r.NoError(err, "without prune the absent managed check must remain")

	// With prune, "b" is deleted.
	res, err = svc.ApplyChecks(ctx, org.Slug, doc("team-a", manifestCheck("alpha")),
		checks.ApplyOptions{Prune: true})
	r.NoError(err)
	r.Equal(1, res.Deleted)

	_, err = dbSvc.GetCheckByUidOrSlug(ctx, org.UID, "bravo")
	r.Error(err, "prune must delete the absent managed check")
}

// TestApplyPruneNeverTouchesUnmanaged verifies hand-created checks (no managed
// label) are never deleted even with prune set.
func TestApplyPruneNeverTouchesUnmanaged(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, dbSvc, org := setupApplyService(t, true)
	ctx := t.Context()

	// Hand-created check, never in any manifest.
	_, err := svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
		Name: "manual", Slug: "manual", Type: "http",
		Config: map[string]any{"url": "https://example.com/manual"},
	})
	r.NoError(err)

	// Apply a managed check, then prune-apply an empty-of-it manifest.
	_, err = svc.ApplyChecks(ctx, org.Slug, doc("team-a", manifestCheck("alpha")), checks.ApplyOptions{})
	r.NoError(err)

	res, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", manifestCheck("keep")),
		checks.ApplyOptions{Prune: true})
	r.NoError(err)
	// Only the managed "a" should be deletable; "manual" is untouched.
	r.Equal(1, res.Deleted)

	_, err = dbSvc.GetCheckByUidOrSlug(ctx, org.UID, "manual")
	r.NoError(err, "prune must never delete an unmanaged hand-created check")
}

// TestApplyDeletionCapRefusesOversizedPrune verifies the deletion cap refuses a
// prune that would delete more than the cap allows (unless forced).
func TestApplyDeletionCapRefusesOversizedPrune(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, dbSvc, org := setupApplyService(t, true)
	ctx := t.Context()

	// Seed three managed checks.
	_, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a",
		manifestCheck("alpha"), manifestCheck("bravo"), manifestCheck("charlie")), checks.ApplyOptions{})
	r.NoError(err)

	// Re-apply an empty-ish manifest with a deletion cap of 1 — 3 deletes > cap.
	_, err = svc.ApplyChecks(ctx, org.Slug, doc("team-a", manifestCheck("keep")),
		checks.ApplyOptions{Prune: true, DeletionCap: 1})
	r.Error(err)
	r.ErrorIs(err, checks.ErrDeletionCapExceeded)

	// All three managed checks must still exist (cap refused before mutating).
	for _, slug := range []string{"alpha", "bravo", "charlie"} {
		_, gErr := dbSvc.GetCheckByUidOrSlug(ctx, org.UID, slug)
		r.NoError(gErr, "deletion-cap refusal must not delete %s", slug)
	}

	// Force lifts the cap.
	res, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", manifestCheck("keep")),
		checks.ApplyOptions{Prune: true, DeletionCap: 1, Force: true})
	r.NoError(err)
	r.Equal(3, res.Deleted)
}

// TestApplyStoresEnvSecretRefAsAReference verifies ${env:NAME} in a secret
// field is STORED AS THE REFERENCE — enveloped like any other secret value,
// with nothing resolved at rest (spec 2026-09-11-03). The value is materialized
// at execution, on the process that runs the check.
//
// Until that spec this test asserted the opposite (the resolved value fed into
// config_private). That was correct only for keys inside SecretFields(); a
// reference in `body` was resolved into the PUBLIC config and served straight
// back by GET /checks/:uid.
//
// Uses t.Setenv, which is incompatible with t.Parallel.
func TestApplyStoresEnvSecretRefAsAReference(t *testing.T) {
	r := require.New(t)
	svc, dbSvc, org := setupApplyService(t, true)
	ctx := t.Context()

	t.Setenv("SP_TEST_APPLY_TOKEN", "s3cr3t-token")
	svc.SetEnvRefAllow(secretref.AllowEnvNames("SP_TEST_APPLY_TOKEN"))

	c := manifestCheck("secured")
	// `username`/`password` stay top-level strings in manifests, so the
	// resolver (which only walks top-level strings) keeps working; the service
	// folds the resolved pair into the encrypted `basicAuth` key afterwards.
	c.Config = map[string]any{
		"url":      "https://example.com",
		"username": "probe",
		"password": "${env:SP_TEST_APPLY_TOKEN}",
	}

	res, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", c), checks.ApplyOptions{})
	r.NoError(err)
	r.Equal(1, res.Created)
	r.Len(res.Warnings, 1, "an ${env:} reference is advised about once per document")
	r.Contains(res.Warnings[0], "${env:")

	row, err := dbSvc.GetCheckByUidOrSlug(ctx, org.UID, "secured")
	r.NoError(err)
	r.NotContains(row.Config, "password", "resolved secret must not land in public config")
	r.NotContains(row.Config, "username")
	r.NotNil(row.ConfigPrivate)
	r.NotEmpty(*row.ConfigPrivate)
	r.Equal([]string{"basicAuth"}, privateKeys(t, row))
}

// TestApplyResolvesParamSecretRef verifies ${param:KEY} resolution against the
// org's own parameters — and only those. There is no system-wide fallback; the
// system row seeded below is there to prove it is not consulted.
func TestApplyResolvesParamSecretRef(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, dbSvc, org := setupApplyService(t, true)
	ctx := t.Context()

	// The system parameter is seeded deliberately: since the spec-03 audit,
	// `${param:}` has NO system-wide fallback (it made every instance
	// credential — the Teams app secret, the PostHog keys, the SMTP password —
	// readable by any org admin who could write a check config). Seeding it here
	// proves the org-scoped row is what resolves, and that the system row is
	// simply not consulted.
	r.NoError(dbSvc.SetSystemParameter(ctx, "shared_token", "system-value", true))
	r.NoError(dbSvc.SetOrgParameter(ctx, org.UID, paramkeys.StorageKey("shared_token"), "org-value", true))

	c := manifestCheck("param-check")
	c.Config = map[string]any{
		"url":      "https://example.com",
		"username": "probe",
		"password": "${param:shared_token}",
	}

	res, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", c), checks.ApplyOptions{})
	r.NoError(err)
	r.Equal(1, res.Created)

	// The resolved value (org-scoped wins) is folded into `basicAuth` and
	// enveloped; confirm neither half leaks onto the public side.
	row, err := dbSvc.GetCheckByUidOrSlug(ctx, org.UID, "param-check")
	r.NoError(err)
	r.NotContains(row.Config, "password")
	r.NotContains(row.Config, "username")
	r.NotContains(row.Config, "basicAuth")
	r.NotNil(row.ConfigPrivate)
	r.Equal([]string{"basicAuth"}, privateKeys(t, row))
}

// TestApplyBasicAuthManifestIsIdempotent pins the reason NormalizeConfig
// overwrites unconditionally: applying the same credential-bearing manifest
// twice must not report a change on the second run.
func TestApplyBasicAuthManifestIsIdempotent(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, dbSvc, org := setupApplyService(t, true)
	ctx := t.Context()

	c := manifestCheck("idem-auth")
	c.Config = map[string]any{"url": "https://example.com", "username": "probe", "password": "hunter2"}

	res, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", c), checks.ApplyOptions{})
	r.NoError(err)
	r.Equal(1, res.Created)

	res, err = svc.ApplyChecks(ctx, org.Slug, doc("team-a", c), checks.ApplyOptions{})
	r.NoError(err)
	r.Equal(0, res.Created)

	row, err := dbSvc.GetCheckByUidOrSlug(ctx, org.UID, "idem-auth")
	r.NoError(err)
	r.Equal([]string{"basicAuth"}, privateKeys(t, row))
	r.NotContains(row.Config, "username")
}

// TestApplyMissingSecretRefIsHardError verifies an unresolvable reference fails
// the apply before any mutation.
func TestApplyMissingSecretRefIsHardError(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, dbSvc, org := setupApplyService(t, true)
	ctx := t.Context()

	c := manifestCheck("broken")
	c.Config = map[string]any{"url": "https://example.com", "password": "${env:DEFINITELY_NOT_SET_XYZ}"}

	_, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", c), checks.ApplyOptions{})
	r.Error(err)
	r.ErrorIs(err, checks.ErrUnresolvedSecretRef)

	// Nothing was created.
	list, _, err := dbSvc.ListChecks(ctx, org.UID, &models.ListChecksFilter{})
	r.NoError(err)
	r.Empty(list, "a missing secret ref must fail closed before mutation")
}

// TestApplyRefusesEnvRefOutsideTheAllowlist is the regression for spec
// 2026-10-16-03: a variable that IS set on the API process but is not on the
// operator allowlist must be refused exactly like an unset one, so import/apply
// is no longer an oracle for which server variables exist, and the reference is
// never stored.
//
// Uses t.Setenv, which is incompatible with t.Parallel.
func TestApplyRefusesEnvRefOutsideTheAllowlist(t *testing.T) {
	r := require.New(t)
	svc, dbSvc, org := setupApplyService(t, true)
	ctx := t.Context()

	t.Setenv("SP_TEST_APPLY_PLATFORM_SECRET", "platform-secret-value")
	svc.SetEnvRefAllow(secretref.AllowEnvNames("SP_TEST_APPLY_OTHER"))

	applyWith := func(name string) error {
		c := manifestCheck("leaky")
		c.Config = map[string]any{"url": "https://example.com", "password": "${env:" + name + "}"}

		_, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", c), checks.ApplyOptions{DryRun: true})

		return err
	}

	setErr := applyWith("SP_TEST_APPLY_PLATFORM_SECRET")
	r.Error(setErr)
	r.NotContains(setErr.Error(), "platform-secret-value")

	unsetErr := applyWith("SP_TEST_APPLY_NEVER_SET")
	r.Error(unsetErr)

	// Same outcome whether the variable exists or not: the oracle is closed.
	r.Equal(
		strings.ReplaceAll(setErr.Error(), "SP_TEST_APPLY_PLATFORM_SECRET", "X"),
		strings.ReplaceAll(unsetErr.Error(), "SP_TEST_APPLY_NEVER_SET", "X"))

	c := manifestCheck("leaky")
	c.Config = map[string]any{"url": "https://example.com", "password": "${env:SP_TEST_APPLY_PLATFORM_SECRET}"}
	_, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", c), checks.ApplyOptions{})
	r.Error(err)

	list, _, err := dbSvc.ListChecks(ctx, org.UID, &models.ListChecksFilter{})
	r.NoError(err)
	r.Empty(list, "a refused env reference must fail closed before mutation")
}

// TestApplySecretRefLeaksNothingWithoutAMasterKey is the successor to the old
// TestApplySecretRefPlaintextFallbackWarns.
//
// That test asserted a warning saying "resolved secret references are stored in
// plaintext config", which was an honest description of a real leak: with no
// master key the resolved value went into the public config. Spec 2026-09-11-03
// removed the leak rather than the warning — the REFERENCE is stored, so there
// is no plaintext value to warn about, with or without a key. What is asserted
// now is the negative the warning used to apologize for.
//
// Uses t.Setenv, which is incompatible with t.Parallel.
func TestApplySecretRefLeaksNothingWithoutAMasterKey(t *testing.T) {
	r := require.New(t)
	svc, dbSvc, org := setupApplyService(t, false) // no master key → plaintext envelope
	ctx := t.Context()

	t.Setenv("SP_TEST_PLAINTEXT_TOKEN", "exposed-fixture-value")
	svc.SetEnvRefAllow(secretref.AllowEnvNames("SP_TEST_PLAINTEXT_TOKEN"))

	c := manifestCheck("warned")
	c.Config = map[string]any{
		"url":      "https://example.com",
		"body":     "password=${env:SP_TEST_PLAINTEXT_TOKEN}",
		"password": "${env:SP_TEST_PLAINTEXT_TOKEN}",
	}

	res, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", c), checks.ApplyOptions{})
	r.NoError(err)
	r.Len(res.Warnings, 1, "the ${env:} advisory still fires")

	row, err := dbSvc.GetCheckByUidOrSlug(ctx, org.UID, "warned")
	r.NoError(err)

	// `body` is NOT a secret field, so it stays in the public config — holding
	// the reference, never the value. This is the exact leak the spec names.
	r.Equal("password=${env:SP_TEST_PLAINTEXT_TOKEN}", row.Config["body"])

	blob, marshalErr := json.Marshal(row.Config)
	r.NoError(marshalErr)
	r.NotContains(string(blob), "exposed-fixture-value", "no resolved value may reach the public config")
}

// TestApplyExportRoundTripIsIdempotent verifies that applying an exported
// document is a no-op on the second run (apply of an export round-trips).
func TestApplyExportRoundTripIsIdempotent(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, _, org := setupApplyService(t, true)
	ctx := t.Context()

	// First apply: creates two checks under manifest "team-a".
	_, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", manifestCheck("one"), manifestCheck("two")),
		checks.ApplyOptions{})
	r.NoError(err)

	// Export, then re-apply the exported document with the same manifest name.
	exported, err := svc.ExportChecks(ctx, org.Slug, checks.ListChecksOptions{})
	r.NoError(err)
	exported.Organization = "team-a"

	res, err := svc.ApplyChecks(ctx, org.Slug, exported, checks.ApplyOptions{DryRun: true})
	r.NoError(err)
	r.Equal(0, res.Created, "round-tripped export must not create new checks")
	r.Equal(0, res.Updated, "a fresh export changes nothing, so nothing is an update")
	r.Equal(2, res.Unchanged, "round-tripped export must reconcile as unchanged")
	r.Equal(0, res.Deleted)
	r.Equal(0, res.Unmanaged, "round-tripped checks carry the managed label")
	for _, e := range res.Plan {
		r.Equal(checks.ApplyActionUnchanged, e.Action, "slug %s should be unchanged", e.Slug)
		r.Empty(e.Changes, "slug %s should carry no field diff", e.Slug)
	}
}

// TestApplyRenameViaPreviousSlug verifies an explicit previousSlug reconciles a
// rename in place rather than delete+create.
func TestApplyRenameViaPreviousSlug(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, _, org := setupApplyService(t, true)
	ctx := t.Context()

	_, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", manifestCheck("old-name")), checks.ApplyOptions{})
	r.NoError(err)

	renamed := manifestCheck("new-name")
	renamed.PreviousSlug = "old-name"

	res, err := svc.ApplyChecks(ctx, org.Slug, doc("team-a", renamed), checks.ApplyOptions{DryRun: true})
	r.NoError(err)
	r.Equal(checks.ApplyActionRename, planAction(res.Plan, "new-name"))
	// The previous slug must NOT show up as a delete (the rename consumes it).
	r.Empty(planAction(res.Plan, "old-name"))
}

// planAction returns the planned action for a slug, or "" if absent.
func planAction(plan []checks.ApplyPlanEntry, slug string) string {
	for _, e := range plan {
		if e.Slug == slug {
			return e.Action
		}
	}

	return ""
}

// A manifest apply goes through the same type gate as the write API: a
// disabled check type is refused (spec 2026-12-12-06).
func TestApplyRefusesDisabledCheckType(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	svc, dbSvc, org := setupApplyService(t, true)
	ctx := t.Context()

	cfg := &config.Config{}
	cfg.EnableLivePolicy()
	svc.SetActivationResolver(checkerdef.NewLiveActivationResolver(cfg))
	cfg.PublishPolicy(&config.PolicySnapshot{CheckersDisabled: []string{"http"}})

	res, err := svc.ApplyChecks(ctx, org.Slug, doc("apply-org", manifestCheck("blocked")), checks.ApplyOptions{})
	if err == nil {
		r.NotEmpty(res.Errors, "a disabled type must surface as an apply error")
		r.Contains(res.Errors[0].Error, "disabled")
	} else {
		r.Contains(err.Error(), "disabled")
	}

	_, getErr := dbSvc.GetCheckByUidOrSlug(ctx, org.UID, "blocked")
	r.Error(getErr, "no check may be created")
}
