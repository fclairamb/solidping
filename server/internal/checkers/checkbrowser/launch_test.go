package checkbrowser

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func fakeChrome(t *testing.T, script string) string {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("the fake Chrome is a shell script")
	}

	path := filepath.Join(t.TempDir(), "chrome")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755))

	return path
}

func TestLaunchRecorderRecordsCommand(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	launch := &launchRecorder{}
	cmd := exec.CommandContext(t.Context(), "/some/chrome", "--flag", "--other=1")

	launch.record(cmd)

	r.Equal("/some/chrome", launch.path)
	r.Equal([]string{"--flag", "--other=1"}, launch.args)
}

func TestLaunchRecorderDiagnoseNothingRecorded(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.Empty((&launchRecorder{}).diagnose(t.Context()))
}

func TestLaunchRecorderDiagnoseReturnsOutput(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	fake := fakeChrome(t, "echo \"out $1\"\necho 'No usable sandbox!' >&2\nexit 1\n")
	launch := &launchRecorder{}

	launch.record(exec.CommandContext(t.Context(), fake, "first"))

	output := launch.diagnose(t.Context())
	r.Contains(output, "out first")
	r.Contains(output, "No usable sandbox!")
}

func TestRecoverStartOutput(t *testing.T) {
	t.Parallel()

	fake := fakeChrome(t, "echo 'No usable sandbox!' >&2\nexit 1\n")
	recorded := &launchRecorder{}
	recorded.record(exec.CommandContext(t.Context(), fake))

	otherErr := errors.New("chrome failed to start: some other crash") //nolint:err113 // test fixture
	emptyErr := errors.New(emptyStartFailure)                          //nolint:err113 // test fixture

	t.Run("other errors pass through untouched", func(t *testing.T) {
		t.Parallel()

		require.Equal(t, otherErr, recoverStartOutput(t.Context(), recorded, otherErr))
	})

	t.Run("empty failure gets Chrome's output", func(t *testing.T) {
		t.Parallel()

		got := recoverStartOutput(t.Context(), recorded, emptyErr)
		require.ErrorContains(t, got, "No usable sandbox!")
		require.ErrorContains(t, got, emptyStartFailure)
	})

	t.Run("empty failure with nothing recorded is kept", func(t *testing.T) {
		t.Parallel()

		require.Equal(t, emptyErr, recoverStartOutput(t.Context(), &launchRecorder{}, emptyErr))
	})
}
