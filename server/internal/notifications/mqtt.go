package notifications

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	neturl "net/url"
	"strconv"
	"strings"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

// MQTT settings keys, shared with the integration handlers' save-time
// validation. snake_case to match the dashboard form, like gotify.
const (
	MQTTSettingBrokerURL   = "broker_url"
	MQTTSettingStateTopic  = "state_topic"
	MQTTSettingEventsTopic = "events_topic"
	MQTTSettingQoS         = "qos"
)

const (
	mqttTimeout           = 30 * time.Second
	mqttDisconnectQuiesce = 250 // milliseconds paho waits for in-flight work on Disconnect
	mqttVarOrg            = "$org"
	mqttVarCheckSlug      = "$check_slug"
	mqttVarCheckID        = "$check_id"
	mqttDefaultPort       = "1883"
	mqttDefaultTLSPort    = "8883"
	mqttMaxQoS            = 1
)

// Topic templates used when the channel leaves them empty.
const (
	// MQTTDefaultStateTopic is the default retained state topic, one per check.
	MQTTDefaultStateTopic = "solidping/" + mqttVarOrg + "/checks/" + mqttVarCheckSlug + "/state"
	// MQTTDefaultEventsTopic is the default topic of incident events.
	MQTTDefaultEventsTopic = "solidping/" + mqttVarOrg + "/events"
)

// MQTT check states published on the retained state topic.
const (
	MQTTStateUp       = "up"
	MQTTStateDown     = "down"
	MQTTStateDegraded = "degraded"
	MQTTStateUnknown  = "unknown"
)

var (
	// ErrMQTTBrokerURLNotConfigured is returned when the broker URL is missing.
	ErrMQTTBrokerURLNotConfigured = newConfigError("mqtt broker url not configured", "broker URL")
	// ErrMQTTBrokerURLInvalid wraps every rejection of a broker URL: a bad
	// scheme, embedded credentials, a missing host, or a host the egress
	// policy refuses.
	ErrMQTTBrokerURLInvalid = errors.New("broker url must be a public mqtt:// or mqtts:// endpoint")
	// ErrMQTTTopicInvalid is returned for a topic template carrying an MQTT
	// wildcard, a null character or an empty level: a publish topic cannot
	// hold the first two, and the third is almost always a typo.
	ErrMQTTTopicInvalid = errors.New("topic must not contain +, #, a null character or an empty level")
	// ErrMQTTStateTopicNeedsCheck is returned for a state topic template that
	// names no check: every check would overwrite the same retained topic.
	ErrMQTTStateTopicNeedsCheck = errors.New("state topic must contain $check_slug or $check_id")
	// ErrMQTTQoSInvalid is returned for a QoS other than 0 or 1.
	ErrMQTTQoSInvalid = errors.New("qos must be 0 or 1")
	// errMQTTPublishFailed is returned when the broker refuses or times out.
	errMQTTPublishFailed = errors.New("mqtt publish failed")
)

// MQTTSender publishes incident events, and the state of the check they are
// about, to an MQTT broker (issue #1403). It is meant for home automation
// (Home Assistant, Node-RED, n8n): the retained state topic always holds the
// latest known state of a check, the events topic carries the same JSON as
// the webhook channel.
type MQTTSender struct{}

// mqttSettings is the per-connection settings shape of an MQTT channel.
type mqttSettings struct {
	BrokerURL     string `json:"broker_url"` //nolint:tagliatelle // matches dashboard form key
	ClientID      string `json:"client_id"`  //nolint:tagliatelle // matches dashboard form key
	Username      string `json:"username"`
	Password      string `json:"password"`
	StateTopic    string `json:"state_topic"`  //nolint:tagliatelle // matches dashboard form key
	EventsTopic   string `json:"events_topic"` //nolint:tagliatelle // matches dashboard form key
	QoS           *int   `json:"qos"`
	Retain        *bool  `json:"retain"`
	SkipTLSVerify bool   `json:"tls_skip_verify"` //nolint:tagliatelle // matches dashboard form key
}

// MQTTStatePayload is the JSON published, retained, on
// the state topic (by default `solidping/<org>/checks/<check>/state`).
type MQTTStatePayload struct {
	State       string    `json:"state"`
	CheckUID    string    `json:"checkUid"`
	CheckSlug   string    `json:"checkSlug,omitempty"`
	CheckName   string    `json:"checkName"`
	CheckType   string    `json:"checkType"`
	IncidentUID string    `json:"incidentUid,omitempty"`
	Event       string    `json:"event"`
	Since       time.Time `json:"since"`
	Timestamp   time.Time `json:"timestamp"`
}

// mqttMessage is one publish of a delivery.
type mqttMessage struct {
	topic  string
	body   []byte
	retain bool
}

// Send publishes the event, and the check state when the event changes it.
func (s *MQTTSender) Send(ctx context.Context, jctx *jobdef.JobContext, payload *Payload) error {
	settings, err := parseMQTTSettings(payload.Integration.Settings)
	if err != nil {
		return err
	}

	guard := egressGuardFrom(jctx)

	broker, err := parseBrokerURL(ctx, guard, settings.BrokerURL)
	if err != nil {
		return err
	}

	messages, err := s.buildMessages(settings, payload, time.Now().UTC())
	if err != nil {
		return err
	}

	return s.publish(ctx, guard, broker, settings, messages)
}

// buildMessages returns the publishes of one delivery: the check state first
// (when the event changes it), then the event itself.
func (s *MQTTSender) buildMessages(settings *mqttSettings, payload *Payload, now time.Time) ([]mqttMessage, error) {
	expand := mqttTopicExpander(payload)

	messages := make([]mqttMessage, 0, 2)

	if state, ok := mqttStateFor(payload); ok {
		body, err := json.Marshal(buildMQTTState(state, payload, now))
		if err != nil {
			return nil, fmt.Errorf("marshaling mqtt state: %w", err)
		}

		messages = append(messages, mqttMessage{
			topic:  expand.Replace(settings.stateTopic()),
			body:   body,
			retain: settings.retain(),
		})
	}

	event := (&WebhookSender{}).buildPayload(payload)
	event.Timestamp = now

	body, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("marshaling mqtt event: %w", err)
	}

	// Events are never retained: a subscriber connecting later must not
	// replay an old incident event as if it just happened.
	messages = append(messages, mqttMessage{topic: expand.Replace(settings.eventsTopic()), body: body})

	return messages, nil
}

func (s *MQTTSender) publish(
	ctx context.Context, guard *egress.Guard, broker *neturl.URL, settings *mqttSettings, messages []mqttMessage,
) error {
	client := mqtt.NewClient(mqttClientOptions(ctx, guard, broker, settings))

	token := client.Connect()
	if !token.WaitTimeout(mqttTimeout) {
		return fmt.Errorf("%w: connection timeout", errMQTTPublishFailed)
	}

	if err := token.Error(); err != nil {
		return fmt.Errorf("%w: connecting to broker: %w", errMQTTPublishFailed, err)
	}

	defer client.Disconnect(mqttDisconnectQuiesce)

	qos := byte(settings.qos())

	for i := range messages {
		msg := &messages[i]
		pub := client.Publish(msg.topic, qos, msg.retain, msg.body)
		if !pub.WaitTimeout(mqttTimeout) {
			return fmt.Errorf("%w: publish timeout on %s", errMQTTPublishFailed, msg.topic)
		}

		if err := pub.Error(); err != nil {
			return fmt.Errorf("%w: publishing to %s: %w", errMQTTPublishFailed, msg.topic, err)
		}
	}

	return nil
}

// mqttClientOptions builds the paho options of one delivery. The connection
// is always opened by our own dial function, through the egress guard, so the
// broker host obeys the same outbound policy as the HTTP senders (paho's own
// dialer would bypass it).
func mqttClientOptions(
	ctx context.Context, guard *egress.Guard, broker *neturl.URL, settings *mqttSettings,
) *mqtt.ClientOptions {
	clientID := settings.ClientID
	if clientID == "" {
		// A fresh id per delivery: two deliveries running at the same time
		// with one id would make the broker drop the first connection.
		clientID = "solidping-" + uuid.NewString()[:8]
	}

	opts := mqtt.NewClientOptions().
		AddBroker(broker.String()).
		SetClientID(clientID).
		SetCleanSession(true).
		SetAutoReconnect(false).
		SetConnectRetry(false).
		SetConnectTimeout(mqttTimeout).
		SetWriteTimeout(mqttTimeout)

	if settings.Username != "" {
		opts.SetUsername(settings.Username)
	}

	if settings.Password != "" {
		opts.SetPassword(settings.Password)
	}

	serverName := broker.Hostname()
	skipVerify := settings.SkipTLSVerify

	opts.SetCustomOpenConnectionFn(func(uri *neturl.URL, _ mqtt.ClientOptions) (net.Conn, error) {
		return dialMQTTBroker(ctx, guard, uri, serverName, skipVerify)
	})

	return opts
}

// dialMQTTBroker dials the broker through guard and wraps the connection in
// TLS for mqtts.
func dialMQTTBroker(
	ctx context.Context, guard *egress.Guard, uri *neturl.URL, serverName string, skipVerify bool,
) (net.Conn, error) {
	dialCtx, cancel := context.WithTimeout(ctx, mqttTimeout)
	defer cancel()

	conn, err := guard.DialContext(dialCtx, "tcp", uri.Host)
	if err != nil {
		return nil, err
	}

	if uri.Scheme != "mqtts" {
		return conn, nil
	}

	tlsConn := tls.Client(conn, &tls.Config{
		ServerName:         serverName,
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: skipVerify, // opt-in by the channel's tls_skip_verify, for a self-signed broker
	})

	if err := tlsConn.HandshakeContext(dialCtx); err != nil {
		_ = conn.Close()

		return nil, err
	}

	return tlsConn, nil
}

// mqttStateFor returns the state a delivery publishes on the check's state
// topic, and false when the event does not change it. Only check outages and
// degradations carry a check state: an SLO burn alert or a declared incident
// says nothing about whether one check is up. Comments, acknowledgments and
// reminders leave the state as it is.
func mqttStateFor(payload *Payload) (string, bool) {
	inc := payload.Incident
	if inc == nil || payload.Check == nil || inc.Source == models.IncidentSourceDeclared {
		return "", false
	}

	degraded := inc.Kind == models.IncidentKindDegraded
	if !degraded && inc.Kind != models.IncidentKindCheck && inc.Kind != "" {
		return "", false
	}

	switch payload.EventType {
	case eventTypeIncidentCreated, eventTypeIncidentReopened, eventTypeIncidentEscalated:
		if degraded {
			return MQTTStateDegraded, true
		}

		return MQTTStateDown, true
	case eventTypeIncidentResolved:
		return mqttResolvedState(inc)
	default:
		return "", false
	}
}

// mqttResolvedState maps how an incident closed to the check state.
func mqttResolvedState(inc *models.Incident) (string, bool) {
	resolution := ""
	if inc.ResolutionType != nil {
		resolution = *inc.ResolutionType
	}

	switch resolution {
	case models.ResolutionTypeEscalated:
		// A degraded incident closed because a real outage opened: the
		// outage's own delivery publishes "down". Publishing "up" here could
		// land after it and leave a down check showing up.
		return "", false
	case models.ResolutionTypeCheckDeleted, models.ResolutionTypeCheckDisabled:
		// The check stopped running; nobody knows its state any more.
		return MQTTStateUnknown, true
	default:
		return MQTTStateUp, true
	}
}

func buildMQTTState(state string, payload *Payload, now time.Time) MQTTStatePayload {
	since := payload.Incident.StartedAt
	if state != MQTTStateDown && state != MQTTStateDegraded && payload.Incident.ResolvedAt != nil {
		since = *payload.Incident.ResolvedAt
	}

	slug := ""
	if payload.Check.Slug != nil {
		slug = *payload.Check.Slug
	}

	return MQTTStatePayload{
		State:       state,
		CheckUID:    payload.Check.UID,
		CheckSlug:   slug,
		CheckName:   getCheckName(payload.Check),
		CheckType:   payload.Check.Type,
		IncidentUID: payload.Incident.UID,
		Event:       payload.EventType,
		Since:       since.UTC(),
		Timestamp:   now,
	}
}

// mqttCheckSegment is the check's topic segment: its slug, or its UID for a
// check without one.
func mqttCheckSegment(check *models.Check) string {
	if check.Slug != nil {
		if seg := mqttTopicSegment(*check.Slug); seg != "" {
			return seg
		}
	}

	return mqttTopicSegment(check.UID)
}

// mqttTopicSegment makes s safe as one topic level: the level separator and
// the wildcards become "_", null characters are dropped.
func mqttTopicSegment(segment string) string {
	return strings.Map(func(char rune) rune {
		switch char {
		case '/', '+', '#':
			return '_'
		case 0:
			return -1
		default:
			return char
		}
	}, strings.TrimSpace(segment))
}

func (m *mqttSettings) stateTopic() string {
	if t := strings.TrimSpace(m.StateTopic); t != "" {
		return t
	}

	return MQTTDefaultStateTopic
}

func (m *mqttSettings) eventsTopic() string {
	if t := strings.TrimSpace(m.EventsTopic); t != "" {
		return t
	}

	return MQTTDefaultEventsTopic
}

// mqttTopicExpander replaces the template variables of a topic with the
// delivery's values, each made safe as one topic level.
func mqttTopicExpander(payload *Payload) *strings.Replacer {
	org := mqttTopicSegment(payload.OrgSlug)
	if org == "" && payload.Incident != nil {
		org = mqttTopicSegment(payload.Incident.OrganizationUID)
	}

	slug, checkID := "", ""
	if payload.Check != nil {
		slug = mqttCheckSegment(payload.Check)
		checkID = mqttTopicSegment(payload.Check.UID)
	}

	return strings.NewReplacer(mqttVarOrg, org, mqttVarCheckSlug, slug, mqttVarCheckID, checkID)
}

func (m *mqttSettings) qos() int {
	if m.QoS == nil {
		return 0
	}

	return *m.QoS
}

// retain reports whether the state topic is retained: on unless turned off,
// since a state a new subscriber cannot read is of little use.
func (m *mqttSettings) retain() bool {
	return m.Retain == nil || *m.Retain
}

func parseMQTTSettings(raw models.JSONMap) (*mqttSettings, error) {
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("parsing mqtt settings: %w", err)
	}

	var settings mqttSettings
	if unmarshalErr := json.Unmarshal(data, &settings); unmarshalErr != nil {
		return nil, fmt.Errorf("parsing mqtt settings: %w", unmarshalErr)
	}

	if strings.TrimSpace(settings.BrokerURL) == "" {
		return nil, ErrMQTTBrokerURLNotConfigured
	}

	if optErr := validateMQTTOptions(&settings); optErr != nil {
		return nil, optErr
	}

	return &settings, nil
}

func validateMQTTOptions(settings *mqttSettings) error {
	if err := validateMQTTTopic(settings.stateTopic()); err != nil {
		return err
	}

	if err := validateMQTTTopic(settings.eventsTopic()); err != nil {
		return err
	}

	state := settings.stateTopic()
	if !strings.Contains(state, mqttVarCheckSlug) && !strings.Contains(state, mqttVarCheckID) {
		return ErrMQTTStateTopicNeedsCheck
	}

	if settings.QoS != nil && (*settings.QoS < 0 || *settings.QoS > mqttMaxQoS) {
		return ErrMQTTQoSInvalid
	}

	return nil
}

// validateMQTTTopic rejects a topic template a publish cannot use.
func validateMQTTTopic(topic string) error {
	if strings.ContainsAny(topic, "+#\x00") {
		return ErrMQTTTopicInvalid
	}

	for _, level := range strings.Split(topic, "/") {
		if level == "" {
			return ErrMQTTTopicInvalid
		}
	}

	return nil
}

// ValidateMQTTSettings checks an MQTT channel's settings at save time: the
// broker URL (scheme, no embedded credentials, egress policy), the topic
// templates and the QoS. An absent broker URL is left to the sender, like the
// other sender URLs.
func ValidateMQTTSettings(ctx context.Context, guard *egress.Guard, raw models.JSONMap) error {
	data, err := json.Marshal(raw)
	if err != nil {
		return fmt.Errorf("parsing mqtt settings: %w", err)
	}

	var settings mqttSettings
	if unmarshalErr := json.Unmarshal(data, &settings); unmarshalErr != nil {
		return fmt.Errorf("parsing mqtt settings: %w", unmarshalErr)
	}

	if optErr := validateMQTTOptions(&settings); optErr != nil {
		return optErr
	}

	if strings.TrimSpace(settings.BrokerURL) == "" {
		return nil
	}

	_, err = parseBrokerURL(ctx, guard, settings.BrokerURL)

	return err
}

// parseBrokerURL parses and validates a broker URL, adding the default port
// of its scheme when it has none. Only mqtt:// and mqtts:// are accepted:
// paho's websocket transport dials on its own and would bypass the egress
// guard, and unix:// would open a local socket.
func parseBrokerURL(ctx context.Context, guard *egress.Guard, raw string) (*neturl.URL, error) {
	parsed, err := neturl.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMQTTBrokerURLInvalid, err)
	}

	parsed.Scheme = strings.ToLower(parsed.Scheme)

	defaultPort := mqttDefaultPort

	switch parsed.Scheme {
	case "mqtt":
	case "mqtts":
		defaultPort = mqttDefaultTLSPort
	default:
		return nil, fmt.Errorf("%w: scheme must be mqtt or mqtts, got %q", ErrMQTTBrokerURLInvalid, parsed.Scheme)
	}

	if parsed.User != nil {
		return nil, fmt.Errorf("%w: put the username and password in their own fields", ErrMQTTBrokerURLInvalid)
	}

	if err := checkSenderHost(ctx, guard, parsed.Hostname(), ErrMQTTBrokerURLInvalid); err != nil {
		return nil, err
	}

	port := parsed.Port()
	if port == "" {
		port = defaultPort
	} else if n, convErr := strconv.Atoi(port); convErr != nil || n < 1 || n > 65535 {
		return nil, fmt.Errorf("%w: invalid port %q", ErrMQTTBrokerURLInvalid, port)
	}

	return &neturl.URL{Scheme: parsed.Scheme, Host: net.JoinHostPort(parsed.Hostname(), port)}, nil
}
