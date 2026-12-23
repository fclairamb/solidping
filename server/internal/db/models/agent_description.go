package models

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// SoftwareSolidPing is the software of the usual agent, the SolidPing binary.
// Its version is the only one to compare with the server's.
const SoftwareSolidPing = "solidping"

// maxDescriptionText bounds the free texts of a description.
const maxDescriptionText = 64

// pluginCheckTypePrefix is checkerdef.PluginTypePrefix, which this package
// cannot import.
const pluginCheckTypePrefix = "x-"

var (
	// ErrInvalidAgentDescription is returned by AgentDescription.Validate.
	ErrInvalidAgentDescription = errors.New("invalid agent description")
	// ErrAgentDescriptionScanType is returned when AgentDescription.Scan gets an unsupported type.
	ErrAgentDescriptionScanType = errors.New("unsupported type for AgentDescription.Scan")
)

// AgentDescription is what an agent says it is, stored as one JSON column
// (agents.description). Both lists are closed: a name that is missing is
// something the agent cannot do.
type AgentDescription struct {
	// Device is the hardware model, "" when there is nothing to say about it.
	Device string `json:"device,omitempty"`
	// Software is what the agent runs: SoftwareSolidPing, or another program,
	// with its own versions (`esp32-agent`).
	Software string `json:"software"`
	// CheckTypes are the check types it runs, plugin types included.
	CheckTypes []string `json:"checkTypes"`
	// Capabilities are what it can do on top of its checks (Capability*).
	Capabilities []string `json:"capabilities"`
}

// CapabilitySet is the description as one set of the names stored in
// workers.capabilities, where a check type is a capability. Nil without a
// description.
func (d *AgentDescription) CapabilitySet() []string {
	if d == nil {
		return nil
	}

	out := slices.Clone(d.Capabilities)

	for _, checkType := range d.CheckTypes {
		if !strings.HasPrefix(checkType, pluginCheckTypePrefix) {
			checkType = CheckTypeCapability(checkType)
		}

		out = append(out, checkType)
	}

	return out
}

// Validate checks a description received from an agent.
func (d *AgentDescription) Validate() error {
	if d.Software == "" || d.CheckTypes == nil || d.Capabilities == nil {
		return fmt.Errorf("%w: software, checkTypes and capabilities are required", ErrInvalidAgentDescription)
	}

	if len(d.Software) > maxDescriptionText || len(d.Device) > maxDescriptionText {
		return fmt.Errorf("%w: device or software too long", ErrInvalidAgentDescription)
	}

	if err := ValidateCapabilitySet(d.CapabilitySet()); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidAgentDescription, err)
	}

	return nil
}

// Equal reports whether two descriptions say the same.
func (d *AgentDescription) Equal(other *AgentDescription) bool {
	return reflect.DeepEqual(d, other)
}

// Value implements the driver.Valuer interface for database storage. A nil
// column never reaches it: the field is nullzero.
func (d *AgentDescription) Value() (driver.Value, error) {
	data, err := json.Marshal(d)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal AgentDescription: %w", err)
	}

	return string(data), nil
}

// Scan implements the sql.Scanner interface for database retrieval.
func (d *AgentDescription) Scan(value any) error {
	var data []byte

	switch raw := value.(type) {
	case nil:
		*d = AgentDescription{}

		return nil
	case []byte:
		data = raw
	case string:
		data = []byte(raw)
	default:
		return fmt.Errorf("%w: %T", ErrAgentDescriptionScanType, value)
	}

	if err := json.Unmarshal(data, d); err != nil {
		return fmt.Errorf("failed to unmarshal AgentDescription: %w", err)
	}

	return nil
}
