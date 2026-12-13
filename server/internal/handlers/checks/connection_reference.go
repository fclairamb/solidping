package checks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// ErrConnectionNotFound is returned when a check names a connection that is
// not one of its organization's connections of the expected type.
var ErrConnectionNotFound = errors.New("connection not found in this organization")

// connectionReference is a config key of a check type that names an
// integration connection, and the connection type it must have.
type connectionReference struct {
	key      string
	connType models.ConnectionType
}

// connectionReferences lists, per check type, the config key that names an
// integration connection. The worker-side resolvers enforce the same rule at
// run time; this is the write-time half, so a bad reference is refused when it
// is saved rather than surfacing as an error result.
//
//nolint:gochecknoglobals // Static lookup table.
var connectionReferences = map[checkerdef.CheckType]connectionReference{
	checkerdef.CheckTypeFreeboxLine: {key: "connectionUid", connType: models.ConnectionTypeFreebox},
	checkerdef.CheckTypeKubernetes:  {key: "clusterUid", connType: models.ConnectionTypeKubernetes},
}

// validateConnectionReference refuses a connection reference that is not a
// connection of orgUID with the type the check expects. Another
// organization's connection, a connection of the wrong type and an unknown UID
// all get the same error, so the answer discloses nothing about connections
// outside the organization.
func (s *Service) validateConnectionReference(
	ctx context.Context, orgUID, checkType string, effective map[string]any,
) error {
	ref, ok := connectionReferences[checkerdef.CheckType(checkType)]
	if !ok {
		return nil
	}

	connUID, _ := effective[ref.key].(string)
	if connUID == "" {
		// The offline validator reports the missing reference.
		return nil
	}

	// Not a UUID: no connection can match (and Postgres would reject the
	// lookup itself with a type error).
	if !isUUID(connUID) {
		return checkerdef.NewConfigError(ref.key, ErrConnectionNotFound.Error())
	}

	conn, err := s.db.GetChannel(ctx, connUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return checkerdef.NewConfigError(ref.key, ErrConnectionNotFound.Error())
		}

		return fmt.Errorf("get connection %s: %w", connUID, err)
	}

	if conn.OrganizationUID != orgUID || conn.Type != ref.connType {
		return checkerdef.NewConfigError(ref.key, ErrConnectionNotFound.Error())
	}

	return nil
}
