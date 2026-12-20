package app

// Data key rotation wiring (spec 2026-12-20-04): `solidping rotate-data-keys`.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/crypto/datakey"
	"github.com/fclairamb/solidping/server/internal/db"
)

// Errors of RotateDataKeys.
var (
	// ErrDataKeyScope marks a call that names no scope, or several.
	ErrDataKeyScope = errors.New("choose exactly one of --org <slug>, --system, --all")
	// ErrDataKeyFleetGate marks a rotation held back by workers that predate dkid.
	ErrDataKeyFleetGate = errors.New("live direct-DB workers do not understand data key ids yet")
	// ErrOrgNotFound marks an unknown organization slug.
	ErrOrgNotFound = errors.New("organization not found")
)

// DataKeyScopes selects what RotateDataKeys covers.
type DataKeyScopes struct {
	// Org is an organization slug; System and All select the others.
	Org    string
	System bool
	All    bool
}

// RotateDataKeys is `solidping rotate-data-keys`: for each selected scope it
// generates a new data key and re-encrypts every sealed value under it. force
// skips the fleet gate. settle is how long to wait for the other processes to
// reload the new key before the verification.
func RotateDataKeys(
	ctx context.Context, cfg *config.Config, dbService db.Service,
	scopes DataKeyScopes, force bool, settle time.Duration,
) ([]*datakey.Result, error) {
	chosen := 0

	for _, set := range []bool{scopes.Org != "", scopes.System, scopes.All} {
		if set {
			chosen++
		}
	}

	if chosen != 1 {
		return nil, ErrDataKeyScope
	}

	ring, err := LoadEncryptionKeyRing(cfg)
	if err != nil {
		return nil, err
	}

	if !ring.Enabled() {
		return nil, credentials.ErrDisabled
	}

	if !force {
		blockers, gateErr := directWorkerCapabilityGate(dbService, time.Now)(ctx, credentials.DKIDCapability)
		if gateErr != nil {
			return nil, gateErr
		}

		if len(blockers) > 0 {
			return nil, fmt.Errorf("%w: %v (upgrade them, or use --force)", ErrDataKeyFleetGate, blockers)
		}
	}

	rotator := &datakey.Rotator{DB: dbService.DB(), Ring: ring, Opts: datakey.Options{Settle: settle}}

	targets, err := dataKeyTargets(ctx, dbService, rotator, scopes)
	if err != nil {
		return nil, err
	}

	results := make([]*datakey.Result, 0, len(targets))

	for index := range targets {
		result, rotateErr := rotator.Rotate(ctx, targets[index])
		if rotateErr != nil {
			if scopes.All && errors.Is(rotateErr, datakey.ErrNoDataKey) {
				continue
			}

			return results, fmt.Errorf("rotate the data key of %s: %w", targets[index].Name, rotateErr)
		}

		results = append(results, result)
	}

	return results, nil
}

func dataKeyTargets(
	ctx context.Context, dbService db.Service, rotator *datakey.Rotator, scopes DataKeyScopes,
) ([]datakey.Scope, error) {
	switch {
	case scopes.System:
		return []datakey.Scope{{Name: "system"}}, nil
	case scopes.Org != "":
		org, err := dbService.GetOrganizationBySlug(ctx, scopes.Org)
		if err != nil {
			return nil, fmt.Errorf("find organization %q: %w", scopes.Org, err)
		}

		if org == nil {
			return nil, fmt.Errorf("%w: %q", ErrOrgNotFound, scopes.Org)
		}

		return []datakey.Scope{{OrgUID: org.UID, Name: org.Slug}}, nil
	default:
		orgs, err := rotator.OrgScopes(ctx)
		if err != nil {
			return nil, err
		}

		return append([]datakey.Scope{{Name: "system"}}, orgs...), nil
	}
}
