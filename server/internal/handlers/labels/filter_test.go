package labels

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func TestParseSelectionFilter(t *testing.T) {
	t.Parallel()

	t.Run("no parameter means no filter", func(t *testing.T) {
		t.Parallel()

		filter, err := parseSelectionFilter(url.Values{"key": {"env"}, "q": {"pr"}})
		require.NoError(t, err)
		require.Nil(t, filter)
	})

	t.Run("checks-list parameters are parsed", func(t *testing.T) {
		t.Parallel()

		filter, err := parseSelectionFilter(url.Values{
			"labels":        {"env:prod,team:web"},
			"status":        {"down"},
			"type":          {"http,tcp"},
			"checkGroupUid": {"none"},
			"internal":      {"all"},
			"checkQuery":    {"api"},
		})
		require.NoError(t, err)
		require.Equal(t, map[string]string{"env": "prod", "team": "web"}, filter.Labels)
		require.Equal(t, []models.CheckStatus{models.CheckStatusDown}, filter.Statuses)
		require.Equal(t, []string{"http", "tcp"}, filter.Types)
		require.Equal(t, "none", *filter.CheckGroupUID)
		require.Equal(t, "all", *filter.Internal)
		require.Equal(t, "api", filter.Query)
	})

	t.Run("invalid status is an error", func(t *testing.T) {
		t.Parallel()

		_, err := parseSelectionFilter(url.Values{"status": {"bogus"}})
		require.Error(t, err)
	})
}

func TestWithoutLabel(t *testing.T) {
	t.Parallel()

	require.Nil(t, withoutLabel(nil, "env"))

	in := &models.ListChecksFilter{Labels: map[string]string{"env": "prod", "team": "web"}}
	out := withoutLabel(in, "env")
	require.Equal(t, map[string]string{"team": "web"}, out.Labels)
	require.Len(t, in.Labels, 2, "input untouched")
}
