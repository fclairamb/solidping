package integrations

import (
	"context"
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifications"
)

// OTLP logs integrations (spec 2026-12-16-05 §1).

// hasSecretHeaders reports whether a type carries sealed secretHeaders.
func hasSecretHeaders(connType models.ConnectionType) bool {
	return connType == models.ConnectionTypeWebhook || connType == models.ConnectionTypeOTLPLogs
}

// reservedHeader returns, for a type with header settings, whether the sender
// sets a header itself (so the settings may not) and how to name it.
func reservedHeader(connType models.ConnectionType) (func(string) bool, string) {
	if connType == models.ConnectionTypeOTLPLogs {
		return notifications.IsReservedOTLPHeader, "the reserved header"
	}

	return notifications.IsStandardWebhookHeader, "the signing header"
}

// validateOTLPLogsSettings checks the settings of an otlp-logs integration,
// created or merged: a URL, a known compression, string headers that set
// none of the headers the sink owns.
func validateOTLPLogsSettings(settings map[string]any) error {
	url, _ := settings["url"].(string)
	if strings.TrimSpace(url) == "" {
		return fmt.Errorf("%w: url is required", ErrInvalidSettings)
	}

	for _, key := range []string{"compression", "serviceName"} {
		if raw, present := settings[key]; present && raw != nil {
			if _, ok := raw.(string); !ok {
				return fmt.Errorf("%w: %s must be a string", ErrInvalidSettings, key)
			}
		}
	}

	if compression, _ := settings["compression"].(string); !notifications.IsValidOTLPCompression(compression) {
		return fmt.Errorf("%w: compression must be gzip or none", ErrInvalidSettings)
	}

	plain, present := settings["headers"]
	if !present || plain == nil {
		return nil
	}

	headers, ok := plain.(map[string]any)
	if !ok {
		return fmt.Errorf("%w: headers must be an object of strings", ErrInvalidSettings)
	}

	for name, value := range headers {
		str, isString := value.(string)
		if !isString {
			return fmt.Errorf("%w: headers.%s must be a string", ErrInvalidSettings, name)
		}

		if !headerNamePattern.MatchString(name) {
			return fmt.Errorf("%w: headers: %q is not a valid header name", ErrInvalidSettings, name)
		}

		if notifications.IsReservedOTLPHeader(name) {
			return fmt.Errorf("%w: headers cannot set the reserved header %s", ErrInvalidSettings, name)
		}

		if strings.ContainsAny(str, "\r\n") {
			return fmt.Errorf("%w: headers.%s contains a line break", ErrInvalidSettings, name)
		}
	}

	return nil
}

// prepareOTLPCreateSettings seals-to-be the secret headers of a new otlp-logs
// integration and checks every header.
func prepareOTLPCreateSettings(settings models.JSONMap) (models.JSONMap, error) {
	prepared, err := prepareSecretHeaders(settings, nil)
	if err != nil {
		return nil, err
	}

	if prepared[notifications.SettingsKeySecretHeaders] == nil {
		delete(prepared, notifications.SettingsKeySecretHeaders)
	}

	if err := validateSecretHeaders(models.ConnectionTypeOTLPLogs, prepared); err != nil {
		return nil, err
	}

	return prepared, nil
}

// checkDefaultAllowed refuses isDefault on a type that cannot notify: a
// default integration is pre-selected as an incident channel of new checks.
func checkDefaultAllowed(connType models.ConnectionType, isDefault *bool) error {
	if isDefault == nil || !*isDefault || models.CapabilitiesFor(connType).CanNotify {
		return nil
	}

	return fmt.Errorf("%w: a %s integration cannot notify, so it cannot be a default for new checks",
		ErrInvalidSettings, connType)
}

// defaultAuditStream returns the auditStream of a create: a type that exists
// only to stream (it cannot notify) streams the default categories unless
// the request says otherwise.
func defaultAuditStream(connType models.ConnectionType, req *AuditStreamRequest) *AuditStreamRequest {
	caps := models.CapabilitiesFor(connType)
	if req != nil || !caps.CanStreamAudit || caps.CanNotify {
		return req
	}

	enabled := true

	return &AuditStreamRequest{Enabled: &enabled}
}

// attachSecretHeaderNames lists the sealed header names on a response.
func (s *Service) attachSecretHeaderNames(
	ctx context.Context, conn *models.Integration, resp *IntegrationResponse,
) error {
	effective, err := s.loadDecryptedSettings(ctx, conn)
	if err != nil {
		return err
	}

	resp.SecretHeaderNames = secretHeaderNames(effective)

	return nil
}
