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
	// ListingErrorDiscoveryDisabled is a LAN listing sent to an agent started
	// without SP_AGENT_DISCOVERY_ENABLED (spec 2026-12-19-05).
	ListingErrorDiscoveryDisabled = "discovery_disabled"
	// ListingErrorNotAllowed is a LAN range outside SP_AGENT_DISCOVERY_CIDRS.
	ListingErrorNotAllowed = "discovery_not_allowed"
	// ListingErrorEgressRefused is a LAN listing under an egress policy that
	// refuses private targets.
	ListingErrorEgressRefused = "egress_refused"
	// ListingErrorQuotaExceeded is a LAN listing stopped by the daily address
	// quota of the organization: it ends partial.
	ListingErrorQuotaExceeded = "quota_exceeded"
	// ListingErrorCheckQuotaReached is a listing that stopped creating checks
	// at the check quota of the organization (spec 2026-12-22-01).
	ListingErrorCheckQuotaReached = "check_quota_reached"
	// ListingErrorAgentOutdated is a listing from an agent too old to tell a
	// stopped container from a removed one: nothing is paused.
	ListingErrorAgentOutdated = "agent_outdated"
	// ListingErrorFreeboxNotGranted is a Freebox that is not paired.
	ListingErrorFreeboxNotGranted = "FREEBOX_NOT_GRANTED"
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
