package email

import (
	"errors"
	"net/textproto"
	"testing"

	"github.com/stretchr/testify/require"
)

var errBoom = errors.New("boom")

func TestIsRateLimitSendError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"452", &textproto.Error{Code: 452, Msg: "Too many recipients"}, true},
		{"421", &textproto.Error{Code: 421, Msg: "Service not available"}, true},
		{"4.4.5", &textproto.Error{Code: 450, Msg: "4.4.5 Rate limit exceeded"}, true},
		{"4.7.1", &textproto.Error{Code: 450, Msg: "4.7.1 Try again later"}, true},
		{"other 4xx", &textproto.Error{Code: 451, Msg: "4.3.0 Temporary mailbox problem"}, false},
		{"5xx", &textproto.Error{Code: 550, Msg: "5.7.1 Denied"}, false},
		{"not smtp", errBoom, false},
		{"nil", nil, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, IsRateLimitSendError(tt.err))
		})
	}
}

func TestIsPermanentSendError(t *testing.T) {
	t.Parallel()

	require.True(t, IsPermanentSendError(&textproto.Error{Code: 550, Msg: "5.1.1 No such user"}))
	require.False(t, IsPermanentSendError(&textproto.Error{Code: 535, Msg: "5.7.8 Auth failed"}))
	require.False(t, IsPermanentSendError(&textproto.Error{Code: 452, Msg: "4.4.5 Rate limit"}))
	require.False(t, IsPermanentSendError(errBoom))
}
