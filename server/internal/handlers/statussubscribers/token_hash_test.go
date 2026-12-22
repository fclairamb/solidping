package statussubscribers_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/statussubscribers"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

func isHex64(s string) bool {
	return len(s) == 64 && strings.Trim(s, "0123456789abcdef") == ""
}

// TestSubscriberTokensHashedAtRest pins issue 1641: the stored confirm and
// unsubscribe token columns hold SHA-256 digests, never the plaintext links the
// subscriber received, and both plaintext tokens keep working.
func TestSubscriberTokensHashedAtRest(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSubSetup(t)
	ctx := t.Context()

	res := s.subscribe(t, "hashed@example.com")
	r.NotEmpty(res.Subscriber.ConfirmToken)
	r.NotEmpty(res.Subscriber.UnsubscribeToken)

	var row struct {
		ConfirmToken     string `bun:"confirm_token"`
		UnsubscribeToken string `bun:"unsubscribe_token"`
	}
	r.NoError(s.dbSvc.DB().NewSelect().TableExpr("status_page_subscriber").
		Column("confirm_token", "unsubscribe_token").
		Where("uid = ?", res.Subscriber.UID).Scan(ctx, &row))

	r.Equal(models.HashSubscriberToken(res.Subscriber.ConfirmToken), row.ConfirmToken)
	r.Equal(models.HashSubscriberToken(res.Subscriber.UnsubscribeToken), row.UnsubscribeToken)
	r.NotEqual(res.Subscriber.ConfirmToken, row.ConfirmToken)
	r.NotEqual(res.Subscriber.UnsubscribeToken, row.UnsubscribeToken)
	r.True(isHex64(row.ConfirmToken))
	r.True(isHex64(row.UnsubscribeToken))

	_, err := s.svc.Confirm(ctx, res.Subscriber.ConfirmToken)
	r.NoError(err)

	// A legacy plaintext row still resolves through the hashed+plaintext
	// lookup while the migration catches up.
	legacy := s.subscribe(t, "legacy@example.com")
	const legacyToken = "legacy-plaintext-confirm-token"
	_, err = s.dbSvc.DB().NewUpdate().Model((*models.StatusPageSubscriber)(nil)).
		Set("confirm_token = ?", legacyToken).
		Where("uid = ?", legacy.Subscriber.UID).Exec(ctx)
	r.NoError(err)
	_, err = s.svc.Confirm(ctx, legacyToken)
	r.NoError(err)

	// The signed unsubscribe token resolves and unsubscribes.
	_, err = s.svc.Unsubscribe(ctx, res.Subscriber.UnsubscribeToken)
	r.NoError(err)
	found, err := s.dbSvc.GetSubscriber(ctx, s.page.UID, res.Subscriber.UID)
	r.Error(err, "the subscriber is soft-deleted")
	r.Nil(found)
}

// TestNotifierUnsubscribeLinkWorks: every status-subscriber email carries a
// signed unsubscribe link that resolves through the service and unsubscribes
// the recipient (the stored row holds only the token hash).
func TestNotifierUnsubscribeLinkWorks(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSubSetup(t)
	ctx := t.Context()

	confirmedSubscriber(t, s, "reader@example.com")

	sender := &fakeSender{}
	notifier := statussubscribers.NewNotifier(
		s.dbSvc, sender, testFormatter(t), "https://status.example.com", nil, nil, nil, testTokenSecret)

	notifier.NotifyStatusUpdate(ctx, statussubscribers.UpdateEventFor(
		s.page.UID, nil, string(models.StatusUpdateKindInfo), "Heads up", "Body", nil, "Acme Status", 0))

	msgs := sender.sent()
	r.Len(msgs, 1)

	const marker = "/api/v1/public/status-subscribers/unsubscribe?token="
	token := ""

	for _, body := range []string{msgs[0].HTML, msgs[0].Text} {
		idx := strings.Index(body, marker)
		if idx < 0 {
			continue
		}

		rest := body[idx+len(marker):]
		if end := strings.IndexAny(rest, "\"'<>& \n\r"); end >= 0 {
			rest = rest[:end]
		}

		if rest != "" {
			token = rest
			break
		}
	}

	r.NotEmpty(token, "the mail must carry an unsubscribe link")

	sub, err := s.svc.ResolveUnsubscribeToken(ctx, token)
	r.NoError(err, "the signed unsubscribe token verifies")
	r.Equal("reader@example.com", sub.EmailAddress())

	_, err = s.svc.Unsubscribe(ctx, token)
	r.NoError(err)
	_, err = s.dbSvc.GetSubscriber(ctx, s.page.UID, sub.UID)
	r.Error(err, "the recipient is unsubscribed")
}

// TestNotifierWrongSecretUnsubscribeLinkRejected: a notifier built with a
// different secret mints a link that does not resolve.
func TestNotifierWrongSecretUnsubscribeLinkRejected(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSubSetup(t)
	ctx := t.Context()

	confirmedSubscriber(t, s, "mismatch@example.com")

	sender := &fakeSender{}
	notifier := statussubscribers.NewNotifier(
		s.dbSvc, sender, testFormatter(t), "https://status.example.com", nil, nil, nil,
		signingkeys.Static([]byte("other-secret")))

	notifier.NotifyStatusUpdate(ctx, statussubscribers.UpdateEventFor(
		s.page.UID, nil, string(models.StatusUpdateKindInfo), "Heads up", "Body", nil, "Acme Status", 0))

	r.Len(sender.sent(), 1)

	const marker = "/api/v1/public/status-subscribers/unsubscribe?token="
	html := sender.sent()[0].HTML
	idx := strings.Index(html, marker)
	r.NotEqual(-1, idx)
	rest := html[idx+len(marker):]
	if end := strings.IndexAny(rest, "\"'<>& \n\r"); end >= 0 {
		rest = rest[:end]
	}
	r.NotEmpty(rest)

	_, err := s.svc.ResolveUnsubscribeToken(ctx, rest)
	r.ErrorIs(err, statussubscribers.ErrInvalidToken)
}
