package configregistry_test

import (
	"maps"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/configregistry"
)

func TestNormalizeTarget(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		checkType checkerdef.CheckType
		in        map[string]any
		want      map[string]any
	}{
		{
			"ssl URL", checkerdef.CheckTypeSSL,
			map[string]any{"host": "https://www.acme.com/login?a=b", "criticalDays": 7.0},
			map[string]any{"host": "www.acme.com", "criticalDays": 7.0},
		},
		{
			"the port of the URL wins", checkerdef.CheckTypeSSL,
			map[string]any{"host": " https://www.acme.com:8443/ ", "port": 443.0},
			map[string]any{"host": "www.acme.com", "port": 8443.0},
		},
		{
			"a URL without a port keeps the configured one", checkerdef.CheckTypeSSL,
			map[string]any{"host": "https://www.acme.com", "port": 8443.0},
			map[string]any{"host": "www.acme.com", "port": 8443.0},
		},
		{
			"IPv6 URL", checkerdef.CheckTypeTCP,
			map[string]any{"host": "tcp://[2001:db8::1]:25"},
			map[string]any{"host": "2001:db8::1", "port": 25.0},
		},
		{
			"no port on icmp", checkerdef.CheckTypeICMP,
			map[string]any{"host": "http://www.acme.com:8080"},
			map[string]any{"host": "www.acme.com"},
		},
		{
			"domain", checkerdef.CheckTypeDomain,
			map[string]any{"domain": "https://acme.com/"},
			map[string]any{"domain": "acme.com"},
		},
		{
			"rabbitmq management URL", checkerdef.CheckTypeRabbitMQ,
			map[string]any{"host": "http://mq.acme.com:15673"},
			map[string]any{"host": "mq.acme.com", "managementPort": 15673.0},
		},
		{
			"rabbitmq broker URL", checkerdef.CheckTypeRabbitMQ,
			map[string]any{"host": "amqp://mq.acme.com:5673"},
			map[string]any{"host": "mq.acme.com", "port": 5673.0},
		},
		{
			"kafka listeners", checkerdef.CheckTypeKafka,
			map[string]any{"brokers": []any{"PLAINTEXT://k1.acme.com:9092", "k2.acme.com:9092"}},
			map[string]any{"brokers": []any{"k1.acme.com:9092", "k2.acme.com:9092"}},
		},
		{
			"dns URL and bare resolver", checkerdef.CheckTypeDNS,
			map[string]any{"host": "https://acme.com", "nameserver": "192.0.2.1"},
			map[string]any{"host": "acme.com", "nameserver": "192.0.2.1:53"},
		},
		{
			"dnsbl IPv6 resolver", checkerdef.CheckTypeDNSBL,
			map[string]any{"target": "https://mail.acme.com", "nameserver": "2001:db8::1"},
			map[string]any{"target": "mail.acme.com", "nameserver": "[2001:db8::1]:53"},
		},
		{
			"docker keeps its daemon URI", checkerdef.CheckTypeDocker,
			map[string]any{"host": "tcp://10.0.0.5:2375"},
			map[string]any{"host": "tcp://10.0.0.5:2375"},
		},
		{
			"plain host", checkerdef.CheckTypeSSL,
			map[string]any{"host": "www.acme.com"},
			map[string]any{"host": "www.acme.com"},
		},
		{"nil config", checkerdef.CheckTypeSSL, nil, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			before := maps.Clone(tt.in)

			got := configregistry.NormalizeTarget(tt.checkType, tt.in)
			r.Equal(tt.want, got)
			r.Equal(before, tt.in, "the input must not be mutated")
			r.Equal(got, configregistry.NormalizeTarget(tt.checkType, got), "must be idempotent")
		})
	}
}

// TestTargetKeysCoverEveryHostType keeps pasted URLs working on every type with
// a `host`, the ones added later included.
func TestTargetKeysCoverEveryHostType(t *testing.T) {
	t.Parallel()

	covered := 0

	for _, checkType := range checkerdef.ListCheckTypes(nil) {
		cfg, ok := configregistry.ParseConfig(checkType)
		if !ok || checkType == checkerdef.CheckTypeDocker {
			continue
		}

		keys := jsonKeys(cfg)
		if _, hasHost := keys["host"]; !hasHost {
			continue
		}

		covered++

		got := configregistry.NormalizeTarget(checkType, map[string]any{"host": "x://www.acme.com:1234"})
		require.Equalf(t, "www.acme.com", got["host"], "%s: add it to targetKeys", checkType)

		if _, hasPort := keys["port"]; hasPort {
			require.InDeltaf(t, 1234, got["port"], 0, "%s: the port must be kept", checkType)
		} else {
			require.NotContainsf(t, got, "port", "%s has no port", checkType)
		}
	}

	require.Greater(t, covered, 20)
}

func TestValidateSpecPastedURL(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	spec := &checkerdef.CheckSpec{Config: map[string]any{"host": "https://www.acme.com/"}}
	r.NoError(configregistry.ValidateSpec(checkerdef.CheckTypeSSL, spec))
	r.Equal("SSL: www.acme.com", spec.Name)
	r.Equal("ssl-www.acme.com", spec.Slug)

	for checkType, host := range map[checkerdef.CheckType]string{
		checkerdef.CheckTypeSSL:     "https://",
		checkerdef.CheckTypeTCP:     "https://www.acme.com:port",
		checkerdef.CheckTypeMongoDB: "mongodb+srv://cluster.acme.com",
	} {
		err := configregistry.ValidateSpec(checkType, &checkerdef.CheckSpec{Config: map[string]any{"host": host}})
		r.EqualError(err, "host: must be a hostname or an IP address, not a URL")
	}

	// A resolver without a port, in the config and in the dns:// URL form.
	for _, config := range []map[string]any{
		{"host": "acme.com", "nameserver": "192.0.2.1"},
		{"url": "dns://192.0.2.1/acme.com"},
	} {
		r.NoError(configregistry.ValidateSpec(checkerdef.CheckTypeDNS, &checkerdef.CheckSpec{Config: config}))
	}
}
