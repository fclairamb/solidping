package models

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrAgentSystemScanType is returned when AgentSystem.Scan gets an unsupported type.
var ErrAgentSystemScanType = errors.New("unsupported type for AgentSystem.Scan")

// AgentSystem is the host an agent runs on, as it reported it (spec
// 2026-12-09-01), stored as one JSON column (workers.agent_system). An empty
// field was not reported.
type AgentSystem struct {
	OS     string `json:"os,omitempty"`
	Arch   string `json:"arch,omitempty"`
	Kernel string `json:"kernel,omitempty"`
	OSName string `json:"osName,omitempty"`
	CPUs   int    `json:"cpus,omitempty"`
	// Wrapper is the app that launched the binary (spec 2026-12-09-02);
	// zero when the binary runs on its own.
	Wrapper AgentWrapper `json:"wrapper,omitzero"`
}

// AgentWrapper names the app wrapping an agent's binary and its version.
type AgentWrapper struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

// Value implements the driver.Valuer interface for database storage. A nil
// column never reaches it: the field is nullzero.
func (s *AgentSystem) Value() (driver.Value, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal AgentSystem: %w", err)
	}

	return string(data), nil
}

// Scan implements the sql.Scanner interface for database retrieval.
func (s *AgentSystem) Scan(value any) error {
	var data []byte

	switch raw := value.(type) {
	case nil:
		*s = AgentSystem{}

		return nil
	case []byte:
		data = raw
	case string:
		data = []byte(raw)
	default:
		return fmt.Errorf("%w: %T", ErrAgentSystemScanType, value)
	}

	if err := json.Unmarshal(data, s); err != nil {
		return fmt.Errorf("failed to unmarshal AgentSystem: %w", err)
	}

	return nil
}
