package feedback

import (
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

// MaxReportSize caps the multipart body size accepted by the report endpoint.
// Bigger payloads are rejected with 413 — they can't be a screenshot of a
// useful UI bug at that point.
const MaxReportSize int64 = 10 * 1024 * 1024

// Custom error codes specific to the feedback endpoint.
const (
	errCodeBadRequest    base.ErrorCode = "BAD_REQUEST"
	errCodeRequestTooBig base.ErrorCode = "REQUEST_TOO_LARGE"
)

// Handler exposes the public POST /api/mgmt/report endpoint.
type Handler struct {
	base.HandlerBase
	svc  *Service
	auth *auth.Service
}

// NewHandler builds the handler. authSvc may be nil if attribution is not
// needed (the endpoint still works without auth).
func NewHandler(svc *Service, authSvc *auth.Service, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         svc,
		auth:        authSvc,
	}
}

// SubmitReport handles POST /api/mgmt/report.
func (h *Handler) SubmitReport(writer http.ResponseWriter, req *http.Request) error {
	// Off by default: answer 404 before reading the body, so an anonymous
	// caller cannot push uploads at an endpoint that would drop them.
	if !h.svc.cfg.App.EnableBugReport {
		return h.WriteErrorErr(writer, req, http.StatusNotFound,
			base.ErrorCodeNotFound, "Not found", ErrReportDisabled)
	}

	req.Body = http.MaxBytesReader(writer, req.Body, MaxReportSize)

	if err := req.ParseMultipartForm(MaxReportSize); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return h.WriteErrorErr(writer, req, http.StatusRequestEntityTooLarge,
				errCodeRequestTooBig, "Report exceeds 10 MB", err)
		}

		return h.WriteErrorErr(writer, req, http.StatusBadRequest, errCodeBadRequest, "Invalid multipart body", err)
	}

	form := req.MultipartForm

	submission := &SubmitReportRequest{
		URL:         formValue(form, "url"),
		Comment:     formValue(form, "comment"),
		OrgSlug:     formValue(form, "org"),
		Annotations: formValue(form, "annotations"),
	}

	if submission.URL == "" {
		return h.WriteErrorErr(writer, req, http.StatusBadRequest, errCodeBadRequest, "Missing 'url' field", ErrURLRequired)
	}

	if rawCtx := formValue(form, "context"); rawCtx != "" {
		_ = json.Unmarshal([]byte(rawCtx), &submission.Context)
	}

	h.attachUserIfAuthenticated(req.Context(), req.Header.Get("Authorization"), submission)

	if files := form.File["screenshot"]; len(files) > 0 {
		header := files[0]

		opened, err := header.Open()
		if err != nil {
			return h.WriteInternalError(writer, req, err)
		}

		defer func() { _ = opened.Close() }()

		submission.Screenshot = opened
		submission.ScreenshotName = header.Filename
		submission.ScreenshotSize = header.Size
		submission.ScreenshotMIME = header.Header.Get("Content-Type")
	}

	resp, err := h.svc.SubmitReport(req.Context(), submission)
	if err != nil {
		switch {
		case errors.Is(err, ErrOrganizationNotFound):
			return h.WriteErrorErr(writer, req, http.StatusNotFound,
				base.ErrorCodeOrganizationNotFound, "Organization not found", err)
		case errors.Is(err, ErrURLRequired):
			return h.WriteErrorErr(writer, req, http.StatusBadRequest, errCodeBadRequest, "Missing 'url' field", err)
		case errors.Is(err, ErrStorageQuotaExceeded):
			return h.WriteErrorErr(writer, req, http.StatusRequestEntityTooLarge,
				base.ErrorCodeQuotaExceeded, "Feedback storage quota exceeded for this organization", err)
		case errors.Is(err, ErrReportRateLimited):
			return h.WriteErrorErr(writer, req, http.StatusTooManyRequests,
				base.ErrorCodeRateLimited, "Too many bug reports with a screenshot, try again later", err)
		default:
			return h.WriteInternalError(writer, req, err)
		}
	}

	return h.WriteJSON(writer, http.StatusCreated, resp)
}

// attachUserIfAuthenticated parses the optional bearer token. Failures are
// silent — the endpoint is intentionally permissive on auth.
func (h *Handler) attachUserIfAuthenticated(ctx context.Context, authHeader string, sub *SubmitReportRequest) {
	if h.auth == nil || authHeader == "" {
		return
	}

	const prefix = "Bearer "
	if !strings.HasPrefix(authHeader, prefix) {
		return
	}

	token := strings.TrimSpace(strings.TrimPrefix(authHeader, prefix))
	if token == "" {
		return
	}

	claims, err := h.auth.ValidateToken(ctx, token)
	// An MCP credential only works on the MCP endpoint (spec 2026-10-16-12),
	// an evidence token only on the evidence API (spec 2026-12-16-33): the
	// report stays anonymous.
	if err != nil || claims.IsNarrowCredential() {
		return
	}

	sub.UserUID = claims.UserUID

	user, err := h.svc.db.GetUser(ctx, claims.UserUID)
	if err == nil && user != nil {
		sub.UserEmail = user.Email
		sub.UserSuperAdmin = user.SuperAdmin
	}

	// Filed under an impersonation token: the report shows the target's
	// screen, so it stays attributed to them, but it must also say who
	// really sent it.
	if claims.IsImpersonation() {
		sub.ImpersonatedBy = claims.ImpersonatedBy

		admin, adminErr := h.svc.db.GetUser(ctx, claims.ImpersonatedBy)
		if adminErr == nil && admin != nil {
			sub.ImpersonatedBy = admin.Email
		}
	}
}

func formValue(form *multipart.Form, key string) string {
	if form == nil {
		return ""
	}

	if values, ok := form.Value[key]; ok && len(values) > 0 {
		return values[0]
	}

	return ""
}
