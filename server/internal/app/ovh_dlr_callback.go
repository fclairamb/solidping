package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/ovhsmscb"
	smssvc "github.com/fclairamb/solidping/server/internal/integrations/sms"
)

// ovhDLRToken is the single source of the OVH delivery-receipt path token,
// used both for the URL registered with OVH and for the handler. It must only
// be called after InitializeSystemConfig, and is deliberately not cached.
func (s *Server) ovhDLRToken() string {
	return ovhsmscb.ResolveToken(s.config)
}

// publicBaseURL reports whether the base URL can be reached by OVH: not the
// localhost default and not a loopback host.
func publicBaseURL(baseURL string) bool {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" || trimmed == config.DefaultBaseURL {
		return false
	}

	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Hostname() == "" {
		return false
	}

	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || host == "::1" || strings.HasPrefix(host, "127.") {
		return false
	}

	return true
}

// configureOVHDeliveryCallback registers the account-level OVH `callBack`
// once the config overlay is final. Best effort: failures are one WARN. It
// logs exactly one line when the instance sender is OVH, never the token.
func (s *Server) configureOVHDeliveryCallback(ctx context.Context) {
	if !smssvc.IsOVHSender(s.instanceSMSSender) {
		return
	}

	tokenSource := "stored"
	if os.Getenv(config.EnvSMSOVHDLRToken) != "" {
		tokenSource = "explicit"
	}

	token := s.ovhDLRToken()
	if token == "" {
		slog.WarnContext(ctx, "ovh sms delivery receipts disabled: no DLR token "+
			"(set SP_SMS_OVH_DLR_TOKEN)")

		return
	}

	if !publicBaseURL(s.config.Server.BaseURL) {
		slog.WarnContext(ctx, "ovh sms delivery receipts callback not registered: "+
			"set SP_BASE_URL to the public URL of this instance",
			"tokenSource", tokenSource, "callbackRegistered", false)

		return
	}

	err := smssvc.ConfigureOVHDeliveryCallback(
		ctx, s.instanceSMSSender, ovhsmscb.CallbackURL(s.config.Server.BaseURL, token))
	if err != nil {
		slog.WarnContext(ctx, "could not register the OVH SMS delivery callback; "+
			"set it manually on the SMS account if you want delivery receipts",
			"tokenSource", tokenSource, "callbackRegistered", false, "error", err)

		return
	}

	slog.InfoContext(ctx, "ovh sms delivery receipts enabled",
		"tokenSource", tokenSource, "callbackRegistered", true)
}

// ovhDLRTokenParam is the system parameter holding the OVH delivery-receipt
// token on its own, sealed like the other secrets (spec 2026-12-20-02). Before
// the key ring the token was derived from the JWT secret.
const ovhDLRTokenParam = "sms.ovh_dlr_token"

// ensureOVHDLRToken gives the instance its OVH delivery-receipt token: the
// explicit SP_SMS_OVH_DLR_TOKEN when set, else the stored one, else a new one,
// stored. An instance upgrading from the derived token keeps its current value
// (derived once from the secret it imported), so the URL registered at OVH does
// not change. The result lands in cfg.SMS.OVH.DLRToken, where ResolveToken
// reads it.
func (s *Server) ensureOVHDLRToken(ctx context.Context, cfg *config.Config, legacySecret string) error {
	if strings.TrimSpace(cfg.SMS.OVH.DLRToken) != "" || !smssvc.IsOVHSender(s.instanceSMSSender) {
		return nil
	}

	param, err := s.dbService.GetSystemParameter(ctx, ovhDLRTokenParam)
	if err != nil {
		return fmt.Errorf("read the OVH delivery-receipt token: %w", err)
	}

	if param != nil {
		if stored, ok := param.Value["value"].(string); ok && stored != "" {
			cfg.SMS.OVH.DLRToken = stored

			return nil
		}
	}

	token := ovhsmscb.DerivedTokenFromSecret(legacySecret)
	if token == "" {
		if token, err = randomHex(32); err != nil {
			return err
		}
	}

	if err = s.dbService.SetSystemParameter(ctx, ovhDLRTokenParam, token, true); err != nil {
		return fmt.Errorf("store the OVH delivery-receipt token: %w", err)
	}

	cfg.SMS.OVH.DLRToken = token

	return nil
}

func randomHex(size int) (string, error) {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate a random token: %w", err)
	}

	return hex.EncodeToString(buf), nil
}
