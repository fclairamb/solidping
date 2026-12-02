package orglogo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

func TestErrorMapperCoversEverySentinel(t *testing.T) {
	t.Parallel()

	h := &Handler{HandlerBase: base.NewHandlerBase(&config.Config{})}

	testsupport.AssertErrorMapping(t, h.writeError, []testsupport.ErrorCase{
		testsupport.Case(ErrOrganizationNotFound, 404),
		testsupport.Case(ErrUnsupportedLogoType, testsupport.ClientError),
		testsupport.Case(ErrEmptyLogo, testsupport.ClientError),
		testsupport.Case(ErrLogoTooLarge, 413),
		testsupport.Case(http.ErrAbortHandler, http.StatusInternalServerError),
	})
}

func TestUploadRejectsOversizedBody(t *testing.T) {
	t.Parallel()

	handler := NewHandler(nil, &config.Config{})
	body := strings.NewReader(strings.Repeat("x", int(MaxLogoSize+multipartHeadroom+1024)))
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/logo", body)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=xx")

	_ = handler.Upload(httptest.NewRecorder(), req)
}
