// Package checkjs provides custom JavaScript script execution checks.
package checkjs

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"

	"github.com/fclairamb/solidping/server/internal/checkers/checkbrowser"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checkjs/config"
	checkrdp "github.com/fclairamb/solidping/server/internal/checkers/checkrdp"
	checkvnc "github.com/fclairamb/solidping/server/internal/checkers/checkvnc"
	"github.com/fclairamb/solidping/server/internal/egress"
)

// JS result map keys.
const (
	jsKeyStatus   = "status"
	jsKeyOutput   = "output"
	jsKeyDuration = "duration"
)

// JS console log levels and status values.
const (
	logLevelLog   = "log"
	logLevelWarn  = "warn"
	logLevelError = "error"
	logLevelInfo  = "info"
)

// CheckerResolver is a function type that resolves a check type to a checker and checkconfig.
// It is set by the registry package during init to break the import cycle.
type CheckerResolver func(checkType checkerdef.CheckType) (checkerdef.Checker, checkerdef.Config, bool)

// ResolveChecker is the function used to resolve checkers for sub-checks.
// Must be set before executing JS checks that use solidping.check().
var ResolveChecker CheckerResolver //nolint:gochecknoglobals // Required to break import cycle

// TypeEnabledFunc reports whether a check type is enabled for orgUID
// (`checkers.enabled` / `checkers.disabled` / `checkers.enabled_labels`).
// An empty orgUID answers the SERVER-level question only: callers with no org
// identity (the AI authoring runner, the standalone agent) pass "", and the
// gate must treat it as "no per-org context" rather than a real org.
type TypeEnabledFunc func(checkType checkerdef.CheckType, orgUID string) bool

// typeEnabled holds the server-level activation gate consulted before a
// sub-check runs. It mirrors the ResolveChecker indirection above — checkjs
// cannot import registry or config-derived resolvers without an import cycle —
// and is installed by checkworker.newCheckWorker (SetTypeEnabled), the one
// constructor both the embedded worker and the standalone agent funnel through.
// Atomic because a worker may be constructed while checks of another one run
// (tests, a restart), and a plain variable raced there (issue #1188).
//
// nil means "no gate configured": every type is allowed. That keeps this
// package usable standalone and in unit tests, and keeps the JS checker's
// behavior unchanged for any caller that never installs a gate.
//
//nolint:gochecknoglobals // Mirrors ResolveChecker: same import-cycle break
var typeEnabled atomic.Pointer[TypeEnabledFunc]

// SetTypeEnabled installs the server-level activation gate (nil: no gate) and
// returns the previous one.
func SetTypeEnabled(fn TypeEnabledFunc) TypeEnabledFunc {
	var next *TypeEnabledFunc
	if fn != nil {
		next = &fn
	}

	if prev := typeEnabled.Swap(next); prev != nil {
		return *prev
	}

	return nil
}

// TypeEnabled returns the installed server-level activation gate, nil when
// none is.
func TypeEnabled() TypeEnabledFunc {
	if fn := typeEnabled.Load(); fn != nil {
		return *fn
	}

	return nil
}

// typeAllowed reports whether the activation gate lets checkType run for
// orgUID ("" = server-level only).
func typeAllowed(checkType checkerdef.CheckType, orgUID string) bool {
	fn := TypeEnabled()

	return fn == nil || fn(checkType, orgUID)
}

// DeploymentGateFunc returns a non-empty refusal when THIS process must not run
// checkType as a sub-check for a deployment reason (not because the operator
// disabled the type), or "" to let it through. cfg is the sub-check's parsed
// config, nil on the first, type-only pass: a config can make a check
// host-local (a Unix socket target, spec 2026-11-24-01).
type DeploymentGateFunc func(checkType checkerdef.CheckType, cfg checkerdef.Config) string

// deploymentGate holds the deployment-level gate consulted before a sub-check
// runs, after the activation gate. It is separate from it so its refusal reads
// as what it is — "docker checks are not available on this deployment" on a
// SaaS shared worker (spec 2026-10-16-09) — rather than "disabled on this
// server". Installed (SetDeploymentGate), like the activation gate, in
// checkworker.newCheckWorker, and in the API process for the script-authoring
// runner (app.buildAIChecks), both from checkworker.NewDeploymentGate over the
// same config. Atomic for the same reason as typeEnabled.
//
// nil means "no deployment gate": every type passes.
//
//nolint:gochecknoglobals // Mirrors typeEnabled: same import-cycle break
var deploymentGate atomic.Pointer[DeploymentGateFunc]

// SetDeploymentGate installs the deployment-level gate (nil: no gate) and
// returns the previous one.
func SetDeploymentGate(fn DeploymentGateFunc) DeploymentGateFunc {
	var next *DeploymentGateFunc
	if fn != nil {
		next = &fn
	}

	if prev := deploymentGate.Swap(next); prev != nil {
		return *prev
	}

	return nil
}

// DeploymentGate returns the installed deployment-level gate, nil when none is.
func DeploymentGate() DeploymentGateFunc {
	if fn := deploymentGate.Load(); fn != nil {
		return *fn
	}

	return nil
}

// deploymentRefusal applies the deployment gate, "" when it lets checkType run.
func deploymentRefusal(checkType checkerdef.CheckType, cfg checkerdef.Config) string {
	if gate := DeploymentGate(); gate != nil {
		return gate(checkType, cfg)
	}

	return ""
}

const (
	maxSubChecks     = 20
	maxConsoleOutput = 16 * 1024 // 16KB
	// maxErrorOutput caps the error text of a result, like the console.
	maxErrorOutput = 16 * 1024
	// maxHTTPBody is checkerdef's shared payload cap: the same number bounds a
	// page's text() / evaluate() result, so there is ONE number to change.
	maxHTTPBody = checkerdef.MaxPayloadBytes
	// maxRedirectsCap is both the default and the ceiling for a request's
	// `maxRedirects` option — the same 10 Go's own client defaults to.
	maxRedirectsCap = 10

	// redirectHostPolicyAny is the default `redirectHostPolicy` option value:
	// follow any hop regardless of host, today's behavior.
	redirectHostPolicyAny = "any"
	// redirectHostPolicySameHost refuses any redirect hop whose URL host
	// differs from the PREVIOUS hop's (spec 2026-09-25-21) — the checkjs twin
	// of checkhttp's HTTPConfig.RedirectHostPolicy, spelled as a per-request
	// option here because a script's HTTP calls have no check-level config of
	// their own to carry it.
	redirectHostPolicySameHost = "same-host"
)

// jsKeyStatusCode is the response/redirect field carrying an HTTP status.
const jsKeyStatusCode = "statusCode"

// Errors a script can provoke through the http helper's option map.
var (
	errInvalidTimeoutOption = errors.New(
		"invalid timeout: expected a duration string (\"2s\") or a number of milliseconds")
	errTooManyRedirects = errors.New("stopped after too many redirects")
	// errRedirectHostMismatch's wording matches checkhttp's
	// redirectHostMismatchError so the same phrase means the same thing
	// across both check types.
	errRedirectHostMismatch      = errors.New("redirect to different host refused")
	errInvalidRedirectHostPolicy = fmt.Errorf(
		"redirectHostPolicy must be %q or %q", redirectHostPolicyAny, redirectHostPolicySameHost)
)

// JSChecker implements the Checker interface for JavaScript checks.
type JSChecker struct{}

// Type returns the check type identifier.
func (c *JSChecker) Type() checkerdef.CheckType {
	return checkerdef.CheckTypeJS
}

// Validate checks if the configuration is valid. Every rule lives in the light
// `config` sub-package so an offline validator (`sp checks validate`) can run it
// without linking this checker's execution client.
func (c *JSChecker) Validate(spec *checkerdef.CheckSpec) error {
	return checkconfig.ValidateSpec(spec)
}

// Execute performs the JavaScript check and returns the result.
func (c *JSChecker) Execute(ctx context.Context, config checkerdef.Config) (*checkerdef.Result, error) {
	cfg, err := checkerdef.AssertConfig[*JSConfig](config)
	if err != nil {
		return nil, err
	}

	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = defaultTimeout
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// A script `repair: auto` applied is held to the hosts the version before
	// it reached, on every run (spec 2026-10-24-01). Whatever its `secrets`:
	// a `${param:…}` or `${env:…}` reference in the env or the script carries
	// a real value too once resolved (spec 2026-10-26-02). A caller that already holds the run (the AI loop)
	// keeps its own list. The check worker decided it on the stored config,
	// before references were resolved (spec 2026-10-25-01): the config here
	// may hold their values, which no grant was issued for.
	hosts, held := cfg.RepairAllowlist()
	if hold, ok := ctx.Value(repairHoldKey{}).(repairHold); ok {
		hosts, held = hold.hosts, hold.held
	}

	// The check's own allowedHosts (spec 2026-12-17-33), decided the same
	// way: on the stored config when the worker carried it, else on this one.
	allowed := cfg.AllowedHostsHold()
	if stored, ok := ctx.Value(allowedHostsHoldKey{}).(checkconfig.AllowedHostsHold); ok {
		allowed = stored
	}

	if allowed.Held && len(allowed.Problems) > 0 {
		return allowedHostsProblemResult(allowed.Problems), nil
	}

	lists := runLists{}
	inner := egress.HostAllowlistFrom(ctx)

	if held && inner == nil {
		lists.repair = egress.NewHostAllowlist(hosts)
		inner = lists.repair
	}

	if allowed.Held {
		lists.allowed = egress.NewHostAllowlist(allowed.Hosts).
			AllowIndirect().WithReason(allowedHostsRefusalReason).Within(inner)
		ctx = egress.WithHostAllowlist(ctx, lists.allowed)
	} else if lists.repair != nil {
		ctx = egress.WithHostAllowlist(ctx, lists.repair)
	}

	// The script runs in a memory-limited child process (spec 2026-11-02-06)
	// unless isolation is off: the bindings stay here, in this process.
	if settings := currentIsolation(); settings.Enabled {
		return executeIsolated(ctx, cfg, timeout, lists, settings), nil
	}

	return executeInProcess(ctx, cfg, timeout, lists), nil
}

// runLists are the host allowlists Execute put on one run: the AI repair
// hold and the check's allowedHosts, either nil.
type runLists struct {
	repair  *egress.HostAllowlist
	allowed *egress.HostAllowlist
}

// refusal is the result of a run one of its lists refused, or nil.
func (l runLists) refusal(runtime *jsRuntime, duration time.Duration) *checkerdef.Result {
	if refused := l.repair.Refused(); refused != nil {
		return runtime.repairRefusal(refused, duration)
	}

	if refused := l.allowed.Refused(); refused != nil {
		return runtime.allowedHostsRefusal(refused, duration)
	}

	return nil
}

// executeInProcess runs the script in this process's own goja VM.
func executeInProcess(
	ctx context.Context, cfg *JSConfig, timeout time.Duration, lists runLists,
) *checkerdef.Result {
	start := time.Now()

	runtime := newJSRuntime(ctx, cfg)

	// One page per execution, disposed here whatever the script did — returned
	// early, threw, or was interrupted. Nothing else releases the browser slot
	// (spec 2026-09-12-06 §3).
	defer runtime.closeBrowser()

	// Same rule for the RDP session: a script that returns early, throws or
	// is interrupted never leaks an authenticated logon or its slot — and a
	// script that ended without calling logoff() gets one, the check's
	// default end-session mode.
	defer runtime.closeRDP()

	// Same rule for the VNC session.
	defer runtime.closeVNC()

	// Same rule for every socket the script opened: a script that returns
	// early, throws or is interrupted never leaks a TCP/UDP/WebSocket
	// connection (spec 2026-09-15-06 §3).
	defer runtime.closeSockets()

	// contextcheck: the `browser` bindings derive their per-call contexts from
	// r.execCtx (the check's own budget), which is exactly the rule spec
	// 2026-09-12-06 §3 requires — there is no context parameter to thread
	// through a goja binding signature.
	//nolint:contextcheck // bindings derive from r.execCtx by design
	runtime.registerGlobals()

	result := runtime.runScript(start, timeout)

	// ONE exit point for the capture decision, and deliberately so: a
	// screenshot the script already took must survive every terminal status
	// the browser check would have kept one for — including the INTERRUPT
	// path, which is the case the feature exists for ("show me what the page
	// looked like when the login hung"). Attaching only on the normal-return
	// path silently threw that away. attachScreenshot itself decides what the
	// status earns (spec §5), so no branch here has to remember the rule.
	runtime.attachScreenshot(result)

	if refused := lists.refusal(runtime, result.Duration); refused != nil {
		return refused
	}

	return result
}

// runScript runs the script on the registered globals and turns its outcome
// into a result. The VM is interrupted when the run's context ends.
func (r *jsRuntime) runScript(start time.Time, timeout time.Duration) *checkerdef.Result {
	stop := make(chan struct{})
	defer close(stop)

	go func() {
		select {
		case <-r.execCtx.Done():
			r.vm.Interrupt("timeout")
		case <-stop:
		}
	}()

	// Wrap script in a function so top-level return statements work
	wrapped := "(function() {\n" + r.config.Script + "\n})()"

	val, err := r.vm.RunString(wrapped)
	r.vm.ClearInterrupt()

	// Exporting the result flattens every string in it: a rope built with
	// `+` past the memory budget is refused first.
	if err == nil {
		err = r.guardResult(val)
	} else {
		// So does an uncaught throw's message.
		err = r.guardThrown(err)
	}

	return r.resultFor(val, err, time.Since(start), timeout)
}

// OutputKeyRepairRefused flags the result of a repair-applied script that
// tried to reach a host outside its repair allowlist. The result pipeline
// flips the check back to `repair: propose` on it.
const OutputKeyRepairRefused = "aiRepairHostRefused"

// OutputKeyRedirectDroppedSecretHeaders lists the header names (never their
// values) a cross-origin redirect hop dropped from a check holding secrets —
// the http checker's key, so a broken check is diagnosed the same way.
const OutputKeyRedirectDroppedSecretHeaders = "redirect_dropped_secret_headers"

// jsKeyRedirectDroppedHeaders is the same list on the http.* response object.
const jsKeyRedirectDroppedHeaders = "redirectDroppedHeaders"

// OutputKeyRedirectBodyWithheld is true in a check's output when an http.*
// request got a cross-origin 307/308 that would have replayed its body: the
// hop was not followed and the redirect response was returned (spec
// 2026-11-14-02).
const OutputKeyRedirectBodyWithheld = "redirect_body_withheld"

// jsKeyRedirectBodyWithheld is the same flag on the http.* response object.
const jsKeyRedirectBodyWithheld = "redirectBodyWithheld"

type repairHoldKey struct{}

type allowedHostsHoldKey struct{}

// allowedHostsRefusalReason opens the refusal of a host outside a check's
// allowedHosts.
const allowedHostsRefusalReason = "host not in allowedHosts"

// OutputKeyHostNotAllowed names, in a check's output, the host its
// allowedHosts refused (withheld when the script built it at runtime).
const OutputKeyHostNotAllowed = "hostNotAllowed"

// WithStoredAllowedHosts decides on the STORED config map, before its `${…}`
// references are resolved, the hosts the run is held to by the check's
// allowedHosts (spec 2026-12-17-33), and carries the answer to Execute.
func WithStoredAllowedHosts(ctx context.Context, stored map[string]any) context.Context {
	return context.WithValue(ctx, allowedHostsHoldKey{}, checkconfig.StoredAllowedHostsHold(stored))
}

// repairHold is the repair allowlist decision taken on a stored config.
type repairHold struct {
	hosts []string
	held  bool
}

// WithStoredRepairHold decides on the STORED config map, before its `${…}`
// references are resolved, whether the run is held to a repair grant (spec
// 2026-10-25-01), and carries the answer to Execute. A resolved reference
// changes the script or env text, so deciding on the run's config would let
// a `${var:uuid}` lift the grant.
func WithStoredRepairHold(ctx context.Context, stored map[string]any) context.Context {
	hosts, held := checkconfig.StoredRepairAllowlist(stored)

	return context.WithValue(ctx, repairHoldKey{}, repairHold{hosts: hosts, held: held})
}

// withheldHost names a refused host built at runtime: it may carry a secret.
const withheldHost = "[a host built at runtime]"

// repairRefusal is the error result of a run its repair allowlist refused.
// The host is named only when the script or the env spells it out.
func (r *jsRuntime) repairRefusal(refused *egress.HostNotAllowedError, duration time.Duration) *checkerdef.Result {
	output := r.buildOutput("the script reached a host its AI repair was not granted: " + r.refusedTarget(refused))
	output[OutputKeyRepairRefused] = true

	return &checkerdef.Result{Status: checkerdef.StatusError, Duration: duration, Output: output}
}

// allowedHostsRefusal is the error result of a run its allowedHosts refused
// (spec 2026-12-17-33), naming the host the same way.
func (r *jsRuntime) allowedHostsRefusal(
	refused *egress.HostNotAllowedError, duration time.Duration,
) *checkerdef.Result {
	target := r.refusedTarget(refused)
	output := r.buildOutput(allowedHostsRefusalReason + ": " + target)
	output[OutputKeyHostNotAllowed] = target

	return &checkerdef.Result{Status: checkerdef.StatusError, Duration: duration, Output: output}
}

// refusedTarget names a refused host when the script or the env spells it
// out, and withholds it otherwise: a host built at runtime may carry a
// secret.
func (r *jsRuntime) refusedTarget(refused *egress.HostNotAllowedError) string {
	needle := strings.ToLower(refused.Target)

	texts := make([]string, 0, 1+len(r.config.Env))
	texts = append(texts, r.config.Script)

	for _, value := range r.config.Env {
		texts = append(texts, value)
	}

	for _, text := range texts {
		if strings.Contains(strings.ToLower(text), needle) {
			return refused.Target
		}
	}

	return withheldHost
}

// allowedHostsProblemResult is the result of a run whose allowedHosts has an
// `env:KEY` entry with no host: nothing runs (fail closed).
func allowedHostsProblemResult(problems []string) *checkerdef.Result {
	return &checkerdef.Result{
		Status: checkerdef.StatusError,
		Output: map[string]any{checkerdef.OutputKeyError: strings.Join(problems, "; ")},
	}
}

// resultFor turns the script's outcome — a returned value, a throw, or an
// interrupt — into the check's result. Split out of Execute so the capture
// decision above has a single result to reason about instead of four returns.
func (r *jsRuntime) resultFor(
	val goja.Value, err error, duration, timeout time.Duration,
) *checkerdef.Result {
	// The check's OWN deadline expiring is a `timeout`, not an `error`: the
	// runtime cut the script off, which is exactly what the status is for and
	// what the result contract already promises
	// (web/docs/docs/features/javascript-checks.md#result-contract). A
	// cancellation (worker shutdown) is not a timeout and stays `error`.
	//
	// Checked BEFORE the returned value, and that ordering is load-bearing
	// rather than tidy. goja's Interrupt only lands when control returns to
	// JavaScript AND the VM reaches a point that checks the flag: a script
	// whose last binding returns after the deadline can race past a couple of
	// statements and `return { status: "up" }` before the interrupt is
	// observed. Trusting the interrupt alone therefore makes the SAME run
	// report `timeout` or `up` depending on scheduling — the exact
	// nondeterminism spec 2026-09-12-06 §3 rules out ("the result is
	// timeout"). The budget is spent either way, so the budget decides.
	//
	// `executionDeadlineReached` rather than `execCtx.Err()` alone: a blocked
	// socket call panics the instant the CLOCK passes the deadline, which is a
	// hair before the context's timer fires. Classifying on `Err()` only meant
	// that panic could land here while `Err()` was still nil, turning the
	// budget expiring into `script error: GoError: context deadline exceeded`.
	if errors.Is(r.execCtx.Err(), context.DeadlineExceeded) ||
		r.executionDeadlineReached() {
		return &checkerdef.Result{
			Status:   checkerdef.StatusTimeout,
			Duration: duration,
			Output:   r.buildOutput("script timed out after " + timeout.String()),
		}
	}

	if isRegexpTimeout(err) {
		return &checkerdef.Result{
			Status:   checkerdef.StatusError,
			Duration: duration,
			Output:   r.buildOutput("script error: " + regexpTooLongMessage()),
		}
	}

	if err != nil {
		message := "script error: " + err.Error()
		if stepMessage := r.stepFailureMessage(); stepMessage != "" {
			message = stepMessage
		}

		return &checkerdef.Result{
			Status:   checkerdef.StatusError,
			Duration: duration,
			Output:   r.buildOutput(message),
		}
	}

	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return &checkerdef.Result{
			Status:   checkerdef.StatusError,
			Duration: duration,
			Output:   r.buildOutput("script must return a result object"),
		}
	}

	return r.parseResult(val, duration)
}

// jsRuntime holds the state for a single JS execution.
type jsRuntime struct {
	execCtx       context.Context //nolint:containedctx // Needed for sub-check and HTTP execution in JS callbacks
	vm            *goja.Runtime
	config        *JSConfig
	consoleBuf    bytes.Buffer
	subCheckCount atomic.Int32

	// browser is the page this execution opened, nil until browser.open().
	// browserOpened stays true after a close, which is what enforces the
	// one-page-per-execution rule against a script that closes and re-opens.
	browser       BrowserSession
	browserOpened bool
	// browserActions is the page-method budget, counted SEPARATELY from
	// subCheckCount — see maxBrowserActions.
	browserActions atomic.Int32

	// screenshot is the last successful page.screenshot() capture — bytes and
	// the format they are encoded in — kept only if the final verdict earns it
	// (see attachScreenshot).
	screenshot   checkbrowser.Capture
	screenshotAt time.Time
	// screenshotErr is why the LAST capture attempt produced nothing (errored,
	// empty, over the cap), cleared by a later successful one. Reported as
	// Diagnostics.ScreenshotError when no capture is kept (spec 2026-09-27-01).
	screenshotErr string

	// rdp is the RDP session this execution opened, nil until rdp.connect().
	// rdpOpened stays true after a close, which is what enforces the
	// one-session-per-execution rule against a script that closes and
	// re-connects.
	rdp       checkrdp.RDPSession
	rdpOpened bool
	// rdpActions is the session-action budget, counted SEPARATELY from
	// subCheckCount — see maxRDPActions.
	rdpActions atomic.Int32

	// vnc is the VNC session this execution opened, nil until vnc.connect();
	// vncOpened stays true after a close (one session per execution).
	vnc        checkvnc.VNCSession
	vncOpened  bool
	vncActions atomic.Int32

	// redirectDroppedHeaders are the header names cross-origin redirect hops
	// dropped (spec 2026-11-13-05), reported in the check's output.
	redirectDroppedHeaders []string
	// redirectBodyWithheld is set once a cross-origin 307/308 was refused
	// because it would have replayed a request body.
	redirectBodyWithheld bool

	// sockets holds one disposer per connection the script opened through the
	// `tcp` / `udp` / `websocket` globals, in open order. Execute defers
	// closeSockets() over it, so nothing leaks whatever the script did.
	sockets []func()
	// socketCount is the per-execution CONNECTION budget (maxSocketConnections),
	// counted at open and never given back by a close: a closed connection is
	// one this script already spent.
	socketCount atomic.Int32
	// socketActions is the read/write budget (maxSocketActions), counted
	// SEPARATELY from subCheckCount for the same reason browserActions is —
	// see the comment on maxBrowserActions.
	socketActions atomic.Int32
	// payloadUsed is the shared byte pool socket reads draw from. See
	// remainingPayload.
	payloadUsed atomic.Int64

	// memory is the run's allocation budget (maxScriptAllocBytes), drawn by
	// the capped native builtins. See installMemoryBudget.
	memory memoryBudget

	// invalidStatus is the unknown status string a plugin script returned.
	invalidStatus string

	// steps are the named steps the script ran through step(); see steps.go.
	steps      []stepRecord
	inStep     bool
	stepFailed bool
	// failedStep is the 1-based index of the failed step.
	failedStep int
	// stepShots counts the optional step captures taken (maxStepScreenshots).
	stepShots int
}

// remainingPayload is what is left of the execution's single maxHTTPBody-byte
// payload pool.
//
// Socket reads SPEND from this pool (a `read()` that accumulates 700 KiB leaves
// 324 KiB), and an HTTP response body is capped at whatever remains — so the
// 1 MiB in the Limits table is genuinely ONE number rather than one per
// transport. HTTP bodies deliberately do NOT spend: a script that never touches
// a socket keeps exactly the per-request 1 MiB cap it has always had.
func (r *jsRuntime) remainingPayload() int64 {
	remaining := int64(maxHTTPBody) - r.payloadUsed.Load()
	if remaining < 0 {
		return 0
	}

	return remaining
}

// spendPayload draws n bytes from the shared pool.
func (r *jsRuntime) spendPayload(n int) {
	if n > 0 {
		r.payloadUsed.Add(int64(n))
	}
}

// closeSockets disposes every connection the script opened, in open order.
// Each disposer is idempotent, so a script that closed its own handles costs
// nothing here.
func (r *jsRuntime) closeSockets() {
	for _, dispose := range r.sockets {
		dispose()
	}
}

// newJSRuntime creates a new jsRuntime with the given context and checkconfig.
func newJSRuntime(ctx context.Context, cfg *JSConfig) *jsRuntime {
	return &jsRuntime{
		execCtx: ctx,
		vm:      goja.New(),
		config:  cfg,
	}
}

// registerGlobals sets up the global objects available to the script.
func (r *jsRuntime) registerGlobals() {
	r.registerLocalGlobals()
	r.registerHostGlobals()
	r.guardBindings()
}

// registerLocalGlobals sets up the globals a child process serves itself:
// they need nothing but the script's own config.
func (r *jsRuntime) registerLocalGlobals() {
	r.installMemoryBudget()
	r.registerEnv()
	r.registerSecrets()
	r.registerStep()
	r.registerPluginConfig()
	r.registerConsole()
	r.registerSleep()
	r.registerBase64()
}

// hostGlobals are the globals whose bindings need this process (the egress
// guard and allowlists, the sub-check registry, the browser, RDP and VNC
// pools, sockets). An isolated script reaches them over its channel.
//
//nolint:gochecknoglobals // Fixed list of binding names.
var hostGlobals = []string{"solidping", "http", "browser", "rdp", "vnc", "tcp", "udp", "websocket", stepShotGlobal}

// registerHostGlobals sets up the globals listed in hostGlobals.
func (r *jsRuntime) registerHostGlobals() {
	r.registerSolidping()
	r.registerHTTP()
	r.registerBrowser()
	r.registerRDP()
	r.registerVNC()
	r.registerTCP()
	r.registerUDP()
	r.registerWebSocket()
	r.registerStepShot()
}

// registerEnv exposes checkconfig.Env as a read-only "env" object.
func (r *jsRuntime) registerEnv() {
	envObj := r.vm.NewObject()

	for key, val := range r.config.Env {
		_ = envObj.Set(key, val)
	}

	_ = r.vm.Set("env", envObj)
}

// registerSecrets exposes checkconfig.Secrets as a read-only "secrets" object.
//
// Deliberately a mirror of registerEnv rather than a merge into it: the call
// site is meant to read what the value IS — `secrets.PASSWORD` next to
// `env.BASE_URL` — and the two maps are stored in different columns (public
// `config` vs the encrypted envelope). By the time Execute reaches here the
// effective config is already public ∪ decrypted-private, so both maps are
// simply present.
func (r *jsRuntime) registerSecrets() {
	secretsObj := r.vm.NewObject()

	for key, val := range r.config.Secrets {
		_ = secretsObj.Set(key, val)
	}

	_ = r.vm.Set("secrets", secretsObj)
}

// registerPluginConfig exposes a JS plugin's validated check config as the
// deep-frozen `config` global (spec 2026-10-17-05). A plain js check has no
// such global.
func (r *jsRuntime) registerPluginConfig() {
	if r.config.PluginConfig == nil {
		return
	}

	raw, err := json.Marshal(r.config.PluginConfig)
	if err != nil {
		raw = []byte("{}")
	}

	const freeze = `(function (raw) {
  var deepFreeze = function (o) {
    Object.getOwnPropertyNames(o).forEach(function (k) {
      var v = o[k];
      if (v && typeof v === "object") { deepFreeze(v); }
    });
    return Object.freeze(o);
  };
  return deepFreeze(JSON.parse(raw));
})`

	fn, err := r.vm.RunString(freeze)
	if err != nil {
		return
	}

	call, ok := goja.AssertFunction(fn)
	if !ok {
		return
	}

	value, err := call(goja.Undefined(), r.vm.ToValue(string(raw)))
	if err != nil {
		return
	}

	_ = r.vm.Set("config", value)
}

// registerConsole exposes console.log/warn/error/info.
func (r *jsRuntime) registerConsole() {
	console := r.vm.NewObject()

	for _, level := range []string{logLevelLog, logLevelWarn, logLevelError, logLevelInfo} {
		lvl := level
		_ = console.Set(lvl, func(call goja.FunctionCall) goja.Value {
			r.writeConsole(lvl, call.Arguments)

			return goja.Undefined()
		})
	}

	_ = r.vm.Set("console", console)
}

// writeConsole writes a console line to the buffer, respecting the size cap.
func (r *jsRuntime) writeConsole(level string, args []goja.Value) {
	if r.consoleBuf.Len() >= maxConsoleOutput {
		return
	}

	parts := make([]string, 0, len(args))
	for _, arg := range args {
		parts = append(parts, arg.String())
	}

	line := fmt.Sprintf("[%s] %s\n", level, strings.Join(parts, " "))

	remaining := maxConsoleOutput - r.consoleBuf.Len()
	if len(line) > remaining {
		line = line[:remaining]
	}

	r.consoleBuf.WriteString(line)
}

// registerSleep exposes a sleep(ms) function.
func (r *jsRuntime) registerSleep() {
	_ = r.vm.Set("sleep", func(call goja.FunctionCall) goja.Value {
		millis := call.Argument(0).ToInteger()
		if millis <= 0 {
			return goja.Undefined()
		}

		select {
		case <-time.After(time.Duration(millis) * time.Millisecond):
		case <-r.execCtx.Done():
			panic(r.vm.NewGoError(r.execCtx.Err()))
		}

		return goja.Undefined()
	})
}

// registerBase64 exposes base64.encode(string)/decode(string), the one
// encoding/decoding primitive goja does not ship (btoa/atob are browser APIs,
// not ECMAScript, and the runtime registers neither).
//
// Standard (padded) encoding only — that is what HTTP Basic auth requires
// (`user:pass` -> base64 -> `Authorization: Basic <value>`) and what every
// other consumer of this global expects. Text only: goja strings are UTF-16,
// so a decode of arbitrary binary is not representable as a JS string — the
// documented contract is limited to text (Basic-auth credentials, JSON
// tokens), not general-purpose binary round-tripping.
func (r *jsRuntime) registerBase64() {
	base64Obj := r.vm.NewObject()

	_ = base64Obj.Set("encode", func(call goja.FunctionCall) goja.Value {
		input := call.Argument(0).String()

		return r.vm.ToValue(base64.StdEncoding.EncodeToString([]byte(input)))
	})

	_ = base64Obj.Set("decode", func(call goja.FunctionCall) goja.Value {
		input := call.Argument(0).String()

		decoded, err := base64.StdEncoding.DecodeString(input)
		if err != nil {
			// Malformed input MUST throw rather than return an empty or
			// partial string: a silent empty string would turn a typo'd
			// credential into a check that probes with an empty password and
			// reports "down" with nothing visibly wrong in the script itself.
			panic(r.vm.NewGoError(fmt.Errorf("base64.decode: %w", err)))
		}

		return r.vm.ToValue(string(decoded))
	})

	_ = r.vm.Set("base64", base64Obj)
}

// registerSolidping exposes the solidping.check() function and typed wrappers.
func (r *jsRuntime) registerSolidping() {
	solidping := r.vm.NewObject()

	_ = solidping.Set("check", func(call goja.FunctionCall) goja.Value {
		typeStr := call.Argument(0).String()

		configVal := call.Argument(1).Export()
		configMap, _ := configVal.(map[string]any)

		result := r.check(typeStr, configMap)

		return r.vm.ToValue(result)
	})

	// Typed wrappers for each supported check type
	// `browser` is here for the same reason every other type is: the generic
	// solidping.check("browser", …) form already worked (only `js` and
	// `heartbeat` are refused), so the wrapper's absence was an inconsistency
	// rather than a gate. Note this runs a WHOLE browser check and hands back
	// its verdict; to DRIVE a page, use the `browser` global instead.
	checkerTypes := []string{
		"http", "tcp", "dns", "ssl", "icmp", "smtp", "udp", "ssh",
		"pop3", "imap", "websocket", "postgresql", "ftp", "sftp", "domain",
		"browser", "rdp", "vnc",
	}

	for _, typeName := range checkerTypes {
		checkType := typeName
		_ = solidping.Set(checkType, func(call goja.FunctionCall) goja.Value {
			configVal := call.Argument(0).Export()
			configMap, _ := configVal.(map[string]any)

			result := r.check(checkType, configMap)

			return r.vm.ToValue(result)
		})
	}

	_ = r.vm.Set("solidping", solidping)
}

// errSubCheckRDPLogon is the refusal an authenticated rdp sub-check gets.
const errSubCheckRDPLogon = "an authenticated RDP logon cannot run as a sub-check: its 15-minute " +
	"minimum period is enforced on the script's own check, which cannot see inside " +
	"sub-check arguments. Use rdp.connect(), which carries that floor"

// subCheckFloorRefusal refuses a sub-check whose CONFIG raises its own period
// floor (checkerdef.MinPeriodHint) — today, an rdp check with credentials.
//
// The floor is enforced at validation time on the outer `js` check, by a
// heuristic over its script text (rdp.connect). A sub-check's config is only
// built at run time, from arguments the validator never sees, so running it
// would let solidping.rdp({username, password}) — or solidping.check("rdp",
// …) — perform a real Windows logon at the js check's 30 s period. Refusing
// it at run time is the only way the floor holds whatever the call looks like.
// A pre-auth rdp sub-check (no credentials) has no hint and still runs.
func subCheckFloorRefusal(cfg checkerdef.Config) string {
	hinter, ok := cfg.(checkerdef.MinPeriodHint)
	if !ok || hinter.MinPeriodHint() == 0 {
		return ""
	}

	if sourcer, hasSource := cfg.(checkerdef.MinPeriodHintSource); hasSource &&
		sourcer.MinPeriodHintSource() == checkerdef.MinPeriodSourceRDP {
		return errSubCheckRDPLogon
	}

	return fmt.Sprintf("this sub-check's config requires a minimum period of %s, "+
		"which cannot be enforced on a sub-check", hinter.MinPeriodHint())
}

// jsCheckError builds the {status, output.error} shape every early return
// from check() below uses, so the function's body is refusals plus one line
// each rather than a repeated map literal.
func jsCheckError(msg string) map[string]any {
	return map[string]any{
		jsKeyStatus: logLevelError,
		jsKeyOutput: map[string]any{checkerdef.OutputKeyError: msg},
	}
}

// subCheckGateRefusal applies the activation, deployment and tunnel gates to
// a sub-check of checkType, returning the refusal or "" to let it run.
func subCheckGateRefusal(execCtx context.Context, typeStr string, checkType checkerdef.CheckType) string {
	// The worker puts the job's org on the execution context
	// (checkerdef.WithOrganizationUID); an empty UID means no org identity
	// (AI authoring runner, standalone agent) and answers server-level only.
	if !typeAllowed(checkType, checkerdef.OrganizationUIDFrom(execCtx)) {
		return "check type \"" + typeStr + "\" is disabled on this server"
	}

	// Deployment gate: the top-level refusal of a docker job on a SaaS shared
	// worker (checkworker.executeJob) never sees a type buried in a script, so
	// without this a JS check would read the worker's local Docker socket.
	if refusal := deploymentRefusal(checkType, nil); refusal != "" {
		return refusal
	}

	// A tunneled script cannot let a sub-check of a type that itself lacks
	// SupportsTunnel probe from the WORKER's own network while the script
	// believes it is running behind the bastion — that silent local probing is
	// the security property this refusal exists to prevent. Types that do
	// declare SupportsTunnel need nothing here: they already read the dialer
	// off r.execCtx themselves. Uses the API's own sentence
	// (handlers/checks/tunnel.go) so the message is familiar wherever it
	// appears.
	if checkerdef.TunnelDialerFrom(execCtx) != nil {
		if meta := checkerdef.GetCheckTypeMeta(checkType); meta == nil || !meta.SupportsTunnel {
			return fmt.Sprintf("check type %q cannot run through an SSH tunnel", typeStr)
		}
	}

	return ""
}

// parseSubCheckConfig fills cfg from configMap and runs the config's own
// Validate(), so a sub-check cannot run a config a top-level check of the same
// type would reject at write time.
func parseSubCheckConfig(cfg checkerdef.Config, configMap map[string]any) error {
	if err := cfg.FromMap(configMap); err != nil {
		return err
	}

	if validator, ok := cfg.(interface{ Validate() error }); ok {
		return validator.Validate()
	}

	return nil
}

// subCheckHostTypes are the sub-check types a run held to its allowedHosts
// may start: every host they contact is named in their config (an http
// sub-check checks its redirects against the list too). Any other type is
// refused under the list.
//
//nolint:gochecknoglobals // read-only set
var subCheckHostTypes = map[string]struct{}{
	string(checkerdef.CheckTypeHTTP): {}, string(checkerdef.CheckTypeTCP): {},
	string(checkerdef.CheckTypeUDP): {}, string(checkerdef.CheckTypeICMP): {},
	string(checkerdef.CheckTypeSSL): {}, string(checkerdef.CheckTypeDNS): {},
}

// subCheckHostKeys are the config keys naming a sub-check's destinations.
//
//nolint:gochecknoglobals // read-only list
var subCheckHostKeys = []string{subCheckKeyURL, "host", "hostname", "server", "nameserver", "resolver"}

// subCheckKeyURL is the URL key of a sub-check config.
const subCheckKeyURL = "url"

// subCheckHosts lists the hosts a sub-check's config sends it to; nil for a
// type outside subCheckHostTypes, so the list refuses it.
func subCheckHosts(typeStr string, configMap map[string]any) []string {
	if _, ok := subCheckHostTypes[typeStr]; !ok {
		return nil
	}

	var hosts []string

	for _, key := range subCheckHostKeys {
		value, _ := configMap[key].(string)
		if value == "" {
			continue
		}

		if host := checkconfig.EnvValueHost(value); host != "" {
			hosts = append(hosts, host)
		} else {
			// A value that is not a host is judged as itself: refused.
			hosts = append(hosts, value)
		}
	}

	return hosts
}

// check executes a sub-checker via the resolver.
func (r *jsRuntime) check(typeStr string, configMap map[string]any) map[string]any {
	// Block recursive JS and heartbeat checks
	if typeStr == "js" || typeStr == "heartbeat" {
		return jsCheckError("check type \"" + typeStr + "\" is not allowed in JS scripts")
	}

	// Enforce sub-check limit
	if r.subCheckCount.Add(1) > int32(maxSubChecks) {
		return jsCheckError(fmt.Sprintf("sub-check limit of %d exceeded", maxSubChecks))
	}

	// A sub-check dials through its own checker, outside the allowlist's
	// reach, so it cannot run while a secrets allowlist is active. Under the
	// check's own allowedHosts (spec 2026-12-17-33) a sub-check of a type
	// whose every destination is in its config runs when those hosts are
	// allowed.
	if list := egress.HostAllowlistFrom(r.execCtx); list != nil {
		if err := list.Indirect("solidping."+typeStr, subCheckHosts(typeStr, configMap), false); err != nil {
			return jsCheckError(err.Error())
		}
	}

	checkType := checkerdef.CheckType(typeStr)

	// Server-level activation gate. Without it, solidping.check() would run any
	// type the binary was compiled with, including ones the operator turned off
	// in checkers.enabled/disabled/enabled_labels — the dashboard would say
	// `browser` is disabled while a script still started a real Chrome.
	//
	// Two things this gate deliberately is NOT:
	//
	//   - It is not folded into ResolveChecker's ok=false below, because that
	//     path in check() means "unknown check type" and reporting a disabled type as
	//     nonexistent would be both false and unhelpful.
	//
	// Budget accounting: this runs AFTER the maxSubChecks counter in check(), so a
	// refused sub-check still consumes one unit of the budget. That is
	// deliberate — the existing guard ordering is left untouched and a script
	// cannot spin the refusal path for free.
	if refusal := subCheckGateRefusal(r.execCtx, typeStr, checkType); refusal != "" {
		return jsCheckError(refusal)
	}

	if ResolveChecker == nil {
		return jsCheckError("checker resolver not initialized")
	}

	checker, cfg, ok := ResolveChecker(checkType)
	if !ok {
		return jsCheckError("unknown check type: " + typeStr)
	}

	if err := parseSubCheckConfig(cfg, configMap); err != nil {
		return jsCheckError("invalid config: " + err.Error())
	}

	if refusal := subCheckFloorRefusal(cfg); refusal != "" {
		return jsCheckError(refusal)
	}

	// Second deployment pass, on the parsed config: a socket target makes
	// any socket-capable type host-local.
	if refusal := deploymentRefusal(checkType, cfg); refusal != "" {
		return jsCheckError(refusal)
	}

	result, err := checker.Execute(r.execCtx, cfg)
	if err != nil {
		return jsCheckError("execution error: " + err.Error())
	}

	return map[string]any{
		jsKeyStatus:   result.Status.String(),
		jsKeyDuration: result.Duration.Milliseconds(),
		"metrics":     result.Metrics,
		jsKeyOutput:   result.Output,
	}
}

// registerHTTP exposes http.get/post/put/patch/delete/head plus http.session().
//
// The bare http.* functions stay STATELESS (no cookie jar), exactly as they
// have always been: an existing script must not start carrying cookies between
// calls because this feature shipped. State is opt-in, through a session.
func (r *jsRuntime) registerHTTP() {
	httpObj := r.vm.NewObject()

	r.setRequestMethods(httpObj, nil)

	_ = httpObj.Set("session", func(_ goja.FunctionCall) goja.Value {
		session, err := r.newHTTPSession()
		if err != nil {
			panic(r.vm.NewGoError(err))
		}

		return session
	})

	_ = r.vm.Set("http", httpObj)
}

// setRequestMethods attaches the six verbs to obj, all bound to the same jar
// (nil for the stateless http.* object).
func (r *jsRuntime) setRequestMethods(obj *goja.Object, jar *boundedJar) {
	for _, methodName := range []string{"get", "post", "put", "patch", "delete", "head"} {
		method := strings.ToUpper(methodName)
		_ = obj.Set(methodName, func(call goja.FunctionCall) goja.Value {
			urlStr := call.Argument(0).String()

			var opts map[string]any
			if len(call.Arguments) > 1 {
				opts, _ = call.Argument(1).Export().(map[string]any)
			}

			result := r.httpRequest(jar, method, urlStr, opts)

			return r.vm.ToValue(result)
		})
	}
}

// newHTTPSession builds the object http.session() returns: the same six verbs,
// backed by one bounded cookie jar, plus cookies(url) so a script can assert on
// what the flow actually set.
func (r *jsRuntime) newHTTPSession() (*goja.Object, error) {
	jar, err := newBoundedJar()
	if err != nil {
		return nil, err
	}

	obj := r.vm.NewObject()

	r.setRequestMethods(obj, jar)

	_ = obj.Set("cookies", func(call goja.FunctionCall) goja.Value {
		return r.vm.ToValue(jar.snapshot(call.Argument(0).String()))
	})

	return obj, nil
}

// httpOptions is the parsed form of a request's option map.
type httpOptions struct {
	body            string
	hasBody         bool
	headers         map[string]string
	followRedirects bool
	maxRedirects    int
	// redirectHostPolicy is "" / redirectHostPolicyAny (follow anything, the
	// default) or redirectHostPolicySameHost (refuse a cross-host hop).
	redirectHostPolicy string
	timeout            time.Duration
}

// parseHTTPOptions reads the option map, applying the same defaults the http
// check type uses: redirects are followed, at most maxRedirectsCap of them, and
// the request may not outlive the check's own timeout.
func (r *jsRuntime) parseHTTPOptions(opts map[string]any) (httpOptions, error) {
	checkTimeout := r.config.Timeout
	if checkTimeout <= 0 {
		checkTimeout = defaultTimeout
	}

	parsed := httpOptions{
		followRedirects: true,
		maxRedirects:    maxRedirectsCap,
		timeout:         checkTimeout,
	}

	if opts == nil {
		return parsed, nil
	}

	if body, ok := opts["body"].(string); ok {
		parsed.body, parsed.hasBody = body, true
	}

	if headers, ok := opts["headers"].(map[string]any); ok {
		parsed.headers = make(map[string]string, len(headers))

		for name, val := range headers {
			if strVal, ok := val.(string); ok {
				parsed.headers[name] = strVal
			}
		}
	}

	if follow, ok := opts["followRedirects"].(bool); ok {
		parsed.followRedirects = follow
	}

	if maxRedirects, ok := numericOption(opts["maxRedirects"]); ok {
		parsed.maxRedirects = clampRedirects(int(maxRedirects))
	}

	redirectHostPolicy, err := parseRedirectHostPolicy(opts["redirectHostPolicy"])
	if err != nil {
		return parsed, err
	}

	parsed.redirectHostPolicy = redirectHostPolicy

	timeout, err := optionTimeout(opts["timeout"])
	if err != nil {
		return parsed, err
	}

	// Clamped, never widened: the check's timeout is the budget the scheduler
	// allocated, and a script must not be able to hold a job open past it.
	if timeout > 0 && timeout < parsed.timeout {
		parsed.timeout = timeout
	}

	return parsed, nil
}

// parseRedirectHostPolicy reads the `redirectHostPolicy` option value.
// Absent (nil) yields "" (the default, "any"); a non-string or an unknown
// string is rejected rather than silently treated as "any" — same reasoning
// as checkhttp's ValidateSpec, just checked at call time since a script's
// options are never validated offline. Pulled out of parseHTTPOptions to keep
// that function under the complexity linter's cap.
func parseRedirectHostPolicy(raw any) (string, error) {
	if raw == nil {
		return "", nil
	}

	policyStr, ok := raw.(string)
	if !ok {
		return "", errInvalidRedirectHostPolicy
	}

	switch policyStr {
	case "", redirectHostPolicyAny, redirectHostPolicySameHost:
		return policyStr, nil
	default:
		return "", errInvalidRedirectHostPolicy
	}
}

// clampRedirects keeps maxRedirects inside [0, maxRedirectsCap].
func clampRedirects(value int) int {
	if value < 0 {
		return 0
	}

	if value > maxRedirectsCap {
		return maxRedirectsCap
	}

	return value
}

// numericOption reads a JS number option, which goja exports as float64 or
// int64 depending on how it was written.
func numericOption(raw any) (float64, bool) {
	switch typed := raw.(type) {
	case float64:
		return typed, true
	case int64:
		return float64(typed), true
	case int:
		return float64(typed), true
	default:
		return 0, false
	}
}

// optionTimeout reads the `timeout` option: a duration string ("2s") or a
// number of milliseconds. Anything else is a script bug worth reporting rather
// than silently ignoring.
func optionTimeout(raw any) (time.Duration, error) {
	if raw == nil {
		return 0, nil
	}

	if str, ok := raw.(string); ok {
		parsed, err := time.ParseDuration(str)
		if err != nil {
			return 0, fmt.Errorf("invalid timeout %q: %w", str, err)
		}

		return parsed, nil
	}

	if millis, ok := numericOption(raw); ok {
		return time.Duration(millis) * time.Millisecond, nil
	}

	return 0, errInvalidTimeoutOption
}

// httpRequest performs an HTTP request and returns the result as a map. A nil
// jar means the stateless bare http.* behavior.
func (r *jsRuntime) httpRequest(
	jar *boundedJar, method, requestURL string, rawOpts map[string]any,
) map[string]any {
	// Count against sub-check limit
	if r.subCheckCount.Add(1) > int32(maxSubChecks) {
		return map[string]any{
			checkerdef.OutputKeyError: fmt.Sprintf("sub-check limit of %d exceeded", maxSubChecks),
		}
	}

	opts, err := r.parseHTTPOptions(rawOpts)
	if err != nil {
		return map[string]any{checkerdef.OutputKeyError: err.Error()}
	}

	var bodyReader io.Reader
	if opts.hasBody {
		bodyReader = strings.NewReader(opts.body)
	}

	req, err := http.NewRequestWithContext(r.execCtx, method, requestURL, bodyReader)
	if err != nil {
		return map[string]any{checkerdef.OutputKeyError: "failed to create request: " + err.Error()}
	}

	for headerName, headerVal := range opts.headers {
		req.Header.Set(headerName, headerVal)
	}

	// Recorded from inside CheckRedirect, which is called on the goroutine
	// running this request — the JS runtime is single-threaded and blocked in
	// client.Do while that happens, so a plain slice is safe here.
	redirects := make([]map[string]any, 0)

	// Same goroutine argument: the header names a cross-origin hop dropped,
	// and whether a cross-origin 307/308 was refused to keep the body home.
	var (
		dropped      []string
		bodyWithheld bool
	)

	client := &http.Client{
		Timeout:       opts.timeout,
		CheckRedirect: redirectPolicy(&opts, &redirects, &dropped, &bodyWithheld, r.redirectSecrets()),
		// the shared pooled HTTP/1.1 check transport when untunneled and no IP
		// version is pinned (js does not declare SupportsIPVersion) — the same
		// transport the http and prometheus checkers run on (spec 2026-09-28-04
		// replaced http.DefaultTransport's HTTP/2 there). When a dialer is
		// present the transport hands the raw host:port to it — no local
		// resolution — exactly like the http and prometheus checkers.
		//
		// Under an enforcing egress policy (spec 2026-09-25-19) the transport
		// dials through the guard instead: a script cannot reach a non-public
		// address, and the refusal comes back as the request's error.
		//
		// An AI authoring run holding real secrets also carries a host
		// allowlist: every request, redirects included, is checked against
		// it before it is sent.
		Transport: egress.HostAllowlistFrom(r.execCtx).RoundTripper(checkerdef.HTTPTransportFor(r.execCtx, false)),
	}

	if jar != nil {
		client.Jar = jar
	}

	start := time.Now()

	resp, err := client.Do(req)
	r.recordDroppedHeaders(dropped)
	r.redirectBodyWithheld = r.redirectBodyWithheld || bodyWithheld

	if err != nil {
		return map[string]any{checkerdef.OutputKeyError: "request failed: " + err.Error()}
	}

	defer func() { _ = resp.Body.Close() }()

	duration := time.Since(start)

	// Read body capped at 1MB — minus whatever socket reads already drew from
	// the shared payload pool, so the documented 1 MiB is one number for the
	// whole execution rather than one per transport.
	body, err := io.ReadAll(io.LimitReader(resp.Body, r.remainingPayload()))
	if err != nil {
		return map[string]any{
			jsKeyStatusCode:           resp.StatusCode,
			checkerdef.OutputKeyError: "failed to read body: " + err.Error(),
			jsKeyDuration:             duration.Milliseconds(),
		}
	}

	result := map[string]any{
		jsKeyStatusCode: resp.StatusCode,
		"body":          string(body),
		"headers":       responseHeaders(resp),
		"url":           finalURL(resp, requestURL),
		"redirects":     redirects,
		jsKeyDuration:   duration.Milliseconds(),
	}

	r.addResponseMarkers(result, dropped, bodyWithheld)

	return result
}

// addResponseMarkers sets the http.* response fields present only when they
// apply: tunneled, redirectDroppedHeaders and redirectBodyWithheld.
func (r *jsRuntime) addResponseMarkers(result map[string]any, dropped []string, bodyWithheld bool) {
	// Present only when true, so an untunneled response's shape is unchanged.
	if checkerdef.TunnelDialerFrom(r.execCtx) != nil {
		result[jsKeyTunneled] = true
	}

	addRedirectDroppedHeaders(result, dropped)

	if bodyWithheld {
		result[jsKeyRedirectBodyWithheld] = true
	}
}

// redirectPolicy builds the client's CheckRedirect: it records the chain and
// enforces followRedirects / maxRedirects.
//
// With following disabled it returns http.ErrUseLastResponse, which hands the
// 3xx itself back to the caller — Location intact — instead of an error. That
// is the OAuth case the spec is about: the 302 carrying `code=` IS the success
// signal, so it must be observable, and the chain stays empty because nothing
// was followed.
//
// A cross-origin hop never carries Referer, and a cross-origin 307/308 that
// would replay the request body is not followed either: the redirect response
// is returned and *bodyWithheld is set (checkerdef.ApplyRedirectHop, spec
// 2026-11-14-02).
func redirectPolicy(
	opts *httpOptions, redirects *[]map[string]any, dropped *[]string, bodyWithheld *bool,
	secrets map[string]string,
) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if !opts.followRedirects {
			return http.ErrUseLastResponse
		}

		if len(via) >= opts.maxRedirects {
			return fmt.Errorf("%w: %d", errTooManyRedirects, opts.maxRedirects)
		}

		// A header carrying a secret only goes to the original request's
		// origin (checkerdef.SameRedirectOrigin: same host, and the same
		// scheme and port or an http -> https upgrade). net/http strips just
		// Authorization/Cookie/WWW-Authenticate, and only cross-host.
		//
		// A script can encode a secret (base64, hex, percent-encoding) before
		// putting it in a header, which no value match recognizes (spec
		// 2026-11-13-05). So a check holding secrets sends only the generic
		// headers of redirectSafeHeaders past its origin, and the value match
		// still covers one of those carrying a raw secret.
		if len(via) > 0 {
			if hop := checkerdef.ApplyRedirectHop(via[0].URL, req); hop.CrossOrigin {
				*dropped = append(*dropped, stripRedirectHeaders(req.Header, secrets)...)

				if hop.WithholdBody {
					*bodyWithheld = true

					return http.ErrUseLastResponse
				}
			}
		}

		if req.Response != nil {
			*redirects = append(*redirects, map[string]any{
				jsKeyStatusCode: req.Response.StatusCode,
				"location":      req.Response.Header.Get("Location"),
			})
		}

		// redirectHostPolicy: same-host — refuse a hop whose host differs from
		// the PREVIOUS one. Checked here, before the request is ever built, so
		// a refused hop never reaches the transport (and therefore never
		// dials) at all.
		if opts.redirectHostPolicy == redirectHostPolicySameHost && len(via) > 0 {
			prevHost := via[len(via)-1].URL.Hostname()
			nextHost := req.URL.Hostname()

			if prevHost != nextHost {
				return fmt.Errorf("%w: %s -> %s", errRedirectHostMismatch, prevHost, nextHost)
			}
		}

		return nil
	}
}

// redirectSafeHeaders are the canonical names of the headers that never carry
// credentials: they follow a cross-origin hop even when the check has secrets.
// Referer is not one of them: net/http fills it with the previous URL, whose
// query can hold a secret, so checkerdef.ApplyRedirectHop removes it from
// every cross-origin hop, secrets or not (spec 2026-11-14-02).
//
//nolint:gochecknoglobals // read-only lookup table
var redirectSafeHeaders = map[string]bool{
	"Accept":          true,
	"Accept-Encoding": true,
	"Accept-Language": true,
	"Content-Type":    true,
	"User-Agent":      true,
	"Cache-Control":   true,
}

// stripRedirectHeaders deletes, before a cross-origin hop, every header that
// may carry a secret and returns the deleted names. Without secrets nothing
// can leak, so the headers are left alone. With secrets, every header outside
// redirectSafeHeaders goes, and so does a safe one whose value contains a raw
// secret.
// redirectSecrets is what a cross-origin redirect hop matches headers
// against: the check's `secrets`, plus the values its `${param:…}` /
// `${env:…}` references resolved to (spec 2026-11-15-01). A reference in env
// or in the script carries a real value once resolved, so a check holding one
// counts as holding secrets even with no `secrets` block. http.* always runs
// in this (host) process, isolated or not, so execCtx carries the values.
func (r *jsRuntime) redirectSecrets() map[string]string {
	refs := checkerdef.ResolvedReferenceValuesFrom(r.execCtx)
	if len(refs) == 0 {
		return r.config.Secrets
	}

	merged := make(map[string]string, len(r.config.Secrets)+len(refs))
	for key, value := range r.config.Secrets {
		merged[key] = value
	}

	// The keys only need to be distinct: the matching reads the values. A NUL
	// prefix cannot collide with a `secrets` key.
	for i, value := range refs {
		merged["\x00ref:"+strconv.Itoa(i)] = value
	}

	return merged
}

func stripRedirectHeaders(header http.Header, secrets map[string]string) []string {
	if len(secrets) == 0 {
		return nil
	}

	var removed []string

	for name, values := range header {
		if !redirectSafeHeaders[http.CanonicalHeaderKey(name)] || anyContainsSecret(values, secrets) {
			header.Del(name)

			removed = append(removed, http.CanonicalHeaderKey(name))
		}
	}

	return removed
}

func anyContainsSecret(values []string, secrets map[string]string) bool {
	for _, value := range values {
		if containsSecret(value, secrets) {
			return true
		}
	}

	return false
}

func containsSecret(value string, secrets map[string]string) bool {
	for _, secret := range secrets {
		if secret != "" && strings.Contains(value, secret) {
			return true
		}
	}

	return false
}

// recordDroppedHeaders keeps, for the check's output, the header names a
// cross-origin redirect hop dropped. The JS runtime is single-threaded.
func (r *jsRuntime) recordDroppedHeaders(names []string) {
	r.redirectDroppedHeaders = append(r.redirectDroppedHeaders, names...)
}

// addDroppedHeaders reports the dropped header names (never their values) as
// redirect_dropped_secret_headers, like the http checker does.
//
// It also reports redirect_body_withheld when a cross-origin 307/308 was
// refused to keep a request body on its origin.
func (r *jsRuntime) addDroppedHeaders(out map[string]any) {
	if len(r.redirectDroppedHeaders) > 0 {
		out[OutputKeyRedirectDroppedSecretHeaders] = dedupSorted(r.redirectDroppedHeaders)
	}

	if r.redirectBodyWithheld {
		out[OutputKeyRedirectBodyWithheld] = true
	}
}

// addRedirectDroppedHeaders sets the response's redirectDroppedHeaders, present
// only when a cross-origin hop dropped a header (names only).
func addRedirectDroppedHeaders(result map[string]any, dropped []string) {
	if len(dropped) > 0 {
		result[jsKeyRedirectDroppedHeaders] = dedupSorted(dropped)
	}
}

// dedupSorted returns the distinct names, sorted.
func dedupSorted(names []string) []string {
	out := slices.Clone(names)
	slices.Sort(out)

	return slices.Compact(out)
}

// responseHeaders converts response headers to a JS-friendly map: canonical
// (Go-canonicalized) keys, a bare string for a single value and an array for a
// repeated one.
func responseHeaders(resp *http.Response) map[string]any {
	out := make(map[string]any, len(resp.Header))

	for headerName, headerValues := range resp.Header {
		if len(headerValues) == 1 {
			out[headerName] = headerValues[0]

			continue
		}

		out[headerName] = headerValues
	}

	return out
}

// finalURL reports the URL the response actually came from — the last hop of a
// followed redirect chain, or the requested URL when nothing moved.
func finalURL(resp *http.Response, requestURL string) string {
	if resp.Request != nil && resp.Request.URL != nil {
		return resp.Request.URL.String()
	}

	return requestURL
}

// parseResult extracts status, metrics, and output from the JS return value.
func (r *jsRuntime) parseResult(val goja.Value, duration time.Duration) *checkerdef.Result {
	obj := val.ToObject(r.vm)
	if obj == nil {
		return &checkerdef.Result{
			Status:   checkerdef.StatusError,
			Duration: duration,
			Output:   r.buildOutput("script must return an object"),
		}
	}

	status := r.parseStatus(obj)

	var metrics map[string]any
	if metricsVal := obj.Get("metrics"); metricsVal != nil && !goja.IsUndefined(metricsVal) {
		metrics, _ = metricsVal.Export().(map[string]any)
		dropNonFinite(metrics)
	}

	output := r.buildOutputFromObj(obj)

	if r.invalidStatus != "" {
		output[logLevelError] = fmt.Sprintf("plugin returned an unknown status %q", r.invalidStatus)
	}

	return &checkerdef.Result{
		Status:   status,
		Duration: duration,
		Metrics:  metrics,
		Output:   output,
	}
}

// dropNonFinite removes the NaN and ±Infinity metrics a script computes from
// an undefined value (`Date.now() - undefined`): JSON cannot encode them, so
// one would make the whole result unstorable.
func dropNonFinite(metrics map[string]any) {
	for key, val := range metrics {
		if num, ok := val.(float64); ok && (math.IsNaN(num) || math.IsInf(num, 0)) {
			delete(metrics, key)
		}
	}
}

// finiteJSON returns val with every NaN or ±Infinity number, at any depth,
// replaced by nil (JSON null), for the same reason as dropNonFinite.
func finiteJSON(val any) any {
	switch typed := val.(type) {
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return nil
		}
	case map[string]any:
		for key, inner := range typed {
			typed[key] = finiteJSON(inner)
		}
	case []any:
		for i, inner := range typed {
			typed[i] = finiteJSON(inner)
		}
	}

	return val
}

// parseStatus extracts the status from the returned object.
func (r *jsRuntime) parseStatus(obj *goja.Object) checkerdef.Status {
	statusVal := obj.Get("status")
	if statusVal == nil || goja.IsUndefined(statusVal) {
		return checkerdef.StatusError
	}

	switch statusVal.String() {
	case "up":
		return checkerdef.StatusUp
	case "down":
		return checkerdef.StatusDown
	case "timeout":
		return checkerdef.StatusTimeout
	default:
		if r.config.PluginConfig != nil {
			// A plugin may also report warning or error; anything else is
			// flagged rather than silently mapped (spec 2026-10-17-05 §10).
			if status, ok := checkerdef.ParseStatus(statusVal.String()); ok {
				return status
			}

			r.invalidStatus = statusVal.String()
		}

		return checkerdef.StatusError
	}
}

// buildOutput creates an output map carrying an error message plus the console
// log. The key is always `error` — every caller reports a runtime-level
// failure, and a script's own output goes through buildOutputFromObj instead.
func (r *jsRuntime) buildOutput(value string) map[string]any {
	out := make(map[string]any)
	out[logLevelError] = truncateErrorText(value)

	if r.consoleBuf.Len() > 0 {
		out["console"] = r.consoleBuf.String()
	}

	r.addDroppedHeaders(out)
	r.addSteps(out)

	return out
}

// buildOutputFromObj merges the script's output field with console output.
func (r *jsRuntime) buildOutputFromObj(obj *goja.Object) map[string]any {
	out := make(map[string]any)

	if outputVal := obj.Get("output"); outputVal != nil && !goja.IsUndefined(outputVal) {
		if exported, ok := outputVal.Export().(map[string]any); ok {
			for key, val := range exported {
				out[key] = finiteJSON(val)
			}
		}
	}

	if r.consoleBuf.Len() > 0 {
		out["console"] = r.consoleBuf.String()
	}

	r.addDroppedHeaders(out)
	r.addSteps(out)

	return out
}

// errorTruncatedSuffix ends an error text cut at maxErrorOutput.
const errorTruncatedSuffix = "... (truncated)"

// truncateErrorText caps the error text stored with the result (spec
// 2026-11-02-01): a script can throw a string of tens of megabytes.
func truncateErrorText(text string) string {
	if len(text) <= maxErrorOutput {
		return text
	}

	cut := maxErrorOutput - len(errorTruncatedSuffix)
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}

	return text[:cut] + errorTruncatedSuffix
}
