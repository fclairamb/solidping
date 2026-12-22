package discovery

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

func lanSource(config models.JSONMap) *models.Check {
	check := models.NewCheck("org", "lan", string(checkerdef.CheckTypeLANScan))
	check.Config = config

	return check
}

func hostFinding(ip, hostname string, icmp bool, ports ...any) checkerdef.Finding {
	return checkerdef.Finding{Key: ip, Label: ip, Facts: map[string]any{
		FactIP: ip, FactHostname: hostname, FactICMPReachable: icmp, FactOpenPorts: ports,
	}}
}

func TestSuggestLANFinding(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	source := lanSource(models.JSONMap{"cidrs": []any{"10.0.0.0/24"}, "ports": []any{float64(22), float64(80)}})

	got := SuggestLANFinding(source, "", hostFinding("10.0.0.5", "NAS.lan", true, float64(22), 80, float64(443), 22))
	r.Len(got, 3, "ping, 22 and 80: 443 is not a probed port")
	r.Equal("nas.lan", got[0].GroupLabel)
	r.Equal(ItemKeyICMP, got[0].ItemKey)
	r.Equal("port:22", got[1].ItemKey)
	r.Equal("port:80", got[2].ItemKey)

	for i := range got {
		r.Equal(models.DiscoveryRelationAutonomous, got[i].Relation)
		r.Equal([]string{ownedName}, got[i].Owned)
	}

	// A bad hostname is dropped, the address labels the host.
	got = SuggestLANFinding(source, "", hostFinding("10.0.0.6", "evil<script>", true))
	r.Equal("10.0.0.6", got[0].GroupLabel)

	// Refused: outside the range, not IPv4, a key that is not the address,
	// a source whose config is not a range.
	r.Empty(SuggestLANFinding(source, "", hostFinding("10.0.1.5", "", true)))
	r.Empty(SuggestLANFinding(source, "", hostFinding("::1", "", true)))

	finding := hostFinding("10.0.0.7", "", true)
	finding.Key = "other"
	r.Empty(SuggestLANFinding(source, "", finding))

	r.Empty(SuggestLANFinding(lanSource(models.JSONMap{"cidrs": 1}), "", hostFinding("10.0.0.5", "", true)))
	r.Empty(SuggestLANFinding(lanSource(models.JSONMap{}), "", hostFinding("10.0.0.5", "", true)))
	r.Empty(SuggestLANFinding(lanSource(models.JSONMap{
		"cidrs": []any{"10.0.0.0/24"}, "ports": []any{float64(0)},
	}), "", hostFinding("10.0.0.5", "", true)))

	r.NotNil(SuggesterFor(checkerdef.CheckTypeLANScan))
	r.Equal(models.DiscoverySource("lan-scan"), SourceFor(checkerdef.CheckTypeLANScan))
}

func TestSuggestFreeboxFinding(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	got := SuggestFreeboxFinding(nil, "", hostFinding("192.168.1.2", "Living room TV", true, float64(8080)))
	r.Len(got, 2)
	r.Equal("Living room TV", got[0].GroupLabel)

	got = SuggestFreeboxFinding(nil, "", hostFinding("192.168.1.3", "bad\x00name", true))
	r.Equal("192.168.1.3", got[0].GroupLabel)

	got = SuggestFreeboxFinding(nil, "", hostFinding("192.168.1.4", strings.Repeat("x", 201), true))
	r.Equal("192.168.1.4", got[0].GroupLabel)

	r.Empty(SuggestFreeboxFinding(nil, "", hostFinding("nope", "", true)))
	r.Empty(SuggestFreeboxFinding(nil, "", hostFinding("192.168.1.5", "", false)), "unreachable, no port")

	r.Empty(CleanHostname(strings.Repeat("a", 254)))
}

func workloadFinding() checkerdef.Finding {
	return checkerdef.Finding{Key: "uid-1", Label: "prod/web", Facts: map[string]any{
		FactUID: "uid-1", FactKind: "Deployment", FactNamespace: "prod", FactName: "web",
		FactImages:          []any{"nginx", 3, ""},
		FactDesiredReplicas: float64(3), FactReadyReplicas: 2, FactAvailableReplicas: "x",
		FactConditions: []any{map[string]any{"type": "Available", "status": "True"}, "bad"},
		FactEndpoints: []any{
			map[string]any{"address": "203.0.113.1", "port": float64(443), "scheme": "https"},
			map[string]any{"address": "203.0.113.1", "port": float64(80), "scheme": "http"},
			map[string]any{"address": "203.0.113.1", "port": float64(5432), "scheme": "tcp"},
			map[string]any{"address": "a b", "port": float64(80), "scheme": "http"},
			map[string]any{"address": "x", "port": float64(0), "scheme": "http"},
			map[string]any{"address": "x", "port": float64(80), "scheme": "ftp"},
			"bad",
		},
	}}
}

func TestSuggestKubernetesFinding(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	source := models.NewCheck("org", "cluster", string(checkerdef.CheckTypeKubernetes))
	source.Config = models.JSONMap{"clusterUid": "c-1", "namespace": "prod", "kind": "Deployment", "name": "api"}

	got := SuggestKubernetesFinding(source, "", workloadFinding())
	r.Len(got, 4, "the workload and its three valid endpoints")
	r.Equal(ItemKeyKubernetes, got[0].ItemKey)
	r.Equal("endpoint:https:203.0.113.1:443", got[1].ItemKey)
	r.JSONEq(`{"clusterUid":"c-1","namespace":"prod","kind":"Deployment","name":"web"}`, string(got[0].Config))

	for i := range got {
		r.Equal(models.DiscoveryRelationDepends, got[i].Relation)
	}

	// An in-cluster source: its checks read the same agent's cluster.
	source.Config = models.JSONMap{"inCluster": true, "namespace": "prod", "kind": "Deployment", "name": "api"}
	got = SuggestKubernetesFinding(source, "", workloadFinding())
	r.Len(got, 4)
	r.JSONEq(`{"inCluster":true,"namespace":"prod","kind":"Deployment","name":"web"}`, string(got[0].Config))

	// Refused: the source's own workload, no cluster, a malformed workload.
	source.Config["name"] = "web"
	r.Empty(SuggestKubernetesFinding(source, "", workloadFinding()))

	r.Empty(SuggestKubernetesFinding(models.NewCheck("org", "c", "kubernetes"), "", workloadFinding()))

	source.Config["name"] = "api"

	for _, mutate := range []func(f checkerdef.Finding){
		func(f checkerdef.Finding) { f.Facts[FactKind] = "StatefulSet" },
		func(f checkerdef.Finding) { f.Facts[FactUID] = "other" },
		func(f checkerdef.Finding) { f.Facts[FactName] = "" },
	} {
		finding := workloadFinding()
		mutate(finding)
		r.Empty(SuggestKubernetesFinding(source, "", finding))
	}

	r.Equal(int32(0), factInt32(float64(-1)))
	r.Equal(int32(0), factInt32(1.5))
	r.Equal(int32(4), factInt32(4))
}
