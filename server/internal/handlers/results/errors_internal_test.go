package results

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/fclairamb/solidping/server/internal/archive"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/regions"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

func TestErrorMapperCoversEverySentinel(t *testing.T) {
	t.Parallel()

	h := &Handler{HandlerBase: base.NewHandlerBase(&config.Config{})}

	testsupport.AssertErrorMapping(t, h.handleListError, []testsupport.ErrorCase{
		testsupport.Case(ErrOrganizationNotFound, 404),
		testsupport.Case(ErrInvalidCursor, 400),
		testsupport.Case(regions.ErrForeignPrivateRegion, 400),
		testsupport.Case(ErrWindowTooLong, 400),
		testsupport.Case(&TooManyResultsError{Count: 6, Limit: 5}, 400),
		testsupport.Case(fmt.Errorf("read archive: %w", &archive.TooManyFilesError{Files: 401, Limit: 400}), 400),
		testsupport.Case(http.ErrAbortHandler, http.StatusInternalServerError),
	})
}
