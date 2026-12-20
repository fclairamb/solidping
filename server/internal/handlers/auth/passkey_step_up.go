package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"

	"github.com/go-webauthn/webauthn/protocol"
)

// The passkey step-up (spec 2026-12-20-02). A member whose only second factor
// is a passkey and who signed in another way (password, LDAP, an identity
// provider) holds a session that proved no second factor; an org requiring
// two-factor authentication answers it TWO_FACTOR_STEP_UP_REQUIRED. The
// step-up verifies a passkey assertion of the signed-in user and mints a
// session for the same org that proved it (Claims.MFA).

// passkeyStepUpChallengeKeyPrefix keys the single-use record of a step-up
// challenge in the global counters: an assertion over a challenge already
// redeemed is refused, even inside the sealed session's lifetime.
const passkeyStepUpChallengeKeyPrefix = "passkey_step_up_challenge:"

// BeginStepUp starts the assertion ceremony for the signed-in user, over the
// user's own passkeys. ErrPasskeyNotFound when the user has none.
func (s *PasskeyService) BeginStepUp(ctx context.Context, userUID string) (*LoginBeginResponse, error) {
	if !s.enabled {
		return nil, ErrWebAuthnNotConfigured
	}

	user, err := s.dbSvc.GetUser(ctx, userUID)
	if err != nil {
		return nil, fmt.Errorf("load user: %w", err)
	}

	passkeys, err := s.dbSvc.ListUserPasskeysByUser(ctx, user.UID)
	if err != nil {
		return nil, fmt.Errorf("list passkeys: %w", err)
	}

	if len(passkeys) == 0 {
		return nil, ErrPasskeyNotFound
	}

	options, sessionData, err := s.webAuthn.BeginLogin(&passkeyUser{user: user, passkeys: passkeys})
	if err != nil {
		return nil, fmt.Errorf("begin step-up: %w", err)
	}

	//nolint:contextcheck // signers own their context
	sealed, err := s.authSvc.sealPasskeySession(passkeySessionPurposeStepUp, user.UID, sessionData)
	if err != nil {
		return nil, err
	}

	return &LoginBeginResponse{Options: options, Session: sealed}, nil
}

// FinishStepUp verifies the assertion against the step-up session sealed for
// the caller and mints a session for the caller's org through completeLogin,
// as a passkey sign-in. The step-up session must have been issued to the
// caller, and its challenge is redeemed once. The caller's previous session
// (its refresh-token row) is signed out: it proved no second factor.
func (s *PasskeyService) FinishStepUp(
	ctx context.Context, caller *Claims, sessionToken string, credentialJSON []byte, authContext Context,
) (*LoginResponse, error) {
	if !s.enabled {
		return nil, ErrWebAuthnNotConfigured
	}

	//nolint:contextcheck // signers own their context
	sealed, sessionData, err := s.authSvc.unsealPasskeySession(sessionToken, passkeySessionPurposeStepUp)
	if err != nil {
		if errors.Is(err, errPasskeySessionExpired) {
			return nil, ErrPasskeySessionExpired
		}

		return nil, ErrPasskeyVerificationFailed
	}

	if caller == nil || sealed.UserUID == "" || sealed.UserUID != caller.UserUID {
		return nil, fmt.Errorf("%w: step-up session issued to another user", ErrPasskeyVerificationFailed)
	}

	parsed, err := protocol.ParseCredentialRequestResponseBytes(credentialJSON)
	if err != nil {
		return nil, fmt.Errorf("%w: parse: %w", ErrPasskeyVerificationFailed, err)
	}

	if err = s.authSvc.redeemStepUpChallenge(ctx, sessionData.Challenge); err != nil {
		return nil, err
	}

	user, credential, err := s.resolveAndVerifyAssertion(ctx, sealed, sessionData, parsed)
	if err != nil {
		return nil, err
	}

	if err = s.recordPasskeyUse(ctx, credential); err != nil {
		return nil, err
	}

	resolvedOrg, role, loginAction, orgSummaries, err := s.authSvc.resolveOrgPreference(ctx, caller.OrgSlug, user)
	if err != nil {
		return nil, err
	}

	resp, err := s.authSvc.completeLogin(
		ctx, user, resolvedOrg, role, loginAction, orgSummaries, AuthMethodPasskey, authContext)
	if err != nil {
		return nil, err
	}

	if caller.RefreshUID != "" {
		if logoutErr := s.authSvc.LogoutSession(ctx, caller.UserUID, caller.RefreshUID); logoutErr != nil {
			slog.WarnContext(ctx, "Failed to sign out the session replaced by a passkey step-up",
				"userUID", caller.UserUID, "error", logoutErr)
		}
	}

	return resp, nil
}

// redeemStepUpChallenge records the step-up challenge as used, refusing one
// already redeemed.
func (s *Service) redeemStepUpChallenge(ctx context.Context, challenge string) error {
	digest := sha256.Sum256([]byte(challenge))

	raised, err := s.db.RaiseGlobalCounter(ctx,
		passkeyStepUpChallengeKeyPrefix+hex.EncodeToString(digest[:]), 1, passkeySessionTTL)
	if err != nil {
		return fmt.Errorf("record step-up challenge: %w", err)
	}

	if !raised {
		return fmt.Errorf("%w: step-up challenge already used", ErrPasskeyVerificationFailed)
	}

	return nil
}
