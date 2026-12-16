package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Audit retention per organization (spec 2026-12-16-32): an owner may keep
// their organization's audit trail longer than the server window, up to the
// server maximum. Shortening it below the window is not offered.

var (
	// ErrInvalidAuditRetention is returned when auditRetentionDays is neither
	// 0 nor in the allowed range. The wrapped message names the range.
	ErrInvalidAuditRetention = errors.New("invalid audit retention")
	// ErrAuditRetentionOwnerOnly is returned when an admin who is not an owner
	// sends auditRetentionDays.
	ErrAuditRetentionOwnerOnly = errors.New("only an owner can change the audit log retention")
)

// validateAuditRetention checks auditRetentionDays before anything is
// written: 0 (remove the organization value) or above the server window and
// at most the server maximum.
func (s *Service) validateAuditRetention(ctx context.Context, days *int) error {
	if days == nil || *days == 0 {
		return nil
	}

	server := audit.ServerRetention(ctx, s.db, s.fullCfg)

	switch {
	case server.KeptForever():
		return fmt.Errorf("%w: audit events are kept for ever on this server", ErrInvalidAuditRetention)
	case !server.CanRaise():
		return fmt.Errorf("%w: this server does not allow a longer retention than %d days",
			ErrInvalidAuditRetention, server.DefaultDays)
	case !server.ValidOrgDays(*days):
		return fmt.Errorf("%w: auditRetentionDays must be 0 (the server's %d days) or between %d and %d days",
			ErrInvalidAuditRetention, server.DefaultDays, server.DefaultDays+1, server.MaxDays)
	default:
		return nil
	}
}

// updateAuditRetention stores (or, for 0, removes) the organization's audit
// retention and records org.audit_retention.changed when the effective
// retention moved. Lowering it makes older events eligible at the next sweep.
func (s *Service) updateAuditRetention(ctx context.Context, org *models.Organization, days int) error {
	before := audit.EffectiveRetention(ctx, s.db, s.fullCfg, org.UID)

	var err error
	if days == 0 {
		err = s.db.DeleteOrgParameter(ctx, org.UID, audit.ParamKeyRetentionDays)
	} else {
		err = s.db.SetOrgParameter(ctx, org.UID, audit.ParamKeyRetentionDays, days, false)
	}

	if err != nil {
		return fmt.Errorf("set audit retention: %w", err)
	}

	after := audit.EffectiveRetention(ctx, s.db, s.fullCfg, org.UID)
	if after == before {
		return nil
	}

	audit.Record(ctx, s.db, org.UID, models.EventTypeOrgAuditRetentionChanged,
		audit.Target{Type: "organization", UID: org.UID, Name: org.Slug},
		models.JSONMap{"from_days": before.Days, "to_days": after.Days, "source": after.Source})

	return nil
}
