package checks_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// sealingRecipientsRequest calls GET /sealing-recipients?region=<regions>.
func sealingRecipientsRequest(
	t *testing.T, handler http.Handler, org, regionParam string,
) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		"/api/v1/orgs/"+org+"/sealing-recipients?region="+regionParam, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	return rec
}

func TestSealingRecipientsRegionCap(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, _, org, _ := setupBrowserSealing(t, sqliteSealingEnv)

	router := httpx.New()
	router.GET("/api/v1/orgs/:org/sealing-recipients", checks.NewHandler(svc, &config.Config{}).SealingRecipients)

	repeat := func(n int) string {
		return strings.TrimSuffix(strings.Repeat(sealTestRegion+",", n), ",")
	}

	// Cap + 1 entries are refused, whatever they are.
	rec := sealingRecipientsRequest(t, router, org.Slug, repeat(checks.MaxSealingRecipientRegions+1))
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), "VALIDATION_ERROR")
	r.Contains(rec.Body.String(), "region lists more than")

	// One owned region listed the cap number of times answers like once.
	single := sealingRecipientsRequest(t, router, org.Slug, sealTestRegion)
	r.Equal(http.StatusOK, single.Code, single.Body.String())

	capped := sealingRecipientsRequest(t, router, org.Slug, repeat(checks.MaxSealingRecipientRegions))
	r.Equal(http.StatusOK, capped.Code, capped.Body.String())

	var singleBody, cappedBody checks.SealingRecipientsResponse
	r.NoError(json.Unmarshal(single.Body.Bytes(), &singleBody))
	r.NoError(json.Unmarshal(capped.Body.Bytes(), &cappedBody))
	r.Len(singleBody.Data, 1)
	r.Equal(singleBody, cappedBody)
}

// customRegionsCountingDB counts the reads of the org custom regions.
type customRegionsCountingDB struct {
	db.Service

	reads atomic.Int64
}

func (c *customRegionsCountingDB) GetOrgParameter(
	ctx context.Context, orgUID, key string,
) (*models.Parameter, error) {
	if key == regions.ParamCustomRegions {
		c.reads.Add(1)
	}

	return c.Service.GetOrgParameter(ctx, orgUID, key)
}

func TestSealingRecipientsReadsCustomRegionsOnce(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	_, dbSvc, creds, org := setupEncryptedChecksServiceCreds(t)
	defineSealRegions(t, dbSvc, org.UID)
	enrollSealAgent(t, dbSvc, org.UID, "dc1-agent")

	readsFor := func(n int) int64 {
		counting := &customRegionsCountingDB{Service: dbSvc}
		svc := checks.NewService(counting, nil, creds, nil)

		list := make([]string, n)
		for i := range list {
			list[i] = sealTestRegion
		}

		resp, err := svc.SealingRecipients(ctx, org.Slug, list)
		r.NoError(err)
		r.Len(resp.Data, 1)

		return counting.reads.Load()
	}

	one := readsFor(1)
	many := readsFor(checks.MaxSealingRecipientRegions)
	r.Equal(one, many, "the custom regions are read a fixed number of times, not once per entry")
	r.LessOrEqual(many, int64(2), "once for ownership, once for the region keys")
}
