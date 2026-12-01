package runtimeenv

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func probe(env map[string]string, files ...string) Probe {
	return Probe{
		Getenv: func(key string) string { return env[key] },
		FileExists: func(path string) bool {
			for _, file := range files {
				if file == path {
					return true
				}
			}

			return false
		},
	}
}

func TestDetect(t *testing.T) {
	t.Parallel()

	k8s := map[string]string{"KUBERNETES_SERVICE_HOST": "10.0.0.1"}

	cases := []struct {
		name  string
		probe Probe
		want  Runtime
	}{
		{"kubernetes first, even with a container marker", probe(k8s, DockerMarker), Kubernetes},
		{"podman", probe(nil, PodmanMarker), Podman},
		{"docker", probe(nil, DockerMarker), Docker},
		{"binary", probe(nil), Binary},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, tc.probe.Detect())
		})
	}
}

func TestValid(t *testing.T) {
	t.Parallel()

	for _, value := range []string{"kubernetes", "podman", "docker", "binary"} {
		require.True(t, Valid(value), value)
	}

	require.False(t, Valid(""))
	require.False(t, Valid("lxc"))
}
