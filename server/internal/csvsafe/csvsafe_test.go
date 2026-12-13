package csvsafe_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/fclairamb/solidping/server/internal/csvsafe"
)

func TestNeutralize(t *testing.T) {
	t.Parallel()

	assert.Empty(t, csvsafe.Neutralize(""))
	assert.Equal(t, "plain", csvsafe.Neutralize("plain"))

	for _, cell := range []string{"=1+1", "+1", "-1", "@SUM(A1)", "\tx", "\rx"} {
		assert.Equal(t, "'"+cell, csvsafe.Neutralize(cell))
	}
}
