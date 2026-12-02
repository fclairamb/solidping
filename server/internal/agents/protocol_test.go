package agents_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestToAgentJobNeverShipsConfigPrivate is the load-bearing security assertion
// for the agent dispatch path: the job's own config_private symmetric envelope
// must never cross to an agent. ToAgentJob ships only the public config and the
// region-sealed blob.
func TestToAgentJobNeverShipsConfigPrivate(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	secretEnvelope := "SUPER-SECRET-SYMMETRIC-ENVELOPE"
	sealed := "SEALED-TO-REGION-AGENTS"
	region := "@acme/paris"

	job := &models.CheckJob{
		UID:             "job-1",
		CheckUID:        "check-1",
		OrganizationUID: "org-1",
		Type:            "http",
		Config:          models.JSONMap{"url": "http://internal.private/health"},
		ConfigPrivate:   &secretEnvelope,
		ConfigSealed:    &sealed,
		Region:          &region,
	}

	wire := agents.ToAgentJob(job)
	raw, err := json.Marshal(wire)
	r.NoError(err)

	r.NotContains(string(raw), secretEnvelope, "config_private must never cross to an agent")
	r.Contains(string(raw), sealed, "the region-sealed envelope is shipped verbatim")
	// The wire shape has no field that could carry the symmetric envelope.
	r.NotContains(string(raw), "configPrivate")
}

// TestAgentJobTunnelRoundTripsAndHidesPrivate proves the tunnel block survives
// the wire round-trip and structurally cannot carry config_private: only the
// SSH check's public config plus its region-sealed envelope cross.
func TestAgentJobTunnelRoundTripsAndHidesPrivate(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	sealed := "SSH-BASTION-SEALED-ENVELOPE"
	region := "@acme/paris"

	job := agents.AgentJob{
		UID:      "job-1",
		CheckUID: "check-1",
		Type:     "http",
		Config: map[string]any{
			"url":                "http://internal.private/health",
			"tunnelCheckUid":     "ssh-1",
			"someUnrelatedField": true,
		},
		Region: &region,
		Period: "1m0s",
		Tunnel: &agents.AgentJobTunnel{
			CheckUID: "ssh-1",
			// PUBLIC config only — a real secret value must never be placed here.
			Config: map[string]any{
				"host":                 "bastion.internal",
				"port":                 float64(22),
				"username":             "probe",
				"expected_fingerprint": "SHA256:abc",
			},
			ConfigSealed: &sealed,
		},
	}

	raw, err := json.Marshal(job)
	r.NoError(err)
	r.Contains(string(raw), "\"tunnel\"")
	r.Contains(string(raw), sealed)

	var back agents.AgentJob
	r.NoError(json.Unmarshal(raw, &back))
	r.NotNil(back.Tunnel)
	r.Equal("ssh-1", back.Tunnel.CheckUID)
	r.Equal("bastion.internal", back.Tunnel.Config["host"])
	r.NotNil(back.Tunnel.ConfigSealed)
	r.Equal(sealed, *back.Tunnel.ConfigSealed)

	// A common untunneled job serializes with no tunnel block at all.
	plain := agents.ToAgentJob(&models.CheckJob{UID: "j", CheckUID: "c", Type: "http", Period: 0})
	plainRaw, err := json.Marshal(plain)
	r.NoError(err)
	r.NotContains(string(plainRaw), "\"tunnel\"")
}

// TestClaimFrameCapabilitiesSurviveThreeStates is the wire half of spec
// 2026-08-16-02's central invariant.
//
// The claim frame must round-trip THREE distinct answers: an agent that did not
// report (nil), one that reported an empty set ("I have none"), and one that
// reported a set. This is why the field deliberately carries no `omitempty` —
// omitempty would erase an empty non-nil slice and make "none" indistinguishable
// from "not reported", collapsing the three states to two on the wire.
func TestClaimFrameCapabilitiesSurviveThreeStates(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		caps []string
		json string
	}{
		{"not-reported", nil, `"capabilities":null`},
		{"reported-none", []string{}, `"capabilities":[]`},
		{"reported-set", []string{"ipv4", "ipv6"}, `"capabilities":["ipv4","ipv6"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)

			encoded, err := json.Marshal(&agents.ClientFrame{
				Type: agents.MsgTypeClaim, MaxJobs: 4, Capabilities: tc.caps,
			})
			r.NoError(err)
			r.Contains(string(encoded), tc.json,
				"the empty set must stay on the wire — omitempty here would lose a state")

			var back agents.ClientFrame
			r.NoError(json.Unmarshal(encoded, &back))

			if tc.caps == nil {
				r.Nil(back.Capabilities)

				return
			}

			r.NotNil(back.Capabilities, "a reported empty set must not decode as nil")
			r.Equal(tc.caps, back.Capabilities)
		})
	}
}

// TestClaimFrameFromAgentPredatingCapabilities: a frame with no capabilities
// field at all decodes to nil, i.e. "unknown", which is what leaves the stored
// column untouched and makes the agent/server rollout order irrelevant.
func TestClaimFrameFromAgentPredatingCapabilities(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	var frame agents.ClientFrame
	r.NoError(json.Unmarshal([]byte(`{"type":"claim","maxJobs":4}`), &frame))
	r.Nil(frame.Capabilities)
}

// TestClaimFrameVersionOmittedWhenEmpty is the wire half of spec
// 2026-08-19-07's rollout-order independence: an agent predating version
// reporting sends no `version` field at all (proving omitempty is doing its
// job, unlike Capabilities which deliberately omits it), and the server
// decodes that into the zero value "" — the sentinel this package's
// UpdateWorkerHeartbeat treats as "not reported, leave the column alone".
func TestClaimFrameVersionOmittedWhenEmpty(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	encoded, err := json.Marshal(&agents.ClientFrame{Type: agents.MsgTypeClaim, MaxJobs: 4})
	r.NoError(err)
	r.NotContains(string(encoded), "version",
		"an agent reporting no version must not put the key on the wire at all")

	var back agents.ClientFrame
	r.NoError(json.Unmarshal(encoded, &back))
	r.Empty(back.Version)
}

// TestClaimFrameVersionRoundTrips: a reported version survives the wire
// round trip intact.
func TestClaimFrameVersionRoundTrips(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	encoded, err := json.Marshal(&agents.ClientFrame{
		Type: agents.MsgTypeClaim, MaxJobs: 4, Version: "0.17.0",
	})
	r.NoError(err)
	r.Contains(string(encoded), `"version":"0.17.0"`)

	var back agents.ClientFrame
	r.NoError(json.Unmarshal(encoded, &back))
	r.Equal("0.17.0", back.Version)
}

// TestClaimFrameUnknownExtraFieldIsIgnored proves rollout-order independence
// the OTHER direction: a frame carrying a field this server build does not
// know about (e.g. a future field an older server predates) must decode
// without error, rather than rejecting the whole frame — exactly what makes
// it safe for a NEWER agent to talk to an OLDER server.
func TestClaimFrameUnknownExtraFieldIsIgnored(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	var frame agents.ClientFrame
	err := json.Unmarshal(
		[]byte(`{"type":"claim","maxJobs":4,"version":"0.17.0","aFieldFromTheFuture":"whatever"}`),
		&frame,
	)
	r.NoError(err, "an unknown extra field must be ignored, not rejected")
	r.Equal("0.17.0", frame.Version)
	r.Equal(4, frame.MaxJobs)
}

// TestHelloCarriesServerVersion: the hello frame announces the server's build
// version (spec 2026-11-22-04), and omits the field when it is unknown.
func TestHelloCarriesServerVersion(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	raw, err := json.Marshal(agents.ServerFrame{Type: agents.MsgTypeHello, ServerVersion: "1.2.3"})
	r.NoError(err)
	r.Contains(string(raw), `"serverVersion":"1.2.3"`)

	var decoded agents.ServerFrame
	r.NoError(json.Unmarshal(raw, &decoded))
	r.Equal("1.2.3", decoded.ServerVersion)

	raw, err = json.Marshal(agents.ServerFrame{Type: agents.MsgTypeHello})
	r.NoError(err)
	r.NotContains(string(raw), "serverVersion")
}

// TestOldAgentIgnoresUpgradeFrame: an agent that predates the upgrade frame
// decodes it into its older frame shape without error, and the frame carries
// no correlation id, so it is never mistaken for the answer to a request: the
// old read pump drops it like any unsolicited frame it does not know.
func TestOldAgentIgnoresUpgradeFrame(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	raw, err := json.Marshal(agents.ServerFrame{Type: agents.MsgTypeUpgrade, TargetVersion: "1.2.3"})
	r.NoError(err)
	r.JSONEq(`{"type":"upgrade","targetVersion":"1.2.3"}`, string(raw))

	// The frame shape of an agent built before the field existed.
	var old struct {
		Type string `json:"type"`
		ID   string `json:"id,omitempty"`
		Jobs []any  `json:"jobs,omitempty"`
	}

	r.NoError(json.Unmarshal(raw, &old))
	r.Equal("upgrade", old.Type)
	r.Empty(old.ID, "uncorrelated: never routed to a pending request")
}

// TestClientFrameVersionPinned: only an explicit autoUpgrade: false pins an
// agent; an older agent omitting the field follows the server (spec
// 2026-11-22-04).
func TestClientFrameVersionPinned(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	for raw, pinned := range map[string]bool{
		`{"type":"claim"}`:                     false,
		`{"type":"claim","autoUpgrade":true}`:  false,
		`{"type":"claim","autoUpgrade":false}`: true,
	} {
		var frame agents.ClientFrame
		r.NoError(json.Unmarshal([]byte(raw), &frame))
		r.Equal(pinned, frame.VersionPinned(), raw)
	}

	follow := false
	out, err := json.Marshal(agents.ClientFrame{Type: agents.MsgTypeClaim, AutoUpgrade: &follow})
	r.NoError(err)
	r.Contains(string(out), `"autoUpgrade":false`, "a pin survives omitempty")
}

func TestAgentOutdatedAgainst(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, agent, server string
		want                bool
	}{
		{"below", "0.53.9", "0.60.0", true},
		{"equal", agents.MinAgentVersion, "0.60.0", false},
		{"above", "0.60.0", "0.60.0", false},
		{"prefixed above", "v0.60.0", "0.60.0", false},
		{"empty is outdated", "", "0.60.0", true},
		{"dev agent never", "dev", "0.60.0", false},
		{"invalid is unknown", "banana", "0.60.0", false},
		{"dev server flags nothing", "0.40.0", "dev", false},
		{"dev server flags no empty", "", "dev", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, agents.AgentOutdatedAgainst(tc.agent, tc.server))
		})
	}
}

func TestAgentOutdatedUsesTheServerBuild(t *testing.T) {
	t.Parallel()

	// Test binaries are dev builds: nothing is outdated.
	require.False(t, agents.AgentOutdated("0.1.0"))
}

func TestMinAgentVersionIsAtLeastTheCompatibilityFloor(t *testing.T) {
	t.Parallel()

	require.False(t, agents.VersionOlder(agents.MinAgentVersion, agents.MinSupportedAgentVersion),
		"agents.MinAgentVersion must not be below agents.MinSupportedAgentVersion")
}
