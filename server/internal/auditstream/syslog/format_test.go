package syslog_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/auditstream/syslog"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
)

func ptr(s string) *string { return &s }

func wireEvent(eventType string) *auditstream.WireEvent {
	return &auditstream.WireEvent{
		EventResponse: events.EventResponse{
			UID: "0b0c6f8e-1", EventType: eventType, ActorType: "user", ActorUID: ptr("user-1"),
			ActorName: ptr("Élodie Müller Ünal"),
			Payload:   map[string]any{"target_type": "member", "role": "admin"},
			CreatedAt: time.Date(2026, 12, 16, 9, 12, 44, 512000000, time.FixedZone("CET", 3600)),
		},
		Category:     "member",
		Organization: auditstream.WireOrganization{UID: "org-1", Slug: "acme"},
	}
}

func TestPriority(t *testing.T) {
	t.Parallel()

	cases := []struct {
		facility  int
		eventType string
		want      int
	}{
		{13, "member.role_changed", 109},
		{13, "auth.login_failed", 108},
		{13, "auth.token_misuse", 108},
		{13, "integration.audit_stream.failing", 108},
		{4, "member.invited", 37},
		{10, "auth.login_failed", 84},
		{0, "member.invited", 5},
		{23, "integration.audit_stream.skipped", 188},
	}

	for _, tc := range cases {
		require.Equal(t, tc.want, syslog.Priority(tc.facility, tc.eventType), "%d %s", tc.facility, tc.eventType)
	}
}

func TestParseFacility(t *testing.T) {
	t.Parallel()

	good := map[any]int{
		nil: 13, "": 13, "logaudit": 13, "kern": 0, "AUTH": 4, "authpriv": 10, "local0": 16, "local7": 23,
		"17": 17, float64(5): 5, 23: 23,
	}
	for raw, want := range good {
		got, err := syslog.ParseFacility(raw)
		require.NoError(t, err, "%v", raw)
		require.Equal(t, want, got, "%v", raw)
	}

	for _, raw := range []any{"local8", "24", "-1", float64(24), float64(1.5), 99, true, "nope"} {
		_, err := syslog.ParseFacility(raw)
		require.ErrorIs(t, err, syslog.ErrInvalidFacility, "%v", raw)
	}
}

func TestValidateNames(t *testing.T) {
	t.Parallel()

	require.NoError(t, syslog.ValidateAppName(""))
	require.NoError(t, syslog.ValidateAppName("solidping"))
	require.NoError(t, syslog.ValidateAppName(strings.Repeat("a", 48)))
	require.ErrorIs(t, syslog.ValidateAppName(strings.Repeat("a", 49)), syslog.ErrInvalidAppName)
	require.ErrorIs(t, syslog.ValidateAppName("solid ping"), syslog.ErrInvalidAppName)
	require.ErrorIs(t, syslog.ValidateAppName("solidpingé"), syslog.ErrInvalidAppName)

	require.NoError(t, syslog.ValidateHostname(""))
	require.NoError(t, syslog.ValidateHostname("solidping.acme.com"))
	require.NoError(t, syslog.ValidateHostname(strings.Repeat("h", 255)))
	require.ErrorIs(t, syslog.ValidateHostname(strings.Repeat("h", 256)), syslog.ErrInvalidHostname)
	require.ErrorIs(t, syslog.ValidateHostname("a b"), syslog.ErrInvalidHostname)

	require.NoError(t, syslog.ValidateFraming(""))
	require.NoError(t, syslog.ValidateFraming("newline"))
	require.NoError(t, syslog.ValidateFraming("octet-counting"))
	require.ErrorIs(t, syslog.ValidateFraming("lf"), syslog.ErrInvalidFraming)
}

func TestMsgID(t *testing.T) {
	t.Parallel()

	require.Equal(t, "member.role_changed", syslog.MsgID("member.role_changed"))
	require.Equal(t, "org.two_factor_requirement.disab", syslog.MsgID("org.two_factor_requirement.disabled"))
	require.Len(t, syslog.MsgID("org.two_factor_requirement.disabled"), 32)
	require.Equal(t, "-", syslog.MsgID(""))
}

func TestFormat(t *testing.T) {
	t.Parallel()

	event := wireEvent("member.role_changed")

	msg, err := syslog.Format(event, syslog.Options{Facility: 13, Hostname: "solidping.acme.com"})
	require.NoError(t, err)

	body, err := json.Marshal(event)
	require.NoError(t, err)

	require.Equal(t,
		"<109>1 2026-12-16T08:12:44.512000Z solidping.acme.com solidping - member.role_changed - "+string(body),
		string(msg))
	require.NotContains(t, string(msg), "\n")
	require.Contains(t, string(msg), "Élodie Müller Ünal", "non-ASCII names survive as UTF-8")

	msg, err = syslog.Format(event, syslog.Options{Facility: 4, AppName: "audit"})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(string(msg), "<37>1 2026-12-16T08:12:44.512000Z - audit - member.role_changed - {"),
		string(msg[:80]))
}

func TestFormatTruncatesALargePayload(t *testing.T) {
	t.Parallel()

	event := wireEvent("member.invited")
	event.Payload = map[string]any{"blob": strings.Repeat("x", 40<<10)}

	msg, err := syslog.Format(event, syslog.Options{Facility: 13})
	require.NoError(t, err)
	require.Less(t, len(msg), syslog.MaxMessageBytes)

	jsonStart := strings.Index(string(msg), "{")

	var decoded map[string]any
	require.NoError(t, json.Unmarshal(msg[jsonStart:], &decoded))
	require.Equal(t, "0b0c6f8e-1", decoded["uid"])
	require.Equal(t, map[string]any{"truncated": true}, decoded["payload"])
	require.Equal(t, "member.invited", decoded["eventType"])

	// The caller's event is untouched.
	require.Contains(t, event.Payload, "blob")
}

func TestFrame(t *testing.T) {
	t.Parallel()

	msg := []byte("<109>1 - - solidping - x - {\"a\":\"é\"}")
	require.Equal(t, "37 "+string(msg), string(syslog.Frame(msg, syslog.FramingOctetCounting)))
	require.Equal(t, "37 "+string(msg), string(syslog.Frame(msg, "")))
	require.Equal(t, string(msg)+"\n", string(syslog.Frame(msg, syslog.FramingNewline)))
}
