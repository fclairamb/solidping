package checkjs

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	dockerconfig "github.com/fclairamb/solidping/server/internal/checkers/checkdocker/config"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// stubConfig is a no-op checkerdef.Config: the gate tests care about whether
// Execute is reached, not about parsing.
type stubConfig struct{}

func (c *stubConfig) FromMap(_ map[string]any) error { return nil }

func (c *stubConfig) GetConfig() map[string]any { return map[string]any{} }

// stubChecker records every Execute call so a test can assert the sub-checker
// was NEVER entered. Asserting only on the returned error string would pass
// even if the check had really run and failed afterwards — which is the whole
// point of the negative test.
type stubChecker struct {
	checkType checkerdef.CheckType
	calls     atomic.Int32
}

func (c *stubChecker) Type() checkerdef.CheckType { return c.checkType }

func (c *stubChecker) Validate(_ *checkerdef.CheckSpec) error { return nil }

func (c *stubChecker) Execute(_ context.Context, _ checkerdef.Config) (*checkerdef.Result, error) {
	c.calls.Add(1)

	return &checkerdef.Result{
		Status:   checkerdef.StatusUp,
		Duration: time.Millisecond,
		Output:   map[string]any{"stub": true},
	}, nil
}

// installStubResolver points the package-level ResolveChecker at a set of stub
// checkers and restores the previous value when the test ends.
func installStubResolver(t *testing.T, stubs map[checkerdef.CheckType]*stubChecker) {
	t.Helper()

	previous := ResolveChecker

	t.Cleanup(func() { ResolveChecker = previous })

	ResolveChecker = func(checkType checkerdef.CheckType) (checkerdef.Checker, checkerdef.Config, bool) {
		stub, ok := stubs[checkType]
		if !ok {
			return nil, nil, false
		}

		return stub, &stubConfig{}, true
	}
}

// installGate installs a server-level activation gate that disables exactly the
// given types, restoring the previous gate when the test ends.
func installGate(t *testing.T, disabled ...checkerdef.CheckType) {
	t.Helper()

	disabledSet := make(map[checkerdef.CheckType]bool, len(disabled))
	for _, checkType := range disabled {
		disabledSet[checkType] = true
	}

	previous := SetTypeEnabled(func(checkType checkerdef.CheckType, _ string) bool {
		return !disabledSet[checkType]
	})

	t.Cleanup(func() { SetTypeEnabled(previous) })
}

// clearGate pins TypeEnabled to nil (the "no gate configured" default) for the
// duration of a test.
func clearGate(t *testing.T) {
	t.Helper()

	previous := SetTypeEnabled(nil)

	t.Cleanup(func() { SetTypeEnabled(previous) })
}

// runScript executes a JS check with the given script and returns its result.
func runScript(t *testing.T, script string) *checkerdef.Result {
	t.Helper()

	checker := &JSChecker{}

	result, err := checker.Execute(context.Background(), &JSConfig{
		Script:  script,
		Timeout: 10 * time.Second,
	})
	require.NoError(t, err)
	require.NotNil(t, result)

	return result
}

// subCheckError digs the sub-check error message out of the result the script
// returned verbatim.
func subCheckError(t *testing.T, result *checkerdef.Result) string {
	t.Helper()

	// buildOutputFromObj merges the script's `output` field into the top-level
	// result output, so the sub-check result map lands under "output".
	nested, ok := result.Output[jsKeyOutput].(map[string]any)
	require.True(t, ok, "sub-check output is not a map: %#v", result.Output)

	msg, ok := nested[checkerdef.OutputKeyError].(string)
	require.True(t, ok, "sub-check output has no error string: %#v", nested)

	return msg
}

// subCheckStatus reads the status of the sub-check result the script returned.
func subCheckStatus(t *testing.T, result *checkerdef.Result) string {
	t.Helper()

	status, ok := result.Output[jsKeyStatus].(string)
	require.True(t, ok, "sub-check result has no status: %#v", result.Output)

	return status
}

// The gate and the resolver are package-level globals (the import-cycle break),
// so these tests must not run concurrently with one another.

// TestSubCheckGateRefusesDisabledType is the core negative test: a script
// asking for a server-disabled type gets an error result that names the type
// and says it is DISABLED, and the sub-checker is never entered.
//
//nolint:paralleltest // mutates the package-level TypeEnabled/ResolveChecker globals
func TestSubCheckGateRefusesDisabledType(t *testing.T) {
	r := require.New(t)

	browser := &stubChecker{checkType: checkerdef.CheckTypeBrowser}
	installStubResolver(t, map[checkerdef.CheckType]*stubChecker{
		checkerdef.CheckTypeBrowser: browser,
	})
	installGate(t, checkerdef.CheckTypeBrowser)

	result := runScript(t, `
		var res = solidping.check("browser", { url: "https://acme.com" });
		return { status: "up", output: res };
	`)

	r.Equal(logLevelError, subCheckStatus(t, result))

	msg := subCheckError(t, result)
	r.Contains(msg, "browser")
	r.Contains(msg, "disabled")
	r.NotContains(msg, "unknown")

	// The single most important assertion: the disabled checker never ran.
	r.Zero(browser.calls.Load(), "disabled sub-checker must never be executed")
}

// TestSubCheckGateAllowsEnabledType is the positive control: with the very same
// gate installed, an enabled type still resolves and executes normally.
//
//nolint:paralleltest // mutates the package-level TypeEnabled/ResolveChecker globals
func TestSubCheckGateAllowsEnabledType(t *testing.T) {
	r := require.New(t)

	browser := &stubChecker{checkType: checkerdef.CheckTypeBrowser}
	httpStub := &stubChecker{checkType: checkerdef.CheckTypeHTTP}
	installStubResolver(t, map[checkerdef.CheckType]*stubChecker{
		checkerdef.CheckTypeBrowser: browser,
		checkerdef.CheckTypeHTTP:    httpStub,
	})
	installGate(t, checkerdef.CheckTypeBrowser)

	result := runScript(t, `
		var res = solidping.check("http", { url: "https://acme.com" });
		return { status: "up", output: res };
	`)

	r.Equal(checkerdef.StatusUp.String(), subCheckStatus(t, result))
	r.EqualValues(1, httpStub.calls.Load(), "enabled sub-checker must still execute")
	r.Zero(browser.calls.Load())
}

// TestSubCheckGateTypedWrapperRefusesDisabledType pins that the fifteen typed
// wrappers (solidping.http(), solidping.icmp(), …) go through the same gate —
// they are convenience aliases over check(), not a second entry point.
//
//nolint:paralleltest // mutates the package-level TypeEnabled/ResolveChecker globals
func TestSubCheckGateTypedWrapperRefusesDisabledType(t *testing.T) {
	r := require.New(t)

	icmp := &stubChecker{checkType: checkerdef.CheckTypeICMP}
	installStubResolver(t, map[checkerdef.CheckType]*stubChecker{
		checkerdef.CheckTypeICMP: icmp,
	})
	installGate(t, checkerdef.CheckTypeICMP)

	result := runScript(t, `
		var res = solidping.icmp({ host: "example.invalid" });
		return { status: "up", output: res };
	`)

	r.Contains(subCheckError(t, result), "disabled")
	r.Zero(icmp.calls.Load(), "disabled sub-checker must never be executed")
}

// TestSubCheckNilGateAllowsEverything is the nil-gate control: with no gate
// configured the package behaves exactly as before, so it stays usable
// standalone and in unit tests.
//
//nolint:paralleltest // mutates the package-level TypeEnabled/ResolveChecker globals
func TestSubCheckNilGateAllowsEverything(t *testing.T) {
	r := require.New(t)

	browser := &stubChecker{checkType: checkerdef.CheckTypeBrowser}
	installStubResolver(t, map[checkerdef.CheckType]*stubChecker{
		checkerdef.CheckTypeBrowser: browser,
	})
	clearGate(t)

	result := runScript(t, `
		var res = solidping.check("browser", { url: "https://acme.com" });
		return { status: "up", output: res };
	`)

	r.Equal(checkerdef.StatusUp.String(), subCheckStatus(t, result))
	r.EqualValues(1, browser.calls.Load(), "with no gate every type must resolve as before")
}

// TestSubCheckUnknownTypeStaysUnknown pins that the refusal reason is
// distinguishable from "unknown check type": a type absent from the registry
// must still report unknown, not disabled.
//
//nolint:paralleltest // mutates the package-level TypeEnabled/ResolveChecker globals
func TestSubCheckUnknownTypeStaysUnknown(t *testing.T) {
	r := require.New(t)

	installStubResolver(t, map[checkerdef.CheckType]*stubChecker{})
	installGate(t) // nothing disabled

	result := runScript(t, `
		var res = solidping.check("not-a-real-type", {});
		return { status: "up", output: res };
	`)

	msg := subCheckError(t, result)
	r.Contains(msg, "unknown check type")
	r.NotContains(msg, "disabled")
}

// TestSubCheckSandboxBlockSurvivesGate pins that the pre-existing js/heartbeat
// sandbox rule is untouched: those two stay refused even when the gate enables
// everything.
//
//nolint:paralleltest // mutates the package-level TypeEnabled/ResolveChecker globals
func TestSubCheckSandboxBlockSurvivesGate(t *testing.T) {
	r := require.New(t)

	jsStub := &stubChecker{checkType: checkerdef.CheckTypeJS}
	heartbeat := &stubChecker{checkType: checkerdef.CheckTypeHeartbeat}
	installStubResolver(t, map[checkerdef.CheckType]*stubChecker{
		checkerdef.CheckTypeJS:        jsStub,
		checkerdef.CheckTypeHeartbeat: heartbeat,
	})
	installGate(t) // everything enabled

	for _, typeName := range []string{"js", "heartbeat"} {
		result := runScript(t, `
			var res = solidping.check("`+typeName+`", {});
			return { status: "up", output: res };
		`)

		r.Contains(subCheckError(t, result), "not allowed in JS scripts")
	}

	r.Zero(jsStub.calls.Load())
	r.Zero(heartbeat.calls.Load())
}

// TestSubCheckGateCountsAgainstBudget pins decision D4: a refused sub-check
// still consumes one unit of the maxSubChecks budget, because the gate runs
// after the counter. If that ordering is ever reshuffled this test fails and
// the decision gets re-made deliberately rather than by accident.
//
//nolint:paralleltest // mutates the package-level TypeEnabled/ResolveChecker globals
func TestSubCheckGateCountsAgainstBudget(t *testing.T) {
	r := require.New(t)

	browser := &stubChecker{checkType: checkerdef.CheckTypeBrowser}
	installStubResolver(t, map[checkerdef.CheckType]*stubChecker{
		checkerdef.CheckTypeBrowser: browser,
	})
	installGate(t, checkerdef.CheckTypeBrowser)

	// maxSubChecks refusals exhaust the budget; the next call reports the
	// limit rather than the refusal.
	result := runScript(t, `
		var last = null;
		for (var i = 0; i < `+"21"+`; i++) {
			last = solidping.check("browser", {});
		}
		return { status: "up", output: last };
	`)

	r.Contains(subCheckError(t, result), "sub-check limit")
	r.Zero(browser.calls.Load())
}

// installDeploymentGate installs a deployment gate refusing exactly the given
// types with the docker gate's message, restoring the previous gate at the end.
func installDeploymentGate(t *testing.T, blocked ...checkerdef.CheckType) {
	t.Helper()

	blockedSet := make(map[checkerdef.CheckType]bool, len(blocked))
	for _, checkType := range blocked {
		blockedSet[checkType] = true
	}

	previous := SetDeploymentGate(func(checkType checkerdef.CheckType, _ checkerdef.Config) string {
		if blockedSet[checkType] {
			return "docker checks are not available on this deployment"
		}

		return ""
	})

	t.Cleanup(func() { SetDeploymentGate(previous) })
}

const dockerSubCheckScript = `
	var res = solidping.check("docker", { host: "tcp://127.0.0.1:2375", containerName: "web" });
	return { status: "up", output: res };
`

// TestSubCheckDeploymentGateRefusesDockerOnSaaSSharedWorker is the regression
// of spec 2026-10-16-09: with the gate a SaaS shared worker installs, a nested
// docker sub-check is refused with the deployment message and the docker
// checker is never entered. A non-docker sub-check is unaffected.
//
//nolint:paralleltest // mutates the package-level gate/resolver globals
func TestSubCheckDeploymentGateRefusesDockerOnSaaSSharedWorker(t *testing.T) {
	r := require.New(t)

	docker := &stubChecker{checkType: checkerdef.CheckTypeDocker}
	httpStub := &stubChecker{checkType: checkerdef.CheckTypeHTTP}
	installStubResolver(t, map[checkerdef.CheckType]*stubChecker{
		checkerdef.CheckTypeDocker: docker,
		checkerdef.CheckTypeHTTP:   httpStub,
	})
	clearGate(t)
	installDeploymentGate(t, checkerdef.CheckTypeDocker)

	result := runScript(t, dockerSubCheckScript)
	r.Equal(logLevelError, subCheckStatus(t, result))
	r.Equal("docker checks are not available on this deployment", subCheckError(t, result))
	r.Zero(docker.calls.Load(), "a gated docker sub-check must never reach the docker checker")

	result = runScript(t, `
		var res = solidping.check("http", { url: "https://acme.com" });
		return { status: "up", output: res };
	`)
	r.Equal(checkerdef.StatusUp.String(), subCheckStatus(t, result))
	r.EqualValues(1, httpStub.calls.Load(), "a non-docker sub-check must be unaffected")
}

// TestSubCheckDeploymentGateAllowsDockerWhereAllowed is the positive control:
// with an agent-mode / self-hosted gate (docker allowed) the same call reaches
// the docker checker.
//
//nolint:paralleltest // mutates the package-level gate/resolver globals
func TestSubCheckDeploymentGateAllowsDockerWhereAllowed(t *testing.T) {
	r := require.New(t)

	docker := &stubChecker{checkType: checkerdef.CheckTypeDocker}
	installStubResolver(t, map[checkerdef.CheckType]*stubChecker{
		checkerdef.CheckTypeDocker: docker,
	})
	clearGate(t)
	installDeploymentGate(t)

	result := runScript(t, dockerSubCheckScript)
	r.Equal(checkerdef.StatusUp.String(), subCheckStatus(t, result))
	r.EqualValues(1, docker.calls.Load(), "an allowed docker sub-check must reach the checker")
}

// TestSubCheckValidatesConfig proves a sub-check runs its config's own
// Validate(): a docker host that is neither unix:// nor tcp:// — rejected for a
// top-level docker check — is refused before the checker is entered.
//
//nolint:paralleltest // mutates the package-level gate/resolver globals
func TestSubCheckValidatesConfig(t *testing.T) {
	r := require.New(t)

	clearGate(t)
	installDeploymentGate(t)

	docker := &stubChecker{checkType: checkerdef.CheckTypeDocker}
	previous := ResolveChecker

	t.Cleanup(func() { ResolveChecker = previous })

	ResolveChecker = func(checkType checkerdef.CheckType) (checkerdef.Checker, checkerdef.Config, bool) {
		if checkType != checkerdef.CheckTypeDocker {
			return nil, nil, false
		}

		return docker, &dockerconfig.DockerConfig{}, true
	}

	result := runScript(t, `
		var res = solidping.check("docker", { host: "http://127.0.0.1:2375", containerName: "web" });
		return { status: "up", output: res };
	`)
	r.Equal(logLevelError, subCheckStatus(t, result))

	msg := subCheckError(t, result)
	r.Contains(msg, "invalid config")
	r.Contains(msg, "must start with unix:// or tcp://")
	r.Zero(docker.calls.Load(), "an invalid sub-config must never reach the checker")

	result = runScript(t, dockerSubCheckScript)
	r.Equal(checkerdef.StatusUp.String(), subCheckStatus(t, result), "a valid config still runs")
	r.EqualValues(1, docker.calls.Load())
}

// TestSubCheckGateReceivesOrgUID pins the org-aware contract of the
// sub-check activation gate: the org UID the worker puts on the execution
// context (checkerdef.WithOrganizationUID) is what the installed
// TypeEnabledFunc receives, together with the requested check type.
//
// White-box and deliberately NOT parallel: the gate is a package-global
// atomic, so parallel tests would overwrite each other's installations.
//
//nolint:paralleltest // mutates the package-level TypeEnabled global
func TestSubCheckGateReceivesOrgUID(t *testing.T) {
	var (
		capturedType atomic.Pointer[checkerdef.CheckType]
		capturedOrg  atomic.Pointer[string]
	)

	prev := SetTypeEnabled(func(checkType checkerdef.CheckType, orgUID string) bool {
		t := checkType
		o := orgUID
		capturedType.Store(&t)
		capturedOrg.Store(&o)

		return true
	})
	t.Cleanup(func() { SetTypeEnabled(prev) })

	ctx := checkerdef.WithOrganizationUID(context.Background(), "org-123")

	refusal := subCheckGateRefusal(ctx, "http", checkerdef.CheckTypeHTTP)
	require.Empty(t, refusal)

	require.NotNil(t, capturedType.Load())
	require.NotNil(t, capturedOrg.Load())
	require.Equal(t, checkerdef.CheckTypeHTTP, *capturedType.Load())
	require.Equal(t, "org-123", *capturedOrg.Load())
}

// TestSubCheckGateRefusesOnFalse is the negative half: a gate that answers
// false produces the server-level refusal, unchanged in shape.
//
//nolint:paralleltest // mutates the package-level TypeEnabled global
func TestSubCheckGateRefusesOnFalse(t *testing.T) {
	prev := SetTypeEnabled(func(_ checkerdef.CheckType, _ string) bool { return false })
	t.Cleanup(func() { SetTypeEnabled(prev) })

	ctx := checkerdef.WithOrganizationUID(context.Background(), "org-123")

	refusal := subCheckGateRefusal(ctx, "http", checkerdef.CheckTypeHTTP)
	require.Contains(t, refusal, "disabled on this server")
}

// TestSubCheckGateEmptyOrg pins the empty-org fallback: a context with no org
// (AI authoring runner, standalone agent) passes "" to the gate, which answers
// server-level only.
//
//nolint:paralleltest // mutates the package-level TypeEnabled global
func TestSubCheckGateEmptyOrg(t *testing.T) {
	var capturedOrg atomic.Pointer[string]

	prev := SetTypeEnabled(func(_ checkerdef.CheckType, orgUID string) bool {
		o := orgUID
		capturedOrg.Store(&o)

		return true
	})
	t.Cleanup(func() { SetTypeEnabled(prev) })

	require.Empty(t, subCheckGateRefusal(context.Background(), "http", checkerdef.CheckTypeHTTP))
	require.NotNil(t, capturedOrg.Load())
	require.Empty(t, *capturedOrg.Load())
}
