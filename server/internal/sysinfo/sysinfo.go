// Package sysinfo describes the host an agent runs on: the operating system,
// architecture, kernel, distribution, CPU count (spec
// 2026-12-09-01), and the app that wraps the binary when there is one (spec
// 2026-12-09-02). Nothing identifying (no hostname) and no subprocess.
package sysinfo

import (
	"bufio"
	"io"
	"os"
	"runtime"
	"strings"
	"unicode"
)

// MaxLen caps every reported string.
const MaxLen = 128

// Info is the system report an agent sends and the server stores.
type Info struct {
	OS     string `json:"os,omitempty"`
	Arch   string `json:"arch,omitempty"`
	Kernel string `json:"kernel,omitempty"`
	OSName string `json:"osName,omitempty"`
	CPUs   int    `json:"cpus,omitempty"`
	// Wrapper is the app that launched the binary and owns its lifecycle
	// (spec 2026-12-09-02), e.g. the Android app. Zero for a binary run on
	// its own.
	Wrapper Wrapper `json:"wrapper,omitzero"`
}

// Wrapper names the app that wraps the binary and its version. The binary
// never guesses it: the wrapper passes it (SP_AGENT_WRAPPER_NAME and
// SP_AGENT_WRAPPER_VERSION).
type Wrapper struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

// MaxWrapperLen caps the wrapper name and version.
const MaxWrapperLen = 64

// maxCPUs bounds a reported CPU count to something plausible.
const maxCPUs = 100000

// Collect gathers the system info. It does not change for the life of the
// process: call it once, at startup.
func Collect() Info {
	info := Info{
		OS:     runtime.GOOS,
		Arch:   runtime.GOARCH,
		Kernel: kernelRelease(),
		OSName: osName(),
		CPUs:   runtime.NumCPU(),
	}
	Sanitize(&info)

	return info
}

// Sanitize drops non-printable characters, trims and caps every string, and
// bounds the CPU count. It is applied on both ends of the wire.
func Sanitize(info *Info) {
	info.OS = clean(info.OS)
	info.Arch = clean(info.Arch)
	info.Kernel = clean(info.Kernel)
	info.OSName = clean(info.OSName)
	info.Wrapper.Name = capRunes(clean(info.Wrapper.Name), MaxWrapperLen)
	info.Wrapper.Version = capRunes(clean(info.Wrapper.Version), MaxWrapperLen)

	// A version without a name says nothing about what wraps the binary.
	if info.Wrapper.Name == "" {
		info.Wrapper = Wrapper{}
	}

	if info.CPUs < 0 || info.CPUs > maxCPUs {
		info.CPUs = 0
	}
}

// IsZero reports whether nothing was reported.
func (i *Info) IsZero() bool { return *i == Info{} }

func clean(value string) string {
	value = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}

		return -1
	}, value))

	return capRunes(value, MaxLen)
}

func capRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		value = strings.TrimSpace(string(runes[:limit]))
	}

	return value
}

// osName reads the distribution's PRETTY_NAME (Linux only).
func osName() string {
	if runtime.GOOS != "linux" {
		return ""
	}

	return OSNameFrom("/etc/os-release", "/usr/lib/os-release")
}

// OSNameFrom returns the PRETTY_NAME of the first readable os-release file.
func OSNameFrom(paths ...string) string {
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			continue
		}

		name := ParseOSRelease(file)
		_ = file.Close()

		if name != "" {
			return name
		}
	}

	return ""
}

// ParseOSRelease extracts PRETTY_NAME from an os-release file.
func ParseOSRelease(reader io.Reader) string {
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		value, found := strings.CutPrefix(line, "PRETTY_NAME=")
		if !found {
			continue
		}

		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}

		return value
	}

	return ""
}
