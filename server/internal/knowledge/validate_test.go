package knowledge_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/knowledge"
)

func TestSecretFormatsRefused(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"pem":        "-----BEGIN OPENSSH PRIVATE KEY-----",
		"pem-rsa":    "-----BEGIN RSA PRIVATE KEY-----",
		"pat":        "token pat_" + strings.Repeat("a1B2", 8),
		"spe":        "spe_" + strings.Repeat("Zx9_", 8),
		"aws":        "key AKIAABCDEFGHIJKLMNOP here",
		"slack-bot":  "xoxb-1234-5678-abcdef",
		"slack-user": "xoxp-1234-abcdef",
		"slack-app":  "xoxa-2-abcdef",
		"github":     "ghp_" + strings.Repeat("A", 36),
		"github-pat": "github_pat_" + strings.Repeat("b", 40),
	}

	for name, line := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := knowledge.ValidateBody(models.KnowledgeKindContext, "first line\n"+line+"\nlast")

			var validation *knowledge.ValidationError

			require.ErrorAs(t, err, &validation)
			require.Equal(t, "body", validation.Field)
			require.Contains(t, validation.Message, "line 2")
			require.ErrorIs(t, err, knowledge.ErrValidation)
		})
	}
}

func TestHonestSentencesAccepted(t *testing.T) {
	t.Parallel()

	body := "password: see the vault\ntoken = in 1Password\nsecret: ask ops\npat_short and spe_ alone"

	require.NoError(t, knowledge.ValidateBody(models.KnowledgeKindContext, body))
	require.Equal(t, []int{1, 2, 3}, knowledge.WarningLines(body))
}

func TestBodyLimits(t *testing.T) {
	t.Parallel()

	require.NoError(t, knowledge.ValidateBody(models.KnowledgeKindContext, strings.Repeat("a", knowledge.MaxContextBodyBytes)))
	require.Error(t, knowledge.ValidateBody(models.KnowledgeKindContext, strings.Repeat("a", knowledge.MaxContextBodyBytes+1)))
	require.NoError(t, knowledge.ValidateBody(models.KnowledgeKindNote, strings.Repeat("a", knowledge.MaxNoteBodyBytes)))
	require.Error(t, knowledge.ValidateBody(models.KnowledgeKindNote, strings.Repeat("a", knowledge.MaxNoteBodyBytes+1)))
}

func TestValidateTitle(t *testing.T) {
	t.Parallel()

	title := "Disk fills on Sundays"
	empty := " "
	long := strings.Repeat("x", knowledge.MaxTitleLength+1)
	secret := "AKIAABCDEFGHIJKLMNOP"

	require.NoError(t, knowledge.ValidateTitle(models.KnowledgeKindContext, nil))
	require.NoError(t, knowledge.ValidateTitle(models.KnowledgeKindContext, &empty))
	require.Error(t, knowledge.ValidateTitle(models.KnowledgeKindContext, &title))
	require.NoError(t, knowledge.ValidateTitle(models.KnowledgeKindNote, &title))
	require.Error(t, knowledge.ValidateTitle(models.KnowledgeKindNote, nil))
	require.Error(t, knowledge.ValidateTitle(models.KnowledgeKindNote, &long))
	require.Error(t, knowledge.ValidateTitle(models.KnowledgeKindNote, &secret))
}

func TestNormalizeFields(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	out, err := knowledge.NormalizeFields(models.KnowledgeKindContext, map[string]any{
		"owner": " team-a ", "access": "", "logs": nil, "criticality": "high",
	})
	r.NoError(err)
	r.Equal(models.JSONMap{"owner": "team-a", "criticality": "high"}, out)

	out, err = knowledge.NormalizeFields(models.KnowledgeKindContext, map[string]any{"owner": ""})
	r.NoError(err)
	r.Nil(out)

	out, err = knowledge.NormalizeFields(models.KnowledgeKindNote, nil)
	r.NoError(err)
	r.Nil(out)

	for _, bad := range []map[string]any{
		{"color": "red"},
		{"owner": 3},
		{"criticality": "extreme"},
		{"owner": strings.Repeat("o", knowledge.MaxFieldLength+1)},
		{"access": "ssh with xoxb-123-abc"},
	} {
		_, err = knowledge.NormalizeFields(models.KnowledgeKindContext, bad)
		r.Error(err, "%v", bad)
	}

	_, err = knowledge.NormalizeFields(models.KnowledgeKindNote, map[string]any{"owner": "a"})
	r.True(errors.Is(err, knowledge.ErrValidation))
}

func TestOrgEditorContext(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	require.False(t, knowledge.IsOrgEditor(ctx))
	require.True(t, knowledge.IsOrgEditor(knowledge.WithOrgEditor(ctx, true)))
	require.False(t, knowledge.IsOrgEditor(knowledge.WithOrgEditor(ctx, false)))
}
