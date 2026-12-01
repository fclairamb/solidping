// Package runtimeenv tells which runtime the process runs under: a Kubernetes
// pod, a Podman or Docker container, or a bare binary. The log setup reads it
// to pick its format, and a deported agent to decide how it upgrades itself
// (spec 2026-12-01-05).
package runtimeenv

import "os"

// Runtime is where the process runs.
type Runtime string

// The runtimes, as reported on the agent's enroll and claim frames.
const (
	// Kubernetes: KUBERNETES_SERVICE_HOST is set. Checked first, a pod also
	// carries a container marker.
	Kubernetes Runtime = "kubernetes"
	// Podman: /run/.containerenv exists.
	Podman Runtime = "podman"
	// Docker: /.dockerenv exists.
	Docker Runtime = "docker"
	// Binary: none of the above, a process started by hand or by systemd.
	Binary Runtime = "binary"
)

// Markers a container runtime leaves at the root of the container filesystem.
const (
	DockerMarker = "/.dockerenv"
	PodmanMarker = "/run/.containerenv"
)

// Probe is what Detect looks at. Every input is injectable, so the decision
// is testable outside a real container.
type Probe struct {
	// Getenv reads an environment variable, "" when unset.
	Getenv func(key string) string
	// FileExists reports whether a file exists at path.
	FileExists func(path string) bool
}

// System probes the real process.
func System() Probe {
	return Probe{Getenv: os.Getenv, FileExists: FileExists}
}

// Detect returns the runtime of the real process.
func Detect() Runtime {
	return System().Detect()
}

// InKubernetes reports whether the process runs in a Kubernetes pod.
func (p Probe) InKubernetes() bool {
	return p.Getenv("KUBERNETES_SERVICE_HOST") != ""
}

// InContainer reports whether a container runtime marker exists.
func (p Probe) InContainer() bool {
	return p.FileExists(DockerMarker) || p.FileExists(PodmanMarker)
}

// Detect returns the runtime, Kubernetes first, then Podman, Docker, binary.
func (p Probe) Detect() Runtime {
	switch {
	case p.InKubernetes():
		return Kubernetes
	case p.FileExists(PodmanMarker):
		return Podman
	case p.FileExists(DockerMarker):
		return Docker
	default:
		return Binary
	}
}

// Valid reports whether value names a known runtime.
func Valid(value string) bool {
	switch Runtime(value) {
	case Kubernetes, Podman, Docker, Binary:
		return true
	default:
		return false
	}
}

// FileExists reports whether a file exists at path.
func FileExists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}
