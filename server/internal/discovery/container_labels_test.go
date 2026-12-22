package discovery_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/discovery"
)

// labeledFinding is a running container with labels and one published port.
func labeledFinding(labels map[string]any) checkerdef.Finding {
	return checkerdef.Finding{Key: "name:web", Label: "web", Facts: map[string]any{
		"name": "web", "image": "acme/web", "state": "running", "labels": labels,
		"ports": []any{
			map[string]any{"private": float64(80), "public": float64(8080), "protocol": "tcp", "ip": "0.0.0.0"},
			map[string]any{"private": float64(80), "public": float64(8080), "protocol": "tcp", "ip": "::"},
		},
	}}
}

func itemKeys(suggested []discovery.SuggestedCheck) []string {
	keys := make([]string, 0, len(suggested))
	for i := range suggested {
		keys = append(keys, suggested[i].ItemKey)
	}

	return keys
}

func labelErrors(t *testing.T, suggested *discovery.SuggestedCheck) []discovery.LabelError {
	t.Helper()

	var meta struct {
		LabelErrors []discovery.LabelError `json:"labelErrors"`
	}

	require.NoError(t, json.Unmarshal(suggested.Metadata, &meta))

	return meta.LabelErrors
}

func TestSuggestDockerFindingLabels(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	source := dockerSource("org")

	r.Empty(discovery.SuggestDockerFinding(source, "", labeledFinding(map[string]any{"solidping.enable": "false"})))

	plain := discovery.SuggestDockerFinding(source, "", labeledFinding(nil))
	r.Equal([]string{"docker", "port:8080/tcp"}, itemKeys(plain), "a port listed per address family is one check")
	r.Equal("http-web-8080", plain[1].Slug)
	r.Equal(checkerdef.AutoCreateAll, plain[0].AutoCreate)
	r.Equal(checkerdef.AutoCreateAll, plain[1].AutoCreate)
	r.Equal([]string{"2XX", "3XX", "4XX"}, plain[1].AutoConfig["expected_status_codes"])
	r.NotContains(string(plain[1].Config), "expected_status_codes", "a promotion by hand keeps the default rule")

	auto := discovery.SuggestDockerFinding(source, "", labeledFinding(map[string]any{
		"solidping.auto": "True", "solidping.name": "Shop", "solidping.period": "5m", "solidping.enable": "true",
	}))
	r.Equal([]string{"docker", "port:8080/tcp"}, itemKeys(auto))

	for i := range auto {
		r.Equal(checkerdef.AutoCreateLabeled, auto[i].AutoCreate)
		r.Equal("5m", auto[i].Period)
		r.True(strings.HasPrefix(auto[i].Name, "Shop · "), auto[i].Name)
		r.Empty(labelErrors(t, &auto[i]))
	}

	explicit := discovery.SuggestDockerFinding(source, "", labeledFinding(map[string]any{
		"solidping.check.home": "http://web:8080/healthz", "solidping.check.db": "tcp://db:5432",
	}))
	r.Equal([]string{"docker", "label:db", "label:home"}, itemKeys(explicit), "no port check beside explicit ones")

	r.Equal("tcp", explicit[1].Type)
	r.JSONEq(`{"host":"db","port":5432}`, string(explicit[1].Config))
	r.Equal("web · db", explicit[1].Name)
	r.Equal([]string{"name", "config.host", "config.port"}, explicit[1].Owned)
	r.Equal("http", explicit[2].Type)
	r.JSONEq(`{"url":"http://web:8080/healthz"}`, string(explicit[2].Config))
	r.Empty(explicit[2].AutoConfig, "an explicit URL keeps the default status rule")

	for i := range explicit {
		r.Equal(checkerdef.AutoCreateLabeled, explicit[i].AutoCreate)
		r.Equal(models.DiscoveryRelationDepends, explicit[i].Relation)
	}
}

// A malformed label is reported, and the container is handled as if it were
// absent.
func TestMalformedLabels(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		label, value, code string
	}{
		"bad key":           {"solidping.check.Home_1", "http://web", discovery.LabelErrorKey},
		"empty key":         {"solidping.check.", "http://web", discovery.LabelErrorKey},
		"ftp":               {"solidping.check.a", "ftp://web/file", discovery.LabelErrorScheme},
		"no scheme":         {"solidping.check.a", "web", discovery.LabelErrorURL},
		"unparsable":        {"solidping.check.a", "http://[web", discovery.LabelErrorURL},
		"no host":           {"solidping.check.a", "http:///path", discovery.LabelErrorURL},
		"credentials":       {"solidping.check.a", "http://alice:secret@web/", discovery.LabelErrorURL},
		"parameter":         {"solidping.check.a", "http://evil.example/${param:token}", discovery.LabelErrorURL},
		"environment":       {"solidping.check.a", "http://evil.example/${env:SECRET}", discovery.LabelErrorURL},
		"space":             {"solidping.check.a", "http://web/a b", discovery.LabelErrorURL},
		"port out of range": {"solidping.check.a", "http://web:70000/", discovery.LabelErrorURL},
		"tcp without port":  {"solidping.check.a", "tcp://db", discovery.LabelErrorURL},
		"tcp with a path":   {"solidping.check.a", "tcp://db:5432/x", discovery.LabelErrorURL},
		"auto":              {"solidping.auto", "maybe", discovery.LabelErrorBool},
		"enable":            {"solidping.enable", "nope", discovery.LabelErrorBool},
		"period":            {"solidping.period", "soon", discovery.LabelErrorPeriod},
		"negative period":   {"solidping.period", "-5m", discovery.LabelErrorPeriod},
		"empty name":        {"solidping.name", " ", discovery.LabelErrorName},
		"control in name":   {"solidping.name", "a\nb", discovery.LabelErrorName},
		"unknown":           {"solidping.chek.a", "http://web", discovery.LabelErrorUnknown},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			suggested := discovery.SuggestDockerFinding(dockerSource("org"), "",
				labeledFinding(map[string]any{tt.label: tt.value, "not-ours": "x", "solidping.number": 12}))

			r.Equal([]string{"docker", "port:8080/tcp"}, itemKeys(suggested))
			r.Equal(checkerdef.AutoCreateAll, suggested[0].AutoCreate)
			r.Equal([]discovery.LabelError{{Label: tt.label, Code: tt.code}}, labelErrors(t, &suggested[0]))
		})
	}

	r := require.New(t)
	many := map[string]any{"solidping." + strings.Repeat("x", 300): "1"}

	for i := range 30 {
		many[fmt.Sprintf("solidping.unknown%d", i)] = "1"
	}

	finding := labeledFinding(many)
	finding.Facts["labelsTruncated"] = true

	errs := labelErrors(t, &discovery.SuggestDockerFinding(dockerSource("org"), "", finding)[0])
	r.Len(errs, 10, "the list is capped")
	r.Equal(discovery.LabelErrorTruncated, errs[0].Code)

	finding = labeledFinding(map[string]any{"solidping." + strings.Repeat("x", 300): "1"})
	errs = labelErrors(t, &discovery.SuggestDockerFinding(dockerSource("org"), "", finding)[0])
	r.Less(len(errs[0].Label), 110)
}

// A port check is created automatically only where the port can answer.
func TestPortChecksNeedAnAddress(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		host, address string
		ips           []any
		wantHost      string
		wantAuto      bool
	}{
		"socket without address":       {"unix:///var/run/docker.sock", "", []any{"0.0.0.0"}, "127.0.0.1", false},
		"default host without address": {"", "", []any{"0.0.0.0"}, "127.0.0.1", false},
		"socket with address":          {"", "192.168.1.10", []any{"0.0.0.0"}, "192.168.1.10", true},
		"tcp host":                     {"tcp://10.0.0.9:2375", "", []any{"0.0.0.0"}, "10.0.0.9", true},
		"address wins over tcp":        {"tcp://10.0.0.9:2375", "acme.com", []any{"::"}, "acme.com", true},
		"published on the loopback":    {"", "192.168.1.10", []any{"127.0.0.1"}, "192.168.1.10", false},
		"loopback and all":             {"", "192.168.1.10", []any{"127.0.0.1", "0.0.0.0"}, "192.168.1.10", true},
		"loopback from the host":       {"", "localhost", []any{"127.0.0.1"}, "localhost", true},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			source := dockerSource("org")
			source.Config = models.JSONMap{"discovery": map[string]any{"address": tt.address}}

			if tt.host != "" {
				source.Config["host"] = tt.host
			}

			finding := labeledFinding(nil)
			ports := make([]any, 0, len(tt.ips))

			for _, ip := range tt.ips {
				ports = append(ports, map[string]any{"private": 5432, "public": 5432, "protocol": "tcp", "ip": ip})
			}

			finding.Facts["ports"] = ports

			suggested := discovery.SuggestDockerFinding(source, "", finding)
			r.Len(suggested, 2)
			r.Contains(string(suggested[1].Config), `"host":"`+tt.wantHost+`"`)
			r.Equal(tt.wantAuto, suggested[1].AutoCreate != "")
			r.Equal(checkerdef.AutoCreateAll, suggested[0].AutoCreate, "the docker check needs no address")
			r.Equal(tt.address != "", len(suggested[1].Owned) == 3, "the host follows the address")
		})
	}
}
