package slos_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/handlers/slos"
)

// TestCreateSLOGeneratedSlugIsSuffixed: two SLOs with the same name and no
// slug both get created (the second one with -2), the same as every other
// resource whose slug the server derives. A slug the caller typed still
// conflicts instead of being renamed.
func TestCreateSLOGeneratedSlugIsSuffixed(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newBurndownEnv(t)
	ctx := t.Context()

	create := func(name, slug string) (slos.Response, error) {
		return env.svc.CreateSLO(ctx, env.org.Slug, &slos.CreateRequest{
			Name: name, Slug: slug, CheckUID: &env.checkUID,
		})
	}

	first, err := create("API availability", "")
	r.NoError(err)
	r.Equal("api-availability", first.Slug)

	second, err := create("API availability", "")
	r.NoError(err)
	r.Equal("api-availability-2", second.Slug)

	short, err := create("A", "")
	r.NoError(err)
	r.Equal("a-slo", short.Slug)

	_, err = create("Other", "api-availability")
	r.ErrorIs(err, slos.ErrSlugTaken)
}
