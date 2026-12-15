package caps

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

var errBoom = errors.New("boom")

const bit = uint32(1) << capNetRaw

func fake(sets capSets, getErr, setErr error) (ops, *[]capSets) {
	var applied []capSets

	return ops{
		capget: func() (capSets, error) { return sets, getErr },
		capset: func(s capSets) error {
			applied = append(applied, s)

			return setErr
		},
	}, &applied
}

func TestRaiseWhenPermittedNotEffective(t *testing.T) {
	t.Parallel()

	o, applied := fake(capSets{permitted: [2]uint32{bit | 1, 7}, inheritable: [2]uint32{2, 0}}, nil, nil)

	changed, err := raise(o)
	require.NoError(t, err)
	require.True(t, changed)
	require.Len(t, *applied, 1)
	require.Equal(t, [2]uint32{bit, 0}, (*applied)[0].effective)
	require.Equal(t, [2]uint32{bit | 1, 7}, (*applied)[0].permitted)
	require.Equal(t, [2]uint32{2, 0}, (*applied)[0].inheritable)
}

func TestRaiseAlreadyEffective(t *testing.T) {
	t.Parallel()

	o, applied := fake(capSets{effective: [2]uint32{bit, 0}, permitted: [2]uint32{bit, 0}}, nil, nil)

	changed, err := raise(o)
	require.NoError(t, err)
	require.False(t, changed)
	require.Empty(t, *applied)
}

func TestRaiseNotPermitted(t *testing.T) {
	t.Parallel()

	o, applied := fake(capSets{}, nil, nil)

	changed, err := raise(o)
	require.ErrorIs(t, err, ErrNotPermitted)
	require.False(t, changed)
	require.Empty(t, *applied)
}

func TestRaiseSyscallErrors(t *testing.T) {
	t.Parallel()

	boom := errBoom

	o, _ := fake(capSets{}, boom, nil)
	_, err := raise(o)
	require.ErrorIs(t, err, boom)

	o, _ = fake(capSets{permitted: [2]uint32{bit, 0}}, nil, boom)
	changed, err := raise(o)
	require.ErrorIs(t, err, boom)
	require.False(t, changed)
}

func TestRaiseNetRawNeverPanics(t *testing.T) {
	t.Parallel()

	RaiseNetRaw()
}

func TestRaiseAndLog(t *testing.T) {
	t.Parallel()

	o, applied := fake(capSets{permitted: [2]uint32{bit, 0}}, nil, nil)
	raiseAndLog(o)
	require.Len(t, *applied, 1)

	o, applied = fake(capSets{}, nil, nil)
	raiseAndLog(o)
	require.Empty(t, *applied)
}
