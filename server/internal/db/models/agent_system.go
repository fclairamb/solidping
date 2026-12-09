package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

// AgentSystem is the host an agent runs on, as it reported it (spec
// 2026-12-09-01), stored as one JSON column (workers.agent_system). An empty
// field was not reported.
type AgentSystem struct {
	OS     string `json:"os,omitempty"`
	Arch   string `json:"arch,omitempty"`
	Kernel string `json:"kernel,omitempty"`
	OSName string `json:"osName,omitempty"`
	CPUs   int    `json:"cpus,omitempty"`
}

// Value implements the driver.Valuer interface for database storage.
func (s AgentSystem) Value() (driver.Value, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal AgentSystem: %w", err)
	}

	return string(data), nil
}

// Scan implements the sql.Scanner interface for database retrieval.
func (s *AgentSystem) Scan(value any) error {
	var data []byte

	switch v := value.(type) {
	case nil:
		*s = AgentSystem{}

		return nil
	case []byte:
		data = v
	case string:
		data = []byte(v)
	default:
		return fmt.Errorf("unsupported type for AgentSystem: %T", value)
	}

	if err := json.Unmarshal(data, s); err != nil {
		return fmt.Errorf("failed to unmarshal AgentSystem: %w", err)
	}

	return nil
}
