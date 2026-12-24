package agents

import (
	"encoding/json"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/plugins/protocol"
	"github.com/fclairamb/solidping/server/internal/sysinfo"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
	"github.com/fclairamb/solidping/server/internal/version"
)

// ProtocolVersion is announced in the `hello` frame so agents can detect
// incompatible server upgrades and force a clean reconnect.
const ProtocolVersion = 1

// MinSupportedAgentVersion is the oldest agent release the server still
// serves in full. Raised only when a compatibility shim for older agents is
// removed, and never past a release less than 30 days old: see
// wiki/conventions/agent-compatibility.md. An agent below it is still
// accepted (the server only refuses a connection on a ProtocolVersion break);
// it is flagged "Unsupported" in the dashboard and logged once per connection.
const MinSupportedAgentVersion = "0.41.0"

// MinAgentVersion is the version below which an agent is "outdated": it is
// flagged in the dashboard, the org's admins are mailed once, and the agent
// logs an error on connect. It is independent of the compatibility floor
// MinSupportedAgentVersion (never below it, see the invariant test), so it can
// be raised without removing any shim. Nothing is refused (issue #1177 part A).
//
// 0.62.0 is the first release whose agents generate hybrid (post-quantum)
// sealing keys and convert their classic one (issue #1177 part C).
const MinAgentVersion = "0.62.0"

// HeaderBootID carries the agent's boot ID on a signed reconnect, which has
// no frame of its own (the enroll frame carries it as BootID). See
// ClientFrame.BootID. Not covered by the reconnect signature: the worst a
// forged value does is free the agent's own leases early.
const HeaderBootID = "X-Sp-Agent-Boot-Id"

// Client -> server frame types.
const (
	MsgTypeEnroll = "enroll"
	MsgTypeClaim  = "claim"
	MsgTypeResult = "result"
	// MsgTypeDescribe says what the agent is (Device, Software, Version,
	// CheckTypes, Capabilities), and carries the other reports of a first claim
	// (Runtime, System, Pool). It is the first frame an agent sends on every
	// connection, and it is sent again when something in it changes. Only to a
	// server whose identity hello carries AcceptsDescription. No answer, unless
	// it is an `error`.
	MsgTypeDescribe = "describe"
	// MsgTypeRotateKey asks the server to replace the agent's sealing key by
	// NewSealingPublicKey (issue #1177 part B). The server answers `ack` when
	// it already is the current key, a rotate-key-challenge, or an `error`
	// with one of the Rotation* codes.
	MsgTypeRotateKey = "rotate-key"
	// MsgTypeRotateKeyProof answers a rotate-key-challenge: the values sealed
	// to the current and to the new key (CurrentAnswer, NewAnswer).
	MsgTypeRotateKeyProof = "rotate-key-proof"
)

// Server -> client frame types.
const (
	MsgTypeHello         = "hello"
	MsgTypeEnrolled      = "enrolled"
	MsgTypeJobs          = "jobs"
	MsgTypeAck           = "ack"
	MsgTypeError         = "error"
	MsgTypeJobsAvailable = "jobs-available"
	// MsgTypeTasksAvailable tells the agent there may be worker tasks to
	// claim (spec 2026-12-19-01). Kinds, when set, names the kinds with work;
	// absent means any kind. A nudge, never a count: the claim stays the
	// authority. An agent claims worker tasks only after one, once the
	// identity hello carried SignalsTasks.
	MsgTypeTasksAvailable = "tasks-available"
	// MsgTypeUploadRequest asks the agent to upload a binary capture it is
	// holding (spec 2026-08-21-05). It is the server's half of the split the
	// JSON control channel forces: the result frame carries only a marker
	// naming the agent's own cache slot, and THIS frame — emitted only when
	// that result opened or reopened an incident — names the topic to POST the
	// bytes to.
	//
	// UNSOLICITED AND UNCORRELATED: it carries no ID, expects no response on
	// the socket, and an agent that does not understand it ignores it. That is
	// what makes it safe to add to a protocol whose agents upgrade on their own
	// schedule.
	MsgTypeUploadRequest = "upload-request"
	// MsgTypeTraceRequest asks the agent to RUN an MTR-style path trace and
	// upload the resulting capture (spec 2026-08-21-10).
	//
	// It differs from MsgTypeUploadRequest in one important way: there is no
	// capture waiting in the agent's cache. The trace has not happened yet, and
	// it has to happen ON THE AGENT because the agent's path to the target is
	// the one that failed — a trace run on the master would describe a route
	// the probe never took.
	//
	// UNSOLICITED AND UNCORRELATED, exactly like the upload request: no id, no
	// response on the socket, and an agent that predates it ignores it.
	MsgTypeTraceRequest = "trace-request"
	// MsgTypeUpgrade asks the agent to restart on the server's version (spec
	// 2026-11-22-04): it stops claiming, finishes its in-flight jobs, closes
	// the socket and exits 0, so its supervisor (kubelet with
	// imagePullPolicy: Always, a compose updater) starts it again on the
	// image the server's registry now resolves `current` to.
	//
	// UNSOLICITED AND UNCORRELATED, like the two frames above: an agent that
	// predates it ignores it, which is what keeps the rollout order free.
	MsgTypeUpgrade = "upgrade"
	// MsgTypeRotateKeyChallenge answers a rotate-key frame (correlated by
	// ID): one value sealed to the agent's current sealing key, one to the
	// new key (CurrentChallenge, NewChallenge). The agent proves it holds
	// both with a rotate-key-proof within RotationChallengeTTL.
	MsgTypeRotateKeyChallenge = "rotate-key-challenge"
	// MsgTypeRotateKeyRequest asks the agent to rotate its sealing key (an
	// admin asked for it). UNSOLICITED AND UNCORRELATED: it is only sent to
	// an agent reporting RotateKeyCapability.
	MsgTypeRotateKeyRequest = "rotate-key-request"
)

// RotateKeyCapability is what an agent able to rotate its sealing key
// reports: its keys file is writable (an agent started with SP_AGENT_KEYS
// cannot save a new identity, its operator runs `solidping agent keys rotate`).
const RotateKeyCapability = "rotate-key"

// RotationChallengeTTL is how long the server waits for a rotate-key-proof.
const RotationChallengeTTL = 60 * time.Second

// Error codes of a refused sealing key rotation (issue #1177 part B).
const (
	// RotationInvalidKey is a new key that is not an age recipient of a
	// supported kind.
	RotationInvalidKey = "ROTATION_INVALID_KEY"
	// RotationInProgress is a rotation while blobs still list the agent's
	// previous key: their re-wrap has not finished.
	RotationInProgress = "ROTATION_IN_PROGRESS"
	// RotationWeakerKey is a new key weaker than the current one.
	RotationWeakerKey = "ROTATION_WEAKER_KEY"
	// RotationDuplicateKey is a new key equal to another live agent's key, a
	// region key of the organization (current or retired), or a key this
	// agent already used.
	RotationDuplicateKey = "ROTATION_DUPLICATE_KEY"
	// RotationNoChallenge is a proof without a pending challenge, or after
	// it expired.
	RotationNoChallenge = "ROTATION_NO_CHALLENGE"
	// RotationInvalidProof is a proof that does not open both challenges.
	RotationInvalidProof = "ROTATION_INVALID_PROOF"
	// RotationConflict is a rotation another one overtook: the current key
	// changed meanwhile.
	RotationConflict = "ROTATION_CONFLICT"
)

// SealingFingerprints are the agent's sealing key fingerprints the server
// holds, on the identity hello: the current one, and the previous one while
// a blob still lists it. An agent drops an older identity only when neither
// names it.
type SealingFingerprints struct {
	Current  string `json:"current,omitempty"`
	Previous string `json:"previous,omitempty"`
	// Next is a hybrid key registered while the agent's per-agent region
	// still seals to classic keys (issue #1177 part C): it becomes current
	// when the region switches. The agent keeps the identity and does not
	// send rotate-key for it again.
	Next string `json:"next,omitempty"`
}

// SealingKindHybrid is the sealingKinds entry of a server that seals to
// hybrid (post-quantum) keys (issue #1177 part C).
const SealingKindHybrid = "mlkem768x25519"

// SealingKeyClassicCode refuses the enrollment of an agent that sent a
// classic (X25519) sealing key: it is too old to generate a hybrid one
// (issue #1177 part C). Already enrolled agents keep reconnecting.
const SealingKeyClassicCode = "SEALING_KEY_CLASSIC"

// ClientFrame is the envelope every agent->server frame decodes into. Fields
// irrelevant to the frame's type are left zero.
type ClientFrame struct {
	Type string `json:"type"`
	// ID is the correlation id echoed on the response frame.
	ID string `json:"id,omitempty"`

	// enroll (the agent's name); set-parameter (the parameter's name)
	Name             string `json:"name,omitempty"`
	Ed25519PublicKey string `json:"ed25519PublicKey,omitempty"`
	X25519PublicKey  string `json:"x25519PublicKey,omitempty"`
	// BootID is a random ID the agent generates once per process (spec
	// 2026-11-14-03), sent here on enroll and in HeaderBootID on reconnect.
	// The server frees the agent's check-job leases when it changes: a new
	// process cannot finish the runs the old one leased. OPTIONAL: an older
	// agent omits it and its leases wait for expiry, as before.
	BootID string `json:"bootId,omitempty"`

	// set-parameter: the value to set (parameters.go).
	Value json.RawMessage `json:"value,omitempty"`

	// rotate-key
	NewSealingPublicKey string `json:"newSealingPublicKey,omitempty"`
	// rotate-key-proof
	CurrentAnswer string `json:"currentAnswer,omitempty"`
	NewAnswer     string `json:"newAnswer,omitempty"`

	// claim
	MaxJobs int `json:"maxJobs,omitempty"`
	// MaxSlowJobs caps the slow-lane jobs of this claim: what the agent's
	// pool leaves to slow checks once its fast-lane reserve and the slow
	// checks it is running are set aside (spec 2026-07-01-03 D3). The server
	// claims slow jobs first up to it, then fast jobs in the rest of MaxJobs,
	// exactly as for an in-process worker. A pointer, as 0 is a real answer
	// (no slow job now). OPTIONAL: an older agent omits it and its claims mix
	// the lanes without a cap; an older server ignores it.
	MaxSlowJobs *int   `json:"maxSlowJobs,omitempty"`
	CheckUID    string `json:"checkUid,omitempty"`
	// Capabilities is the agent's self-reported capability set — the names of
	// what it CAN do, today the egress families it self-probed (specs
	// 2026-08-15-11, 2026-08-16-02). Reported on the claim frame because that
	// is the agent's real heartbeat — WSBackend.Heartbeat is a no-op and the
	// server refreshes liveness from frames.
	//
	// OPTIONAL ON BOTH SIDES, AND THREE-STATE. `null`/absent means "not
	// reported": an older agent omits the field and the server leaves the
	// column NULL, which means "unknown" and must never be rendered as "no
	// IPv6" — that is what makes the agent/server rollout order irrelevant.
	// `[]` is a DIFFERENT answer: "I reported, and I have none of them".
	//
	// DELIBERATELY NOT `omitempty`: omitempty erases an empty non-nil slice,
	// which would make "I have none" indistinguishable from "I did not report"
	// and silently collapse the three states back to two on the wire.
	//
	// This is advertised capability — a hint for the region picker. It never
	// gates execution; the per-run egress pre-flight remains the authority.
	Capabilities []string `json:"capabilities"`
	// Version is the agent's self-reported build version (spec
	// 2026-08-19-07), populated from version.Get().Version and sent on both
	// the enroll frame and every claim. OPTIONAL, AND `omitempty` IS CORRECT
	// HERE — unlike Capabilities, a real version is never the empty string,
	// so there is no "I have none" answer that omitempty could collapse into
	// "not reported". An older agent simply omits the field; an older server
	// ignores it. Detection only: this never gates execution, throttles, or
	// disconnects an agent on a stale version.
	Version string `json:"version,omitempty"`
	// describe, with Version and Capabilities, which then does not hold the
	// check types: see models.AgentDescription. DELIBERATELY NOT `omitempty` on
	// CheckTypes, for the reason given at Capabilities.
	Device     string   `json:"device,omitempty"`
	Software   string   `json:"software,omitempty"`
	CheckTypes []string `json:"checkTypes"`
	// AutoUpgrade is the agent's answer to the rolling upgrade (spec
	// 2026-11-22-04), sent on the enroll frame and every claim. `false` means
	// the agent is pinned (SP_AGENT_IGNORE_VERSION_DRIFT=true): it ignores any
	// `upgrade` frame, so the server never sends one and skips it in the
	// rollout. OPTIONAL AND THREE-STATE ON THE WIRE: absent means the agent
	// predates the rolling upgrade and does not know the `upgrade` frame, so
	// the server never sends it one either (it must be upgraded by hand). Use
	// VersionPinned and PredatesAutoUpgrade rather than reading the pointer.
	AutoUpgrade *bool `json:"autoUpgrade,omitempty"`
	// Runtime is where the agent runs (spec 2026-12-01-05): kubernetes,
	// docker, podman or binary (runtimeenv). Sent with Version. OPTIONAL: an
	// older agent omits it and the server leaves the stored value as it is.
	Runtime string `json:"runtime,omitempty"`
	// SelfUpdated is set when the running binary is one the agent downloaded
	// and exec'd on an upgrade request (SP_AGENT_SELF_UPDATE), not the image's
	// own. ImageVersion is then the version of the image under it. Both sent
	// with Runtime.
	SelfUpdated  bool   `json:"selfUpdated,omitempty"`
	ImageVersion string `json:"imageVersion,omitempty"`
	// System is the host the agent runs on (spec 2026-12-09-01), sent with
	// Runtime. OPTIONAL: an older agent omits it and the server leaves the
	// stored value as it is; an older server ignores it.
	System *sysinfo.Info `json:"system,omitempty"`
	// Plugins are the plugin check types the agent loaded, with their schema
	// (spec 2026-10-17-05 §18). Sent on the first claim of each connection
	// only; the server stores them per org so the form and the validation of
	// those types work while the agent is offline. Optional on both sides: an
	// older agent omits it, an older server ignores it.
	Plugins []protocol.TypeManifest `json:"plugins,omitempty"`
	// Pool is the agent's check-runner pool, sent with Version (the first
	// claim of each connection): the daily scheduling review sizes the
	// agent's region from it (spec 2026-12-08-01), as it does for an
	// in-process worker. OPTIONAL: an older agent omits it and its region
	// keeps an "unknown" verdict; an older server ignores it.
	Pool *PoolReport `json:"pool,omitempty"`

	// result
	JobUID string `json:"jobUid,omitempty"`
	// LeaseToken is the claimed job's leaseToken, sent back so that a result
	// arriving after the job was claimed again does not end the newer run's
	// lease. OPTIONAL: without it (an older agent) the server matches the lease
	// on the agent alone.
	LeaseToken string         `json:"leaseToken,omitempty"`
	Status     int            `json:"status,omitempty"`
	Duration   float32        `json:"duration,omitempty"`
	Metrics    map[string]any `json:"metrics,omitempty"`
	Output     map[string]any `json:"output,omitempty"`
	// Diagnostics carries the opt-in failure capture (spec 2026-08-20-01) —
	// what the probe actually received from a failing target. It rides NEXT TO
	// Output rather than inside it precisely because Output is persisted on
	// every raw result row and this payload is kilobytes; the server persists
	// it only when the result opens or reopens an incident.
	//
	// OPTIONAL AND `omitempty` ON BOTH SIDES. An older agent omits the field
	// entirely and the server simply stores no capture; a newer agent talking
	// to an older server loses nothing but the capture. That is what makes the
	// rollout order irrelevant.
	Diagnostics *checkerdef.Diagnostics `json:"diagnostics,omitempty"`
	// ExecStart is the agent's wall-clock instant the outbound probe began. It
	// is the ONE scheduling input the server cannot derive from the result, and
	// it feeds the server-side delay EWMA (spec 2026-07-27-01 Decisions).
	// Optional on both sides: an older agent omits it and simply contributes no
	// delay sample. Agent clock skew is harmless here — the delay EWMA is
	// telemetry and never steers claim order or lanes.
	ExecStart *time.Time `json:"execStart,omitempty"`
	// ConfigPatch is the result's config patch (checkerdef.Result.ConfigPatch).
	// The server applies it, restricted to what the check type may learn.
	ConfigPatch map[string]any `json:"configPatch,omitempty"`
}

// PoolReport is the capacity of an agent's check worker: its runner slots,
// the slots reserved for fast-lane checks, and the largest pool its memory
// limit allows (nil when it has no limit).
type PoolReport struct {
	Size             int  `json:"size"`
	FastLaneReserved int  `json:"fastLaneReserved"`
	MaxPoolHint      *int `json:"maxPoolHint,omitempty"`
}

// AgentJob is the wire shape of one dispatched job: the public config plus the
// region-sealed credential blob shipped VERBATIM (the server never decrypts on
// this path), and just enough scheduling metadata for the agent's worker loop
// (phase-locked rescheduling, cost-aware ordering).
type AgentJob struct {
	UID          string         `json:"uid"`
	CheckUID     string         `json:"checkUid"`
	Type         string         `json:"type"`
	Config       map[string]any `json:"config,omitempty"`
	ConfigSealed *string        `json:"configSealed,omitempty"`
	Region       *string        `json:"region,omitempty"`
	Period       string         `json:"period"`
	ScheduledAt  *time.Time     `json:"scheduledAt,omitempty"`
	CostEWMAMs   float64        `json:"costEwmaMs,omitempty"`
	Lane         uint8          `json:"lane,omitempty"`
	// CheckPeriod / CheckRegions carry the attached check's schedule identity
	// so the agent's phase-locked rescheduling matches the server's.
	CheckPeriod  string   `json:"checkPeriod,omitempty"`
	CheckRegions []string `json:"checkRegions,omitempty"`
	// Tunnel carries the sealed SSH-tunnel endpoint for a job whose check dials
	// its probe through an SSH check (`tunnelCheckUid`). Assembled per claim from
	// the live SSH check row (spec 2026-07-18-07) and nil for the common
	// untunneled job. Like the job's own config, the SSH check's credentials
	// cross ONLY as its region-sealed envelope, never as config_private.
	//
	// Since chained tunnels (spec 2026-12-01-02) it is filled only when the
	// route is a single ssh hop, so agents predating TunnelHops keep working
	// on exactly what they always handled.
	Tunnel *AgentJobTunnel `json:"tunnel,omitempty"`
	// TunnelHops is the whole route of a tunneled job, in DIAL order: hop 1 is
	// dialed from the agent, every next hop through the previous one, and the
	// last hop is the job's own `tunnelCheckUid`. Each hop is an ssh or socks5
	// check, shipped like Tunnel (public config + sealed envelope). An agent
	// predating the field ignores it: a job whose route is not a single ssh hop
	// then fails there with "not available on this agent" instead of running
	// untunneled.
	TunnelHops []AgentJobTunnel `json:"tunnelHops,omitempty"`
	// CaptureRequestedAt is set when an operator asked for an on-demand
	// screenshot of this check ("Capture now", spec 2026-09-25-34): the agent
	// forces the capture and stamps its marker OnDemand. An agent predating the
	// field ignores it and runs the job normally — no capture unless it fails.
	CaptureRequestedAt *time.Time `json:"captureRequestedAt,omitempty"`
	// LeaseToken names this claim of the job: the agent sends it back with the
	// result. Set at dispatch only. An agent predating the field ignores it.
	LeaseToken *string `json:"leaseToken,omitempty"`
}

// AgentJobTunnel is the SSH-tunnel endpoint attached to a dispatched job. It
// carries the referenced SSH check's PUBLIC config plus its region-sealed
// credential envelope shipped VERBATIM — the same zero-new-exposure posture as
// AgentJob.ConfigSealed. config_private is DELIBERATELY absent from this shape:
// the server never decrypts on the agent path, and the symmetric envelope must
// never leave the server. The agent unseals ConfigSealed with its own identity
// (it is a recipient by construction — the SSH check is allocated to the
// agent's region) and merges the secrets over Config to build the dialer.
type AgentJobTunnel struct {
	// Type is the hop's check type, `ssh` or `socks5`. Empty reads as `ssh`
	// (the only kind the single-block form ever carried).
	Type string `json:"type,omitempty"`
	// CheckUID is the SSH check's uid, the resolver key the agent's worker loop
	// looks the unsealed snapshot up by (`tunnelCheckUid` in the job's config).
	CheckUID string `json:"checkUid"`
	// Config is the SSH check's PUBLIC config only (host, port, timeout,
	// expected_fingerprint, username) — never a secret value.
	Config map[string]any `json:"config,omitempty"`
	// ConfigSealed is the SSH check's region-sealed (age X25519 v2) envelope,
	// shipped verbatim. nil when the SSH check has no sealed secrets (e.g.
	// plaintext self-hosted fallback), in which case Config alone must carry the
	// credentials.
	ConfigSealed *string `json:"configSealed,omitempty"`
}

// VersionPinned reports whether the agent announced it ignores upgrade frames
// (AutoUpgrade explicitly false). An absent field is not a pin.
func (f *ClientFrame) VersionPinned() bool {
	return f.AutoUpgrade != nil && !*f.AutoUpgrade
}

// PredatesAutoUpgrade reports whether the agent is older than the rolling
// upgrade protocol (no AutoUpgrade field): it ignores `upgrade` frames, so it
// is never asked and must be upgraded by hand.
func (f *ClientFrame) PredatesAutoUpgrade() bool {
	return f.AutoUpgrade == nil
}

// ServerFrame is the envelope for every server->agent frame.
type ServerFrame struct {
	Type string `json:"type"`
	ID   string `json:"id,omitempty"`

	// hello / enrolled
	Protocol    int    `json:"protocol,omitempty"`
	ServerTime  string `json:"serverTime,omitempty"`
	AgentUID    string `json:"agentUid,omitempty"`
	WorkerUID   string `json:"workerUid,omitempty"`
	Region      string `json:"region,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	// NoWorkerTasks, on the identity hello, tells the agent the server refuses
	// it worker tasks (a system agent: cloud workers already run the shared
	// regions' tasks), so it never starts its task loop. Absent from old
	// servers, which keeps the loop on.
	NoWorkerTasks bool `json:"noWorkerTasks,omitempty"`
	// SignalsTasks, on the identity hello, tells the agent the server sends
	// tasks-available frames when worker tasks become claimable: the agent
	// claims only after one, never on a timer. Absent from old servers, so the
	// agent keeps polling.
	SignalsTasks bool `json:"signalsTasks,omitempty"`
	// Kinds, on a tasks-available frame, are the task kinds with work. Absent
	// or empty means any kind.
	Kinds []string `json:"kinds,omitempty"`
	// ReportsOnce, on the identity hello, tells the agent the server keeps its
	// capability set and version for the whole connection: the agent sends
	// them on its first claim, then the set again only when it changes.
	// Absent from old servers, so the agent keeps sending both on every claim.
	ReportsOnce bool `json:"reportsOnce,omitempty"`
	// AcceptsDescription, on the identity hello, tells the agent the server
	// knows the describe frame. Older servers omit it, and would close the
	// connection on that frame.
	AcceptsDescription bool `json:"acceptsDescription,omitempty"`
	// Parameters, on the identity hello, are the connection parameters the
	// server accepts (parameters.go) with their stored values (0: none set).
	// Older servers omit it: the agent then never sends set-parameter.
	Parameters map[string]int `json:"parameters,omitempty"`
	// ServerVersion is the server's build version (version.Get().Version),
	// carried on every hello (spec 2026-11-22-04). Informational: older
	// agents ignore it, older servers omit it.
	ServerVersion string `json:"serverVersion,omitempty"`
	// MinAgentVersion is the version below which the server counts an agent as
	// outdated (MinAgentVersion), carried on every hello so the agent can log
	// that it is. Older servers omit it.
	MinAgentVersion string `json:"minAgentVersion,omitempty"`
	// SealingFingerprints, on the identity hello, are this agent's sealing
	// key fingerprints as the server holds them (issue #1177 part B). Older
	// servers omit it: the agent then never rotates nor drops an identity.
	SealingFingerprints *SealingFingerprints `json:"sealingFingerprints,omitempty"`
	// SealingKinds, on both hellos, are the sealing key kinds the server
	// seals to (issue #1177 part C): "x25519" and "mlkem768x25519". A new
	// agent generates a hybrid key when it lists mlkem768x25519; an older
	// server omits it, and the agent then generates a classic key.
	SealingKinds []string `json:"sealingKinds,omitempty"`

	// parameter: the parameter set and the value applied.
	ParameterName  string `json:"name,omitempty"`
	ParameterValue *int   `json:"value,omitempty"`

	// rotate-key-challenge
	CurrentChallenge string `json:"currentChallenge,omitempty"`
	NewChallenge     string `json:"newChallenge,omitempty"`

	// jobs
	Jobs []AgentJob `json:"jobs,omitempty"`
	// RetryInMs, on a jobs frame, tells the agent how long until the next job
	// in its scope becomes claimable (0/absent = none known within the
	// server's hint horizon). The agent's fetcher sleeps on it instead of its
	// flat fallback poll, so sub-minute check periods hold on an idle agent.
	// Optional on both sides: old agents ignore it, old servers omit it.
	RetryInMs int64 `json:"retryInMs,omitempty"`

	// ack
	NextScheduledAt *time.Time `json:"nextScheduledAt,omitempty"`

	// error
	Code  string `json:"code,omitempty"`
	Title string `json:"title,omitempty"`

	// upload-request
	//
	// Topic is the attachment topic the agent must POST to. It is ALWAYS
	// server-generated from the entity the server just wrote (e.g.
	// `incidents/<uid>/screenshot`) and is NEVER echoed from anything the agent
	// sent: the topic is a storage key and an authorization subject, so letting
	// an agent name it would hand it the choice of what it is writing over.
	Topic string `json:"topic,omitempty"`
	// CaptureID names the capture in the AGENT'S OWN cache. It is echoed back
	// verbatim from the marker the agent sent, and that is fine precisely
	// because it never leaves the agent's process boundary in any meaningful
	// sense — it indexes a map in the agent's RAM, never a path, a query, or a
	// storage key.
	CaptureID string `json:"captureId,omitempty"`

	// trace-request
	//
	// Trace carries what the agent needs to run one path capture. It travels as
	// its own object rather than as more flat fields so a frame that is not a
	// trace request costs nothing on the wire.
	Trace *TraceRequestFrame `json:"trace,omitempty"`

	// upgrade
	//
	// TargetVersion is the version the server expects the agent to come back
	// on (its own). Informational: the agent does not pick an image, its
	// supervisor does.
	TargetVersion string `json:"targetVersion,omitempty"`
}

// TraceRequestFrame is the payload of MsgTypeTraceRequest.
//
// EVERY FIELD IS SERVER-CHOSEN, and Address is the load-bearing one: it is the
// IP the FAILING PROBE actually dialed, carried forward from the checker's own
// network-failure marker. Letting the agent re-resolve the hostname would let a
// round-robin record point the trace at a machine that never failed, and would
// quietly discard the check's IP-family pinning.
type TraceRequestFrame struct {
	// Host is the configured hostname, for display in the capture.
	Host string `json:"host,omitempty"`
	// Address is the IP to trace to.
	Address string `json:"address"`
	// Port is the target port. Zero for an ICMP check, which is what makes the
	// unprivileged TCP fallback unavailable there.
	Port int `json:"port,omitempty"`
	// Rounds / MaxHops / BudgetMs are the server's settings, so an operator
	// tunes one place rather than every agent.
	Rounds   int   `json:"rounds,omitempty"`
	MaxHops  int   `json:"maxHops,omitempty"`
	BudgetMs int64 `json:"budgetMs,omitempty"`
}

// ToAgentJob converts a claimed CheckJob row into its wire shape. ConfigPrivate
// (the v1 symmetric envelope) is deliberately NOT mapped: the server-side
// decrypt-and-merge that the cloud dispatch path performs must never happen on
// the agent path, and the envelope itself must never leave the server.
func ToAgentJob(job *models.CheckJob) AgentJob {
	out := AgentJob{
		UID:          job.UID,
		CheckUID:     job.CheckUID,
		Type:         job.Type,
		Config:       job.Config,
		ConfigSealed: job.ConfigSealed,
		Region:       job.Region,
		Period:       time.Duration(job.Period).String(),
		ScheduledAt:  job.ScheduledAt,
		CostEWMAMs:   job.CostEWMAMs,
		Lane:         job.Lane,
		// A pending "Capture now" request travels with the job so a deported
		// agent forces the capture exactly like the in-process worker.
		CaptureRequestedAt: job.CaptureRequestedAt,
	}

	if job.Check != nil {
		out.CheckPeriod = time.Duration(job.Check.Period).String()
		out.CheckRegions = job.Check.Regions
	}

	return out
}

// ToCheckJob reconstructs the worker-loop model from the wire shape
// (agent side). The attached Check carries only what phase-locked
// rescheduling needs.
func (j *AgentJob) ToCheckJob() *models.CheckJob {
	period, _ := time.ParseDuration(j.Period)

	job := &models.CheckJob{
		UID:          j.UID,
		CheckUID:     j.CheckUID,
		Type:         j.Type,
		Config:       models.JSONMap(j.Config),
		ConfigSealed: j.ConfigSealed,
		Region:       j.Region,
		Period:       timeutils.Duration(period),
		ScheduledAt:  j.ScheduledAt,
		CostEWMAMs:   j.CostEWMAMs,
		Lane:         j.Lane,

		CaptureRequestedAt: j.CaptureRequestedAt,
		LeaseToken:         j.LeaseToken,
	}

	if j.CheckPeriod != "" {
		checkPeriod, err := time.ParseDuration(j.CheckPeriod)
		if err == nil {
			job.Check = &models.Check{
				UID:     j.CheckUID,
				Type:    j.Type,
				Period:  timeutils.Duration(checkPeriod),
				Regions: j.CheckRegions,
			}
		}
	}

	return job
}

// VersionSupported reports whether an agent's self-reported build version is at
// or above MinSupportedAgentVersion. An empty or unparsable version (never
// reported, dev build) is never "unsupported": we do not know.
func VersionSupported(agentVersion string) bool {
	return versionAtLeast(agentVersion, MinSupportedAgentVersion)
}

// VersionOlder reports whether version a is strictly older than version b.
// Both must be release versions ("0.57.0", "v0.57.0", "0.58.0-rc.1"): when
// either is empty, "dev" or unparsable, the order is unknown and the answer
// is false. The rolling upgrade only ever moves an agent forward on that
// answer (issue #1110): a newer agent, or one we cannot place, is left alone.
func VersionOlder(a, b string) bool {
	ca, cb := "v"+strings.TrimPrefix(a, "v"), "v"+strings.TrimPrefix(b, "v")
	if !semver.IsValid(ca) || !semver.IsValid(cb) {
		return false
	}

	return semver.Compare(ca, cb) < 0
}

func versionAtLeast(agentVersion, minimum string) bool {
	canonical := "v" + strings.TrimPrefix(agentVersion, "v")
	if !semver.IsValid(canonical) {
		return true
	}

	return semver.Compare(canonical, "v"+strings.TrimPrefix(minimum, "v")) >= 0
}

// AgentOutdated reports whether an agent's self-reported version is below
// MinAgentVersion, against this server's own version.
func AgentOutdated(agentVersion string) bool {
	return AgentOutdatedAgainst(agentVersion, version.Get().Version)
}

// AgentOutdatedAgainst is AgentOutdated for an explicit server version: a dev
// server (or dev agent) never has outdated agents, an empty agent version
// (never reported) is outdated, a valid release below MinAgentVersion is
// outdated, and an unparsable non-empty version is unknown, so not outdated.
func AgentOutdatedAgainst(agentVersion, serverVersion string) bool {
	if serverVersion == "" || serverVersion == "dev" || agentVersion == "dev" {
		return false
	}

	if agentVersion == "" {
		return true
	}

	return VersionOlder(agentVersion, MinAgentVersion)
}
