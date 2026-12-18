package checks

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	jsconfig "github.com/fclairamb/solidping/server/internal/checkers/checkjs/config"
	"github.com/fclairamb/solidping/server/internal/checkversion"
	"github.com/fclairamb/solidping/server/internal/db/dbctx"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// Sharing check templates (spec 2026-12-17-32): a template set to `link` or
// `listed` is readable by anyone with its address, always by copy. A template
// travels as an export document holding that one check, plus a `template`
// object. Nothing here resyncs a check.

var (
	// ErrTemplateSharingDisabled refuses sharing on an instance whose operator
	// turned it off (checks.template_sharing).
	ErrTemplateSharingDisabled = errors.New("check template sharing is turned off on this instance")
	// ErrTemplateVisibilityInvalid refuses a visibility that is not private,
	// link or listed.
	ErrTemplateVisibilityInvalid = errors.New("visibility must be private, link or listed")
	// ErrTemplateListedNeedsAllowedHosts refuses `listed` to a js template
	// expecting secrets without allowedHosts.
	ErrTemplateListedNeedsAllowedHosts = errors.New(
		"a listed JavaScript template that expects secrets must declare allowedHosts")
	// ErrTemplateListedNeedsSuperAdmin refuses `listed` to anyone but a super
	// admin: the public list of an instance is curated by its operator.
	ErrTemplateListedNeedsSuperAdmin = errors.New("only a super admin can list a template")
	// ErrNotATemplate refuses a template action on a check that is not one.
	ErrNotATemplate = errors.New("the check is not a template")
	// ErrTemplateHashMismatch refuses a document whose TemplateHash is not the
	// hash the caller reviewed.
	ErrTemplateHashMismatch = errors.New("the document does not match the hash that was reviewed")
	// ErrTemplateDocumentInvalid refuses a document that is not a template
	// document.
	ErrTemplateDocumentInvalid = errors.New("not a template document")
	// ErrTemplateURLInvalid refuses a template address that is not an https
	// URL of at most 2,000 characters.
	ErrTemplateURLInvalid = errors.New("a template URL must be an https address of at most 2000 characters")
	// ErrTemplateFetchDenied is a host refused by the egress policy.
	ErrTemplateFetchDenied = errors.New("the host is refused by the egress policy of this instance")
	// ErrTemplateFetchUnreachable is a template address that could not be
	// read.
	ErrTemplateFetchUnreachable = errors.New("the template is not reachable")
	// ErrTemplateFetchTooLarge is a document over the size cap.
	ErrTemplateFetchTooLarge = errors.New("the template document is too large (256 KiB at most)")
	// ErrTemplateSourceRequired is a resolve without a source or a document.
	ErrTemplateSourceRequired = errors.New("source or document is required")
)

// The limits of fetching a template from a URL.
const (
	templateFetchTimeout      = 10 * time.Second
	templateFetchMaxBytes     = 256 << 10
	templateFetchMaxRedirects = 3
	templateURLMaxLength      = 2000
	// TemplateSourceDocument is the `solidping-template-source` of a check
	// made from a pasted document.
	TemplateSourceDocument = "document"
	// sharedTemplateListDefault and sharedTemplateListMax bound the public
	// list.
	sharedTemplateListDefault = 50
	sharedTemplateListMax     = 200
	// expectedSecretConfigPrefix prefixes an expected secret in a document:
	// the path is relative to the check.
	expectedSecretConfigPrefix = "config."
	// sharedTemplatePathPrefix is the path of the public read, up to the
	// organization slug.
	sharedTemplatePathPrefix  = "/api/v1/orgs/"
	sharedTemplatePathSegment = "check-templates"
)

// Field names of the sharing errors.
const (
	fieldVisibility = "visibility"
	fieldSource     = "source"
	fieldDocument   = "document"
	fieldHash       = "hash"
)

// TemplateDocumentMeta is the `template` object of a template document, the
// `template` of a resolve, and one entry of the public list.
type TemplateDocumentMeta struct {
	Ref         string `json:"ref,omitempty"`
	Hash        string `json:"hash"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	// Type is set on the entries of the public list only: in a document the
	// type is the check's.
	Type string `json:"type,omitempty"`
	// ExpectedSecrets are the secrets a check made from the template has to
	// provide, as paths in the check (`config.secrets.PASSWORD`).
	ExpectedSecrets []string `json:"expectedSecrets,omitempty"`
	UpdatedAt       string   `json:"updatedAt,omitempty"`
}

// templateDocumentV2 is the wire shape of a template document: a v2 export
// document plus the `template` object.
type templateDocumentV2 struct {
	exportDocumentV2

	Template *TemplateDocumentMeta `json:"template,omitempty"`
}

// exportDocumentV1Wire is the v1 export document without its UnmarshalJSON.
type exportDocumentV1Wire ExportDocument

// templateDocumentV1 is a v1 export document plus the `template` object.
type templateDocumentV1 struct {
	exportDocumentV1Wire

	Template        *TemplateDocumentMeta `json:"template,omitempty"`
	SecretsStripped bool                  `json:"_secretsStripped,omitempty"` //nolint:tagliatelle // legacy v1 meta field
}

// parsedTemplateDocument is a template document read back.
type parsedTemplateDocument struct {
	entry        ExportCheck
	organization string
	meta         *TemplateDocumentMeta
}

// ResolveTemplateRequest is the body of POST /check-templates/resolve: a
// template address (`<org>/<slug>` or an https URL), or a pasted document.
type ResolveTemplateRequest struct {
	Source   string          `json:"source,omitempty"`
	Document json.RawMessage `json:"document,omitempty"`
}

// ResolvedTemplate is a template read for review: its document and what it
// is. Nothing is created.
type ResolvedTemplate struct {
	Document json.RawMessage      `json:"document"`
	Template TemplateDocumentMeta `json:"template"`
}

// SetTemplateVisibilityRequest is the body of PUT .../template/visibility.
type SetTemplateVisibilityRequest struct {
	Visibility string `json:"visibility"`
}

// SharedTemplateListOptions filters the public list.
type SharedTemplateListOptions struct {
	Query string
	Type  string
	Limit int
}

// SetTemplateSharing wires the operator switch checks.template_sharing.
// Unwired, sharing is on (the default).
func (s *Service) SetTemplateSharing(enabled bool) {
	s.templateSharingDisabled = !enabled
}

// SetEgressGuard wires the egress policy a template URL is fetched under.
// Unwired (unit tests), every destination is allowed.
func (s *Service) SetEgressGuard(guard func() *egress.Guard) {
	s.egressGuard = guard
}

// SetTemplateFetchTLSConfigForTest makes the template fetcher trust a test
// server's certificate. Tests only.
func (s *Service) SetTemplateFetchTLSConfigForTest(config *tls.Config) {
	s.templateFetchTLS = config
}

func (s *Service) currentEgressGuard() *egress.Guard {
	if s.egressGuard == nil {
		return nil
	}

	return s.egressGuard()
}

// SetTemplateVisibility sets who can read a template. `listed` needs a super
// admin; sharing needs the operator switch on, except to go back to private.
//
//nolint:cyclop // one linear gate per rule
func (s *Service) SetTemplateVisibility(
	ctx context.Context, orgSlug, identifier, visibility string, superAdmin bool,
) (CheckResponse, error) {
	if visibility != models.TemplateVisibilityPrivate && !models.IsSharedTemplateVisibility(visibility) {
		return CheckResponse{}, ErrTemplateVisibilityInvalid
	}

	if callerFromContext(ctx).demo {
		return CheckResponse{}, ErrDemoReadOnly
	}

	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return CheckResponse{}, ErrOrganizationNotFound
	}

	check, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || check == nil {
		return CheckResponse{}, ErrCheckNotFound
	}

	labels, err := s.storedLabelMap(ctx, check.UID)
	if err != nil {
		return CheckResponse{}, err
	}

	previous, isTemplate := labels[models.TemplateLabelKey]
	if !isTemplate {
		return CheckResponse{}, ErrNotATemplate
	}

	if visibility != models.TemplateVisibilityPrivate && s.templateSharingDisabled {
		return CheckResponse{}, ErrTemplateSharingDisabled
	}

	if visibility == models.TemplateVisibilityListed && !superAdmin {
		return CheckResponse{}, ErrTemplateListedNeedsSuperAdmin
	}

	if visibility == models.TemplateVisibilityListed && listedNeedsAllowedHosts(check) {
		return CheckResponse{}, ErrTemplateListedNeedsAllowedHosts
	}

	if previous != visibility {
		labels[models.TemplateLabelKey] = visibility

		if labelErr := s.attachLabels(withTemplateLabelWriter(ctx), org.UID, check.UID, labels); labelErr != nil {
			return CheckResponse{}, labelErr
		}

		event := audit.NewEvent(ctx, org.UID, models.EventTypeCheckTemplateVisibilityChanged,
			audit.Target{Type: KindCheck, UID: check.UID, Name: checkDisplayName(check)},
			models.JSONMap{
				"from":                   previous,
				"to":                     visibility,
				eventPayloadCheckUIDKey:  check.UID,
				eventPayloadCheckSlugKey: check.Slug,
				eventPayloadCheckNameKey: check.Name,
			})
		event.CheckUID = &check.UID

		if eventErr := s.db.CreateEvent(ctx, event); eventErr != nil {
			return CheckResponse{}, fmt.Errorf("record template visibility change: %w", eventErr)
		}
	}

	response := s.convertCheckToResponse(check)
	response.Labels = labels
	applyTemplateProjection(&response, check)

	return response, nil
}

// listedNeedsAllowedHosts reports a js template expecting secrets that does
// not declare the hosts its script may contact (spec 2026-12-17-33): anyone
// may add a listed template, and type their credentials into its script.
func listedNeedsAllowedHosts(check *models.Check) bool {
	return check.Type == string(checkerdef.CheckTypeJS) &&
		len(expectedTemplateSecrets(check.Type, check.Config)) > 0 &&
		!jsconfig.HasAllowedHosts(check.Config)
}

// sharedTemplate loads a template of this instance readable by anyone: set
// to link or listed, sharing on. Anything else is the same
// ErrTemplateNotFound, so a flag mistake never exposes a live check.
func (s *Service) sharedTemplate(
	ctx context.Context, orgSlug, slug string,
) (*models.Organization, *models.Check, error) {
	if s.templateSharingDisabled {
		return nil, nil, ErrTemplateNotFound
	}

	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return nil, nil, ErrTemplateNotFound
	}

	template, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, slug)
	if err != nil || template == nil || template.Internal {
		return nil, nil, ErrTemplateNotFound
	}

	labels, err := s.storedLabelMap(ctx, template.UID)
	if err != nil || !models.IsSharedTemplateVisibility(labels[models.TemplateLabelKey]) {
		return nil, nil, ErrTemplateNotFound
	}

	return org, template, nil
}

// SharedTemplateDocument is the public read of a template: its document.
func (s *Service) SharedTemplateDocument(ctx context.Context, orgSlug, slug string) ([]byte, error) {
	org, template, err := s.sharedTemplate(ctx, orgSlug, slug)
	if err != nil {
		return nil, err
	}

	resolved, err := s.buildTemplateDocument(ctx, org, template)
	if err != nil {
		return nil, err
	}

	return resolved.Document, nil
}

// TemplateDocument is the document of a template of the caller's
// organization, whatever its visibility: the file a template is downloaded
// as.
func (s *Service) TemplateDocument(ctx context.Context, orgSlug, identifier string) ([]byte, string, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return nil, "", ErrOrganizationNotFound
	}

	template, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || template == nil {
		return nil, "", ErrCheckNotFound
	}

	if !isTemplateLabelsOf(ctx, s, template.UID) {
		return nil, "", ErrNotATemplate
	}

	resolved, err := s.buildTemplateDocument(ctx, org, template)
	if err != nil {
		return nil, "", err
	}

	return resolved.Document, derefOr(template.Slug, template.UID), nil
}

// ListSharedTemplates is the public list of the instance: its listed
// templates.
func (s *Service) ListSharedTemplates(
	ctx context.Context, opts SharedTemplateListOptions,
) ([]TemplateDocumentMeta, error) {
	if s.templateSharingDisabled {
		return nil, ErrTemplateNotFound
	}

	templates, err := s.db.ListChecksWithLabel(ctx, models.TemplateLabelKey, models.TemplateVisibilityListed)
	if err != nil {
		return nil, fmt.Errorf("list listed templates: %w", err)
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = sharedTemplateListDefault
	}

	limit = min(limit, sharedTemplateListMax)
	query := strings.ToLower(strings.TrimSpace(opts.Query))
	orgSlugs := map[string]string{}
	out := []TemplateDocumentMeta{}

	for _, template := range templates {
		if len(out) >= limit {
			break
		}

		if template.Internal || (opts.Type != "" && template.Type != opts.Type) ||
			!matchesTemplateQuery(template, query) {
			continue
		}

		orgSlug, known := orgSlugs[template.OrganizationUID]
		if !known {
			org, orgErr := s.db.GetOrganization(ctx, template.OrganizationUID)
			if orgErr != nil || org == nil {
				continue
			}

			orgSlug = org.Slug
			orgSlugs[template.OrganizationUID] = orgSlug
		}

		hash, hashErr := templateHashOf(template)
		if hashErr != nil {
			return nil, hashErr
		}

		out = append(out, TemplateDocumentMeta{
			Ref:         orgSlug + "/" + derefOr(template.Slug, template.UID),
			Hash:        hash,
			Name:        derefOr(template.Name, ""),
			Description: derefOr(template.Description, ""),
			Type:        template.Type,
			UpdatedAt:   template.UpdatedAt.UTC().Format(time.RFC3339),
		})
	}

	return out, nil
}

func matchesTemplateQuery(template *models.Check, query string) bool {
	if query == "" {
		return true
	}

	for _, field := range []*string{template.Name, template.Slug, template.Description} {
		if field != nil && strings.Contains(strings.ToLower(*field), query) {
			return true
		}
	}

	return false
}

// buildTemplateDocument renders a template of this instance as a template
// document: the check's type, config with empty secrets, period and
// alerting fields, nothing naming the organization beyond its slug.
func (s *Service) buildTemplateDocument(
	ctx context.Context, org *models.Organization, template *models.Check,
) (*ResolvedTemplate, error) {
	decrypted, err := s.loadDecryptedConfig(ctx, template)
	if err != nil {
		return nil, err
	}

	config := templateConfig(template.Type, decrypted)
	secretFields := secretFieldsOf(template.Type)

	// A key the exporter hides that is not a declared secret (a redacted
	// field) leaves the document: a secret stays, emptied, so the reader
	// knows what to provide.
	for key := range checkversion.HiddenConfigKeys(template.Type, template.ConfigPrivateKeys) {
		if !slices.Contains(secretFields, key) {
			delete(config, key)
		}
	}

	entry := projectChecksToExport([]*models.Check{template}, nil, nil, nil)[0]
	sanitizeTemplateEntry(&entry)
	entry.Config = config

	hash, err := templateHashOf(template)
	if err != nil {
		return nil, err
	}

	meta := TemplateDocumentMeta{
		Ref:             org.Slug + "/" + derefOr(template.Slug, template.UID),
		Hash:            hash,
		Name:            entry.Name,
		Description:     entry.Description,
		ExpectedSecrets: documentExpectedSecrets(entry.Type, config),
		UpdatedAt:       template.UpdatedAt.UTC().Format(time.RFC3339),
	}

	document, err := renderTemplateDocument(org.Slug, &entry, &meta)
	if err != nil {
		return nil, err
	}

	meta.UpdatedAt = ""

	return &ResolvedTemplate{Document: document, Template: meta}, nil
}

// sanitizeTemplateEntry leaves out of a template's check everything that
// belongs to its organization: labels, group, regions and placement,
// dependencies, the previous slug. The copy runs.
func sanitizeTemplateEntry(entry *ExportCheck) {
	entry.PreviousSlug = ""
	entry.Labels = nil
	entry.Group = ""
	entry.Regions = nil
	entry.Placement = ""
	entry.RegionCount = nil
	entry.RegionPool = nil
	entry.DependsOn = nil
	entry.SealedSecrets = nil
	entry.Internal = false
	entry.Enabled = true
}

func documentExpectedSecrets(checkType string, config map[string]any) []string {
	secrets := expectedTemplateSecrets(checkType, config)

	out := make([]string, 0, len(secrets))
	for _, path := range secrets {
		out = append(out, expectedSecretConfigPrefix+path)
	}

	return out
}

// renderTemplateDocument renders one check and its `template` object.
func renderTemplateDocument(orgSlug string, entry *ExportCheck, meta *TemplateDocumentMeta) ([]byte, error) {
	wire, err := buildExportDocumentV2(&ExportDocument{
		Version:      ExportVersionV2,
		Organization: orgSlug,
		Secrets:      SecretsMarkerStripped,
		Checks:       []ExportCheck{*entry},
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTemplateDocumentInvalid, err)
	}

	encoded, err := json.MarshalIndent(templateDocumentV2{exportDocumentV2: *wire, Template: meta}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("render template document: %w", err)
	}

	return encoded, nil
}

// decodeStrict decodes JSON refusing unknown fields: a field this version
// does not know is refused, never silently dropped.
func decodeStrict(data []byte, out any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("%w: %w", ErrTemplateDocumentInvalid, err)
	}

	return nil
}

// parseTemplateDocument reads a template document, JSON or YAML, v1 or v2.
// It must hold exactly one check.
func parseTemplateDocument(body []byte) (*parsedTemplateDocument, error) {
	data := bytes.TrimSpace(body)
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: the document is empty", ErrTemplateDocumentInvalid)
	}

	if data[0] != '{' {
		converted, err := yamlToJSON(data)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrTemplateDocumentInvalid, err)
		}

		data = converted
	}

	var probe struct {
		Version int `json:"version"`
	}

	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTemplateDocumentInvalid, err)
	}

	parsed := &parsedTemplateDocument{}

	var entries []ExportCheck

	switch probe.Version {
	case ExportVersionV2:
		var err error
		if entries, err = parseTemplateDocumentV2(data, parsed); err != nil {
			return nil, err
		}
	case ExportVersionV1:
		var wire templateDocumentV1
		if err := decodeStrict(data, &wire); err != nil {
			return nil, err
		}

		entries = wire.Checks
		parsed.organization, parsed.meta = wire.Organization, wire.Template
	default:
		return nil, fmt.Errorf("%w: version must be 1 or 2", ErrTemplateDocumentInvalid)
	}

	if len(entries) != 1 {
		return nil, fmt.Errorf("%w: it holds %d checks, a template holds exactly one", ErrTemplateDocumentInvalid,
			len(entries))
	}

	parsed.entry = entries[0]
	sanitizeTemplateEntry(&parsed.entry)

	if parsed.entry.Type == "" {
		return nil, fmt.Errorf("%w: its check has no type", ErrTemplateDocumentInvalid)
	}

	return parsed, nil
}

// parseTemplateDocumentV2 reads the checks of a v2 template document.
func parseTemplateDocumentV2(data []byte, parsed *parsedTemplateDocument) ([]ExportCheck, error) {
	var wire templateDocumentV2
	if err := decodeStrict(data, &wire); err != nil {
		return nil, err
	}

	defaults := wire.Defaults
	if defaults == nil {
		defaults = &exportDefaultsV2{}
	}

	entries := make([]ExportCheck, 0, len(wire.Checks))

	for i := range wire.Checks {
		resolved, err := resolveCheckV2(&wire.Checks[i], defaults)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrTemplateDocumentInvalid, err)
		}

		entries = append(entries, resolved)
	}

	parsed.organization, parsed.meta = wire.Organization, wire.Template

	return entries, nil
}

// exportCheckTemplateHash is the TemplateHash of a document's check,
// computed here and never read from the document.
func exportCheckTemplateHash(entry *ExportCheck) (string, error) {
	seconds, err := periodStringToSeconds(entry.Period)
	if err != nil {
		return "", fmt.Errorf("%w: period: %w", ErrTemplateDocumentInvalid, err)
	}

	return templateHashOf(&models.Check{
		Type:   entry.Type,
		Config: models.JSONMap(entry.Config),
		Period: timeutils.Duration(time.Duration(seconds) * time.Second),
	})
}

// resolveDocumentBytes reads a document for review: re-rendered from what was
// parsed, with its hash computed here.
func resolveDocumentBytes(body []byte, ref string) (*ResolvedTemplate, error) {
	parsed, err := parseTemplateDocument(body)
	if err != nil {
		return nil, err
	}

	hash, err := exportCheckTemplateHash(&parsed.entry)
	if err != nil {
		return nil, err
	}

	meta := TemplateDocumentMeta{
		Ref:             ref,
		Hash:            hash,
		Name:            parsed.entry.Name,
		Description:     parsed.entry.Description,
		ExpectedSecrets: documentExpectedSecrets(parsed.entry.Type, parsed.entry.Config),
	}

	if parsed.meta != nil {
		meta.Name = firstNonEmpty(parsed.meta.Name, meta.Name)
		meta.Description = firstNonEmpty(parsed.meta.Description, meta.Description)
	}

	document, err := renderTemplateDocument(parsed.organization, &parsed.entry, &meta)
	if err != nil {
		return nil, err
	}

	return &ResolvedTemplate{Document: document, Template: meta}, nil
}

// documentBody returns the bytes of a `document` field: a JSON object, or a
// JSON string holding the pasted text (JSON or YAML).
func documentBody(raw json.RawMessage) []byte {
	trimmed := bytes.TrimSpace(raw)

	var text string
	if len(trimmed) > 0 && trimmed[0] == '"' && json.Unmarshal(trimmed, &text) == nil {
		return []byte(text)
	}

	return trimmed
}

func hasDocument(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)

	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

// isDocumentTemplateRequest reports a from-template request that carries its
// template as a document: a URL, or no reference and a pasted document.
func isDocumentTemplateRequest(req *CreateFromTemplateRequest) bool {
	return isTemplateURL(req.Template) || (strings.TrimSpace(req.Template) == "" && hasDocument(req.Document))
}

func isTrue(value *bool) bool {
	return value != nil && *value
}

func isTemplateURL(ref string) bool {
	return strings.Contains(ref, "://")
}

// ResolveTemplate reads a template for review, from a reference of this
// instance, a URL (fetched by the server) or a pasted document. It creates
// nothing.
func (s *Service) ResolveTemplate(
	ctx context.Context, orgSlug string, req *ResolveTemplateRequest,
) (*ResolvedTemplate, error) {
	if org, err := s.db.GetOrganizationBySlug(ctx, orgSlug); err != nil || org == nil {
		return nil, ErrOrganizationNotFound
	}

	source := strings.TrimSpace(req.Source)

	switch {
	case hasDocument(req.Document):
		return resolveDocumentBytes(documentBody(req.Document), "")
	case isTemplateURL(source):
		body, err := s.fetchTemplate(ctx, source)
		if err != nil {
			return nil, err
		}

		return resolveDocumentBytes(body, source)
	case source != "":
		templateOrgSlug, templateSlug, err := parseTemplateRef(source)
		if err != nil {
			return nil, err
		}

		templateOrg, template, _, err := s.readableTemplate(ctx, templateOrgSlug, templateSlug)
		if err != nil {
			return nil, err
		}

		return s.buildTemplateDocument(ctx, templateOrg, template)
	default:
		return nil, ErrTemplateSourceRequired
	}
}

// validateTemplateURL accepts an absolute https URL of at most 2,000
// characters, without credentials.
func validateTemplateURL(raw string) (*url.URL, error) {
	if len(raw) > templateURLMaxLength {
		return nil, ErrTemplateURLInvalid
	}

	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil {
		return nil, ErrTemplateURLInvalid
	}

	return parsed, nil
}

// checkTemplateHost runs the egress policy on a host before any request.
func checkTemplateHost(ctx context.Context, guard *egress.Guard, host string) error {
	err := guard.CheckHost(ctx, host)
	if err == nil {
		return nil
	}

	if errors.Is(err, egress.ErrDenied) {
		return fmt.Errorf("%w: %s", ErrTemplateFetchDenied, host)
	}

	return fmt.Errorf("%w: %s does not resolve", ErrTemplateFetchUnreachable, host)
}

// fetchTemplate reads a template document from a URL: https only, the host
// checked by the egress policy before the request and on every redirect (3
// at most), 10 s, 256 KiB.
func (s *Service) fetchTemplate(ctx context.Context, raw string) ([]byte, error) {
	target, err := validateTemplateURL(raw)
	if err != nil {
		return nil, err
	}

	guard := s.currentEgressGuard()

	if hostErr := checkTemplateHost(ctx, guard, target.Hostname()); hostErr != nil {
		return nil, hostErr
	}

	client := &http.Client{
		Timeout: templateFetchTimeout,
		Transport: &http.Transport{
			DialContext:           guard.DialContext,
			TLSClientConfig:       s.templateFetchTLS,
			TLSHandshakeTimeout:   templateFetchTimeout,
			ResponseHeaderTimeout: templateFetchTimeout,
			DisableKeepAlives:     true,
		},
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) > templateFetchMaxRedirects {
				return fmt.Errorf("%w: more than %d redirects", ErrTemplateFetchUnreachable, templateFetchMaxRedirects)
			}

			if next.URL.Scheme != "https" {
				return fmt.Errorf("%w: redirected to a non-https address", ErrTemplateURLInvalid)
			}

			return checkTemplateHost(next.Context(), guard, next.URL.Hostname())
		},
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTemplateURLInvalid, err)
	}

	request.Header.Set("Accept", "application/json, application/yaml;q=0.9, */*;q=0.1")
	request.Header.Set("User-Agent", "SolidPing-TemplateImport/1")

	response, err := client.Do(request)
	if err != nil {
		return nil, classifyTemplateFetchError(err)
	}

	defer func() { _ = response.Body.Close() }()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("%w: HTTP %d", ErrTemplateFetchUnreachable, response.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, templateFetchMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTemplateFetchUnreachable, err)
	}

	if len(body) > templateFetchMaxBytes {
		return nil, ErrTemplateFetchTooLarge
	}

	return body, nil
}

// classifyTemplateFetchError keeps the refusals the fetch itself raised and
// reads anything else as "not reachable".
func classifyTemplateFetchError(err error) error {
	for _, known := range []error{ErrTemplateFetchDenied, ErrTemplateURLInvalid, ErrTemplateFetchUnreachable} {
		if errors.Is(err, known) {
			var urlErr *url.Error
			if errors.As(err, &urlErr) {
				return urlErr.Err
			}

			return err
		}
	}

	if errors.Is(err, egress.ErrDenied) {
		return fmt.Errorf("%w: %w", ErrTemplateFetchDenied, err)
	}

	slog.Debug("Template fetch failed", "error", err)

	return fmt.Errorf("%w: %w", ErrTemplateFetchUnreachable, err)
}

// templateSourceLabelValue is the `solidping-template-source` of a check
// made from a document: `<host>/<org>/<slug>` for a template served by the
// public read of an instance, the URL when it fits in a label value, its
// origin otherwise, and `document` for a pasted one.
func templateSourceLabelValue(template string) string {
	if !isTemplateURL(template) {
		return TemplateSourceDocument
	}

	parsed, err := url.Parse(template)
	if err != nil || parsed.Host == "" {
		return TemplateSourceDocument
	}

	if orgSlug, slug, ok := sharedTemplatePath(parsed.Path); ok {
		if value := parsed.Host + "/" + orgSlug + "/" + slug; len(value) <= models.LabelValueMaxLen {
			return value
		}
	}

	if len(template) <= models.LabelValueMaxLen {
		return template
	}

	return parsed.Scheme + "://" + parsed.Host
}

// sharedTemplatePath splits the path of a public template read:
// /api/v1/orgs/<org>/check-templates/<slug>.
func sharedTemplatePath(path string) (string, string, bool) {
	rest, found := strings.CutPrefix(path, sharedTemplatePathPrefix)
	if !found {
		return "", "", false
	}

	parts := strings.Split(rest, "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] != sharedTemplatePathSegment || parts[2] == "" {
		return "", "", false
	}

	return parts[0], parts[2], true
}

// createCheckFromDocument creates a check from a template document the
// caller reviewed: the document travels with the request, the server
// recomputes its hash and never fetches it a second time. Always a copy.
func (s *Service) createCheckFromDocument(
	ctx context.Context, orgSlug string, req *CreateFromTemplateRequest,
) (CheckResponse, error) {
	if isTrue(req.Linked) {
		return CheckResponse{}, ErrTemplateLinkNotAllowed
	}

	if !hasDocument(req.Document) {
		return CheckResponse{}, ErrTemplateDocumentRequired
	}

	if guardErr := guardTemplateLabels(ctx, nil, req.Labels); guardErr != nil {
		return CheckResponse{}, guardErr
	}

	parsed, err := parseTemplateDocument(documentBody(req.Document))
	if err != nil {
		return CheckResponse{}, err
	}

	hash, err := exportCheckTemplateHash(&parsed.entry)
	if err != nil {
		return CheckResponse{}, err
	}

	if req.Hash != hash {
		return CheckResponse{}, ErrTemplateHashMismatch
	}

	entry := &parsed.entry
	if req.Type != "" && req.Type != entry.Type {
		return CheckResponse{}, ErrInvalidCheckType
	}

	create := req.CreateCheckRequest
	create.Type = entry.Type

	if entry.Period != "" {
		period := entry.Period
		create.Period = &period
	}

	create.Config = deepMergeConfig(baseConfigWithoutEmptySecrets(entry.Type, entry.Config), req.Config)

	if strings.TrimSpace(create.Name) == "" {
		create.Name = entry.Name
	}

	source := templateSourceLabelValue(strings.TrimSpace(req.Template))
	create.Labels = templateRefLabels(req.Labels, false, source, hash)

	if changeSource := dbctx.ChangeSourceFromContext(ctx); changeSource != nil {
		changeSource.Reason = "created from template " + source
	}

	return s.CreateCheck(withTemplateLabelWriter(ctx), orgSlug, create)
}
