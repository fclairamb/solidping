// Package apnsrelay forwards Web Push messages to the SolidPing iPhone app.
//
// The app registers as an ordinary `webpush` contact whose endpoint is this
// relay. The body stays encrypted for the phone (RFC 8291): neither the relay
// nor Apple can read an alert. Only the instance holding the app's push key
// (solidping.io) serves it, on behalf of every self-hosted server.
package apnsrelay

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

const (
	// topic is the bundle id of the iPhone app.
	topic = "io.solidping.app"
	// maxBody keeps the APNs payload under Apple's 4096 bytes once the body is
	// base64-encoded and wrapped.
	maxBody = 2900
	// providerTokenLifetime: Apple refuses a token older than an hour, and one
	// renewed more often than every 20 minutes.
	providerTokenLifetime = 40 * time.Minute
	requestTimeout        = 10 * time.Second
	maxTTL                = 30 * 24 * time.Hour
	maxErrorBody          = 4096

	environmentProduction = "production"
	environmentSandbox    = "sandbox"
)

var (
	deviceTokenPattern = regexp.MustCompile(`^[0-9a-f]{64,200}$`)

	errAppleRefused = errors.New("apnsrelay: Apple refused the notification")
)

// Handler serves the relay.
type Handler struct {
	base.HandlerBase
	key    *ecdsa.PrivateKey
	keyID  string
	teamID string
	hosts  map[string]string
	client *http.Client

	mu            sync.Mutex
	providerToken string
	issuedAt      time.Time
}

// NewHandler creates the relay handler. Without a push key, which is the case
// of every self-hosted server, its routes answer 404.
func NewHandler(ctx context.Context, cfg *config.Config) *Handler {
	var key *ecdsa.PrivateKey

	if cfg.APNS.PrivateKey != "" {
		parsed, err := parseKey(cfg.APNS.PrivateKey)
		if err != nil {
			slog.ErrorContext(ctx, "The iPhone push relay is off", "error", err)
		}

		key = parsed
	}

	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		key:         key,
		keyID:       cfg.APNS.KeyID,
		teamID:      cfg.APNS.TeamID,
		hosts: map[string]string{
			environmentProduction: "https://api.push.apple.com",
			environmentSandbox:    "https://api.sandbox.push.apple.com",
		},
		client: &http.Client{Timeout: requestTimeout},
	}
}

// parseKey reads the .p8 key, as PEM text or as that text base64-encoded.
func parseKey(value string) (*ecdsa.PrivateKey, error) {
	pemText := []byte(value)

	if !strings.Contains(value, "BEGIN") {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
		if err != nil {
			return nil, fmt.Errorf("apnsrelay: decode push key: %w", err)
		}

		pemText = decoded
	}

	key, err := jwt.ParseECPrivateKeyFromPEM(pemText)
	if err != nil {
		return nil, fmt.Errorf("apnsrelay: parse push key: %w", err)
	}

	return key, nil
}

type alert struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type aps struct {
	Alert          alert  `json:"alert"`
	Sound          string `json:"sound"`
	MutableContent int    `json:"mutable-content"` //nolint:tagliatelle // Apple's own key
}

type payload struct {
	APS aps `json:"aps"`
	// WebPush is the encrypted body, decrypted by the app's extension.
	WebPush string `json:"wp"`
}

// Push accepts one Web Push message for a device (RFC 8030).
// Route: POST /api/v1/push/apns/:environment/:token.
func (h *Handler) Push(writer http.ResponseWriter, req *http.Request) error {
	host, known := h.hosts[httpx.Param(req, "environment")]
	token := httpx.Param(req, "token")

	if h.key == nil || !known || !deviceTokenPattern.MatchString(token) {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound, "Unknown subscription")
	}

	if req.Header.Get("Content-Encoding") != "aes128gcm" {
		return h.WriteError(writer, http.StatusUnsupportedMediaType, base.ErrorCodeValidationError,
			"The body must be encrypted with aes128gcm")
	}

	body, err := io.ReadAll(http.MaxBytesReader(writer, req.Body, maxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return h.WriteError(writer, http.StatusRequestEntityTooLarge, base.ErrorCodeValidationError,
				fmt.Sprintf("The body must not exceed %d bytes", maxBody))
		}

		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Unreadable body")
	}

	if len(body) == 0 {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "The body is empty")
	}

	status, reason, err := h.send(req, host+"/3/device/"+token, body)
	if err != nil {
		return h.WriteErrorErr(writer, req, http.StatusBadGateway, base.ErrorCodeInternalError,
			"Apple could not be reached", err)
	}

	switch {
	case status == http.StatusOK:
		writer.WriteHeader(http.StatusCreated)

		return nil
	// The app was removed, or the token never was one of ours: the sender must
	// drop the subscription.
	case status == http.StatusGone, reason == "BadDeviceToken", reason == "DeviceTokenNotForTopic":
		return h.WriteError(writer, http.StatusGone, base.ErrorCodeNotFound, "The subscription is gone")
	case status == http.StatusTooManyRequests:
		return h.WriteError(writer, http.StatusTooManyRequests, base.ErrorCodeRateLimited,
			"Too many notifications for this device")
	default:
		return h.WriteErrorErr(writer, req, http.StatusBadGateway, base.ErrorCodeInternalError,
			"Apple refused the notification", fmt.Errorf("%w: %d %s", errAppleRefused, status, reason))
	}
}

// send posts the notification to Apple and returns its status and reason.
func (h *Handler) send(req *http.Request, url string, body []byte) (int, string, error) {
	content, err := json.Marshal(payload{
		APS: aps{
			// Shown only when the phone cannot decrypt the alert.
			Alert:          alert{Title: "SolidPing", Body: "New alert. Open the app to see it."},
			Sound:          "default",
			MutableContent: 1,
		},
		WebPush: base64.StdEncoding.EncodeToString(body),
	})
	if err != nil {
		return 0, "", fmt.Errorf("apnsrelay: encode payload: %w", err)
	}

	bearer, err := h.bearer(time.Now())
	if err != nil {
		return 0, "", err
	}

	out, err := http.NewRequestWithContext(req.Context(), http.MethodPost, url, bytes.NewReader(content))
	if err != nil {
		return 0, "", fmt.Errorf("apnsrelay: build request: %w", err)
	}

	out.Header.Set("Authorization", "bearer "+bearer)
	out.Header.Set("Apns-Topic", topic)
	out.Header.Set("Apns-Push-Type", "alert")
	out.Header.Set("Apns-Priority", "10")
	out.Header.Set("Apns-Expiration", expiration(req.Header.Get("TTL"), time.Now()))

	resp, err := h.client.Do(out)
	if err != nil {
		return 0, "", fmt.Errorf("apnsrelay: send: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var refusal struct {
		Reason string `json:"reason"`
	}

	if resp.StatusCode != http.StatusOK {
		// A refusal without a readable reason is still reported by its status.
		_ = json.NewDecoder(io.LimitReader(resp.Body, maxErrorBody)).Decode(&refusal)
	}

	return resp.StatusCode, refusal.Reason, nil
}

// expiration turns a Web Push TTL into the date Apple stops retrying at. "0"
// means a single attempt, which is also what a missing TTL gets.
func expiration(ttl string, now time.Time) string {
	seconds, err := strconv.ParseInt(ttl, 10, 64)
	if err != nil || seconds <= 0 {
		return "0"
	}

	seconds = min(seconds, int64(maxTTL/time.Second))

	return strconv.FormatInt(now.Unix()+seconds, 10)
}

// bearer returns the provider token, renewed before Apple refuses it.
func (h *Handler) bearer(now time.Time) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.providerToken != "" && now.Sub(h.issuedAt) < providerTokenLifetime {
		return h.providerToken, nil
	}

	token := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{"iss": h.teamID, "iat": now.Unix()})
	token.Header["kid"] = h.keyID

	signed, err := token.SignedString(h.key)
	if err != nil {
		return "", fmt.Errorf("apnsrelay: sign provider token: %w", err)
	}

	h.providerToken, h.issuedAt = signed, now

	return signed, nil
}

type webCredentials struct {
	Apps []string `json:"apps"`
}

type siteAssociation struct {
	WebCredentials webCredentials `json:"webcredentials"`
}

// SiteAssociation lets the app use the passkeys and passwords of this domain.
// Route: GET /.well-known/apple-app-site-association.
func (h *Handler) SiteAssociation(writer http.ResponseWriter, _ *http.Request) error {
	if h.key == nil {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound, "Not found")
	}

	return h.WriteJSON(writer, http.StatusOK, siteAssociation{
		WebCredentials: webCredentials{Apps: []string{h.teamID + "." + topic}},
	})
}
