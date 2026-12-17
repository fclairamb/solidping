package checks

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

// Helpers of the check templates (spec 2026-12-17-30).

func TestTemplateConfigHelpers(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// Scalar and map secrets are emptied, the rest kept; an unknown type has
	// no declared secret.
	r.Equal(map[string]any{"host": "a", "password": ""},
		templateConfig("ssh", map[string]any{"host": "a", "password": "p"}))
	r.Equal(map[string]any{"script": "x", "secrets": map[string]any{"A": ""}},
		templateConfig("js", map[string]any{"script": "x", "secrets": map[string]any{"A": "1"}}))
	r.Equal(map[string]any{}, templateConfig("ssh", nil))
	r.Equal(map[string]any{"password": "p"}, templateConfig("no-such-type", map[string]any{"password": "p"}))

	r.Equal("password", templateSecretSet("ssh", map[string]any{"password": "p"}))
	r.Empty(templateSecretSet("ssh", map[string]any{"password": ""}))
	r.Equal("secrets.A", templateSecretSet("js", map[string]any{"secrets": map[string]any{"A": "1", "B": ""}}))
	r.Empty(templateSecretSet("js", map[string]any{"secrets": map[string]any{"A": ""}}))

	r.Empty(reservedTemplateLabelOf(errUnrelatedForTest))
	r.Equal(models.TemplateHashLabelKey, reservedTemplateLabelOf(
		guardTemplateLabels(context.Background(), nil, map[string]string{models.TemplateHashLabelKey: "x"})))

	r.NoError(guardTemplateLabels(withTemplateLabelWriter(context.Background()), nil,
		map[string]string{models.TemplateLabelKey: "private"}))

	// An empty scalar secret gets a placeholder for validation only.
	validated := validationConfigForTemplate("ssh", map[string]any{"host": "a", "password": ""})
	r.NotEmpty(validated["password"])

	r.Equal(map[string]any{"a": map[string]any{"b": 1, "c": 3}, "d": []any{2}},
		deepMergeConfig(map[string]any{"a": map[string]any{"b": 1, "c": 2}, "d": []any{1}},
			map[string]any{"a": map[string]any{"c": 3}, "d": []any{2}}))

	_, _, err := parseTemplateRef("acme/a/b")
	r.ErrorIs(err, ErrTemplateRefInvalid)
	_, _, err = parseTemplateRef("/slug")
	r.ErrorIs(err, ErrTemplateRefInvalid)
	org, slug, err := parseTemplateRef(" acme/keycloak ")
	r.NoError(err)
	r.Equal("acme", org)
	r.Equal("keycloak", slug)

	r.Equal("x", derefOr(nil, "x"))
}

func TestAssertTemplateSource(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	svc := NewService(dbSvc, notifier.NewLocalEventNotifier(), nil, nil)

	internalCheck := models.NewCheck("org", "int", "http")
	internalCheck.Internal = true
	r.ErrorIs(svc.assertTemplateSource(ctx, internalCheck, nil), ErrTemplateNotAllowed)

	sealed := models.NewCheck("org", "sealed", "http")
	blob := "sealed-blob"
	sealed.ConfigSealed = &blob
	r.ErrorIs(svc.assertTemplateSource(ctx, sealed, nil), ErrTemplateNotAllowed)

	email := models.NewCheck("org", "email", "email")
	r.ErrorIs(svc.assertTemplateSource(ctx, email, nil), ErrTemplateNotAllowed)

	plain := models.NewCheck("org", "plain", "http")
	r.NoError(svc.assertTemplateSource(ctx, plain, nil))
	r.ErrorIs(svc.assertTemplateSource(ctx, plain, map[string]string{models.TemplateLabelKey: "private"}),
		ErrAlreadyTemplate)

	// The refusals of the service entry points.
	_, err = svc.SaveAsTemplate(ctx, "missing-org", "x", nil)
	r.ErrorIs(err, ErrOrganizationNotFound)

	_, err = svc.CreateCheckFromTemplate(ctx, "missing-org", &CreateFromTemplateRequest{Template: "acme/x"})
	r.ErrorIs(err, ErrOrganizationNotFound)

	orgRow := models.NewOrganization("acme", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, orgRow))

	// No caller: no template is readable.
	_, err = svc.CreateCheckFromTemplate(ctx, "acme", &CreateFromTemplateRequest{Template: "acme/x"})
	r.ErrorIs(err, ErrTemplateNotFound)

	source := models.NewCheck(orgRow.UID, "acme-http", "http")
	source.Config = models.JSONMap{"url": "https://acme.com"}
	r.NoError(dbSvc.CreateCheck(ctx, source))

	bad := "Not A Slug"
	_, err = svc.SaveAsTemplate(ctx, "acme", source.UID, &SaveAsTemplateRequest{Slug: &bad})
	r.Error(err)

	r.Error(svc.rewriteTemplateRefs(ctx, "missing-org-uid", "a", "b"))
}

var errUnrelatedForTest = errors.New("unrelated")
