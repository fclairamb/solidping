package checks_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// A crawl run starts on a worker's claim, and workers claim only when
// signaled (spec 2026-12-19-01): creating a crawl check, and an edit that
// makes its job due, raise worker_task.available. Other edits and other check
// types do not.
func TestCrawlCheckWritesSignalTheWorkers(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("crawl-signal-org", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	events := notifier.NewLocalEventNotifier()
	t.Cleanup(func() { _ = events.Close() })

	signals := events.Listen(workertasks.EventAvailable)

	next := func() (workertasks.Signal, bool) {
		select {
		case payload := <-signals:
			return workertasks.ParseSignal(payload), true
		case <-time.After(100 * time.Millisecond):
			return workertasks.Signal{}, false
		}
	}

	svc := checks.NewService(dbSvc, events, disabledCreds(t), nil)
	svc.SetDeploymentMode(config.DeploymentModeSelfHosted)
	svc.SetTaskCanceler(&recordingCanceler{})

	_, err = svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
		Type: "http", Config: map[string]any{"url": "https://www.acme.com/"},
	})
	r.NoError(err)

	_, ok := next()
	r.False(ok, "an HTTP check runs no worker task")

	created, err := svc.CreateCheck(ctx, org.Slug, crawlReq("24:00:00", []string{"eu-west"}, nil))
	r.NoError(err)

	sig, ok := next()
	r.True(ok, "a new crawl check")
	r.Equal(workertasks.Signal{Org: org.UID, Kind: "crawl"}, sig)

	name := "renamed"
	_, err = svc.UpdateCheck(ctx, org.Slug, created.UID, &checks.UpdateCheckRequest{Name: &name})
	r.NoError(err)

	_, ok = next()
	r.False(ok, "a rename")

	// A config edit cancels the run in progress and makes the job due now.
	cfg := map[string]any{"url": "https://www.acme.com/blog/"}
	_, err = svc.UpdateCheck(ctx, org.Slug, created.UID, &checks.UpdateCheckRequest{Config: &cfg})
	r.NoError(err)

	sig, ok = next()
	r.True(ok)
	r.Equal(workertasks.Signal{Org: org.UID, Region: "eu-west", Kind: "crawl"}, sig)

	// A new period makes it due later: only the Watchers wake.
	period := "48:00:00"
	_, err = svc.UpdateCheck(ctx, org.Slug, created.UID, &checks.UpdateCheckRequest{Period: &period})
	r.NoError(err)

	sig, ok = next()
	r.True(ok)
	r.True(sig.Later)
}
