package sealing_test

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/sealing"
)

// agentCountingStore counts the active-agent lookups per region.
type agentCountingStore struct {
	sealing.Store

	mu    sync.Mutex
	calls map[string]int
}

func (c *agentCountingStore) ListActiveAgentsByRegion(
	ctx context.Context, orgUID, region string,
) ([]*models.Agent, error) {
	c.mu.Lock()
	c.calls[region]++
	c.mu.Unlock()

	return c.Store.ListActiveAgentsByRegion(ctx, orgUID, region)
}

func TestRecipientsForRegionsLooksUpADuplicatedRegionOnce(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	store, org := newStore(t)

	counting := &agentCountingStore{Store: store, calls: map[string]int{}}

	_, err := sealing.RecipientsForRegions(t.Context(), counting, org.UID,
		[]string{"@dc1", "@dc2", "@dc1", "@dc1", "@dc2"})
	r.NoError(err)
	r.Equal(map[string]int{"@dc1": 1, "@dc2": 1}, counting.calls)
}
