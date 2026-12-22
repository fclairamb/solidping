package emailcheck

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestInvertedEmailReceiptFlipsToDown: an email receipt is the condition being
// met — for an inverted check that is the wrong state, so the row lands `down`
// with the expected-failure wording (issue #1732).
func TestInvertedEmailReceiptFlipsToDown(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	f := newAuthFixture(t, models.JSONMap{}, &stubResolver{})
	r.NoError(f.svc.UpdateCheck(t.Context(), f.check.UID, &models.CheckUpdate{Inverted: ptrBool(true)}))

	res := f.deliver(t, testToken+"@inbox.example.com", "<invert-up@x>")

	r.Equal(int(models.ResultStatus(checkerdef.StatusDown)), *res.Status)
	r.Equal(true, res.Output["inverted"])
	r.Equal("up", res.Output["original_status"])
	r.Equal("Expected the check to fail, but it succeeded", res.Output["error"])
	r.Equal("Expected the check to fail, but it succeeded", res.Output["message"])
}

// TestInvertedEmailFailureBecomesUp: a deliberate `+down` beat means the
// condition was not met — healthy for an inverted check.
func TestInvertedEmailFailureBecomesUp(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	f := newAuthFixture(t, models.JSONMap{}, &stubResolver{})
	r.NoError(f.svc.UpdateCheck(t.Context(), f.check.UID, &models.CheckUpdate{Inverted: ptrBool(true)}))

	res := f.deliver(t, testToken+"+down@inbox.example.com", "<invert-down@x>")

	r.Equal(int(models.ResultStatus(checkerdef.StatusUp)), *res.Status)
	r.Equal("down", res.Output["original_status"])
	r.Equal("Email reported failure", res.Output["message"])
}

func ptrBool(v bool) *bool { return &v }
