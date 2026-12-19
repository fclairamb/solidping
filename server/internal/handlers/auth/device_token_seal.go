package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Sealing of the pending PAT in device_auth_requests.token_value (issue 1637).
//
// The token the consent page just minted sits in the database until the client
// collects it (at most the DeviceAuthTTL). It is sealed with the same job
// secrets service that seals credential-bearing email values: with a master
// key it is an AES-GCM envelope under the system DEK, without one it is a v3
// plaintext envelope (the documented fallback — structurally separated from
// the row's other columns, but NOT encrypted). Rows written before the change
// hold the raw PAT; those open through the legacy path until their TTL
// expires.

// Errors returned by the device token sealing helpers.
var (
	// errDeviceTokenEmpty is returned when a stored token is missing.
	errDeviceTokenEmpty = errors.New("device auth request holds no token value")
	// errDeviceTokenValueMissing is returned when a sealed envelope has no token field.
	errDeviceTokenValueMissing = errors.New("open sealed device token: envelope holds no token value")
)

// sealDeviceToken seals the pending PAT for device_auth_requests.token_value.
// A nil or disabled job secrets service yields a plaintext envelope rather
// than an error, so a server without a master key keeps working.
func (s *Service) sealDeviceToken(ctx context.Context, token string) (string, error) {
	sealed, err := s.jobSecrets.Seal(ctx, "", map[string]any{"token": token})
	if err != nil {
		return "", fmt.Errorf("seal device token: %w", err)
	}

	return sealed, nil
}

// openDeviceToken reverses sealDeviceToken. A value that is not an envelope is
// a row written before sealing existed and is returned verbatim (legacy
// fallback). An envelope that cannot be opened is a loud error: the caller
// must never hand ciphertext, or a token sealed under a lost key, to a client.
func (s *Service) openDeviceToken(ctx context.Context, stored string) (string, error) {
	if strings.TrimSpace(stored) == "" {
		return "", errDeviceTokenEmpty
	}

	if !strings.HasPrefix(stored, "{") {
		// Legacy row: the raw PAT from before issue 1637.
		return stored, nil
	}

	values, err := s.jobSecrets.Open(ctx, "", stored)
	if err != nil {
		// Wrap loudly WITHOUT echoing any part of the envelope.
		return "", fmt.Errorf("open sealed device token: %w", err)
	}

	token, ok := values["token"].(string)
	if !ok || strings.TrimSpace(token) == "" {
		return "", errDeviceTokenValueMissing
	}

	return token, nil
}
