package auth

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
)

func TestCredentialsEncryptionDisabledFor(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	superAdmin := &Claims{Role: RoleSuperAdmin}
	orgAdmin := &Claims{Role: "admin"}

	svc := &Service{}
	r.True(svc.CredentialsEncryptionDisabledFor(superAdmin))
	r.False(svc.CredentialsEncryptionDisabledFor(orgAdmin), "only a super admin can set the key")

	svc.SetCredentialsEncryption(true)
	r.False(svc.CredentialsEncryptionDisabledFor(superAdmin))
}

func TestCredentialsEncryptionNeverWarnsInTestMode(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	superAdmin := &Claims{Role: RoleSuperAdmin}

	svc := &Service{fullCfg: &config.Config{RunMode: "test"}}
	r.False(svc.CredentialsEncryptionDisabledFor(superAdmin), "test mode holds fixtures, not real secrets")

	// Positive control: the same caller is warned outside test mode.
	svc.fullCfg.RunMode = "demo"
	r.True(svc.CredentialsEncryptionDisabledFor(superAdmin))
}
