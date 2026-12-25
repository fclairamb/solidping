package configregistry

import (
	"maps"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

const (
	keyHost       = "host"
	keyPort       = "port"
	keyBrokers    = "brokers"
	keyNameserver = "nameserver"
)

// targetKeys gives, for each check type probing a host, the config key that
// holds a bare hostname or IP address. People paste URLs there, which no
// resolver can look up. checkdocker is absent on purpose: its `host` is the
// URI of the Docker daemon. TestTargetKeysCoverEveryHostType fails when a new
// type with a `host` is missing.
//
//nolint:gochecknoglobals // read-only lookup table
var targetKeys = map[checkerdef.CheckType]string{
	checkerdef.CheckTypeA2S:        keyHost,
	checkerdef.CheckTypeClickHouse: keyHost,
	checkerdef.CheckTypeDNS:        keyHost,
	checkerdef.CheckTypeDNSBL:      "target",
	checkerdef.CheckTypeDomain:     "domain",
	checkerdef.CheckTypeFTP:        keyHost,
	checkerdef.CheckTypeGRPC:       keyHost,
	checkerdef.CheckTypeICMP:       keyHost,
	checkerdef.CheckTypeIMAP:       keyHost,
	checkerdef.CheckTypeMinecraft:  keyHost,
	checkerdef.CheckTypeMongoDB:    keyHost,
	checkerdef.CheckTypeMQTT:       keyHost,
	checkerdef.CheckTypeMSSQL:      keyHost,
	checkerdef.CheckTypeMySQL:      keyHost,
	checkerdef.CheckTypeNTP:        keyHost,
	checkerdef.CheckTypeOracle:     keyHost,
	checkerdef.CheckTypePOP3:       keyHost,
	checkerdef.CheckTypePostgreSQL: keyHost,
	checkerdef.CheckTypeRabbitMQ:   keyHost,
	checkerdef.CheckTypeRDP:        keyHost,
	checkerdef.CheckTypeRedis:      keyHost,
	checkerdef.CheckTypeSFTP:       keyHost,
	checkerdef.CheckTypeSIP:        keyHost,
	checkerdef.CheckTypeSMTP:       keyHost,
	checkerdef.CheckTypeSNMP:       keyHost,
	checkerdef.CheckTypeSOCKS5:     keyHost,
	checkerdef.CheckTypeSSH:        keyHost,
	checkerdef.CheckTypeSSL:        keyHost,
	checkerdef.CheckTypeTCP:        keyHost,
	checkerdef.CheckTypeUDP:        keyHost,
	checkerdef.CheckTypeVNC:        keyHost,
}

// portKey returns the config key that receives the port of a pasted URL, ""
// for a type that has no port.
func portKey(checkType checkerdef.CheckType, scheme string) string {
	switch checkType { //nolint:exhaustive // the exceptions only
	case checkerdef.CheckTypeDNS, checkerdef.CheckTypeDNSBL, checkerdef.CheckTypeDomain, checkerdef.CheckTypeICMP:
		return ""
	case checkerdef.CheckTypeRabbitMQ:
		// An HTTP URL is the one of the management interface.
		if scheme == "http" || scheme == "https" {
			return "managementPort"
		}
	}

	return keyPort
}

// NormalizeTarget rewrites the address a check probes into the form its checker
// can dial: a pasted URL keeps only its host, and its port when it names one,
// and a DNS server without a port gets port 53. The input map is never mutated,
// and is returned as is when there is nothing to change. A URL with no usable
// host is left alone, for ValidateSpec to refuse.
func NormalizeTarget(checkType checkerdef.CheckType, config map[string]any) map[string]any {
	changes := map[string]any{}

	key := targetKeys[checkType]
	if value, ok := config[key].(string); ok && isURL(value) {
		if parsed := parseHostURL(value); parsed != nil {
			changes[key] = parsed.Hostname()

			// A float64, like every number decoded from JSON.
			port, err := strconv.ParseFloat(parsed.Port(), 64)
			if destination := portKey(checkType, parsed.Scheme); err == nil && destination != "" {
				changes[destination] = port
			}
		}
	}

	if checkType == checkerdef.CheckTypeDNS || checkType == checkerdef.CheckTypeDNSBL {
		if value, ok := config[keyNameserver].(string); ok {
			if normalized := checkerdef.WithDefaultDNSPort(value); normalized != value {
				changes[keyNameserver] = normalized
			}
		}
	}

	if checkType == checkerdef.CheckTypeKafka {
		if brokers, changed := normalizeBrokers(config[keyBrokers]); changed {
			changes[keyBrokers] = brokers
		}
	}

	if len(changes) == 0 {
		return config
	}

	normalized := maps.Clone(config)
	maps.Copy(normalized, changes)

	return normalized
}

// normalizeBrokers reduces the URLs of a Kafka broker list, such as a listener
// copied from the broker's settings, to host:port. The second return tells
// whether anything changed.
func normalizeBrokers(raw any) ([]any, bool) {
	var brokers []any

	switch list := raw.(type) {
	case []any:
		brokers = append(brokers, list...)
	case []string:
		for _, broker := range list {
			brokers = append(brokers, broker)
		}
	}

	changed := false

	for i := range brokers {
		value, ok := brokers[i].(string)
		if !ok || !isURL(value) {
			continue
		}

		parsed := parseHostURL(value)
		if parsed == nil {
			continue
		}

		changed = true
		brokers[i] = parsed.Hostname()

		if port := parsed.Port(); port != "" {
			brokers[i] = net.JoinHostPort(parsed.Hostname(), port)
		}
	}

	return brokers, changed
}

// rejectURLTarget refuses a URL that NormalizeTarget could not reduce to a host.
func rejectURLTarget(checkType checkerdef.CheckType, config map[string]any) error {
	key := targetKeys[checkType]
	if value, ok := config[key].(string); ok && isURL(value) {
		return checkerdef.NewConfigError(key, "must be a hostname or an IP address, not a URL")
	}

	return nil
}

func isURL(value string) bool {
	return strings.Contains(value, "://")
}

// parseHostURL parses a pasted URL, nil when it names no host to dial. An SRV
// URL (mongodb+srv://) names a DNS record, not a host.
func parseHostURL(value string) *url.URL {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Hostname() == "" || strings.HasSuffix(parsed.Scheme, "+srv") {
		return nil
	}

	return parsed
}
