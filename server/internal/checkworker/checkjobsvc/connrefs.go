package checkjobsvc

import (
	"context"
	"errors"
	neturl "net/url"
	"strconv"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	mqttconfig "github.com/fclairamb/solidping/server/internal/checkers/checkmqtt/config"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// The errors an unresolvable connectionUid gives. Their text becomes the
// check's error result, so it never carries a setting of the integration.
var (
	// ErrMQTTConnectionNotFound covers a missing, deleted, foreign or
	// non-mqtt integration alike: a check must not learn which.
	ErrMQTTConnectionNotFound = errors.New("MQTT integration not found")
	// ErrMQTTConnectionDisabled is a referenced integration turned off.
	ErrMQTTConnectionDisabled = errors.New("MQTT integration is disabled")
	// ErrMQTTConnectionForbidden is the deployment's integration policy
	// refusing the mqtt type (spec 2026-12-12-06).
	ErrMQTTConnectionForbidden = errors.New("MQTT integrations are disabled on this deployment")
	// ErrMQTTConnectionUnreadable is an integration whose settings cannot be
	// opened or whose broker URL cannot be parsed.
	ErrMQTTConnectionUnreadable = errors.New("MQTT integration settings cannot be read")
)

const (
	mqttDefaultPort    = 1883
	mqttDefaultTLSPort = 8883
)

// ConnectionStore is the slice of the database ConnectionOverlay reads.
type ConnectionStore interface {
	GetChannel(ctx context.Context, uid string) (*models.Integration, error)
}

// ConnectionSource is what resolving a check's connectionUid needs: the
// integration rows, the key that opens their private settings, and the
// deployment's integration policy (a nil Config allows every type).
type ConnectionSource struct {
	Store  ConnectionStore
	Creds  credentials.Service
	Config *config.Config
}

// ConnectionOverlay resolves the `connectionUid` of an mqtt check into the
// broker settings of the integration it names (issue #1410), as the overlay
// to lay over the stored config. Like ParamOverlay, the reference is stored and
// the value resolved at the claim and dispatch boundary, never written to a row:
// a change on the integration applies at the next run.
//
// It returns an empty overlay, without reading anything, for any other check
// type and for an mqtt check without connectionUid. The overlay also blanks
// connectionUid, so the merged config is the plain host-based one the checker's
// Validate accepts.
//
// The integration must exist, be of type mqtt, be enabled, belong to orgUID
// and be allowed by the deployment's policy. The organization is compared at
// each resolution. Any failure is an error the caller turns into an explicit
// error result: never a run against an empty host.
func ConnectionOverlay(
	ctx context.Context, src ConnectionSource, orgUID, checkType string, cfg map[string]any,
) (map[string]any, error) {
	uid := connectionUIDOf(checkType, cfg)
	if uid == "" {
		return map[string]any{}, nil
	}

	conn, err := LoadMQTTConnection(ctx, src, orgUID, uid)
	if err != nil {
		return nil, err
	}

	settings, err := credentials.OpenConnectionSettings(ctx, src.Creds, conn)
	if err != nil {
		return nil, ErrMQTTConnectionUnreadable
	}

	return mqttOverlayFromSettings(settings)
}

// LoadMQTTConnection loads the integration a check's connectionUid names and
// asserts it may serve as the check's broker. It is shared with the save-time
// validation, so the two cannot disagree.
func LoadMQTTConnection(
	ctx context.Context, src ConnectionSource, orgUID, uid string,
) (*models.Integration, error) {
	if src.Store == nil {
		return nil, ErrMQTTConnectionNotFound
	}

	conn, err := src.Store.GetChannel(ctx, uid)
	if err != nil || conn == nil || conn.DeletedAt != nil ||
		conn.OrganizationUID != orgUID || conn.Type != models.ConnectionTypeMQTT {
		return nil, ErrMQTTConnectionNotFound
	}

	if !src.Config.IntegrationTypeAllowed(string(conn.Type)) {
		return nil, ErrMQTTConnectionForbidden
	}

	if !conn.Enabled {
		return nil, ErrMQTTConnectionDisabled
	}

	return conn, nil
}

// ConnectionSecretValues returns the secret values a connection overlay put
// in the config, for the result masking: a resolved password must be masked
// in what the checker reports, as a resolved `${param:…}` is.
func ConnectionSecretValues(overlay map[string]any) []string {
	if password, _ := overlay[mqttconfig.KeyPassword].(string); password != "" {
		return []string{password}
	}

	return nil
}

// connectionUIDOf returns the connectionUid of an mqtt check config, or "".
func connectionUIDOf(checkType string, cfg map[string]any) string {
	if checkerdef.CheckType(checkType) != checkerdef.CheckTypeMQTT {
		return ""
	}

	uid, _ := cfg[mqttconfig.KeyConnectionUID].(string)

	return uid
}

// mqttOverlayFromSettings maps an MQTT integration's settings onto the mqtt
// check keys. The integration's client_id, topics, qos and retain are not
// used: the check keeps its own random client ID, as a second session with
// the channel's client_id would make the broker disconnect the first one.
func mqttOverlayFromSettings(settings map[string]any) (map[string]any, error) {
	raw, _ := settings["broker_url"].(string)

	parsed, err := neturl.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Hostname() == "" {
		return nil, ErrMQTTConnectionUnreadable
	}

	port := mqttDefaultPort
	tls := false

	switch strings.ToLower(parsed.Scheme) {
	case "mqtt":
	case "mqtts":
		port, tls = mqttDefaultTLSPort, true
	default:
		return nil, ErrMQTTConnectionUnreadable
	}

	if raw := parsed.Port(); raw != "" {
		n, convErr := strconv.Atoi(raw)
		if convErr != nil || n < 1 || n > 65535 {
			return nil, ErrMQTTConnectionUnreadable
		}

		port = n
	}

	overlay := map[string]any{
		mqttconfig.KeyConnectionUID: "",
		mqttconfig.KeyHost:          parsed.Hostname(),
		mqttconfig.KeyPort:          port,
	}

	if tls {
		overlay[mqttconfig.KeyTLS] = true
	}

	for _, key := range []string{mqttconfig.KeyUsername, mqttconfig.KeyPassword} {
		if value, _ := settings[key].(string); value != "" {
			overlay[key] = value
		}
	}

	if skip, _ := settings["tls_skip_verify"].(bool); skip {
		overlay[mqttconfig.KeyVerifySsl] = false
	}

	return overlay, nil
}
