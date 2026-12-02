package checks

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkfilter"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/sealing"
)

// Error codes of browser-sealed secrets (spec 2026-11-08-01).
const (
	errorCodeSealedSecretsRequirePrivateRegions base.ErrorCode = "SEALED_SECRETS_REQUIRE_PRIVATE_REGIONS"
	errorCodeSecretsMustBeSealed                base.ErrorCode = "SECRETS_MUST_BE_SEALED"
	errorCodeSealingRecipientsChanged           base.ErrorCode = "SEALING_RECIPIENTS_CHANGED"
	errorCodeSealedTargetChanged                base.ErrorCode = "SEALED_TARGET_CHANGED"
)

// writeSealingError translates the browser-sealing errors. The first return
// reports whether err was one of them.
func (h *Handler) writeSealingError(writer http.ResponseWriter, request *http.Request, err error) (bool, error) {
	var changed *SealingRecipientsChangedError

	switch {
	case errors.As(err, &changed):
		recipients := changed.Recipients
		if recipients == nil {
			recipients = []sealing.Recipient{}
		}

		return true, h.WriteJSON(writer, http.StatusConflict, map[string]any{
			"title":      "Sealing recipients changed",
			"code":       string(errorCodeSealingRecipientsChanged),
			"detail":     changed.Error(),
			"recipients": recipients,
		})
	case errors.Is(err, ErrSealedTargetChanged):
		return true, h.WriteErrorErr(writer, request, http.StatusConflict,
			errorCodeSealedTargetChanged, err.Error(), err)
	case errors.Is(err, ErrSealedSecretsRequirePrivateRegions):
		return true, h.WriteErrorErr(writer, request, http.StatusBadRequest,
			errorCodeSealedSecretsRequirePrivateRegions, err.Error(), err)
	case errors.Is(err, ErrSecretsMustBeSealed):
		return true, h.WriteErrorErr(writer, request, http.StatusBadRequest,
			errorCodeSecretsMustBeSealed, err.Error(), err)
	case errors.Is(err, ErrSealedSecretsInvalid):
		return true, h.WriteErrorErr(writer, request, http.StatusBadRequest,
			base.ErrorCodeValidationError, err.Error(), err)
	default:
		return false, nil
	}
}

// writeConfigOrSealingError translates a checker config error or a
// browser-sealing error. The first return reports whether err was one.
func (h *Handler) writeConfigOrSealingError(
	writer http.ResponseWriter, request *http.Request, err error,
) (bool, error) {
	if configErr := checkerdef.IsConfigError(err); configErr != nil {
		return true, h.WriteValidationError(writer, "Configuration validation failed", []base.ValidationErrorField{
			{Name: configErr.Parameter, Message: configErr.Message},
		})
	}

	return h.writeSealingError(writer, request, err)
}

// MaxSealingRecipientRegions caps the raw entries of the `region` list of
// GET /orgs/:org/sealing-recipients. It sits far above any real check's region
// count; each region costs store reads, so the list must stay bounded.
const MaxSealingRecipientRegions = 50

// errTooManySealingRegions is the message of the 400 for a too-long list,
// the same 400 VALIDATION_ERROR as a region the org does not own.
// Keep the number in sync with MaxSealingRecipientRegions.
const errTooManySealingRegions = "region lists more than 50 regions"

// splitSealingRegions splits the `region` query value into trimmed, non-empty,
// distinct regions in first-seen order. It reports false when the value holds
// more than MaxSealingRecipientRegions raw entries, counted before splitting
// so an oversized value is refused without allocating the split.
func splitSealingRegions(raw string) ([]string, bool) {
	if raw == "" {
		return nil, true
	}

	if strings.Count(raw, ",")+1 > MaxSealingRecipientRegions {
		return nil, false
	}

	var out []string

	seen := make(map[string]struct{})

	for _, region := range strings.Split(raw, ",") {
		region = strings.TrimSpace(region)
		if region == "" {
			continue
		}

		if _, dup := seen[region]; dup {
			continue
		}

		seen[region] = struct{}{}
		out = append(out, region)
	}

	return out, true
}

// SealingRecipients handles GET /orgs/:org/sealing-recipients?region=@a,@b.
func (h *Handler) SealingRecipients(writer http.ResponseWriter, req *http.Request) error {
	regionList, ok := splitSealingRegions(req.URL.Query().Get("region"))
	if !ok {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, errTooManySealingRegions)
	}

	resp, err := h.svc.SealingRecipients(req.Context(), httpx.Param(req, "org"), regionList)
	if err != nil {
		switch {
		case errors.Is(err, ErrOrganizationNotFound):
			return h.WriteErrorErr(writer, req, http.StatusNotFound,
				base.ErrorCodeOrganizationNotFound, "Organization not found", err)
		case errors.Is(err, ErrSealedSecretsRequirePrivateRegions):
			return h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError,
				"region must list private regions of this organization", err)
		default:
			return h.WriteInternalError(writer, req, err)
		}
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// NonCompliantChecks handles GET /orgs/:org/sealing/noncompliant-checks: the
// checks a `required` org still has to fix.
func (h *Handler) NonCompliantChecks(writer http.ResponseWriter, req *http.Request) error {
	checks, err := h.svc.ListNonCompliantChecks(req.Context(), httpx.Param(req, "org"))
	if err != nil {
		if errors.Is(err, ErrOrganizationNotFound) {
			return h.WriteErrorErr(writer, req, http.StatusNotFound,
				base.ErrorCodeOrganizationNotFound, "Organization not found", err)
		}

		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, map[string]any{responseDataKey: checks})
}

// ResealChecks handles GET /orgs/:org/sealing/reseal-checks: the checks
// flagged `needsReseal`, listed by the Re-seal page.
func (h *Handler) ResealChecks(writer http.ResponseWriter, req *http.Request) error {
	checks, err := h.svc.ListResealChecks(req.Context(), httpx.Param(req, "org"))
	if err != nil {
		if errors.Is(err, ErrOrganizationNotFound) {
			return h.WriteErrorErr(writer, req, http.StatusNotFound,
				base.ErrorCodeOrganizationNotFound, "Organization not found", err)
		}

		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, map[string]any{responseDataKey: checks})
}

// responseDataKey is the key of a list response's items.
const responseDataKey = "data"

// errorCodeRewrapUnavailable is a server without the peer re-wrap kind.
const errorCodeRewrapUnavailable base.ErrorCode = "REWRAP_UNAVAILABLE"

// writeRewrapError translates the errors of the peer re-wrap endpoints.
func (h *Handler) writeRewrapError(writer http.ResponseWriter, req *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(writer, req, http.StatusNotFound,
			base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrCheckNotFound):
		return h.WriteErrorErr(writer, req, http.StatusNotFound, base.ErrorCodeCheckNotFound, "Check not found", err)
	case errors.Is(err, ErrSealedSecretsRequirePrivateRegions):
		return h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError,
			"region must be a private region of this organization", err)
	case errors.Is(err, checkfilter.ErrTooManyIdentifiers):
		return h.WriteValidationError(writer, err.Error(), []base.ValidationErrorField{
			{Name: "checkUid", Message: err.Error()},
		})
	case errors.Is(err, ErrRewrapUnavailable):
		return h.WriteErrorErr(writer, req, http.StatusServiceUnavailable, errorCodeRewrapUnavailable, err.Error(), err)
	default:
		return h.WriteInternalError(writer, req, err)
	}
}

// StartRewrap handles POST /orgs/:org/sealing/rewrap (spec 2026-11-10-03):
// re-seal the flagged checks of a region (or the given checks) on an online
// agent that can open them. Each check is reported: started, or why not.
func (h *Handler) StartRewrap(writer http.ResponseWriter, req *http.Request) error {
	var body RewrapRequest
	if req.ContentLength != 0 {
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
				{Name: fieldBody, Message: msgInvalidJSON},
			})
		}
	}

	outcomes, err := h.svc.StartRewrap(req.Context(), httpx.Param(req, "org"), &body)
	if err != nil {
		return h.writeRewrapError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, map[string]any{responseDataKey: outcomes})
}

// RewrapStatus handles GET /orgs/:org/sealing/rewrap?checkUid=<uid>,<uid> (`check` is
// an alias): the
// latest re-wrap of each check (of every check with a recent one without
// `checkUid`). A re-wrap left unfinished for rewraptask.Timeout reads as failed
// with `timed_out`.
func (h *Handler) RewrapStatus(writer http.ResponseWriter, req *http.Request) error {
	raw := req.URL.Query().Get("checkUid")
	if raw == "" {
		raw = req.URL.Query().Get("check") // legacy alias
	}

	checkUIDs, splitErr := checkfilter.Split(raw)
	if splitErr != nil {
		return h.writeRewrapError(writer, req, splitErr)
	}

	outcomes, err := h.svc.RewrapStatus(req.Context(), httpx.Param(req, "org"), checkUIDs)
	if err != nil {
		return h.writeRewrapError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, map[string]any{responseDataKey: outcomes})
}
