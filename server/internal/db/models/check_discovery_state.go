package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Error codes of a listing, stored on check_discovery_states.error (spec
// 2026-12-19-02).
const (
	ListingErrorNoCapableWorker = "no_capable_worker"
	ListingErrorListFailed      = "list_failed"
	ListingErrorPayloadRejected = "payload_rejected"
	ListingErrorInventoryFull   = "inventory_full"
	ListingErrorNotSupported    = "not_supported"
)

// CheckDiscoveryState is the listing state of a check with discovery on, in
// one region. A row exists while discovery is on for the check.
type CheckDiscoveryState struct {
	bun.BaseModel `bun:"table:check_discovery_states,alias:cds"`

	UID             string     `bun:"uid,pk,type:varchar(36)"                      json:"uid"`
	OrganizationUID string     `bun:"organization_uid,notnull"                     json:"organizationUid"`
	CheckUID        string     `bun:"check_uid,notnull"                            json:"checkUid"`
	Region          string     `bun:"region,notnull"                               json:"region"`
	LastStartedAt   *time.Time `bun:"last_started_at"                              json:"lastStartedAt,omitempty"`
	LastSucceededAt *time.Time `bun:"last_succeeded_at"                            json:"lastSucceededAt,omitempty"`
	Error           *string    `bun:"error"                                        json:"error,omitempty"`
	ItemCount       *int       `bun:"item_count"                                   json:"itemCount,omitempty"`
	Complete        *bool      `bun:"complete"                                     json:"complete,omitempty"`
	ListingHash     *string    `bun:"listing_hash"                                 json:"-"`
	CreatedAt       time.Time  `bun:"created_at,notnull,default:current_timestamp" json:"createdAt"`
	UpdatedAt       time.Time  `bun:"updated_at,notnull,default:current_timestamp" json:"updatedAt"`
}

// NewCheckDiscoveryState builds the state row of a check in a region.
func NewCheckDiscoveryState(orgUID, checkUID, region string) *CheckDiscoveryState {
	now := time.Now().UTC()

	return &CheckDiscoveryState{
		UID:             uuid.New().String(),
		OrganizationUID: orgUID,
		CheckUID:        checkUID,
		Region:          region,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}
