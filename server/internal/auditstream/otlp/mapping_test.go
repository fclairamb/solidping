package otlp

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
)

//nolint:gochecknoglobals // test flag
var update = flag.Bool("update", false, "rewrite the golden files")

func ptr(s string) *string { return &s }

//nolint:gochecknoglobals // fixed test values
var (
	createdAt = time.Date(2026, 12, 16, 9, 30, 0, 123456789, time.UTC)
	observed  = time.Date(2026, 12, 16, 9, 30, 5, 0, time.UTC)
	acmeOrg   = auditstream.WireOrganization{UID: "org-uid-1", Slug: "acme"}
)

func goldenEvents() map[string]auditstream.WireEvent {
	return map[string]auditstream.WireEvent{
		"member_role_changed": {
			EventResponse: events.EventResponse{
				UID: "evt-role-1", EventType: "member.role_changed", ActorType: "user",
				ActorUID: ptr("user-uid-1"), ActorName: ptr("Alice Admin"), ActorEmail: ptr("alice@acme.test"),
				SourceIP: ptr("203.0.113.7"), UserAgent: ptr("Mozilla/5.0"),
				Payload: map[string]any{
					"target_type": "member", "target_uid": "user-uid-2", "target_name": "bob@acme.test",
					"changed_fields": []any{"role"}, "before": map[string]any{"role": "user"},
					"after": map[string]any{"role": "admin"},
				},
				TargetUserName: ptr("Bob"),
				CreatedAt:      createdAt,
			},
			Category: "member", Organization: acmeOrg,
		},
		"auth_login_failed": {
			EventResponse: events.EventResponse{
				UID: "evt-login-1", EventType: "auth.login_failed", ActorType: "system",
				SourceIP: ptr("198.51.100.4"), UserAgent: ptr("curl/8.0"),
				Payload:   map[string]any{"email": "bob@acme.test", "count": float64(3), "method": "password"},
				CreatedAt: createdAt,
			},
			Category: "auth", Organization: acmeOrg,
		},
		"system_no_actor": {
			EventResponse: events.EventResponse{
				UID: "evt-failing-1", EventType: "integration.audit_stream.failing", ActorType: "system",
				Payload: map[string]any{
					"target_type": "integration", "target_uid": "int-uid-1", "target_name": "SIEM",
				},
				CreatedAt: createdAt,
			},
			Category: "integration", Organization: acmeOrg,
		},
		"capture_ip_off": {
			EventResponse: events.EventResponse{
				UID: "evt-check-1", EventType: "check.updated", ActorType: "user",
				ActorUID: ptr("user-uid-1"), ActorName: ptr("Alice Admin"), ActorEmail: ptr("alice@acme.test"),
				CheckUID:    ptr("check-uid-1"),
				IncidentUID: ptr("incident-uid-1"),
				Payload: map[string]any{
					"target_type": "check", "target_uid": "check-uid-1", "target_name": "Homepage",
					"changed_fields": []string{"interval", "name"},
				},
				CreatedAt: createdAt,
			},
			Category: "check", Organization: acmeOrg,
		},
	}
}

// encode sends a request through the wire format and renders it as stable,
// indented JSON (protojson output is deliberately unstable in whitespace).
func encode(t *testing.T, req *collogspb.ExportLogsServiceRequest) []byte {
	t.Helper()

	raw, err := proto.Marshal(req)
	require.NoError(t, err)

	var decoded collogspb.ExportLogsServiceRequest
	require.NoError(t, proto.Unmarshal(raw, &decoded))

	text, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(&decoded)
	require.NoError(t, err)

	var compact, out bytes.Buffer
	require.NoError(t, json.Compact(&compact, text))
	require.NoError(t, json.Indent(&out, compact.Bytes(), "", "  "))
	out.WriteByte('\n')

	return out.Bytes()
}

func TestBuildRequestGolden(t *testing.T) {
	t.Parallel()

	for name, event := range goldenEvents() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			req, err := BuildRequest([]auditstream.WireEvent{event}, Options{Version: "1.2.3", Observed: observed})
			require.NoError(t, err)

			got := encode(t, req)
			path := filepath.Join("testdata", name+".golden.json")

			if *update {
				require.NoError(t, os.WriteFile(path, got, 0o600))
			}

			want, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))
		})
	}
}

func TestRecordBodyIsTheWebhookData(t *testing.T) {
	t.Parallel()

	event := goldenEvents()["member_role_changed"]

	record, err := Record(&event, observed)
	require.NoError(t, err)

	envelope, err := json.Marshal(struct {
		Data auditstream.WireEvent `json:"data"`
	}{Data: event})
	require.NoError(t, err)

	data := strings.TrimSuffix(strings.TrimPrefix(string(envelope), `{"data":`), "}")
	require.Equal(t, data, record.GetBody().GetStringValue())
}

func TestBuildRequestServiceNameAndOrder(t *testing.T) {
	t.Parallel()

	all := goldenEvents()
	batch := []auditstream.WireEvent{all["member_role_changed"], all["auth_login_failed"]}

	req, err := BuildRequest(batch, Options{ServiceName: "acme-audit", Version: "dev", Observed: observed})
	require.NoError(t, err)

	resource := req.GetResourceLogs()[0]
	require.Equal(t, "service.name", resource.GetResource().GetAttributes()[0].GetKey())
	require.Equal(t, "acme-audit", resource.GetResource().GetAttributes()[0].GetValue().GetStringValue())

	records := resource.GetScopeLogs()[0].GetLogRecords()
	require.Len(t, records, 2)
	require.Equal(t, "solidping.audit.member.role_changed", records[0].GetEventName())
	require.Equal(t, "INFO", records[0].GetSeverityText())
	require.Equal(t, "solidping.audit.auth.login_failed", records[1].GetEventName())
	require.Equal(t, "WARN", records[1].GetSeverityText())
}

func TestPayloadIntTypes(t *testing.T) {
	t.Parallel()

	for _, value := range []any{3, int64(3), float64(3), json.Number("3")} {
		got, ok := payloadInt(map[string]any{"count": value}, "count")
		require.True(t, ok)
		require.Equal(t, int64(3), got)
	}

	_, ok := payloadInt(map[string]any{"count": "3"}, "count")
	require.False(t, ok)
	require.Nil(t, payloadStrings(map[string]any{"x": 1}, "x"))
	require.Equal(t, uint64(0), unixNano(time.Time{}))
}

// mappingDecisions is the decision taken for every field of the wire event:
// the attribute it becomes, or "body" when it is carried by the body only.
// A field added to the wire event fails TestEveryWireFieldHasAMappingDecision
// until it is listed here.
//
//nolint:gochecknoglobals // constant lookup table
var mappingDecisions = map[string]string{
	"uid":            AttrEventUID,
	"incidentUid":    AttrIncidentUID,
	"checkUid":       AttrCheckUID,
	"eventType":      AttrEventType,
	"actorType":      AttrActorType,
	"actorUid":       "user.id",
	"actorName":      "user.full_name",
	"actorEmail":     "user.email",
	"sourceIp":       "client.address",
	"userAgent":      "user_agent.original",
	"payload":        "target_*, changed_fields and count as attributes, the rest in the body",
	"targetUserName": "body",
	"createdAt":      "time_unix_nano",
	"category":       AttrEventCategory,
	"organization":   AttrOrganizationUID + ", " + AttrOrganizationSlug,
}

func jsonFields(t reflect.Type) []string {
	var out []string

	for i := range t.NumField() {
		field := t.Field(i)
		if field.Anonymous {
			out = append(out, jsonFields(field.Type)...)

			continue
		}

		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name != "" && name != "-" {
			out = append(out, name)
		}
	}

	return out
}

func TestEveryWireFieldHasAMappingDecision(t *testing.T) {
	t.Parallel()

	fields := jsonFields(reflect.TypeFor[auditstream.WireEvent]())
	for _, field := range fields {
		_, ok := mappingDecisions[field]
		require.True(t, ok, "wire field %q has no OTLP mapping decision (spec 2026-12-16-05 §3)", field)
	}

	for field := range mappingDecisions {
		require.True(t, slices.Contains(fields, field), "mapping decision for a removed wire field %q", field)
	}
}

func TestInvalidUTF8StaysEncodable(t *testing.T) {
	t.Parallel()

	event := goldenEvents()["member_role_changed"]
	event.UserAgent = ptr("bad\xffagent")
	event.Payload = map[string]any{"changed_fields": []any{"na\xffme"}}

	req, err := BuildRequest([]auditstream.WireEvent{event}, Options{Observed: observed})
	require.NoError(t, err)

	_, err = proto.Marshal(req)
	require.NoError(t, err)
}

func TestBuildRequestRefusesAnUnencodablePayload(t *testing.T) {
	t.Parallel()

	event := goldenEvents()["member_role_changed"]
	event.Payload = map[string]any{"bad": func() {}}

	_, err := BuildRequest([]auditstream.WireEvent{event}, Options{Observed: observed})
	require.Error(t, err)
}
