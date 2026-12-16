package usernotifications

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

// serveTestRoute runs Handler.TestRoute for the given user and route.
func serveTestRoute(h *Handler, user *models.User, orgSlug, routeUID string) *httptest.ResponseRecorder {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("org", orgSlug)
	rctx.URLParams.Add("routeUid", routeUID)

	ctx := context.WithValue(context.Background(), chi.RouteCtxKey, rctx)

	if user != nil {
		ctx = context.WithValue(ctx, base.ContextKeyUser, user)
	}

	rec := httptest.NewRecorder()
	_ = h.TestRoute(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, "/test", nil))

	return rec
}

func TestTestRoute_Unauthenticated(t *testing.T) {
	t.Parallel()

	h := &Handler{HandlerBase: base.NewHandlerBase(&config.Config{})}

	rec := serveTestRoute(h, nil, "org", "route")
	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

// The test button on a phone whose destination Twilio refuses answers 422 with
// the actionable message, not a 500 and not the provider's raw error.
func TestTestRoute_SMSDestinationRefused(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()

	svc, org, user, contact, dbSvc := setupVerifyEnv(t, true)
	withFakeVerifyTwilio(svc, dbSvc, fakeTwilioRefusing(t, http.StatusBadRequest,
		`{"code":21408,"message":"Permission to send an SMS has not been enabled for the region"}`))

	r.NoError(dbSvc.MarkUserContactVerified(ctx, contact.UID, time.Now()))

	route := models.NewUserNotificationRoute(user.UID, org.UID, contact.UID, 0)
	_, err := dbSvc.DB().NewInsert().Model(route).Exec(ctx)
	r.NoError(err)

	h := &Handler{HandlerBase: base.NewHandlerBase(&config.Config{}), svc: svc}

	rec := serveTestRoute(h, user, org.Slug, route.UID)
	r.Equal(http.StatusUnprocessableEntity, rec.Code)
	r.Contains(rec.Body.String(), ErrSMSDestinationRefused.Error())
	r.NotContains(rec.Body.String(), "21408")
}
