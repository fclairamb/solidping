package embeddedpg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"testing"

	"github.com/stretchr/testify/require"
	_ "github.com/uptrace/bun/driver/pgdriver"
)

var errStart = errors.New("start failed")

func TestIsPortInUse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"address in use", fmt.Errorf("%w: FATAL: Address already in use", errStart), true},
		{"could not bind", fmt.Errorf("%w: LOG: could not bind IPv4 address", errStart), true},
		{"other failure", fmt.Errorf("%w: permission denied", errStart), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.want, isPortInUse(tt.err))
		})
	}
}

func TestReassignPortReturnsAFreePort(t *testing.T) {
	t.Parallel()

	const old = uint32(1)

	port := reassignPort(old)
	require.NotEqual(t, old, port)
	require.NotZero(t, port)

	var listenConfig net.ListenConfig

	listener, err := listenConfig.Listen(context.Background(), "tcp", fmt.Sprintf("127.0.0.1:%d", port))
	require.NoError(t, err, "the returned port is free")
	require.NoError(t, listener.Close())
}

func TestStartRetriesOnAnotherPortWhenItsPortIsTaken(t *testing.T) {
	t.Parallel()

	var listenConfig net.ListenConfig

	blocker, err := listenConfig.Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	t.Cleanup(func() { _ = blocker.Close() })

	taken := blocker.Addr().(*net.TCPAddr).Port //nolint:forcetypeassert // a TCP listener has a TCP address

	inst, err := Start(&Options{Suite: "porttest", Port: uint32(taken)})
	require.NoError(t, err)

	t.Cleanup(func() { _ = inst.Stop() })

	require.NotEqual(t, uint32(taken), inst.Port(), "Start moved off the taken port")
	require.Contains(t, inst.DSN(), fmt.Sprintf(":%d/", inst.Port()), "the DSN reports the port actually used")

	db, err := sql.Open("pg", inst.DSN())
	require.NoError(t, err)

	t.Cleanup(func() { _ = db.Close() })

	var one int

	require.NoError(t, db.QueryRowContext(context.Background(), "SELECT 1").Scan(&one))
	require.Equal(t, 1, one)
}

func TestStartReturnsAFailureThatIsNotAPortClash(t *testing.T) {
	t.Parallel()

	inst, err := Start(&Options{
		Suite:           "badparam",
		StartParameters: map[string]string{"no_such_setting": "1"},
	})
	if inst != nil {
		_ = inst.Stop()
	}

	require.Error(t, err)
	require.Nil(t, inst)
	require.False(t, isPortInUse(err), "a configuration failure is not retried: %v", err)
}
