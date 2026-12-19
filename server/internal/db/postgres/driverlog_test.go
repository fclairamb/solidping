package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun/driver/pgdriver"
)

// TestDriverLoggerEmitsSlogWarn proves a line pgdriver prints on its own (a
// failed socket write) reaches the JSON log stream as a WARN, not a plain
// stderr line outside it.
func TestDriverLoggerEmitsSlogWarn(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	var buf bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	dl := driverLogger{logger: func() *slog.Logger { return logger }}

	dl.Printf(context.Background(), "pgdriver: Conn.Write failed (zero-length): %s", "i/o timeout")

	var line map[string]any
	r.NoError(json.Unmarshal(buf.Bytes(), &line))
	r.Equal("WARN", line["level"])
	r.Equal(driverLogMessage, line["msg"])
	r.Equal("Conn.Write failed (zero-length): i/o timeout", line["detail"])

	buf.Reset()
	bunLogger{dl}.Printf("WARN: bun: %s", "deprecated")
	r.NoError(json.Unmarshal(buf.Bytes(), &line))
	r.Equal("WARN: bun: deprecated", line["detail"])
}

// TestInstallDriverLoggerReplacesStdLog proves the install swaps pgdriver's
// standard-library logger for the slog one.
func TestInstallDriverLoggerReplacesStdLog(t *testing.T) {
	t.Parallel()

	installDriverLogger()

	_, ok := pgdriver.Logger.(driverLogger)
	require.True(t, ok, "pgdriver.Logger must be the slog adapter, got %T", pgdriver.Logger)
}
