package listingtask

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

// visibilityNotifier records, at each announcement, whether the listing task
// is visible outside the transaction that creates it.
type visibilityNotifier struct {
	notifier.EventNotifier

	h       *harness
	visible []bool
}

func (n *visibilityNotifier) Notify(parent context.Context, _, _ string) error {
	// The in-memory database has one connection: during the transaction, this
	// read waits for it and times out.
	// Detached: the announcing context may be the transaction's.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 200*time.Millisecond)
	defer cancel()

	count, err := n.h.db.DB().NewSelect().Model((*models.WorkerTask)(nil)).Count(ctx)
	n.visible = append(n.visible, err == nil && count > 0)

	return nil
}

// A claim woken before the commit finds nothing and drops the signal, so the
// listing waited a minute for the watcher's scan: the task must be announced
// once it can be read.
//
//nolint:paralleltest // one listing server per process
func TestListingAnnouncedAfterCommit(t *testing.T) {
	r := require.New(t)
	h := newHarness(t, newSQLite(t), "announce", nil, nil)
	check := h.sleepCheck("source", 2)

	events := &visibilityNotifier{h: h}
	h.tasks.SetNotifier(events)

	started, _, err := h.srv.start(t.Context(), h.org.UID, check.UID, string(checkerdef.CheckTypeSleep), "", "",
		time.Hour, false)
	r.NoError(err)
	r.True(started)
	r.NotEmpty(events.visible)
	r.True(events.visible[len(events.visible)-1], "last announcement must follow the commit: %v", events.visible)
}
