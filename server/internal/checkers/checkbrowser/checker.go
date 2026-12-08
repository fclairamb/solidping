// Package checkbrowser provides headless Chrome browser monitoring checks.
package checkbrowser

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	neturl "net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/chromedp/cdproto"
	cdptarget "github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"

	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checkbrowser/config"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkersession"
)

const microsecondsPerMilli = 1000.0

// MaxScreenshotBytes caps a single capture (spec 2026-08-21-01).
//
// Deliberately far below files.MaxFileSize (25 MB). Captures are viewport-only
// at ViewportWidth x ViewportHeight (spec 2026-09-27-01), so a WebP of a real
// page is tens of KB; anything past 4 MiB is pathological and worth less than
// the storage and transfer it costs.
// An over-cap capture is DROPPED, never truncated — a half-written image is
// not an image, it is a corrupt file that renders as a broken icon three days
// later.
const MaxScreenshotBytes = 4 * 1024 * 1024

// screenshotTimeout time-boxes the capture. It is an alias for
// checkconfig.ScreenshotTimeout — see there for why 5s — kept as a
// package-local name because it is used throughout this file; the config
// package is where BrowserConfig.ExtraBudget shares the same number with the
// worker's execution-budget sizing (spec 2026-09-25-35).
const screenshotTimeout = checkconfig.ScreenshotTimeout

// ScreenshotFormat is the encoding EVERY capture in this process is taken in,
// and the value stamped on checkerdef.Screenshot.Format so the rest of the
// chain never has to guess (spec 2026-09-13-01).
//
// WebP, deliberately, and written down here because the previous format was
// folklore — the code said PNG, chromedp emitted JPEG, and the attachment
// store refused the result:
//
//   - 25-35% smaller than JPEG at equal visual quality, which keeps
//     MaxScreenshotBytes comfortable on busy pages. A PNG of the same viewport
//     is several times larger.
//   - Decoded by every browser that can open the dashboard, which is the only
//     consumer: the incident card's <img> and the signed download URL.
//   - It is on files.safeInlineMIME's allowlist, so it is served inline rather
//     than downloaded.
//
// It is a CONSTANT on purpose (resolved open question 1): a per-check
// `screenshotFormat` field would be a migration plus a form field plus an
// import/export round-trip for rope nobody asked for. The plumbing carries the
// format as a value all the same, so promoting this to a system parameter is a
// one-line follow-up.
const ScreenshotFormat = checkerdef.ImageFormatWebP

// ViewportWidth and ViewportHeight are the CSS-pixel size of every browser
// session's viewport, set before the first navigation (spec 2026-09-27-01).
//
// Nothing used to set one, so Chrome's headless default of 800x600 applied and
// pages laid out at a width many sites treat as tablet or mobile (the stored
// images were 785 px wide: 800 minus the scrollbar). 1280x800 is a common
// laptop size, lays a desktop site out as a desktop site, and — because every
// capture is viewport-only — is also exactly the size of every screenshot.
// Device scale factor 1 and not mobile, so one CSS pixel is one image pixel.
const (
	ViewportWidth  = 1280
	ViewportHeight = 800
)

// screenshotQuality is the lossy-encoder quality Page.captureScreenshot is
// driven with. Ignored by Chrome for PNG (lossless); 85 is the usual
// sweet spot for WebP, where the artifacts are invisible at the size an
// operator actually looks at a page screenshot.
const screenshotQuality = 85

// MaxConcurrentBrowsers caps simultaneous browser executions per worker
// process, on BOTH the remote and the exec path.
//
// Four, deliberately low: a browser execution is the most expensive check type
// there is (a tab, a renderer, tens of MB of RAM, seconds of wall clock), and
// the runner pool is sized for cheap I/O-bound probes — 25 concurrent tabs
// would either OOM the sidecar or make every one of them slow enough to time
// out. Waiting happens INSIDE the check's own timeout budget, so a saturated
// worker reports a timeout on the late check instead of silently queueing it.
const MaxConcurrentBrowsers = 4

// browserSlots is the semaphore behind MaxConcurrentBrowsers. Process-wide,
// because the resource it protects (the Chrome the whole process shares) is.
// Its own instance of the shared checkersession.Slots: the RDP checker has a
// separate one, and the two caps never share capacity.
//
//nolint:gochecknoglobals // process-wide concurrency cap, see MaxConcurrentBrowsers
var browserSlots = checkersession.NewSlots(MaxConcurrentBrowsers, ErrSlotTimeout)

// BrowserChecker implements the Checker interface for headless Chrome browser checks.
type BrowserChecker struct {
	// session replaces the real browser session, for tests only. Production
	// code always builds a zero-value BrowserChecker (the registry does), so
	// this is nil and runBrowser takes the real path. It is spliced in AFTER
	// the CDP pre-flight so a test still exercises the pre-flight it is meant
	// to be a positive control for.
	session func(
		ctx context.Context, cfg *BrowserConfig, start time.Time, metrics, output map[string]any,
	) *checkerdef.Result

	// screenshot replaces the real chromedp capture, for tests only. Nil in
	// production, where captureScreenshot delegates to Session.Screenshot —
	// the ONE capture this package makes, shared with the JS runtime's
	// page.screenshot(). It is a separate seam from `session` on purpose: a
	// test needs to drive the capture decision (opted in? failing? over cap?
	// errored?) without also having to fake a browser session that produces
	// the right verdict.
	screenshot func(ctx context.Context) (Capture, error)
}

// MaxTestRunBrowsers caps how many of the MaxConcurrentBrowsers slots test
// runs (POST …/checks/test-run, spec 2026-11-18-01) may hold at once, so a
// tenant looping test runs can never starve the scheduled browser checks of
// the node: they always keep MaxConcurrentBrowsers - MaxTestRunBrowsers slots.
const MaxTestRunBrowsers = 2

// testRunBrowserSlots is the test-run budget inside browserSlots. A test run
// takes one of these first, then a browserSlots slot; scheduled checks only
// ever touch browserSlots, so the way they wait is unchanged.
//
//nolint:gochecknoglobals // process-wide concurrency cap, see MaxTestRunBrowsers
var testRunBrowserSlots = checkersession.NewSlots(MaxTestRunBrowsers, ErrSlotTimeout)

type testRunKey struct{}

// WithTestRunBudget marks ctx as a test run's: every browser it opens counts
// against MaxTestRunBrowsers on top of MaxConcurrentBrowsers.
func WithTestRunBudget(ctx context.Context) context.Context {
	return context.WithValue(ctx, testRunKey{}, true)
}

// IsTestRun reports whether ctx was marked by WithTestRunBudget.
func IsTestRun(ctx context.Context) bool {
	marked, _ := ctx.Value(testRunKey{}).(bool)

	return marked
}

// acquireSlot waits for one of the MaxConcurrentBrowsers slots, giving up when
// the check's context (which already carries the check's timeout) is done. A
// test run's context first waits for one of the MaxTestRunBrowsers slots.
// The returned release must be called exactly once.
func acquireSlot(ctx context.Context) (func(), bool) {
	if !IsTestRun(ctx) {
		release, err := browserSlots.Acquire(ctx)

		return release, err == nil
	}

	releaseBudget, err := testRunBrowserSlots.Acquire(ctx)
	if err != nil {
		return nil, false
	}

	release, err := browserSlots.Acquire(ctx)
	if err != nil {
		releaseBudget()

		return nil, false
	}

	return func() {
		release()
		releaseBudget()
	}, true
}

// Type returns the check type identifier.
func (c *BrowserChecker) Type() checkerdef.CheckType {
	return checkerdef.CheckTypeBrowser
}

// Validate checks if the configuration is valid. Every rule lives in the light
// `config` sub-package so an offline validator (`sp checks validate`) can run it
// without linking this checker's execution client.
func (c *BrowserChecker) Validate(spec *checkerdef.CheckSpec) error {
	return checkconfig.ValidateSpec(spec)
}

// Execute performs the browser health check and returns the result.
func (c *BrowserChecker) Execute(
	ctx context.Context,
	config checkerdef.Config,
) (*checkerdef.Result, error) {
	cfg, err := checkerdef.AssertConfig[*BrowserConfig](config)
	if err != nil {
		return nil, err
	}

	timeout := cfg.ResolveTimeout()

	// TWO nested budgets, and the distinction is load-bearing.
	//
	// The SESSION bounds the browser itself and outlives the probe by exactly
	// the screenshot budget when a capture is configured, because the shot has
	// to be taken while the tab is still alive. The PROBE keeps the check's
	// own timeout exactly as it was, so a capture never buys the target extra
	// time to answer in.
	//
	// Both descend from the caller's ctx, so a worker shutdown still tears the
	// whole thing down — nothing here is ever detached from cancellation.
	sessionBudget := timeout
	if wantsCapture(ctx, cfg) {
		sessionBudget += screenshotTimeout
	}

	sessionCtx, cancelSession := context.WithTimeout(ctx, sessionBudget)
	defer cancelSession()

	probeCtx, cancelProbe := context.WithTimeout(sessionCtx, timeout)
	defer cancelProbe()

	start := time.Now()

	metrics := map[string]any{}
	output := map[string]any{
		"url": cfg.URL,
	}

	// The concurrency cap lives in openSession, around the whole session, and
	// its wait counts against the check's own timeout (probeCtx) — an
	// execution that never gets a slot reports a timeout rather than queueing
	// invisibly. See runBrowser's ErrSlotTimeout branch.
	result := c.runBrowser(sessionCtx, probeCtx, cfg, start, metrics, output)

	recordOutcome(result.Status)

	return result, nil
}

// recordOutcome feeds a finished execution back into the capability cache.
//
// StatusError from this checker is INFRASTRUCTURE by construction — every path
// that produces it is "no Chrome here" or "the CDP endpoint is not answering",
// never a target verdict — so it drops the capability immediately instead of
// waiting out the TTL. Up/down means a browser really ran, which refreshes it.
// A timeout says nothing either way and is left alone.
func recordOutcome(status checkerdef.Status) {
	switch status {
	case checkerdef.StatusError:
		MarkUnavailable()
	case checkerdef.StatusUp, checkerdef.StatusDown:
		MarkAvailable()
	case checkerdef.StatusRunning, checkerdef.StatusTimeout,
		checkerdef.StatusDegraded, checkerdef.StatusWarning:
	}
}

// runBrowser drives one execution, as a thin verdict layer over Session.
//
// sessionCtx bounds the BROWSER (probe timeout plus the screenshot budget);
// probeCtx bounds the PROBE (the check's own timeout, and the slot wait and
// pre-flight inside it). The session is opened on the former and driven on the
// latter, which is what leaves a live tab to photograph after a probe that
// timed out or failed.
func (c *BrowserChecker) runBrowser(
	sessionCtx context.Context,
	probeCtx context.Context,
	cfg *BrowserConfig,
	start time.Time,
	metrics map[string]any,
	output map[string]any,
) *checkerdef.Result {
	if c.session != nil {
		// The test seam is spliced in AFTER the CDP pre-flight, so a test that
		// fakes the session still exercises the pre-flight it is a positive
		// control for. openSession does the same pre-flight on the real path.
		if current := CurrentSettings(); current.Remote() {
			if err := probeCDP(probeCtx, current.CDPURL); err != nil {
				return infraResult(cdpUnreachableMessage(current.CDPURL, err), start, metrics, output)
			}
		}

		result := c.session(probeCtx, cfg, start, metrics, output)

		// No Session on this path, so there is nothing to capture FROM unless
		// the test also replaced the capture seam — which is exactly what a
		// screenshot test does. Without it the capture is refused rather than
		// reaching for a browser that was never opened.
		c.captureScreenshot(sessionCtx, cfg, result, nil)

		return result
	}

	// Under an enforcing egress policy the main host is pre-flighted here and
	// its approved address pinned for Chrome's resolver. A refusal is left to
	// Navigate, which runs the same pre-flight and reports it on the normal
	// failure path.
	pin, _ := preflightEgress(probeCtx, cfg.URL)

	session, err := openSessionPinned(sessionCtx, probeCtx, pin)
	if err != nil {
		if result, isSlotTimeout := checkersession.SlotTimeoutResult(err, start, metrics, output); isSlotTimeout {
			return result
		}

		// Everything else Open returns is infrastructure by construction:
		// StatusError, never StatusDown.
		return infraResult(err.Error(), start, metrics, output)
	}

	defer session.Close()

	result := c.navigateAndCheck(probeCtx, session, cfg, start, metrics, output)

	// Capture here, not inside the verdict paths: the session is still alive
	// (Close runs when this function returns), and this is the ONE place every
	// failing path funnels through — a new verdict branch cannot forget to
	// capture. sessionCtx is the budget that outlives the probe by exactly the
	// screenshot allowance; the session itself supplies the chromedp context.
	c.captureScreenshot(sessionCtx, cfg, result, session)

	return result
}

// captureScreenshot hangs an image of the failing page on the result, when the
// check opted in. Best-effort by construction: it runs AFTER the verdict is
// decided and mutates only Diagnostics, so no outcome of this function — a
// capture error, an over-cap image, a dead browser — can change whether the
// check is reported up or down. That is the whole safety argument, and it is
// why this is a void function with no error return to ignore.
func (c *BrowserChecker) captureScreenshot(
	ctx context.Context, cfg *BrowserConfig, result *checkerdef.Result, session *Session,
) {
	if result == nil || !shouldCapture(ctx, cfg, result.Status) {
		return
	}

	// ONE real capture path, with a seam in front of it: the default delegates
	// to Session.Screenshot — the same method the JS runtime's
	// page.screenshot() calls — rather than making a second chromedp.Run of
	// its own. The `screenshot` field stays a seam so a test can drive the
	// capture DECISION (opted in? failing? over cap? errored?) without having
	// to produce a real browser.
	capture := c.screenshot
	if capture == nil {
		if session == nil {
			return
		}

		capture = session.Screenshot
	}

	// A plain child of the still-live SESSION context.
	//
	// NEVER context.WithoutCancel here, however tempting: the common
	// capture-worthy failure is the check timing out, but detaching the
	// capture from the lifecycle chromedp manages lets it race the allocator's
	// teardown and panic the whole process. The session budget in Execute is
	// what guarantees there is time left on this context instead.
	shotCtx, cancel := context.WithTimeout(ctx, screenshotTimeout)
	defer cancel()

	// Captured BEFORE the attempt, not after: once capture returns an error
	// the context is very likely already expired, which would make every
	// starvation log read "0ms remaining" regardless of how much budget the
	// attempt actually started with. Logged as milliseconds-remaining AT THE
	// START, so a starved capture (this budget under a few hundred ms) reads
	// differently at a glance from a real CDP/infra failure (this budget
	// still close to screenshotTimeout) — spec 2026-09-25-35, the failure
	// mode this exists to make visible without a code read.
	budgetRemaining := time.Duration(-1)
	if deadline, ok := shotCtx.Deadline(); ok {
		budgetRemaining = time.Until(deadline)
	}

	shot, err := capture(shotCtx)
	if err != nil {
		// A page that closed or crashed before the shot is the monitored
		// page's doing, not a CDP/infra failure: logged at INFO so it does not
		// read as a worker fault in the pod logs.
		detached := pageDetached(err)

		level := slog.LevelWarn
		if detached {
			level = slog.LevelInfo
		}

		slog.Log(ctx, level, "browser check: screenshot capture failed",
			"url", cfg.URL, "error", err, "budget_remaining_ms", budgetRemaining.Milliseconds(),
			"page_detached", detached)
		setScreenshotError(result, CaptureErrorMessage(err, budgetRemaining))

		return
	}

	if shot.Empty() {
		setScreenshotError(result, "the capture returned an empty image")

		return
	}

	if len(shot.Image) > MaxScreenshotBytes {
		slog.WarnContext(ctx, "browser check: screenshot dropped, over cap",
			"url", cfg.URL, "bytes", len(shot.Image), "cap", MaxScreenshotBytes)
		setScreenshotError(result, OverCapMessage(len(shot.Image)))

		return
	}

	if result.Diagnostics == nil {
		result.Diagnostics = &checkerdef.Diagnostics{}
	}

	result.Diagnostics.ScreenshotError = ""
	result.Diagnostics.Screenshot = &checkerdef.Screenshot{
		Image:      shot.Image,
		Format:     shot.Format,
		CapturedAt: time.Now(),
	}
}

// setScreenshotError records why an attempted capture produced no image
// (spec 2026-09-27-01). Diagnostics only, like the capture itself, so it can
// never change the verdict.
func setScreenshotError(result *checkerdef.Result, reason string) {
	if result.Diagnostics == nil {
		result.Diagnostics = &checkerdef.Diagnostics{}
	}

	result.Diagnostics.ScreenshotError = reason
}

// CaptureErrorMessage turns a failed capture into the sentence an operator
// reads after "The capture failed:". A deadline is spelled out, with the
// budget the attempt started with when it is known (budget > 0), because
// "context deadline exceeded" says nothing about which deadline. Shared with
// the JS runtime's page.screenshot(), which passes 0.
func CaptureErrorMessage(err error, budget time.Duration) string {
	if errors.Is(err, context.DeadlineExceeded) {
		if budget > 0 {
			return fmt.Sprintf("the capture timed out after %s", budget.Round(100*time.Millisecond))
		}

		return "the capture timed out"
	}

	if pageDetached(err) {
		return "the page was closed or crashed before the capture"
	}

	return err.Error()
}

// cdpServerError is the JSON-RPC "server error" code Chrome answers with when
// a command targets a session whose page is gone.
const cdpServerError = -32000

// pageDetached reports whether a CDP command failed because its page was no
// longer attached: the tab closed itself, crashed, or the target went away
// before the command ran. Chrome reports it as -32000 "Not attached to an
// active page" (or "Session with given id not found").
func pageDetached(err error) bool {
	var cdpErr *cdproto.Error
	if !errors.As(err, &cdpErr) || cdpErr.Code != cdpServerError {
		return false
	}

	return strings.Contains(cdpErr.Message, "Not attached to an active page") ||
		strings.Contains(cdpErr.Message, "Session with given id not found")
}

// OverCapMessage is the ScreenshotError of a capture dropped over
// MaxScreenshotBytes. Shared with the JS runtime.
func OverCapMessage(size int) string {
	return fmt.Sprintf("the image was %d bytes, over the %d-byte limit", size, MaxScreenshotBytes)
}

// wantsCapture reports whether this execution may take a screenshot at all:
// the check opted into failure captures, or the run is an on-demand capture
// (spec 2026-09-25-34). It sizes the session budget before the verdict
// exists, and is built on cfg.ExtraBudget so this and the worker's execution
// -budget sizing (checkworker.resolveExtraBudget, spec 2026-09-25-35) can
// never drift apart — both ask the same question through the same method.
func wantsCapture(ctx context.Context, cfg *BrowserConfig) bool {
	return cfg.ExtraBudget(checkerdef.ForcedCapture(ctx)) > 0
}

// shouldCapture is the capture decision once the verdict is known.
//
// An on-demand capture ("Capture now") is kept whatever the verdict except
// StatusError, which from this checker means there was no browser and so no
// page to photograph. Otherwise the opt-in failure rule applies unchanged.
func shouldCapture(ctx context.Context, cfg *BrowserConfig, status checkerdef.Status) bool {
	if checkerdef.ForcedCapture(ctx) {
		return status != checkerdef.StatusError
	}

	return cfg.Screenshot && capturableStatus(status)
}

// capturableStatus reports whether a verdict is worth a screenshot.
//
// StatusError is excluded on purpose: from this checker it means "no browser
// to drive" (Chrome missing, CDP endpoint unreachable), so there is no page to
// photograph and the attempt would only log noise. Down and Timeout are the
// two verdicts where a real tab really did look at the target.
func capturableStatus(status checkerdef.Status) bool {
	return status == checkerdef.StatusDown || status == checkerdef.StatusTimeout
}

// CapturableStatus is capturableStatus for callers outside this package — the
// JS runtime, which lets a SCRIPT decide when to shoot but keeps the capture
// only for the verdicts a browser check would have kept it for (spec
// 2026-09-12-06 §5). Sharing the predicate is what keeps storage, retention
// and the incident card unchanged.
func CapturableStatus(status checkerdef.Status) bool {
	return capturableStatus(status)
}

// errNoBrowserAllocated marks a capture skipped because no browser was ever
// attached to the context. See browserWasAllocated for why that is not merely
// pointless but dangerous.
var errNoBrowserAllocated = errors.New("no browser was allocated for this execution")

// browserWasAllocated reports whether a browser is actually attached to this
// chromedp context.
//
// This guard is NOT an optimization — it prevents a crash that takes the whole
// server down. chromedp's `Run` funnels through `initContextBrowser`, which
// calls `Allocator.Allocate` **whenever `c.Browser == nil`**, and
// `ExecAllocator.Allocate` in turn arms a goroutine that does
// `close(c.allocated)` once the Chrome process exits.
//
// So when the probe's own Run fails AFTER that goroutine is armed but BEFORE
// `c.Browser` is set — a Chrome that starts and then fails its CDP handshake,
// which is exactly what a sandbox-restricted CI runner produces — the context
// is left with a nil Browser and an already-closing `allocated` channel. A
// second Run on it allocates again and closes that channel a second time:
//
//	panic: close of closed channel
//	chromedp.(*ExecAllocator).Allocate.func2()
//
// That panic happens on a goroutine chromedp owns, so no recover() of ours can
// contain it. Not calling Run at all is the only reliable defense, and it
// costs nothing real: a context with no browser has no page worth capturing.
func browserWasAllocated(ctx context.Context) bool {
	chromeCtx := chromedp.FromContext(ctx)

	return chromeCtx != nil && chromeCtx.Browser != nil
}

// allocator builds the chromedp allocator for the configured backend: a remote
// one against the long-lived Chrome when a CDP URL is set, the historical exec
// allocator otherwise.
func allocator(
	ctx context.Context, current Settings, pin *hostPin, proxy *egressProxy, env *envProxy,
	launch *launchRecorder,
) (context.Context, context.CancelFunc) {
	if current.Remote() {
		return chromedp.NewRemoteAllocator(ctx, current.CDPURL)
	}

	// Copy before appending: DefaultExecAllocatorOptions is a package-level
	// array and appending to a full slice of it would write into it.
	opts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	opts = append(opts, chromedp.WSURLReadTimeout(chromeStartTimeout))
	if launch != nil {
		opts = append(opts, chromedp.ModifyCmdFunc(launch.record))
	}
	// The sandbox stays on unless the operator turned it off (see
	// sandboxExecFlags). chromedp's defaults already carry
	// disable-dev-shm-usage.
	for name, value := range sandboxExecFlags(current) {
		opts = append(opts, chromedp.Flag(name, value))
	}
	if current.ChromePath != "" {
		opts = append(opts, chromedp.ExecPath(current.ChromePath))
	}

	// Egress: this Chrome is started for this check only, so the policy is
	// set on its command line (see egressExecFlags).
	for name, value := range egressExecFlags(pin, proxy) {
		opts = append(opts, chromedp.Flag(name, value))
	}

	// The environment's proxy (spec 2026-12-01-01), only when the guarded
	// egress proxy is not in use: the two are never chained.
	if proxy == nil {
		for name, value := range envProxyExecFlags(env) {
			opts = append(opts, chromedp.Flag(name, value))
		}
	}

	return chromedp.NewExecAllocator(ctx, opts...)
}

// sandboxExecFlags is the sandbox half of an exec Chrome's command line:
// nothing by default, --no-sandbox only when the operator set
// SP_CHECKERS_BROWSER_NO_SANDBOX. A browser check loads arbitrary pages, so
// dropping the sandbox on a host install or an agent machine would hand a
// renderer exploit the process's user. The -chrome image needs no setting:
// its /usr/local/bin/chrome wrapper passes --no-sandbox itself.
func sandboxExecFlags(current Settings) map[string]any {
	if !current.NoSandbox {
		return nil
	}

	return map[string]any{"no-sandbox": true}
}

// envProxyExecFlags is the command-line flags of the environment's proxy for
// a Chrome this process starts (spec 2026-12-01-01): never credentials,
// which Chrome cannot take there.
func envProxyExecFlags(env *envProxy) map[string]any {
	if env == nil {
		return nil
	}

	flags := map[string]any{"proxy-server": env.rules}
	if env.bypass != "" {
		flags["proxy-bypass-list"] = env.bypass
	}

	return flags
}

// webRTCIPHandlingPolicy is the WebRTC IP handling policy of an enforcing
// Chrome (spec 2026-11-20-01). WebRTC does not go through an HTTP proxy: under
// Chrome's default policy ICE sends its STUN checks straight over UDP, to any
// IP literal a page names, around the guarded proxy. disable_non_proxied_udp
// forbids every UDP socket that does not go through the proxy, and Chrome's
// HTTP proxy cannot carry UDP, so WebRTC is left with TURN over TCP through
// the proxy, which the guard judges like any other connection.
const webRTCIPHandlingPolicy = "disable_non_proxied_udp"

// egressExecFlags is the command-line flags the egress policy adds to a
// Chrome this process starts for one check (specs 2026-09-25-19,
// 2026-11-19-04 and 2026-11-20-01).
//
// Under an enforcing policy (proxy set), every connection goes through the
// session's guarded proxy, Chrome's own resolver knows the ONE address the
// pre-flight approved for the main host and NOTHING else (whatever would not
// go through the proxy cannot resolve a name either), and WebRTC may not send
// UDP around the proxy. Without a proxy, only the pin applies.
func egressExecFlags(pin *hostPin, proxy *egressProxy) map[string]any {
	if proxy == nil {
		if pin == nil {
			return nil
		}

		return map[string]any{"host-resolver-rules": pin.resolverRule()}
	}

	flags := map[string]any{
		"proxy-server":        proxy.URL(),
		"proxy-bypass-list":   egressProxyBypassList,
		"host-resolver-rules": egressResolverRules(pin, proxy.host()),
	}

	if !omitWebRTCPolicyFlags.Load() {
		// Both spellings, each read by one build and ignored by the
		// other (checked against a loopback STUN listener on 2026-11-20):
		// desktop Chrome reads --webrtc-ip-handling-policy, chromedp's
		// headless-shell only --force-webrtc-ip-handling-policy.
		flags["force-webrtc-ip-handling-policy"] = webRTCIPHandlingPolicy
		flags["webrtc-ip-handling-policy"] = webRTCIPHandlingPolicy
	}

	return flags
}

// omitWebRTCPolicyFlags is a test seam: set, a Chrome this process starts
// lacks the WebRTC IP handling policy, the way a remote sidecar whose
// manifest predates spec 2026-11-20-01 does. Nothing outside tests sets it.
var omitWebRTCPolicyFlags atomic.Bool //nolint:gochecknoglobals // test seam, see the doc above

// egressResolverRules is the deny-by-default --host-resolver-rules of an
// enforcing session: the pinned navigation host maps to its approved
// address, the proxy's own address is left alone, every other host maps to
// ~NOTFOUND. Chrome takes the first MAP that matches and applies EXCLUDE
// before any MAP.
func egressResolverRules(pin *hostPin, proxyHost string) string {
	rules := make([]string, 0, 3)

	if pin != nil {
		rules = append(rules, pin.resolverRule())
	}

	rules = append(rules, "MAP * ~NOTFOUND")

	if proxyHost != "" {
		rules = append(rules, "EXCLUDE "+proxyHost)
	}

	return strings.Join(rules, ", ")
}

// proxyReachableFrom reports whether the browser of these settings can reach
// a proxy listening on this process's loopback: always for a Chrome started
// here, and for a remote one only when its CDP endpoint is on the loopback
// too (the Kubernetes sidecar shares the pod's network namespace). A remote
// Chrome elsewhere falls back to watchEgress alone.
func proxyReachableFrom(current Settings) bool {
	if !current.Remote() {
		return true
	}

	parsed, err := neturl.Parse(current.CDPURL)
	if err != nil {
		return false
	}

	host := parsed.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}

	ip := net.ParseIP(host)

	return ip != nil && ip.IsLoopback()
}

// chromeStartTimeout is how long a freshly launched Chrome has to print its
// DevTools URL before chromedp gives up with "websocket url timeout reached".
// It is chromedp's own default, made explicit because that timeout is separate
// from every context deadline and so is invisible from the caller's budget.
// A package variable only so the live tests can widen it on a starved machine.
//
//nolint:gochecknoglobals // tunable by the live tests only; production never writes it
var chromeStartTimeout = 20 * time.Second

// browserContext opens the per-execution browser context.
//
// On the remote path that is a fresh ISOLATED (incognito) browser context plus
// its tab, disposed when this context is canceled — so consecutive checks on
// one long-lived Chrome never share cookies, storage or a service worker. The
// exec path allocates its own short-lived process, so its default context is
// already isolated.
func browserContext(
	allocCtx context.Context, current Settings, proxy *egressProxy, env *envProxy,
) (context.Context, context.CancelFunc) {
	if current.Remote() {
		var contextOpts []chromedp.CreateBrowserContextOption

		// A shared Chrome cannot take per-check flags, but each isolated
		// context can be given its own proxy: the guarded egress proxy under
		// an enforcing policy, else the environment's (spec 2026-12-01-01).
		switch {
		case proxy != nil:
			contextOpts = append(contextOpts,
				func(p *cdptarget.CreateBrowserContextParams) *cdptarget.CreateBrowserContextParams {
					return p.WithProxyServer(proxy.URL()).WithProxyBypassList(egressProxyBypassList)
				})
		case env != nil:
			contextOpts = append(contextOpts,
				func(params *cdptarget.CreateBrowserContextParams) *cdptarget.CreateBrowserContextParams {
					params = params.WithProxyServer(env.rules)
					if env.bypass != "" {
						params = params.WithProxyBypassList(env.bypass)
					}

					return params
				})
		}

		return chromedp.NewContext(allocCtx,
			append(chromedpLogOptions(slog.Default()), chromedp.WithNewBrowserContext(contextOpts...))...)
	}

	return chromedp.NewContext(allocCtx, chromedpLogOptions(slog.Default())...)
}

// infraResult is the shape of "we could not run a browser at all". StatusError,
// never StatusDown: the target was never contacted, so calling it down would
// page a customer for our own outage.
func infraResult(
	message string, start time.Time, metrics, output map[string]any,
) *checkerdef.Result {
	output["error"] = message

	return &checkerdef.Result{
		Status:   checkerdef.StatusError,
		Duration: time.Since(start),
		Metrics:  metrics,
		Output:   output,
	}
}

// navigateAndCheck is the verdict layer: navigate, optionally wait for the
// configured selector, then optionally match the keyword. Every browser
// interaction goes through Session, which is the same code path the JS
// runtime's `browser` global drives.
func (c *BrowserChecker) navigateAndCheck(
	ctx context.Context,
	session *Session,
	cfg *BrowserConfig,
	start time.Time,
	metrics map[string]any,
	output map[string]any,
) *checkerdef.Result {
	navStart := time.Now()

	nav, err := session.Navigate(ctx, cfg.URL)
	if err != nil {
		return c.handleBrowserError(ctx, err, start, metrics, output)
	}

	if cfg.WaitSelector != "" {
		if waitErr := session.WaitVisible(ctx, cfg.WaitSelector); waitErr != nil {
			return c.handleBrowserError(ctx, waitErr, start, metrics, output)
		}
	}

	// load_time_ms spans the navigation AND the selector wait, exactly as it
	// did when both were one chromedp.Run.
	metrics["load_time_ms"] = durationMs(time.Since(navStart))

	output["title"] = nav.Title

	if cfg.Keyword != "" {
		return c.checkKeyword(ctx, session, cfg, start, metrics, output)
	}

	metrics["total_time_ms"] = durationMs(time.Since(start))

	return &checkerdef.Result{
		Status:   checkerdef.StatusUp,
		Duration: time.Since(start),
		Metrics:  metrics,
		Output:   output,
	}
}

func (c *BrowserChecker) checkKeyword(
	ctx context.Context,
	session *Session,
	cfg *BrowserConfig,
	start time.Time,
	metrics map[string]any,
	output map[string]any,
) *checkerdef.Result {
	bodyText, err := session.Text(ctx, "body")
	if err != nil {
		output["error"] = "failed to read page text: " + err.Error()

		return &checkerdef.Result{
			Status:   checkerdef.StatusDown,
			Duration: time.Since(start),
			Metrics:  metrics,
			Output:   output,
		}
	}

	found := strings.Contains(bodyText, cfg.Keyword)
	if cfg.InvertKeyword {
		found = !found
	}

	output["keywordFound"] = found
	metrics["total_time_ms"] = durationMs(time.Since(start))

	if !found {
		output["error"] = "keyword check failed"

		return &checkerdef.Result{
			Status:   checkerdef.StatusDown,
			Duration: time.Since(start),
			Metrics:  metrics,
			Output:   output,
		}
	}

	return &checkerdef.Result{
		Status:   checkerdef.StatusUp,
		Duration: time.Since(start),
		Metrics:  metrics,
		Output:   output,
	}
}

func (c *BrowserChecker) handleBrowserError(
	ctx context.Context,
	err error,
	start time.Time,
	metrics map[string]any,
	output map[string]any,
) *checkerdef.Result {
	if ctx.Err() != nil {
		output["error"] = "browser check timed out"
		// Say why when the page never got a response (spec 2026-12-01-01):
		// "timed out" alone hides a firewall dropping a direct connection or
		// a proxy that never answered.
		if errors.Is(err, ErrNavigationNotConnected) {
			output["error"] = "browser check timed out: " + err.Error()
		}

		return &checkerdef.Result{
			Status:   checkerdef.StatusTimeout,
			Duration: time.Since(start),
			Metrics:  metrics,
			Output:   output,
		}
	}

	errMsg := err.Error()

	// Infrastructure faults, both paths: no browser to drive. StatusError, so
	// the failure reads as ours and never as the target's. Open already
	// classified everything that can go wrong BEFORE the first action (a
	// missing binary, an unreachable endpoint); what is left here is the
	// sidecar dying MID-run, which Infra recognizes.
	if Infra(err) {
		current := CurrentSettings()
		if current.Remote() {
			return infraResult(
				"lost the remote Chrome (CDP) connection to "+current.CDPURL+": "+errMsg+
					" — check that the headless-shell sidecar is running and reachable",
				start, metrics, output,
			)
		}

		return infraResult("lost the connection to the browser: "+errMsg, start, metrics, output)
	}

	output["error"] = errMsg

	return &checkerdef.Result{
		Status:   checkerdef.StatusDown,
		Duration: time.Since(start),
		Metrics:  metrics,
		Output:   output,
	}
}

func durationMs(d time.Duration) float64 {
	return float64(d.Microseconds()) / microsecondsPerMilli
}

// isChromeMissingError recognizes the exec allocator failing because there is
// no binary to run. Matched on the message because chromedp wraps os/exec's
// error without a typed sentinel.
func isChromeMissingError(errMsg string) bool {
	return strings.Contains(errMsg, "exec") ||
		strings.Contains(errMsg, "not found") ||
		strings.Contains(errMsg, "no such file")
}

// isCDPTransportError recognizes the remote allocator failing to reach or keep
// the connection to the browser, as opposed to the page failing to load.
//
// This is the load-bearing half of the remote path's status mapping: the
// pre-flight already catches an endpoint that is down before the run starts, so
// this covers the sidecar dying MID-run, which would otherwise surface as a
// navigation error and be reported as the target being down.
func isCDPTransportError(errMsg string) bool {
	for _, marker := range []string{
		"connection refused",
		"connection reset",
		"websocket",
		"could not dial",
		"failed to modify wsURL",
		"use of closed network connection",
		"unexpected EOF",
		"EOF",
		"no such host",
		"i/o timeout",
		"broken pipe",
	} {
		if strings.Contains(errMsg, marker) {
			return true
		}
	}

	return false
}
