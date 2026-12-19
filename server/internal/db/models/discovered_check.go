package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// DiscoverySource identifies which discovery mechanism produced a suggested
// check. It is a named string (matching the ProviderType / JobType convention)
// so the set of sources is closed in code while staying a plain TEXT column.
type DiscoverySource string

// Supported discovery sources. Additional sources (container, kubernetes) are
// registered by their own specs; the column has no DB CHECK constraint so new
// values are Go-level only.
const (
	// DiscoverySourceLAN marks a check suggested by the CIDR network scanner.
	DiscoverySourceLAN DiscoverySource = "lan"
	// DiscoverySourceFreebox marks a check suggested via the Freebox LAN browser.
	DiscoverySourceFreebox DiscoverySource = "freebox"
	// DiscoverySourceContainer marks a container found on a configured
	// Docker-compatible host (Docker or Podman).
	DiscoverySourceContainer DiscoverySource = "container"
	// DiscoverySourceKubernetes marks a Deployment/ReplicaSet found on a
	// configured Kubernetes cluster connection.
	DiscoverySourceKubernetes DiscoverySource = "kubernetes"
)

// DiscoveredCheck is one suggested check produced by a discovery scan. Rows are
// grouped for display by GroupKey (an IP, container ID, workload UID…) — the
// group is purely a rendering concern; the stored unit is the check itself.
type DiscoveredCheck struct {
	UID                string          `bun:"uid,pk,type:varchar(36)"                         json:"uid"`
	OrganizationUID    string          `bun:"organization_uid,notnull"                        json:"organizationUid"`
	JobUID             string          `bun:"job_uid,nullzero"                                json:"jobUid,omitempty"`
	Source             DiscoverySource `bun:"source,notnull"                                  json:"source"`
	Region             string          `bun:"region,notnull"                                  json:"region,omitempty"`
	GroupKey           string          `bun:"group_key,notnull"                               json:"groupKey"`
	GroupLabel         string          `bun:"group_label,notnull"                             json:"groupLabel"`
	Name               string          `bun:"name,notnull"                                    json:"name"`
	Slug               string          `bun:"slug,notnull"                                    json:"slug"`
	Type               string          `bun:"type,notnull"                                    json:"type"`
	Config             json.RawMessage `bun:"config,type:jsonb"                               json:"config"`
	Metadata           json.RawMessage `bun:"metadata,type:jsonb"                             json:"metadata,omitempty"`
	PromotedToCheckUID *string         `bun:"promoted_to_check_uid"                           json:"promotedToCheckUid,omitempty"` //nolint:lll // aligned tag width
	DiscoveredAt       time.Time       `bun:"discovered_at,notnull,default:current_timestamp" json:"discoveredAt"`
	CreatedAt          time.Time       `bun:"created_at,notnull,default:current_timestamp"    json:"createdAt"`
	UpdatedAt          time.Time       `bun:"updated_at,notnull,default:current_timestamp"    json:"updatedAt"`
	DeletedAt          *time.Time      `bun:"deleted_at,soft_delete"                          json:"deletedAt,omitempty"`

	// SourceCheckUID is the check that listed the thing (spec 2026-12-19-02).
	// Nil for a row found by a scan.
	SourceCheckUID *string `bun:"source_check_uid"                json:"sourceCheckUid,omitempty"`
	// ItemKey is the stable key of the suggested check inside its group. With
	// the group, it is the identity of the row whatever its state.
	ItemKey string `bun:"item_key,notnull"                        json:"itemKey"`
	// Relation is what promotion applies towards the source check: through,
	// depends or autonomous. Nil for a row found by a scan.
	Relation *string `bun:"relation"                              json:"relation,omitempty"`
	// LastSeenAt is the last listing or scan that held the thing.
	LastSeenAt *time.Time `bun:"last_seen_at"                     json:"lastSeenAt,omitempty"`
	// MissingSince is the first complete listing that did not hold it.
	MissingSince *time.Time `bun:"missing_since"                  json:"missingSince,omitempty"`
	// MissedListings counts the complete listings in a row without it.
	MissedListings int `bun:"missed_listings,notnull,default:0"   json:"missedListings"`
	// GoneAt flags a promoted row whose thing missed goneAfter listings.
	GoneAt *time.Time `bun:"gone_at"                              json:"goneAt,omitempty"`
	// DismissedAt is when an admin dismissed the suggestion.
	DismissedAt *time.Time `bun:"dismissed_at"                    json:"dismissedAt,omitempty"`
	// Applied holds the owned values promotion last wrote on the check.
	Applied map[string]any `bun:"applied,type:jsonb,nullzero"     json:"applied,omitempty"`
	// ReconcileError is why the last update of the promoted check was refused.
	ReconcileError *string `bun:"reconcile_error"                 json:"reconcileError,omitempty"`
}

// Relations of a check found by a check to its source (spec 2026-12-19-02).
const (
	// DiscoveryRelationThrough is a check that runs through its source.
	DiscoveryRelationThrough = "through"
	// DiscoveryRelationDepends is a check whose target is hosted by its source.
	DiscoveryRelationDepends = "depends"
	// DiscoveryRelationAutonomous is a check its source only listed.
	DiscoveryRelationAutonomous = "autonomous"
)

// States of a discovered check, as the API reports them.
const (
	DiscoveredStateNew       = "new"
	DiscoveredStatePromoted  = "promoted"
	DiscoveredStateDismissed = "dismissed"
	DiscoveredStateGone      = "gone"
)

// State is the state of the row: dismissed, gone, promoted or new.
func (d *DiscoveredCheck) State() string {
	switch {
	case d.DismissedAt != nil:
		return DiscoveredStateDismissed
	case d.GoneAt != nil:
		return DiscoveredStateGone
	case d.PromotedToCheckUID != nil:
		return DiscoveredStatePromoted
	default:
		return DiscoveredStateNew
	}
}

// NewDiscoveredCheck builds a DiscoveredCheck row from the fully-formed pieces a
// suggester emits within a group. config and meta may be nil; config defaults to
// "{}" so the NOT NULL column is satisfied.
func NewDiscoveredCheck(
	orgUID, jobUID string, source DiscoverySource,
	groupKey, groupLabel, name, slug, checkType string,
	config, meta json.RawMessage,
	region string,
) *DiscoveredCheck {
	if len(config) == 0 {
		config = json.RawMessage("{}")
	}

	now := time.Now()

	return &DiscoveredCheck{
		UID:             uuid.New().String(),
		OrganizationUID: orgUID,
		JobUID:          jobUID,
		Source:          source,
		Region:          region,
		GroupKey:        groupKey,
		GroupLabel:      groupLabel,
		Name:            name,
		Slug:            slug,
		Type:            checkType,
		Config:          config,
		Metadata:        meta,
		ItemKey:         slug,
		LastSeenAt:      &now,
		DiscoveredAt:    now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}
