package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/i18n/recipient"
)

// OAuth 2.0 Device Authorization Grant (RFC 8628) parameters.
//
// The wire format of the device endpoints is snake_case (device_code,
// user_code, verification_uri, expires_in, interval, and the RFC 6749 §5.2
// error codes) rather than solidping's house camelCase: these are the
// interoperable OAuth contract, and every off-the-shelf device-flow client
// expects the RFC spelling. The deviation is deliberate and confined to the
// four /auth/device* endpoints.
const (
	// DeviceAuthTTL bounds how long a device-authorization request stays
	// usable — the human has this long to walk to a browser and approve.
	DeviceAuthTTL = 15 * time.Minute
	// DevicePollIntervalSeconds is the minimum spacing the client must keep
	// between polls (RFC 8628 `interval`). Polling faster earns slow_down.
	DevicePollIntervalSeconds = 5
	// DevicePATExpiry is the lifetime of the PAT minted at consent time when
	// the approving user chose none. It matches the dashboard's default token
	// expiry (90 days).
	DevicePATExpiry = 90 * 24 * time.Hour

	// deviceUserCodeLength is the length of the canonical (dashless) user code.
	deviceUserCodeLength = 8
	// deviceMaxExpiryDays bounds the lifetime the approving user may choose.
	deviceMaxExpiryDays = 3650
	// deviceUserCodeAttempts bounds the collision-retry loop on user codes.
	deviceUserCodeAttempts = 5
	// deviceCodeBytes is the entropy behind the device code — the real
	// capability, never displayed in a browser.
	deviceCodeBytes = 32
	// deviceClientNameMaxLength caps the consent-page label.
	deviceClientNameMaxLength = 200
	// deviceUserAgentMaxLength caps the stored requester User-Agent.
	deviceUserAgentMaxLength = 512
	// deviceUserAgentSummaryLength caps the User-Agent shown on the consent page.
	deviceUserAgentSummaryLength = 120
	// deviceDefaultClientName labels a request that sent no client name.
	deviceDefaultClientName = "Unknown application"
	// deviceVerificationPath is the dashboard route serving the consent page.
	deviceVerificationPath = config.DashboardBasePath + "/device"
	// devicePollGrace absorbs network/scheduler jitter so a client polling at
	// exactly `interval` is never punished with slow_down.
	devicePollGrace = 500 * time.Millisecond

	// DeviceGrantType is the RFC 8628 grant_type the token endpoint accepts.
	// Not a credential despite the linter's guess: it is an RFC 8628 URN.
	DeviceGrantType = "urn:ietf:params:oauth:grant-type:device_code"

	// deviceUserCodeAlphabet excludes visually ambiguous characters (0/O,
	// 1/I/L) so the code can be read aloud or retyped without confusion.
	deviceUserCodeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
)

// Device authorization errors. The four *Device* sentinels below map 1:1 onto
// the RFC 8628 §3.5 token-endpoint error codes.
var (
	// ErrDeviceAuthorizationPending means the human has not decided yet.
	ErrDeviceAuthorizationPending = errors.New("authorization_pending")
	// ErrDeviceSlowDown means the client polled faster than the advertised
	// interval.
	ErrDeviceSlowDown = errors.New("slow_down")
	// ErrDeviceExpiredToken means the device code is unknown, expired, or
	// already consumed — the three are deliberately indistinguishable.
	ErrDeviceExpiredToken = errors.New("expired_token")
	// ErrDeviceAccessDenied means the human denied the request.
	ErrDeviceAccessDenied = errors.New("access_denied")
	// ErrDeviceAuthNotFound means no live request carries that user code.
	ErrDeviceAuthNotFound = errors.New("device authorization request not found or expired")
	// ErrDeviceAuthAlreadyResolved means the request was already approved or
	// denied — consent is single-shot.
	ErrDeviceAuthAlreadyResolved = errors.New("device authorization request already responded to")
	// ErrDeviceClientNameTooLong rejects an oversized consent-page label.
	ErrDeviceClientNameTooLong = errors.New("client_name is too long")
	// ErrDeviceInvalidExpiry rejects a token lifetime out of range.
	ErrDeviceInvalidExpiry = errors.New("invalid expiresInDays")
	// errDeviceUserCodesExhausted means user-code generation kept colliding
	// with live requests — practically impossible, so it is a 500.
	errDeviceUserCodesExhausted = errors.New("exhausted user code attempts")
)

// DeviceAuthorizationResponse is the RFC 8628 §3.2 device authorization
// response. Field names are the RFC's, not the house camelCase style.
//
//nolint:tagliatelle // RFC 8628 wire format requires snake_case field names.
type DeviceAuthorizationResponse struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
	// RedirectURI echoes the redirect URI of a redirect-mode request (spec
	// 2026-12-18-01), so a client can tell that the server took the mode: a
	// server without it ignores the field and opens a classic request.
	RedirectURI string `json:"redirect_uri,omitempty"`
}

// DeviceConsentInfo is the public detail of a device-authorization request,
// safe to render on the (authenticated) consent page. It never carries the
// device code or the minted token.
//
// RequestedAt, RequesterIP and RequesterUserAgent describe who opened the
// request, so a member can tell a sign-in they started from a code someone
// sent them (RFC 8628 §5.4, spec 2026-10-27-01). ApproverIP is the IP of the
// consent page's own caller, for a "different network" hint; the handler sets
// it.
type DeviceConsentInfo struct {
	ClientName         string    `json:"clientName"`
	UserCode           string    `json:"userCode"`
	Status             string    `json:"status"`
	ExpiresAt          time.Time `json:"expiresAt"`
	RequestedAt        time.Time `json:"requestedAt"`
	RequesterIP        string    `json:"requesterIp,omitempty"`
	RequesterUserAgent string    `json:"requesterUserAgent,omitempty"`
	ApproverIP         string    `json:"approverIp,omitempty"`
	// RedirectMode is true for a first-party app request (spec
	// 2026-12-18-01): the page then needs no code comparison and no
	// "I started this sign-in myself" confirmation.
	RedirectMode bool `json:"redirectMode,omitempty"`
	// RedirectVerified is true when the redirect belongs to a registered
	// first-party app, whose name the server vouches for. Otherwise the name
	// is self-declared and ExtensionID says which extension asks.
	RedirectVerified bool   `json:"redirectVerified,omitempty"`
	ExtensionID      string `json:"extensionId,omitempty"`
}

// DeviceRequester describes the client opening a device-authorization
// request. IP must come from the trusted-proxy resolution
// (base.ExtractTrustedClientIP), never from a raw forwarding header.
type DeviceRequester struct {
	IP        string
	UserAgent string
}

// StartDeviceAuthorization opens a new device-authorization request. It is
// unauthenticated: anyone may ask for a request to be opened, but it grants
// nothing until a logged-in user approves it and it is bound to the org that
// user selects.
func (s *Service) StartDeviceAuthorization(
	ctx context.Context, clientName string, requester DeviceRequester,
) (*DeviceAuthorizationResponse, error) {
	return s.StartDeviceAuthorizationWithRedirect(ctx, clientName, requester, nil)
}

// resolveDeviceClientName returns the name the consent page shows: the
// registry's name for a registered app, the caller's otherwise.
func (s *Service) resolveDeviceClientName(clientName string, redirect *DeviceRedirectRequest) (string, error) {
	if redirect != nil {
		name, verified, err := s.validateDeviceRedirect(redirect)
		if err != nil {
			return "", err
		}

		if verified {
			clientName = name
		}
	}

	clientName = strings.TrimSpace(clientName)
	if clientName == "" {
		clientName = deviceDefaultClientName
	}

	if len(clientName) > deviceClientNameMaxLength {
		return "", ErrDeviceClientNameTooLong
	}

	return clientName, nil
}

// StartDeviceAuthorizationWithRedirect is StartDeviceAuthorization with the
// optional redirect mode of a first-party app (spec 2026-12-18-01). In that
// mode the consent page shows the registry's client name, never clientName.
func (s *Service) StartDeviceAuthorizationWithRedirect(
	ctx context.Context, clientName string, requester DeviceRequester, redirect *DeviceRedirectRequest,
) (*DeviceAuthorizationResponse, error) {
	clientName, err := s.resolveDeviceClientName(clientName, redirect)
	if err != nil {
		return nil, err
	}

	// Opportunistic sweep: requests whose human never showed up would
	// otherwise sit on their (unique) user codes until something else cleaned
	// up. Failures here must not fail the request.
	if _, err := s.db.PurgeExpiredDeviceAuthRequests(ctx, time.Now()); err != nil {
		slog.WarnContext(ctx, "failed to purge expired device auth requests", "error", err)
	}

	expiresAt := time.Now().Add(DeviceAuthTTL)

	var created *models.DeviceAuthRequest

	for range deviceUserCodeAttempts {
		deviceCode, err := generateDeviceCode()
		if err != nil {
			return nil, err
		}

		userCode, err := generateDeviceUserCode()
		if err != nil {
			return nil, err
		}

		req := models.NewDeviceAuthRequest(clientName, deviceCode, userCode, expiresAt)
		req.RequesterIP = optionalString(strings.TrimSpace(requester.IP))
		req.RequesterUserAgent = optionalString(truncateRunes(strings.TrimSpace(requester.UserAgent),
			deviceUserAgentMaxLength, ""))

		if redirect != nil {
			redirectURI := redirect.storedURI()
			req.RedirectURI = &redirectURI
			req.CodeChallenge = &redirect.CodeChallenge
		}

		if createErr := s.db.CreateDeviceAuthRequest(ctx, req); createErr != nil {
			// Assume a user-code collision and retry with a fresh pair; a
			// genuine storage failure loses on the last attempt below.
			slog.DebugContext(ctx, "device auth request insert failed, retrying", "error", createErr)

			continue
		}

		created = req

		break
	}

	if created == nil {
		return nil, errDeviceUserCodesExhausted
	}

	displayCode := FormatDeviceUserCode(created.UserCode)
	verificationURI := strings.TrimRight(s.fullCfg.Server.BaseURL, "/") + deviceVerificationPath

	resp := &DeviceAuthorizationResponse{
		DeviceCode:              created.DeviceCode,
		UserCode:                displayCode,
		VerificationURI:         verificationURI,
		VerificationURIComplete: verificationURI + "?user_code=" + displayCode,
		ExpiresIn:               int(time.Until(created.ExpiresAt).Seconds()),
		Interval:                DevicePollIntervalSeconds,
	}

	if created.RedirectURI != nil {
		resp.RedirectURI = withoutQuery(*created.RedirectURI)
	}

	return resp, nil
}

// GetDeviceConsent resolves a live request by user code for the consent page.
// The user code is the brute-forceable surface, so this lookup is both
// authenticated and rate limited at the route level.
func (s *Service) GetDeviceConsent(ctx context.Context, rawUserCode string) (*DeviceConsentInfo, error) {
	userCode := NormalizeDeviceUserCode(rawUserCode)
	if userCode == "" {
		return nil, ErrDeviceAuthNotFound
	}

	req, err := s.db.GetDeviceAuthRequestByUserCode(ctx, userCode)
	if err != nil {
		return nil, ErrDeviceAuthNotFound
	}

	info := &DeviceConsentInfo{
		ClientName:   req.ClientName,
		UserCode:     FormatDeviceUserCode(req.UserCode),
		Status:       req.Status,
		ExpiresAt:    req.ExpiresAt,
		RequestedAt:  req.CreatedAt,
		RedirectMode: req.RedirectURI != nil,
	}

	if req.RedirectURI != nil {
		redirectURI := withoutQuery(*req.RedirectURI)

		_, info.RedirectVerified = s.registeredAppClient(redirectURI)
		if !info.RedirectVerified {
			info.ExtensionID = extensionIDFromRedirect(redirectURI)
		}
	}

	if req.RequesterIP != nil {
		info.RequesterIP = *req.RequesterIP
	}

	if req.RequesterUserAgent != nil {
		info.RequesterUserAgent = summarizeUserAgent(*req.RequesterUserAgent)
	}

	return info, nil
}

// RespondToDeviceConsent approves or denies a pending request on behalf of the
// authenticated user.
//
// On approval it mints a named PAT scoped to orgSlug — the org the user
// SELECTED on the consent page, which is why the caller passes it explicitly
// instead of it being read off the session. The compare-and-set that publishes
// the decision is the authority: if it loses (concurrent decision, expiry), the
// just-minted PAT is revoked again so a lost race can never leave a usable
// token behind.
func (s *Service) RespondToDeviceConsent(
	ctx context.Context, claims *Claims, rawUserCode, orgSlug string, approve bool,
) error {
	_, err := s.RespondToDeviceConsentWithRedirect(ctx, claims, rawUserCode, orgSlug, approve)

	return err
}

// RespondToDeviceConsentWithRedirect is RespondToDeviceConsent that also
// returns, for a redirect-mode request, the URL the consent page must send
// the browser to: the one-time code on approval, access_denied otherwise.
func (s *Service) RespondToDeviceConsentWithRedirect(
	ctx context.Context, claims *Claims, rawUserCode, orgSlug string, approve bool,
) (string, error) {
	return s.DecideDeviceConsent(ctx, claims, &DeviceConsentRequest{
		UserCode: rawUserCode,
		Org:      orgSlug,
		Approve:  approve,
	})
}

// devicePATExpiresAt returns when the PAT of an approval expires: after the
// days the user chose, never for 0, and after the default when they chose
// nothing.
func devicePATExpiresAt(days *int) (*time.Time, error) {
	if days == nil {
		expiresAt := time.Now().Add(DevicePATExpiry)

		return &expiresAt, nil
	}

	if *days < 0 || *days > deviceMaxExpiryDays {
		return nil, ErrDeviceInvalidExpiry
	}

	if *days == 0 {
		return nil, nil //nolint:nilnil // No expiration is a valid choice.
	}

	expiresAt := time.Now().AddDate(0, 0, *days)

	return &expiresAt, nil
}

// DecideDeviceConsent records the decision of the consent page, with every
// choice the user made there. See RespondToDeviceConsentWithRedirect for what
// it returns.
func (s *Service) DecideDeviceConsent(
	ctx context.Context, claims *Claims, consent *DeviceConsentRequest,
) (string, error) {
	// A PAT must not approve a device grant (spec 2026-10-28-01): the org is
	// taken from the body, so it would mint a PAT for any org of its owner.
	// RequireAuth refuses the route already; this holds if it is ever reached
	// another way.
	if claims.IsPAT() || IsPATCredential(ctx) {
		return "", ErrPATForbidden
	}

	expiresAt, err := devicePATExpiresAt(consent.ExpiresInDays)
	if err != nil {
		return "", err
	}

	userCode := NormalizeDeviceUserCode(consent.UserCode)
	if userCode == "" {
		return "", ErrDeviceAuthNotFound
	}

	req, err := s.db.GetDeviceAuthRequestByUserCode(ctx, userCode)
	if err != nil {
		return "", ErrDeviceAuthNotFound
	}

	if req.Status != models.DeviceAuthStatusPending {
		return "", ErrDeviceAuthAlreadyResolved
	}

	if !consent.Approve {
		return s.denyDeviceRequest(ctx, claims, req)
	}

	orgSlug := consent.Org
	if strings.TrimSpace(orgSlug) == "" {
		orgSlug = claims.OrgSlug
	}

	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return "", ErrOrganizationNotFound
	}

	var code, codeHash string

	if req.RedirectURI != nil {
		if code, codeHash, err = newDeviceAuthCode(); err != nil {
			return "", err
		}
	}

	// CreatePAT enforces membership in orgSlug (super admins bypass), so a
	// user cannot mint a token for an org they do not belong to by posting a
	// different slug.
	pat, err := s.CreatePAT(ctx, orgSlug, claims.UserUID, CreateTokenRequest{
		Name:      req.ClientName,
		ExpiresAt: expiresAt,
	})
	if err != nil {
		return "", err
	}

	if publishErr := s.publishDeviceDecision(ctx, req.UID, &models.DeviceAuthResolution{
		Status:          models.DeviceAuthStatusApproved,
		UserUID:         claims.UserUID,
		OrganizationUID: org.UID,
		TokenUID:        pat.UID,
		TokenValue:      pat.Token,
		AuthCodeHash:    codeHash,
	}, pat); publishErr != nil {
		return "", publishErr
	}

	s.notifyDeviceTokenCreated(ctx, claims.UserUID, org, req)

	if req.RedirectURI == nil {
		return "", nil
	}

	return deviceRedirectTarget(*req.RedirectURI, map[string]string{
		"code":   code,
		keyState: FormatDeviceUserCode(req.UserCode),
	}), nil
}

// notifyDeviceTokenCreated emails the approving user a record of the token
// the device flow just minted, so an approval obtained by phishing does not
// go unnoticed for 90 days. Best effort: a failure is logged, never returned,
// because the decision is already published.
func (s *Service) notifyDeviceTokenCreated(
	ctx context.Context, userUID string, org *models.Organization, req *models.DeviceAuthRequest,
) {
	user, err := s.db.GetUser(ctx, userUID)
	if err != nil {
		slog.WarnContext(ctx, "failed to load user for device token notice", "error", err)

		return
	}

	requesterIP := ""
	if req.RequesterIP != nil {
		requesterIP = *req.RequesterIP
	}

	orgName := org.DisplayName()

	tokensURL := fmt.Sprintf("%s%s/orgs/%s/account/tokens",
		strings.TrimRight(s.fullCfg.Server.BaseURL, "/"), config.DashboardBasePath, org.Slug)

	s.enqueueEmail(ctx, "", user.Email, email.TemplateDeviceTokenCreated, recipient.ForUser(user),
		map[string]any{
			"ClientName":  req.ClientName,
			"OrgName":     orgName,
			"RequesterIP": requesterIP,
			"CreatedAt":   time.Now().UTC(),
			"TokensURL":   tokensURL,
		},
	)
}

// publishDeviceDecision publishes the consent decision and, when anything
// fails after the PAT was minted, revokes that PAT so no orphaned token can
// survive: a sealing failure, a storage failure or a lost compare-and-set all
// end with the token deleted again.
//
// The pending token is sealed here (issue 1637), before the row is written:
// the caller's resolution keeps the plaintext, the published copy carries the
// sealed envelope.
func (s *Service) publishDeviceDecision(
	ctx context.Context, uid string, res *models.DeviceAuthResolution, pat *CreateTokenResponse,
) error {
	published := *res

	if res.TokenValue != "" {
		sealed, sealErr := s.sealDeviceToken(ctx, res.TokenValue)
		if sealErr != nil {
			s.revokeDevicePAT(ctx, pat, "failed to seal the pending device PAT")

			return sealErr
		}

		published.TokenValue = sealed
	}

	won, err := s.db.ResolveDeviceAuthRequest(ctx, uid, &published)
	if err != nil {
		s.revokeDevicePAT(ctx, pat, "failed to publish the device consent decision")

		return err
	}

	if !won {
		s.revokeDevicePAT(ctx, pat, "lost device consent race")

		return ErrDeviceAuthAlreadyResolved
	}

	return nil
}

// revokeDevicePAT deletes the PAT minted for a device request that can no
// longer deliver it. Best effort: a failure is logged, never returned.
func (s *Service) revokeDevicePAT(ctx context.Context, pat *CreateTokenResponse, why string) {
	if pat == nil {
		return
	}

	if _, delErr := s.db.DeleteUserToken(ctx, pat.UID); delErr != nil {
		slog.ErrorContext(ctx, "failed to revoke a device-flow PAT", "error", delErr, "tokenUid", pat.UID, "why", why)
	}
}

// PollDeviceToken is the RFC 8628 §3.4 token endpoint body. It returns the
// minted PAT once, and an error sentinel mapping to an OAuth error code
// otherwise.
//
// Delivery is exactly-once: the row is hard-deleted as the gate, and only the
// caller whose delete affected a row receives the token. A poll that arrives
// after delivery therefore looks exactly like an unknown device code
// (expired_token), which is also what a replayed device code should look like.
//
// The stored token is opened BEFORE the row is consumed, so a token that
// cannot be opened (a sealed envelope whose key is unavailable) leaves the row
// intact for a later retry and never delivers ciphertext. An open failure is a
// plain error, which the handler maps to a 500 — never to expired_token.
func (s *Service) PollDeviceToken(ctx context.Context, deviceCode string) (string, error) {
	if strings.TrimSpace(deviceCode) == "" {
		return "", ErrDeviceExpiredToken
	}

	req, err := s.db.GetDeviceAuthRequestByDeviceCode(ctx, deviceCode)
	if err != nil {
		return "", ErrDeviceExpiredToken
	}

	// A redirect-mode request is only delivered by the code exchange (spec
	// 2026-12-18-01): polling it would hand the token to whoever opened it.
	if req.RedirectURI != nil {
		return "", ErrDeviceInvalidGrant
	}

	// Interval enforcement (slow_down). Applied before the status switch so an
	// impatient client is told to back off whatever the request's state is.
	now := time.Now()
	minSpacing := DevicePollIntervalSeconds*time.Second - devicePollGrace

	if req.LastPolledAt != nil && now.Sub(*req.LastPolledAt) < minSpacing {
		return "", ErrDeviceSlowDown
	}

	if touchErr := s.db.TouchDeviceAuthPoll(ctx, req.UID, now); touchErr != nil {
		slog.WarnContext(ctx, "failed to record device auth poll", "error", touchErr)
	}

	switch req.Status {
	case models.DeviceAuthStatusPending:
		return "", ErrDeviceAuthorizationPending
	case models.DeviceAuthStatusDenied:
		// Consume so a denied request stops answering; ignore the outcome —
		// either way the caller is told access_denied.
		if _, delErr := s.db.ConsumeDeviceAuthRequest(ctx, req.UID); delErr != nil {
			slog.WarnContext(ctx, "failed to consume denied device auth request", "error", delErr)
		}

		return "", ErrDeviceAccessDenied
	default:
		return s.deliverApprovedDeviceToken(ctx, req)
	}
}

// deliverApprovedDeviceToken answers a poll of an approved request. The stored
// token is opened BEFORE the row is consumed, so an unopenable sealed token
// leaves the row intact for a later retry and never delivers ciphertext; the
// delete is the exactly-once gate.
func (s *Service) deliverApprovedDeviceToken(
	ctx context.Context, req *models.DeviceAuthRequest,
) (string, error) {
	if req.TokenValue == nil {
		// Consume so a token-less request stops answering; either way the
		// caller is told expired_token.
		if _, delErr := s.db.ConsumeDeviceAuthRequest(ctx, req.UID); delErr != nil {
			slog.WarnContext(ctx, "failed to consume tokenless device auth request", "error", delErr)
		}

		return "", ErrDeviceExpiredToken
	}

	// Open before consuming: an unopenable sealed token must leave the
	// row unconsumed so a later poll can retry.
	token, openErr := s.openDeviceToken(ctx, *req.TokenValue)
	if openErr != nil {
		return "", openErr
	}

	consumed, delErr := s.db.ConsumeDeviceAuthRequest(ctx, req.UID)
	if delErr != nil {
		return "", delErr
	}

	if !consumed {
		// Another poll already took it: never hand out the same token twice.
		return "", ErrDeviceExpiredToken
	}

	return token, nil
}

// optionalString maps "" to nil for a nullable column.
func optionalString(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}

// truncateRunes cuts value to at most maxRunes runes, appending suffix when it
// had to cut.
func truncateRunes(value string, maxRunes int, suffix string) string {
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}

	return string(runes[:maxRunes]) + suffix
}

// summarizeUserAgent turns a stored User-Agent into the short, single-line
// label the consent page shows. It is requester-supplied text, rendered as
// plain text by the dashboard.
func summarizeUserAgent(userAgent string) string {
	return truncateRunes(strings.Join(strings.Fields(userAgent), " "), deviceUserAgentSummaryLength, "…")
}

// generateDeviceCode returns the client's secret device code as hex.
func generateDeviceCode() (string, error) {
	buf := make([]byte, deviceCodeBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate device code: %w", err)
	}

	return hex.EncodeToString(buf), nil
}

// generateDeviceUserCode produces an 8-character canonical (dashless,
// uppercase) user code. The display form (WDJP-4KXR) comes from
// FormatDeviceUserCode.
func generateDeviceUserCode() (string, error) {
	raw := make([]byte, deviceUserCodeLength)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate user code: %w", err)
	}

	code := make([]byte, deviceUserCodeLength)
	for i, v := range raw {
		code[i] = deviceUserCodeAlphabet[int(v)%len(deviceUserCodeAlphabet)]
	}

	return string(code), nil
}

// FormatDeviceUserCode inserts a dash at the midpoint of a canonical user code
// for display (WDJP4KXR -> WDJP-4KXR).
func FormatDeviceUserCode(canonical string) string {
	if len(canonical) != deviceUserCodeLength {
		return canonical
	}

	half := deviceUserCodeLength / 2

	return canonical[:half] + "-" + canonical[half:]
}

// NormalizeDeviceUserCode canonicalizes a user-entered code: uppercased, with
// every character outside the alphabet (dashes, spaces, …) stripped. So
// "wdjp-4kxr", "WDJP 4KXR" and "WDJP4KXR" all resolve to the same stored code.
func NormalizeDeviceUserCode(input string) string {
	upper := strings.ToUpper(strings.TrimSpace(input))

	var builder strings.Builder

	for _, char := range upper {
		if strings.ContainsRune(deviceUserCodeAlphabet, char) {
			builder.WriteRune(char)
		}
	}

	return builder.String()
}
