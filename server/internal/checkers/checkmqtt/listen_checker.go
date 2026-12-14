package checkmqtt

import (
	"context"
	"errors"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checkmqtt/config"
)

// ListenConfig is the configuration of an `mqtt-listen` check.
type ListenConfig = checkconfig.ListenConfig

// ErrListenNotExecutable is returned when Execute is called on an
// `mqtt-listen` check: it is passive. Its messages are heard by the runs of
// its broker check, and its silence is judged by the passive evaluator.
var ErrListenNotExecutable = errors.New("mqtt-listen checks are passive and cannot be executed directly")

// ListenChecker implements the Checker interface for `mqtt-listen` checks
// (spec 2026-12-13-07).
type ListenChecker struct{}

// Type returns the check type identifier.
func (c *ListenChecker) Type() checkerdef.CheckType {
	return checkerdef.CheckTypeMQTTListen
}

// Validate checks the configuration offline (see the config sub-package).
func (c *ListenChecker) Validate(spec *checkerdef.CheckSpec) error {
	return checkconfig.ValidateListenSpec(spec)
}

// Execute is not used: the passive evaluator handles the type.
func (c *ListenChecker) Execute(_ context.Context, _ checkerdef.Config) (*checkerdef.Result, error) {
	return nil, ErrListenNotExecutable
}
