package oauthstate_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/oauthstate"
)

func TestBindingMatches(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	value, hash, err := oauthstate.NewBinding()
	r.NoError(err)
	r.NotEmpty(value)
	r.NotEqual(value, hash, "only the hash is stored")

	other, _, err := oauthstate.NewBinding()
	r.NoError(err)
	r.NotEqual(value, other)

	r.True(oauthstate.BindingMatches(hash, value))
	r.False(oauthstate.BindingMatches(hash, other))
	r.False(oauthstate.BindingMatches(hash, ""))
	r.False(oauthstate.BindingMatches("", value))
	r.False(oauthstate.BindingMatches("", ""))
}

func TestBindingCookiePath(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.Equal("/api/v1/integrations/slack/oauth",
		oauthstate.BindingCookiePath("https://acme.example/api/v1/integrations/slack/oauth"))
	r.Equal("/", oauthstate.BindingCookiePath("https://acme.example"))
	r.Equal("/", oauthstate.BindingCookiePath("://bad"))
}
