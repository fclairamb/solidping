package backend

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestSetPoolKeepsTheRegisteredPool: the pool the worker registers with is
// what the agent's claims report, so the server can size its region.
func TestSetPoolKeepsTheRegisteredPool(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	b := &WSBackend{}

	b.setPool(&models.Worker{})
	r.Nil(b.pool, "a worker without a pool reports none")

	b.setPool(&models.Worker{PoolSize: new(25), FastLaneReserved: new(5), MaxPoolHint: new(200)})
	r.Equal(&agents.PoolReport{Size: 25, FastLaneReserved: 5, MaxPoolHint: new(200)}, b.pool)
}
