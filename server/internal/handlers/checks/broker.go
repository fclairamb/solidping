package checks

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// Reference rules of listening through a broker check (spec 2026-12-13-07).
//
// A broker check is an `mqtt` check with `shareConnection`; an `mqtt-listen`
// check names one in `brokerCheckUid` and listens on its connection. The rules
// here keep that edge legal on every write, the way tunnel.go does for
// `tunnelCheckUid`.

// ErrBrokerCheckInUse is returned when deleting a broker check that other
// checks listen through. They would all stop hearing their topics, so the API
// refuses with 409 and names them.
var ErrBrokerCheckInUse = errors.New("check is used as a broker check by other checks")

// brokerConfigField and shareConfigField are the config fields reported on
// validation errors, so the dashboard attaches the message to the right input.
const (
	brokerConfigField = checkerdef.BrokerCheckUIDConfigKey
	shareConfigField  = checkerdef.ShareConnectionConfigKey
)

// maxListenersNamed bounds how many checks an error message names.
const maxListenersNamed = 10

// validateBrokerConfig enforces the rules of both ends of the edge, on the
// effective config, on the create and the PATCH paths.
//
//   - an `mqtt-listen` check references a check of the same organization,
//     of type `mqtt`, with `shareConnection` on. The lookup is scoped to the
//     organization, so a UID of another one reads as "does not exist".
//   - a broker check serves at most checkerdef.MaxBrokerListeners checks.
//   - an `mqtt` check cannot itself listen through another check (no chain).
//   - `shareConnection` is not available on a private location yet: an agent
//     opens a connection per run, so nobody would be listening there.
//   - `shareConnection` cannot be turned off while checks listen through it.
func (s *Service) validateBrokerConfig(
	ctx context.Context, orgUID, checkType string, effective map[string]any, checkRegions []string,
) error {
	if checkerdef.CheckType(checkType) == checkerdef.CheckTypeMQTTListen {
		return s.validateListenReference(ctx, orgUID, effective)
	}

	if checkerdef.CheckType(checkType) == checkerdef.CheckTypeMQTT {
		return s.validateBrokerCheck(ctx, orgUID, effective, checkRegions)
	}

	return nil
}

// validateReferencesOnRegionChange re-validates, against the stored config, the
// references that depend on a check's regions when a PATCH changes only those:
// its tunnel (the dependent's private regions must stay covered) and its
// kept connection (a broker check cannot move to a private location).
func (s *Service) validateReferencesOnRegionChange(ctx context.Context, check *models.Check) error {
	selfCtx := withTunnelSelf(ctx, check.UID)

	if err := s.validateTunnelConfig(
		selfCtx, check.OrganizationUID, check.Type, check.Config, check.Regions,
	); err != nil {
		return err
	}

	return s.validateBrokerConfig(selfCtx, check.OrganizationUID, check.Type, check.Config, check.Regions)
}

func (s *Service) validateListenReference(ctx context.Context, orgUID string, effective map[string]any) error {
	brokerCheckUID := checkerdef.BrokerCheckUIDFromConfig(effective)
	if brokerCheckUID == "" {
		// The type's own validation reports the missing field.
		return nil
	}

	broker, err := s.db.GetCheck(ctx, orgUID, brokerCheckUID)
	if err != nil || broker == nil {
		return checkerdef.NewConfigErrorf(
			brokerConfigField, "check %s does not exist in this organization", brokerCheckUID,
		)
	}

	if broker.Type != string(checkerdef.CheckTypeMQTT) {
		return checkerdef.NewConfigErrorf(
			brokerConfigField, "check %s is a %q check, only an mqtt check can be listened through",
			checkLabel(broker), broker.Type,
		)
	}

	if !checkerdef.SharesConnection(broker.Config) {
		return checkerdef.NewConfigErrorf(
			brokerConfigField,
			"mqtt check %s must have shareConnection (\"Usable by other checks\") turned on first",
			checkLabel(broker),
		)
	}

	listeners, err := s.db.ListChecksByBrokerCheckUID(ctx, orgUID, brokerCheckUID)
	if err != nil {
		return fmt.Errorf("failed to list the checks of a broker check: %w", err)
	}

	selfUID := tunnelSelfFrom(ctx)
	others := 0

	for _, listener := range listeners {
		if listener.UID != selfUID {
			others++
		}
	}

	if others >= checkerdef.MaxBrokerListeners {
		return checkerdef.NewConfigErrorf(
			brokerConfigField, "mqtt check %s already has %d checks listening through it, the most one check serves",
			checkLabel(broker), checkerdef.MaxBrokerListeners,
		)
	}

	return nil
}

func (s *Service) validateBrokerCheck(
	ctx context.Context, orgUID string, effective map[string]any, checkRegions []string,
) error {
	if checkerdef.BrokerCheckUIDFromConfig(effective) != "" {
		return checkerdef.NewConfigErrorf(
			brokerConfigField, "an mqtt check cannot listen through another check, use an mqtt-listen check",
		)
	}

	if checkerdef.SharesConnection(effective) {
		for _, region := range checkRegions {
			if regions.IsPrivateRegion(region) {
				return checkerdef.NewConfigErrorf(
					shareConfigField,
					"shareConnection is not available on a private location yet (region %s)", regionDisplay(region),
				)
			}
		}

		return nil
	}

	// Not shared (any more): nothing may be listening through it.
	selfUID := tunnelSelfFrom(ctx)
	if selfUID == "" {
		return nil
	}

	listeners, err := s.db.ListChecksByBrokerCheckUID(ctx, orgUID, selfUID)
	if err != nil {
		return fmt.Errorf("failed to list the checks of a broker check: %w", err)
	}

	if len(listeners) == 0 {
		return nil
	}

	return checkerdef.NewConfigErrorf(
		shareConfigField, "checks listen through this check, detach or delete them first: %s",
		listenerNames(listeners),
	)
}

// assertNotUsedAsBroker blocks the deletion of a broker check other checks
// listen through, naming them.
func (s *Service) assertNotUsedAsBroker(ctx context.Context, check *models.Check) error {
	if check.Type != string(checkerdef.CheckTypeMQTT) {
		return nil
	}

	listeners, err := s.db.ListChecksByBrokerCheckUID(ctx, check.OrganizationUID, check.UID)
	if err != nil {
		return fmt.Errorf("failed to list the checks of a broker check: %w", err)
	}

	if len(listeners) == 0 {
		return nil
	}

	return fmt.Errorf("%w: %s", ErrBrokerCheckInUse, listenerNames(listeners))
}

// listenerNames names the first checks of a list, and counts the rest.
func listenerNames(listeners []*models.Check) string {
	labels := dependentLabels(listeners)
	if len(labels) <= maxListenersNamed {
		return strings.Join(labels, ", ")
	}

	return fmt.Sprintf("%s and %d more",
		strings.Join(labels[:maxListenersNamed], ", "), len(labels)-maxListenersNamed)
}

// listenPeriodFactor is how many periods of its broker check the period of a
// listening check should at least be: what it heard is recorded when the
// broker check's run ends, so a shorter period leaves little room between
// "the message is late" and "the message is not on record yet".
const listenPeriodFactor = 3

// listenPeriodWarning warns, without blocking, when a listening check's
// period is under listenPeriodFactor periods of its broker check.
func (s *Service) listenPeriodWarning(
	ctx context.Context, orgUID, checkType string, effective map[string]any,
	period time.Duration, findings *validateFindings,
) {
	if checkerdef.CheckType(checkType) != checkerdef.CheckTypeMQTTListen || period <= 0 {
		return
	}

	brokerCheckUID := checkerdef.BrokerCheckUIDFromConfig(effective)
	if brokerCheckUID == "" {
		return
	}

	broker, err := s.db.GetCheck(ctx, orgUID, brokerCheckUID)
	if err != nil || broker == nil {
		return
	}

	brokerPeriod := time.Duration(broker.Period)
	if brokerPeriod <= 0 || period >= listenPeriodFactor*brokerPeriod {
		return
	}

	findings.addWarning(fieldPeriod, CodeListenPeriodTight, fmt.Sprintf(
		"messages are recorded every %s, when check %s runs: a period under %s can alert before a late message is on record",
		brokerPeriod, checkLabel(broker), listenPeriodFactor*brokerPeriod,
	))
}
