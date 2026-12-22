// Package checktypes provides HTTP handlers for check type metadata endpoints.
package checktypes

import (
	"sort"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/registry"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

// CheckTypeResponse is the JSON representation of a check type with its status.
type CheckTypeResponse struct {
	Type           string   `json:"type"`
	Description    string   `json:"description"`
	Labels         []string `json:"labels"`
	Enabled        bool     `json:"enabled"`
	DisabledReason string   `json:"disabledReason,omitempty"`
	// Advisory is a message for an enabled type whose availability still
	// depends on something the org must satisfy — today, docker in SaaS mode
	// requiring a private-location placement (spec 2026-09-25-22). Empty when
	// there is nothing to say.
	Advisory             string `json:"advisory,omitempty"`
	MinPeriodSeconds     int    `json:"minPeriodSeconds,omitempty"`
	MaxPeriodSeconds     int    `json:"maxPeriodSeconds,omitempty"`
	DefaultPeriodSeconds int    `json:"defaultPeriodSeconds,omitempty"`
	// SupportsTunnel mirrors CheckTypeMeta.SupportsTunnel: the type can be run
	// through a tunnel (`tunnelCheckUid` in its config: an ssh or socks5 check). The
	// dashboard gates its tunnel selector on this flag rather than on a
	// hard-coded type list.
	SupportsTunnel bool `json:"supportsTunnel"`
	// SupportsDiscovery mirrors CheckTypeMeta.SupportsDiscovery: the type
	// lists what its target holds and accepts the `discovery` config key
	// (spec 2026-12-19-02). DefaultGoneAfter is its default goneAfter.
	SupportsDiscovery bool `json:"supportsDiscovery"`
	DefaultGoneAfter  int  `json:"defaultGoneAfter,omitempty"`
	// SupportsAutoCreate mirrors CheckTypeMeta.SupportsAutoCreate: the type
	// accepts `discovery.autoCreate` and `discovery.address`.
	SupportsAutoCreate bool `json:"supportsAutoCreate"`
	// SupportsIPVersion mirrors CheckTypeMeta.SupportsIPVersion: the type honors
	// the shared `ipVersion` config key (auto/ipv4/ipv6). Same reasoning as
	// SupportsTunnel — the dashboard gates its selector on the flag, not on a
	// hard-coded list.
	SupportsIPVersion bool `json:"supportsIpVersion"`
	// SupportsLocalSocket mirrors CheckTypeMeta.SupportsLocalSocket: the
	// type's config accepts a Unix socket target (spec 2026-11-24-01).
	SupportsLocalSocket bool `json:"supportsLocalSocket"`
	// LocalSocketOnServer mirrors CheckTypeStatus.LocalSocketOnServer: this
	// server's own workers accept a socket target for the type. The allowed
	// paths themselves are never served.
	LocalSocketOnServer bool `json:"localSocketOnServer"`
	// ExcludedFromTally mirrors CheckTypeMeta.ExcludedFromTally: a synthetic or
	// system-created type that is not counted in the advertised check-type total.
	ExcludedFromTally bool `json:"excludedFromTally"`
	// SecretFields lists the top-level config keys this type stores encrypted
	// (the checker's `SecretFields()`), sorted. Their values never come back on
	// a read, so the dashboard uses this to know which keys it must NOT carry
	// over when it preserves the config keys its form does not model
	// (spec 2026-09-11-01) — re-sending a credential the operator never touched
	// would defeat the dirty-flag contract. Always present, `[]` when the type
	// has no secrets.
	SecretFields []string `json:"secretFields"`
	// TargetFields lists the config keys that decide where the type's secrets
	// go, sorted (credentials.TargetFieldsFor). A client that seals secrets
	// binds them to the digest of these fields (spec 2026-11-11-01).
	TargetFields []string `json:"targetFields"`
	// Plugin names the plugin a type comes from (spec 2026-10-17-05). Absent
	// on built-in types.
	Plugin *checkerdef.PluginRef `json:"plugin,omitempty"`
	// AgentReported marks a plugin type reported by one of the org's
	// private-location agents rather than loaded by this server (spec
	// 2026-10-17-05 §18). Only the org listing carries it, and only for the
	// org whose agent reported it. Its schema is served at
	// /api/v1/orgs/:org/check-types/:type/schema.
	AgentReported bool `json:"agentReported,omitempty"`
}

// ListCheckTypesResponse wraps the list of check types.
type ListCheckTypesResponse struct {
	Data []CheckTypeResponse `json:"data"`
}

// SampleConfigResponse is the JSON representation of a single sample config.
type SampleConfigResponse struct {
	Name          string         `json:"name"`
	Slug          string         `json:"slug"`
	PeriodSeconds int            `json:"periodSeconds"`
	Config        map[string]any `json:"config"`
}

// CheckTypeSamplesResponse groups sample configs by check type.
type CheckTypeSamplesResponse struct {
	CheckType string                 `json:"checkType"`
	Samples   []SampleConfigResponse `json:"samples"`
}

// ListSamplesResponse wraps the list of check type samples.
type ListSamplesResponse struct {
	Data []CheckTypeSamplesResponse `json:"data"`
}

// Service provides business logic for check type queries.
type Service struct {
	resolver *checkerdef.ActivationResolver
	baseURL  string
}

// NewService creates a new check types service.
func NewService(resolver *checkerdef.ActivationResolver, baseURL string) *Service {
	return &Service{resolver: resolver, baseURL: baseURL}
}

func (s *Service) getSamplesMap() map[checkerdef.CheckType][]SampleConfigResponse {
	opts := &checkerdef.ListSampleOptions{
		Type:    checkerdef.Default,
		BaseURL: s.baseURL,
	}

	allSamples := registry.GetAllSampleConfigs(opts)
	result := make(map[checkerdef.CheckType][]SampleConfigResponse, len(allSamples))

	for checkType, specs := range allSamples {
		samples := make([]SampleConfigResponse, 0, len(specs))
		for idx := range specs {
			samples = append(samples, SampleConfigResponse{
				Name:          specs[idx].Name,
				Slug:          specs[idx].Slug,
				PeriodSeconds: int(specs[idx].Period / time.Second),
				Config:        specs[idx].Config,
			})
		}

		result[checkType] = samples
	}

	return result
}

// ListSampleConfigs returns sample configurations, optionally filtered by check type.
func (s *Service) ListSampleConfigs(filterType string) ListSamplesResponse {
	samplesMap := s.getSamplesMap()

	data := make([]CheckTypeSamplesResponse, 0, len(samplesMap))

	for checkType, samples := range samplesMap {
		if filterType != "" && string(checkType) != filterType {
			continue
		}

		data = append(data, CheckTypeSamplesResponse{
			CheckType: string(checkType),
			Samples:   samples,
		})
	}

	sort.Slice(data, func(i, j int) bool {
		return data[i].CheckType < data[j].CheckType
	})

	return ListSamplesResponse{Data: data}
}

// ListServerCheckTypes returns all check types with server-level activation status.
func (s *Service) ListServerCheckTypes() ListCheckTypesResponse {
	statuses := s.resolver.ListAllWithStatus(nil)

	return toResponse(statuses)
}

// ListOrgCheckTypes returns all check types with org-level activation status.
func (s *Service) ListOrgCheckTypes(orgDisabled []string) ListCheckTypesResponse {
	statuses := s.resolver.ListAllWithStatus(orgDisabled)

	return toResponse(statuses)
}

func durationToSeconds(duration time.Duration) int {
	return int(duration / time.Second)
}

// secretFieldsFor returns the sorted secret config keys a check type declares,
// or an empty (non-nil) slice for a type with no secrets or no parsable config.
func secretFieldsFor(checkType checkerdef.CheckType) []string {
	cfg, ok := registry.ParseConfig(checkType)
	if !ok {
		return []string{}
	}

	fields := credentials.SecretFieldsFor(cfg)
	out := make([]string, len(fields))
	copy(out, fields)
	sort.Strings(out)

	return out
}

// targetFieldsFor returns the sorted target config keys of a check type
// (spec 2026-11-11-01); the default list for a type with no parsable config.
func targetFieldsFor(checkType checkerdef.CheckType) []string {
	cfg, ok := registry.ParseConfig(checkType)
	if !ok {
		return credentials.TargetFieldsFor(nil)
	}

	return credentials.TargetFieldsFor(cfg)
}

func toResponse(statuses []checkerdef.CheckTypeStatus) ListCheckTypesResponse {
	data := make([]CheckTypeResponse, 0, len(statuses))

	for idx := range statuses {
		data = append(data, CheckTypeResponse{
			Type:                 string(statuses[idx].Type),
			Description:          statuses[idx].Description,
			Labels:               statuses[idx].Labels,
			Enabled:              statuses[idx].Enabled,
			DisabledReason:       statuses[idx].DisabledReason,
			Advisory:             statuses[idx].Advisory,
			MinPeriodSeconds:     durationToSeconds(statuses[idx].MinPeriod),
			MaxPeriodSeconds:     durationToSeconds(statuses[idx].MaxPeriod),
			DefaultPeriodSeconds: durationToSeconds(statuses[idx].DefaultPeriod),
			SupportsTunnel:       statuses[idx].SupportsTunnel,
			SupportsDiscovery:    statuses[idx].SupportsDiscovery,
			DefaultGoneAfter:     statuses[idx].DefaultGoneAfter,
			SupportsAutoCreate:   statuses[idx].SupportsAutoCreate,
			SupportsIPVersion:    statuses[idx].SupportsIPVersion,
			SupportsLocalSocket:  statuses[idx].SupportsLocalSocket,
			LocalSocketOnServer:  statuses[idx].LocalSocketOnServer,
			ExcludedFromTally:    statuses[idx].ExcludedFromTally,
			SecretFields:         secretFieldsFor(statuses[idx].Type),
			TargetFields:         targetFieldsFor(statuses[idx].Type),
			Plugin:               statuses[idx].Plugin,
		})
	}

	return ListCheckTypesResponse{Data: data}
}
