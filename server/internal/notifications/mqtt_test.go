package notifications

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/eclipse/paho.mqtt.golang/packets"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

// mqttPublished is one PUBLISH the fake broker received.
type mqttPublished struct {
	Topic   string
	Payload []byte
	Retain  bool
	QoS     byte
}

// mqttFakeBroker is a minimal MQTT 3.1.1 broker recording every PUBLISH.
type mqttFakeBroker struct {
	refuse    byte        // CONNACK return code
	dropOnPub bool        // closes the connection on PUBLISH
	tlsConfig *tls.Config // serves mqtts when set

	mu        sync.Mutex
	published []mqttPublished
	username  string
	password  string
	clientIDs []string
}

func (b *mqttFakeBroker) start(t *testing.T) string {
	t.Helper()

	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = lis.Close() })

	scheme := "mqtt"
	if b.tlsConfig != nil {
		lis = tls.NewListener(lis, b.tlsConfig)
		scheme = "mqtts"
	}

	go func() {
		for {
			conn, acceptErr := lis.Accept()
			if acceptErr != nil {
				return
			}

			go b.serve(conn)
		}
	}()

	addr, ok := lis.Addr().(*net.TCPAddr)
	require.True(t, ok)

	return scheme + "://127.0.0.1:" + strconv.Itoa(addr.Port)
}

func (b *mqttFakeBroker) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()

	for {
		pkt, err := packets.ReadPacket(conn)
		if err != nil {
			return
		}

		switch p := pkt.(type) {
		case *packets.ConnectPacket:
			b.mu.Lock()
			b.username, b.password = p.Username, string(p.Password)
			b.clientIDs = append(b.clientIDs, p.ClientIdentifier)
			b.mu.Unlock()

			ack, _ := packets.NewControlPacket(packets.Connack).(*packets.ConnackPacket)
			ack.ReturnCode = b.refuse
			_ = ack.Write(conn)

			if b.refuse != 0 {
				return
			}
		case *packets.PublishPacket:
			if b.dropOnPub {
				return
			}

			b.mu.Lock()
			b.published = append(b.published, mqttPublished{
				Topic: p.TopicName, Payload: p.Payload, Retain: p.Retain, QoS: p.Qos,
			})
			b.mu.Unlock()

			if p.Qos == 1 {
				ack, _ := packets.NewControlPacket(packets.Puback).(*packets.PubackPacket)
				ack.MessageID = p.MessageID
				_ = ack.Write(conn)
			}
		case *packets.PingreqPacket:
			resp := packets.NewControlPacket(packets.Pingresp)
			_ = resp.Write(conn)
		case *packets.DisconnectPacket:
			return
		}
	}
}

func (b *mqttFakeBroker) messages() []mqttPublished {
	b.mu.Lock()
	defer b.mu.Unlock()

	return append([]mqttPublished(nil), b.published...)
}

func mqttTestPayload(eventType string, settings models.JSONMap) *Payload {
	slug := "api-health"
	name := "API health"

	return &Payload{
		EventType: eventType,
		Incident: &models.Incident{
			UID:             "018e4a2b-incident",
			OrganizationUID: "org-1",
			Kind:            models.IncidentKindCheck,
			Source:          models.IncidentSourceCheck,
			StartedAt:       time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC),
			FailureCount:    3,
		},
		Check:   &models.Check{UID: "018e4a2b-check", Slug: &slug, Name: &name, Type: "http"},
		OrgSlug: "acme",
		Integration: &models.Integration{
			UID: "chan-1", OrganizationUID: "org-1",
			Type:     models.ConnectionTypeMQTT,
			Settings: settings,
		},
	}
}

func TestMQTTSender_PublishesStateAndEvent(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	broker := &mqttFakeBroker{}
	url := broker.start(t)

	payload := mqttTestPayload(eventTypeIncidentCreated, models.JSONMap{
		"broker_url": url,
		"username":   "solidping",
		"password":   "s3cret",
		"qos":        1,
	})

	r.NoError((&MQTTSender{}).Send(context.Background(), newJobCtx(), payload))

	msgs := broker.messages()
	r.Len(msgs, 2)

	r.Equal("solidping/acme/checks/api-health/state", msgs[0].Topic)
	r.True(msgs[0].Retain, "the state topic is retained by default")
	r.Equal(byte(1), msgs[0].QoS)

	var state MQTTStatePayload
	r.NoError(json.Unmarshal(msgs[0].Payload, &state))
	r.Equal(MQTTStateDown, state.State)
	r.Equal("018e4a2b-check", state.CheckUID)
	r.Equal("api-health", state.CheckSlug)
	r.Equal("API health", state.CheckName)
	r.Equal(eventTypeIncidentCreated, state.Event)
	r.True(state.Since.Equal(payload.Incident.StartedAt))

	r.Equal("solidping/acme/events", msgs[1].Topic)
	r.False(msgs[1].Retain, "events are never retained")

	var event WebhookPayload
	r.NoError(json.Unmarshal(msgs[1].Payload, &event))
	r.Equal(eventTypeIncidentCreated, event.Type)
	r.Equal("018e4a2b-incident", event.Data.Incident.UID)
	r.Equal("018e4a2b-check", event.Data.Check.UID)

	broker.mu.Lock()
	defer broker.mu.Unlock()
	r.Equal("solidping", broker.username)
	r.Equal("s3cret", broker.password)
	r.Len(broker.clientIDs, 1)
	r.Contains(broker.clientIDs[0], "solidping-")
}

func TestMQTTSender_CustomPrefixClientIDAndRetainOff(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	broker := &mqttFakeBroker{}
	url := broker.start(t)

	payload := mqttTestPayload(eventTypeIncidentResolved, models.JSONMap{
		"broker_url":   url,
		"client_id":    "home-solidping",
		"state_topic":  "home/monitoring/$check_id/state",
		"events_topic": "home/monitoring/$org/$check_slug/events",
		"retain":       false,
	})
	resolved := payload.Incident.StartedAt.Add(10 * time.Minute)
	payload.Incident.ResolvedAt = &resolved
	auto := models.ResolutionTypeAuto
	payload.Incident.ResolutionType = &auto

	r.NoError((&MQTTSender{}).Send(context.Background(), newJobCtx(), payload))

	// QoS 0 has no PUBACK: Send returns once the bytes are written, maybe
	// before the broker goroutine read them.
	r.Eventually(func() bool { return len(broker.messages()) == 2 }, 5*time.Second, 10*time.Millisecond)

	msgs := broker.messages()
	r.Equal("home/monitoring/018e4a2b-check/state", msgs[0].Topic)
	r.Equal("home/monitoring/acme/api-health/events", msgs[1].Topic)
	r.False(msgs[0].Retain)
	r.Equal(byte(0), msgs[0].QoS)

	var state MQTTStatePayload
	r.NoError(json.Unmarshal(msgs[0].Payload, &state))
	r.Equal(MQTTStateUp, state.State)
	r.True(state.Since.Equal(resolved))

	broker.mu.Lock()
	defer broker.mu.Unlock()
	r.Equal([]string{"home-solidping"}, broker.clientIDs)
}

func TestMQTTSender_BrokerRefusesConnection(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	broker := &mqttFakeBroker{refuse: packets.ErrRefusedNotAuthorised}
	url := broker.start(t)

	err := (&MQTTSender{}).Send(context.Background(), newJobCtx(),
		mqttTestPayload(eventTypeIncidentCreated, models.JSONMap{"broker_url": url}))
	r.ErrorIs(err, errMQTTPublishFailed)
	r.Empty(broker.messages())
}

func TestMQTTSender_EgressGuardRefusesPrivateBroker(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	_, err := parseBrokerURL(context.Background(), egress.New(false), "mqtt://127.0.0.1:1883")
	r.ErrorIs(err, ErrMQTTBrokerURLInvalid)

	_, err = parseBrokerURL(context.Background(), nil, "mqtt://127.0.0.1:1883")
	r.NoError(err)
}

func TestParseBrokerURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		raw     string
		want    string
		wantErr bool
	}{
		{raw: "mqtt://broker.acme.com", want: "mqtt://broker.acme.com:1883"},
		{raw: "mqtts://broker.acme.com", want: "mqtts://broker.acme.com:8883"},
		{raw: "MQTT://broker.acme.com:1884/ignored", want: "mqtt://broker.acme.com:1884"},
		{raw: "mqtt://[2001:db8::1]", want: "mqtt://[2001:db8::1]:1883"},
		{raw: "ws://broker.acme.com", wantErr: true},
		{raw: "unix:///var/run/mosquitto.sock", wantErr: true},
		{raw: "https://broker.acme.com", wantErr: true},
		{raw: "mqtt://user:pass@broker.acme.com", wantErr: true},
		{raw: "mqtt://", wantErr: true},
		{raw: "mqtt://broker.acme.com:99999", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)

			got, err := parseBrokerURL(context.Background(), nil, tt.raw)
			if tt.wantErr {
				r.ErrorIs(err, ErrMQTTBrokerURLInvalid)

				return
			}

			r.NoError(err)
			r.Equal(tt.want, got.String())
		})
	}
}

func TestMQTTStateFor(t *testing.T) {
	t.Parallel()

	ptr := func(s string) *string { return &s }

	tests := []struct {
		name       string
		event      string
		kind       string
		source     string
		resolution *string
		want       string
		publishes  bool
	}{
		{
			name:      "outage opens",
			event:     eventTypeIncidentCreated,
			kind:      models.IncidentKindCheck,
			want:      MQTTStateDown,
			publishes: true,
		},
		{
			name:      "outage reopens",
			event:     eventTypeIncidentReopened,
			kind:      models.IncidentKindCheck,
			want:      MQTTStateDown,
			publishes: true,
		},
		{
			name:      "outage escalates",
			event:     eventTypeIncidentEscalated,
			kind:      models.IncidentKindCheck,
			want:      MQTTStateDown,
			publishes: true,
		},
		{
			name:       "outage resolves",
			event:      eventTypeIncidentResolved,
			kind:       models.IncidentKindCheck,
			resolution: ptr(models.ResolutionTypeAuto),
			want:       MQTTStateUp,
			publishes:  true,
		},
		{
			name:       "manual resolve",
			event:      eventTypeIncidentResolved,
			kind:       models.IncidentKindCheck,
			resolution: ptr(models.ResolutionTypeManual),
			want:       MQTTStateUp,
			publishes:  true,
		},
		{
			name:       "check deleted",
			event:      eventTypeIncidentResolved,
			kind:       models.IncidentKindCheck,
			resolution: ptr(models.ResolutionTypeCheckDeleted),
			want:       MQTTStateUnknown,
			publishes:  true,
		},
		{
			name:       "check disabled",
			event:      eventTypeIncidentResolved,
			kind:       models.IncidentKindCheck,
			resolution: ptr(models.ResolutionTypeCheckDisabled),
			want:       MQTTStateUnknown,
			publishes:  true,
		},
		{
			name:      "degraded opens",
			event:     eventTypeIncidentCreated,
			kind:      models.IncidentKindDegraded,
			want:      MQTTStateDegraded,
			publishes: true,
		},
		{
			name:       "degraded resolves",
			event:      eventTypeIncidentResolved,
			kind:       models.IncidentKindDegraded,
			resolution: ptr(models.ResolutionTypeAuto),
			want:       MQTTStateUp,
			publishes:  true,
		},
		{
			name:       "degraded escalated to outage",
			event:      eventTypeIncidentResolved,
			kind:       models.IncidentKindDegraded,
			resolution: ptr(models.ResolutionTypeEscalated),
		},
		{name: "ack keeps state", event: eventTypeIncidentAcknowledged, kind: models.IncidentKindCheck},
		{name: "comment keeps state", event: eventTypeIncidentComment, kind: models.IncidentKindCheck},
		{name: "reminder keeps state", event: eventTypeIncidentReminder, kind: models.IncidentKindCheck},
		{name: "slo burn has no check state", event: eventTypeIncidentCreated, kind: models.IncidentKindSLOBurn},
		{
			name:   "declared incident has no check state",
			event:  eventTypeIncidentCreated,
			kind:   models.IncidentKindCheck,
			source: models.IncidentSourceDeclared,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)

			payload := mqttTestPayload(tt.event, nil)
			payload.Incident.Kind = tt.kind
			payload.Incident.ResolutionType = tt.resolution

			if tt.source != "" {
				payload.Incident.Source = tt.source
			}

			got, ok := mqttStateFor(payload)
			r.Equal(tt.publishes, ok)
			r.Equal(tt.want, got)
		})
	}
}

func TestMQTTSender_AckPublishesOnlyTheEvent(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	msgs, err := (&MQTTSender{}).buildMessages(&mqttSettings{},
		mqttTestPayload(eventTypeIncidentAcknowledged, nil), time.Now())
	r.NoError(err)
	r.Len(msgs, 1)
	r.Equal("solidping/acme/events", msgs[0].topic)
}

func TestMQTTTopicSegment(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.Equal("a_b_c_d", mqttTopicSegment("a/b+c#d"))
	r.Equal("ab", mqttTopicSegment("a\x00b"))

	msgs, err := (&MQTTSender{}).buildMessages(&mqttSettings{}, func() *Payload {
		p := mqttTestPayload(eventTypeIncidentCreated, nil)
		p.Check.Slug = nil

		return p
	}(), time.Now())
	r.NoError(err)
	r.Equal("solidping/acme/checks/018e4a2b-check/state", msgs[0].topic)
}

func TestValidateMQTTSettings(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()

	r.NoError(ValidateMQTTSettings(ctx, nil, models.JSONMap{}))
	r.NoError(ValidateMQTTSettings(ctx, nil, models.JSONMap{"broker_url": "mqtts://broker.acme.com", "qos": 1}))
	r.ErrorIs(ValidateMQTTSettings(ctx, nil, models.JSONMap{"qos": 2}), ErrMQTTQoSInvalid)
	r.ErrorIs(ValidateMQTTSettings(ctx, nil, models.JSONMap{"state_topic": "home/#/$check_id"}), ErrMQTTTopicInvalid)
	r.ErrorIs(ValidateMQTTSettings(ctx, nil, models.JSONMap{"events_topic": "home/+/events"}), ErrMQTTTopicInvalid)
	r.ErrorIs(ValidateMQTTSettings(ctx, nil, models.JSONMap{"events_topic": "/home/events"}), ErrMQTTTopicInvalid)
	r.ErrorIs(ValidateMQTTSettings(ctx, nil, models.JSONMap{"state_topic": "home//$check_id"}), ErrMQTTTopicInvalid)
	r.ErrorIs(ValidateMQTTSettings(ctx, nil, models.JSONMap{"state_topic": "home/$org/state"}),
		ErrMQTTStateTopicNeedsCheck)
	r.NoError(ValidateMQTTSettings(ctx, nil, models.JSONMap{"state_topic": "solidping/checks/$check_slug/state"}))
	r.ErrorIs(ValidateMQTTSettings(ctx, nil, models.JSONMap{"broker_url": "ws://broker.acme.com"}),
		ErrMQTTBrokerURLInvalid)
	r.ErrorIs(ValidateMQTTSettings(ctx, egress.New(false), models.JSONMap{"broker_url": "mqtt://10.0.0.5"}),
		ErrMQTTBrokerURLInvalid)

	_, err := parseMQTTSettings(models.JSONMap{})
	r.ErrorIs(err, ErrMQTTBrokerURLNotConfigured)
}

// selfSignedTLSConfig borrows the self-signed certificate of an httptest TLS
// server.
func selfSignedTLSConfig(t *testing.T) *tls.Config {
	t.Helper()

	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.StartTLS()
	t.Cleanup(srv.Close)

	return &tls.Config{Certificates: srv.TLS.Certificates, MinVersion: tls.VersionTLS12}
}

func TestMQTTSender_TLSBroker(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	broker := &mqttFakeBroker{tlsConfig: selfSignedTLSConfig(t)}
	url := broker.start(t)

	// The self-signed certificate is refused unless verification is skipped.
	err := (&MQTTSender{}).Send(context.Background(), newJobCtx(),
		mqttTestPayload(eventTypeIncidentCreated, models.JSONMap{"broker_url": url}))
	r.ErrorIs(err, errMQTTPublishFailed)

	r.NoError((&MQTTSender{}).Send(context.Background(), newJobCtx(),
		mqttTestPayload(eventTypeIncidentCreated, models.JSONMap{
			"broker_url": url, "tls_skip_verify": true, "qos": 1,
		})))
	r.Len(broker.messages(), 2)
}

func TestMQTTSender_BrokerDropsOnPublish(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	broker := &mqttFakeBroker{dropOnPub: true}
	url := broker.start(t)

	err := (&MQTTSender{}).Send(context.Background(), newJobCtx(),
		mqttTestPayload(eventTypeIncidentCreated, models.JSONMap{"broker_url": url, "qos": 1}))
	r.ErrorIs(err, errMQTTPublishFailed)
}

func TestMQTTSender_SendRejectsBadSettings(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	enforcing := &jobdef.JobContext{
		Logger:   slog.Default(),
		Services: &services.Registry{EgressGuard: egress.New(false)},
	}

	tests := []struct {
		name     string
		jctx     *jobdef.JobContext
		settings models.JSONMap
		want     error
	}{
		{name: "no broker", jctx: newJobCtx(), settings: models.JSONMap{}, want: ErrMQTTBrokerURLNotConfigured},
		{
			name: "bad qos", jctx: newJobCtx(), settings: models.JSONMap{"broker_url": "mqtt://b", "qos": 5},
			want: ErrMQTTQoSInvalid,
		},
		{
			name: "bad scheme", jctx: newJobCtx(), settings: models.JSONMap{"broker_url": "http://b"},
			want: ErrMQTTBrokerURLInvalid,
		},
		{
			name: "private broker under policy", jctx: enforcing, settings: models.JSONMap{"broker_url": "mqtt://127.0.0.1"},
			want: ErrMQTTBrokerURLInvalid,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := (&MQTTSender{}).Send(ctx, tt.jctx, mqttTestPayload(eventTypeIncidentCreated, tt.settings))
			require.ErrorIs(t, err, tt.want)
		})
	}
}

func TestMQTTSender_Registered(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	sender, ok := GetSender(models.ConnectionTypeMQTT)
	r.True(ok)
	r.IsType(&MQTTSender{}, sender)
	r.True(models.CapabilitiesFor(models.ConnectionTypeMQTT).CanNotify)
}
