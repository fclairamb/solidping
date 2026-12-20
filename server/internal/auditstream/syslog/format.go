// Package syslog formats audit events as RFC 5424 syslog messages, framed for
// a TCP or TLS transport (RFC 6587, RFC 5425). Spec 2026-12-16-06 §2.
package syslog

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/fclairamb/solidping/server/internal/auditstream"
)

// Defaults and limits of the message.
const (
	// DefaultAppName is the APP-NAME when the setting is empty.
	DefaultAppName = "solidping"
	// DefaultFacility is logaudit (13), the facility RFC 5424 reserves for
	// audit logs.
	DefaultFacility = 13
	// MaxMessageBytes is the size above which the event payload is replaced
	// by {"truncated": true}.
	MaxMessageBytes = 32 << 10

	maxFacility    = 23
	maxAppName     = 48
	maxHostname    = 255
	maxMsgID       = 32
	severityNotice = 5
	severityWarn   = 4
	nilValue       = "-"
	timestampFmt   = "2006-01-02T15:04:05.000000Z"
	syslogVersion  = "1"
)

// Framings of a TCP transport.
const (
	// FramingOctetCounting writes "<length> <message>" (RFC 6587 §3.4.1), the
	// only framing RFC 5425 allows. The default.
	FramingOctetCounting = "octet-counting"
	// FramingNewline writes "<message>\n" (non-transparent framing).
	FramingNewline = "newline"
)

var (
	// ErrInvalidFacility is an unknown facility name or a number outside 0-23.
	ErrInvalidFacility = errors.New("facility must be a facility name or a number from 0 to 23")
	// ErrInvalidAppName is an app name that is not 1 to 48 printable ASCII
	// characters without space.
	ErrInvalidAppName = errors.New("appName must be 1 to 48 printable ASCII characters, without space")
	// ErrInvalidHostname is a hostname that is not 1 to 255 printable ASCII
	// characters without space.
	ErrInvalidHostname = errors.New("hostname must be at most 255 printable ASCII characters, without space")
	// ErrInvalidFraming is a framing other than octet-counting or newline.
	ErrInvalidFraming = errors.New("framing must be octet-counting or newline")
)

//nolint:gochecknoglobals // constant lookup table
var facilities = map[string]int{
	"kern": 0, "user": 1, "mail": 2, "daemon": 3, "auth": 4, "syslog": 5, "lpr": 6, "news": 7,
	"uucp": 8, "cron": 9, "authpriv": 10, "ftp": 11, "ntp": 12, "logaudit": 13, "logalert": 14,
	"clock": 15, "local0": 16, "local1": 17, "local2": 18, "local3": 19, "local4": 20,
	"local5": 21, "local6": 22, "local7": 23,
}

// ParseFacility reads a facility setting: absent or empty is the default, a
// name (kern, auth, logaudit, local0...) or a number from 0 to 23, as a JSON
// number or a numeric string.
func ParseFacility(raw any) (int, error) {
	switch value := raw.(type) {
	case nil:
		return DefaultFacility, nil
	case float64:
		if value != math.Trunc(value) || value < 0 || value > maxFacility {
			return 0, ErrInvalidFacility
		}

		return int(value), nil
	case int:
		return facilityNumber(value)
	case string:
		name := strings.ToLower(strings.TrimSpace(value))
		if name == "" {
			return DefaultFacility, nil
		}

		if code, ok := facilities[name]; ok {
			return code, nil
		}

		number, err := strconv.Atoi(name)
		if err != nil {
			return 0, ErrInvalidFacility
		}

		return facilityNumber(number)
	default:
		return 0, ErrInvalidFacility
	}
}

func facilityNumber(value int) (int, error) {
	if value < 0 || value > maxFacility {
		return 0, ErrInvalidFacility
	}

	return value, nil
}

// printableASCII reports whether s is made of PRINTUSASCII (33 to 126).
func printableASCII(s string) bool {
	for i := range len(s) {
		if s[i] < '!' || s[i] > '~' {
			return false
		}
	}

	return true
}

// ValidateAppName checks an APP-NAME setting; empty means the default.
func ValidateAppName(name string) error {
	if name == "" {
		return nil
	}

	if len(name) > maxAppName || !printableASCII(name) {
		return ErrInvalidAppName
	}

	return nil
}

// ValidateHostname checks a HOSTNAME setting; empty means the default.
func ValidateHostname(name string) error {
	if len(name) > maxHostname || !printableASCII(name) {
		return ErrInvalidHostname
	}

	return nil
}

// ValidateFraming checks a framing setting; empty means octet-counting.
func ValidateFraming(framing string) error {
	if framing == "" || framing == FramingOctetCounting || framing == FramingNewline {
		return nil
	}

	return ErrInvalidFraming
}

// SeverityCode is the syslog severity of a level: 4 (warning) or 5 (notice).
func SeverityCode(level auditstream.Level) int {
	if level == auditstream.LevelWarning {
		return severityWarn
	}

	return severityNotice
}

// Priority is the PRI of an event type: facility * 8 + severity.
func Priority(facility int, eventType string) int {
	return facility*8 + SeverityCode(auditstream.Severity(eventType))
}

// Options are the header fields of the settings, already validated.
type Options struct {
	Facility int
	AppName  string // DefaultAppName when empty
	Hostname string // NILVALUE when empty
}

// MsgID is the MSGID of an event type: the type cut at 32 characters.
func MsgID(eventType string) string {
	if eventType == "" {
		return nilValue
	}

	if len(eventType) > maxMsgID {
		return eventType[:maxMsgID]
	}

	return eventType
}

// Format builds the RFC 5424 message of one event. MSG is the wire event as
// compact JSON, byte for byte what the webhook sends in data. A message above
// MaxMessageBytes has its payload replaced by {"truncated": true}, so the
// receiver keeps the uid to read the event through the API.
func Format(event *auditstream.WireEvent, opts Options) ([]byte, error) {
	header := formatHeader(event, opts)

	body, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("encoding audit event: %w", err)
	}

	if len(header)+len(body) > MaxMessageBytes {
		cut := *event
		cut.Payload = map[string]any{"truncated": true}

		if body, err = json.Marshal(&cut); err != nil {
			return nil, fmt.Errorf("encoding audit event: %w", err)
		}
	}

	return append([]byte(header), body...), nil
}

func formatHeader(event *auditstream.WireEvent, opts Options) string {
	appName := opts.AppName
	if appName == "" {
		appName = DefaultAppName
	}

	hostname := opts.Hostname
	if hostname == "" {
		hostname = nilValue
	}

	return fmt.Sprintf("<%d>%s %s %s %s %s %s %s ",
		Priority(opts.Facility, event.EventType), syslogVersion,
		event.CreatedAt.UTC().Format(timestampFmt), hostname, appName, nilValue,
		MsgID(event.EventType), nilValue)
}

// Frame frames a message for the stream: "<length> <message>" for octet
// counting (the default), "<message>\n" for newline.
//
// slices.Concat sizes the copy itself and panics on an overflow, where a
// hand-computed capacity would wrap around silently.
func Frame(msg []byte, framing string) []byte {
	if framing == FramingNewline {
		return slices.Concat(msg, []byte{'\n'})
	}

	return slices.Concat([]byte(strconv.Itoa(len(msg))+" "), msg)
}
