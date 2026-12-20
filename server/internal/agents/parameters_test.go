package agents_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
)

func TestParseMaxIdleValue(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		raw     string
		want    time.Duration
		wantErr bool
	}{
		{raw: `180`, want: 3 * time.Minute},
		{raw: `0`, want: 0},
		{raw: `-5`, wantErr: true},
		{raw: `"180"`, wantErr: true},
		{raw: `1.5`, wantErr: true},
		{raw: `null`, want: 0},
	} {
		got, err := agents.ParseMaxIdleValue(json.RawMessage(tc.raw))
		if tc.wantErr {
			require.ErrorIs(t, err, agents.ErrInvalidParameterValue, tc.raw)

			continue
		}

		require.NoError(t, err, tc.raw)
		require.Equal(t, tc.want, got, tc.raw)
	}
}

func TestClampMaxIdle(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	lo, hi := agents.MinMaxIdle, agents.MaxMaxIdle

	r.Equal(time.Duration(0), agents.ClampMaxIdle(0, lo, hi))
	r.Equal(lo, agents.ClampMaxIdle(time.Second, lo, hi))
	r.Equal(3*time.Minute, agents.ClampMaxIdle(3*time.Minute, lo, hi))
	r.Equal(hi, agents.ClampMaxIdle(24*time.Hour, lo, hi))
}

func TestMaxIdleSecondsRoundTrip(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.Nil(agents.MaxIdleSecondsOf(0))
	r.Equal(time.Duration(0), agents.MaxIdleOf(nil))

	seconds := agents.MaxIdleSecondsOf(90 * time.Second)
	r.NotNil(seconds)
	r.Equal(90, *seconds)
	r.Equal(90*time.Second, agents.MaxIdleOf(seconds))
}
