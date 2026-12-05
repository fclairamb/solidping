package auth

import (
	"testing"

	"github.com/stretchr/testify/require"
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
