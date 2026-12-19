package postgres

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/driver/pgdriver"
)

// driverLogMessage is the slog message of every line bun or its pgdriver
// prints on its own (a failed socket write, a dropped listener connection).
const driverLogMessage = "Postgres driver warning"

// driverLogger routes the lines bun and pgdriver print through the standard
// log package to slog at WARN. Left alone they reach stderr as plain text,
// outside the JSON log stream, so log pipelines can neither parse nor
// level them. logger is resolved on every line so a slog.SetDefault made
// after the install still applies.
type driverLogger struct {
	logger func() *slog.Logger
}

// Printf satisfies pgdriver's logging interface (context-aware).
func (l driverLogger) Printf(ctx context.Context, format string, v ...any) {
	l.logf(ctx, format, v...)
}

// bunLogger adapts driverLogger to bun's context-free logging interface.
type bunLogger struct{ driverLogger }

// Printf satisfies bun's logging interface.
func (l bunLogger) Printf(format string, v ...any) {
	l.logf(context.Background(), format, v...)
}

func (l driverLogger) logf(ctx context.Context, format string, v ...any) {
	detail := strings.TrimSpace(fmt.Sprintf(format, v...))
	detail = strings.TrimPrefix(detail, "pgdriver: ")

	l.logger().WarnContext(ctx, driverLogMessage, "detail", detail)
}

var installDriverLoggerOnce sync.Once //nolint:gochecknoglobals // guards process-global driver loggers

// installDriverLogger points bun's and pgdriver's package-level loggers at
// slog. Both are process globals, so it runs once.
func installDriverLogger() {
	installDriverLoggerOnce.Do(func() {
		dl := driverLogger{logger: slog.Default}
		pgdriver.Logger = dl
		bun.SetLogger(bunLogger{dl})
	})
}
