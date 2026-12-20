package knowledge_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/knowledge"
)

func TestTriggerMatchesEachKey(t *testing.T) {
	t.Parallel()

	input := &knowledge.MatchInput{
		CheckType: "http", Labels: []string{"env:prod", "team:web"},
		FailureReason: "Disk FULL on /var", Event: knowledge.EventIncident,
	}

	cases := []struct {
		name    string
		trigger *models.KnowledgeTrigger
		want    bool
	}{
		{"nil", nil, true},
		{"empty", &models.KnowledgeTrigger{}, true},
		{"type in", &models.KnowledgeTrigger{CheckTypes: []string{"tcp", "http"}}, true},
		{"type out", &models.KnowledgeTrigger{CheckTypes: []string{"tcp"}}, false},
		{"reason case-insensitive", &models.KnowledgeTrigger{FailureReasonContains: []string{"disk full"}}, true},
		{"reason out", &models.KnowledgeTrigger{FailureReasonContains: []string{"timeout"}}, false},
		{"labels all", &models.KnowledgeTrigger{Labels: []string{"env:prod", "team:web"}}, true},
		{"labels one missing", &models.KnowledgeTrigger{Labels: []string{"env:prod", "team:db"}}, false},
		{"on incident", &models.KnowledgeTrigger{On: models.TriggerOnIncident}, true},
		{"on degraded", &models.KnowledgeTrigger{On: models.TriggerOnDegraded}, false},
		{"on any", &models.KnowledgeTrigger{On: models.TriggerOnAny}, true},
		{"combined", &models.KnowledgeTrigger{
			CheckTypes: []string{"http"}, Labels: []string{"env:prod"}, FailureReasonContains: []string{"disk"},
		}, true},
		{"combined one wrong", &models.KnowledgeTrigger{
			CheckTypes: []string{"http"}, Labels: []string{"env:dev"}, FailureReasonContains: []string{"disk"},
		}, false},
	}

	for _, tc := range cases {
		require.Equal(t, tc.want, knowledge.TriggerMatches(tc.trigger, input), tc.name)
	}

	degraded := &knowledge.MatchInput{CheckType: "http", Event: knowledge.EventDegraded}
	require.True(t, knowledge.TriggerMatches(&models.KnowledgeTrigger{On: models.TriggerOnDegraded}, degraded))
	require.False(t, knowledge.TriggerMatches(&models.KnowledgeTrigger{}, degraded), "on defaults to incident")

	// Outside an incident: on is not evaluated, a reason never matches.
	none := &knowledge.MatchInput{CheckType: "http"}
	require.True(t, knowledge.TriggerMatches(&models.KnowledgeTrigger{On: models.TriggerOnDegraded}, none))
	require.False(t, knowledge.TriggerMatches(&models.KnowledgeTrigger{FailureReasonContains: []string{"x"}}, none))
}

func TestNormalizeTrigger(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	out, err := knowledge.NormalizeTrigger(models.KnowledgeKindRunbook, nil)
	r.NoError(err)
	r.Nil(out)

	out, err = knowledge.NormalizeTrigger(models.KnowledgeKindNote, &models.KnowledgeTrigger{CheckTypes: []string{" "}})
	r.NoError(err)
	r.Nil(out, "an empty trigger is none, whatever the kind")

	out, err = knowledge.NormalizeTrigger(models.KnowledgeKindRunbook, &models.KnowledgeTrigger{
		CheckTypes: []string{" http ", "http"}, Labels: []string{"env:prod"}, On: " ANY ",
	})
	r.NoError(err)
	r.Equal([]string{"http"}, out.CheckTypes)
	r.Equal(models.TriggerOnAny, out.On)

	for _, bad := range []*models.KnowledgeTrigger{
		{On: "sometimes"},
		{Labels: []string{"nokey"}},
		{FailureReasonContains: []string{strings.Repeat("x", knowledge.MaxTriggerValueLength+1)}},
		{CheckTypes: manyValues(knowledge.MaxTriggerValues + 1)},
	} {
		_, err = knowledge.NormalizeTrigger(models.KnowledgeKindRunbook, bad)
		r.ErrorIs(err, knowledge.ErrValidation)
	}

	_, err = knowledge.NormalizeTrigger(models.KnowledgeKindNote, &models.KnowledgeTrigger{On: "any"})
	r.ErrorIs(err, knowledge.ErrValidation, "only a runbook has a trigger")
}

func manyValues(count int) []string {
	out := make([]string, count)
	for i := range out {
		out[i] = "t" + strings.Repeat("x", i)
	}

	return out
}

func TestRunbookValidation(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.ErrorIs(knowledge.ValidateTitle(models.KnowledgeKindRunbook, nil), knowledge.ErrValidation)
	r.NoError(knowledge.ValidateBody(models.KnowledgeKindRunbook, strings.Repeat("x", knowledge.MaxRunbookBodyBytes)))
	r.ErrorIs(knowledge.ValidateBody(models.KnowledgeKindRunbook,
		strings.Repeat("x", knowledge.MaxRunbookBodyBytes+1)), knowledge.ErrValidation)
}
