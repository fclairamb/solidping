package checks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/configregistry"
	"github.com/fclairamb/solidping/server/internal/checkversion"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/dbctx"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/teamaccess"
)

// Check templates (spec 2026-12-17-30). A template is a check row carrying the
// reserved label `solidping-template`: it never runs (enabled is false and
// cannot become true), holds no secret, and is left out of everything that
// counts or lists running checks.

var (
	// ErrReservedTemplateLabel refuses a caller-supplied label map that adds,
	// changes or removes a reserved template label.
	ErrReservedTemplateLabel = errors.New("reserved label")
	// ErrTemplateCannotRun refuses enabling or running a template.
	ErrTemplateCannotRun = errors.New("a check template never runs: it cannot be enabled")
	// ErrTemplateSecret refuses a write that sets a secret on a template.
	ErrTemplateSecret = errors.New("a check template holds no secret")
	// ErrTemplateNotAllowed refuses saving a check as a template.
	ErrTemplateNotAllowed = errors.New("this check cannot be saved as a template")
	// ErrAlreadyTemplate refuses saving a template as a template.
	ErrAlreadyTemplate = errors.New("the check is already a template")
	// ErrTemplateNotFound is answered for a template that does not exist and
	// for one the caller cannot read alike.
	ErrTemplateNotFound = errors.New("template not found")
	// ErrTemplateRefInvalid refuses a template reference that is not
	// `<org>/<slug>`.
	ErrTemplateRefInvalid = errors.New("template must be <org>/<slug>")
	// ErrTemplateLinkNotAllowed refuses `linked: true` for a template that is
	// not on this instance.
	ErrTemplateLinkNotAllowed = errors.New("linked is only accepted for a template of an organization you belong to")
	// ErrTemplateDocumentRequired refuses a template URL without the
	// document the caller reviewed.
	ErrTemplateDocumentRequired = errors.New("a template URL needs the resolved document and its hash")
)

// Field names of the template errors.
const (
	fieldTemplate = "template"
	fieldLinked   = "linked"
)

// TemplateInfo is the read-only projection of the `solidping-template` label
// on a template.
type TemplateInfo struct {
	Visibility string `json:"visibility"`
	// ExpectedSecrets lists the secrets a check made from the template has to
	// provide: a declared secret field (`password`) or one entry of a map
	// secret (`secrets.PASSWORD`).
	ExpectedSecrets []string `json:"expectedSecrets,omitempty"`
}

// TemplateSourceInfo is the read-only projection of the labels a check made
// from a template carries.
type TemplateSourceInfo struct {
	// Kind is `linked` (kept in sync with the template) or `source` (a copy).
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
	Hash string `json:"hash,omitempty"`
	// State is, on a linked check read alone, `upToDate`, `behind` or
	// `orphan` (the template is gone) (spec 2026-12-17-31).
	State string `json:"state,omitempty"`
}

// Template source kinds.
const (
	TemplateSourceKindLinked = "linked"
	TemplateSourceKindSource = "source"
)

type templateLabelWriterKey struct{}

// withTemplateLabelWriter marks a write as coming from a template endpoint:
// the one internal path allowed to write the reserved template labels.
func withTemplateLabelWriter(ctx context.Context) context.Context {
	return context.WithValue(ctx, templateLabelWriterKey{}, true)
}

func canWriteTemplateLabels(ctx context.Context) bool {
	allowed, _ := ctx.Value(templateLabelWriterKey{}).(bool)

	return allowed
}

// guardTemplateLabels is THE reserved-label rule, shared by every path that
// takes a label map from a caller: requested may repeat the stored reserved
// labels, never add, change or remove one. stored is nil for a new check.
func guardTemplateLabels(ctx context.Context, stored, requested map[string]string) error {
	if canWriteTemplateLabels(ctx) {
		return nil
	}

	for _, key := range models.ReservedTemplateLabelKeys() {
		storedValue, hasStored := stored[key]
		requestedValue, hasRequested := requested[key]

		if hasStored != hasRequested || storedValue != requestedValue {
			return fmt.Errorf("%w: %q is written by the template endpoints only", ErrReservedTemplateLabel, key)
		}
	}

	return nil
}

// reservedTemplateLabelOf returns the reserved key named by a
// ErrReservedTemplateLabel, for the field of the validation error.
func reservedTemplateLabelOf(err error) string {
	for _, key := range models.ReservedTemplateLabelKeys() {
		if strings.Contains(err.Error(), `"`+key+`"`) {
			return key
		}
	}

	return ""
}

// isTemplateLabels reports whether a label map marks a template.
func isTemplateLabels(labels map[string]string) bool {
	_, ok := labels[models.TemplateLabelKey]

	return ok
}

// withoutReservedTemplateLabels returns labels minus the reserved keys.
func withoutReservedTemplateLabels(labels map[string]string) map[string]string {
	out := make(map[string]string, len(labels))

	for key, value := range labels {
		if !models.IsReservedTemplateLabelKey(key) {
			out[key] = value
		}
	}

	return out
}

// storedLabelMap reads a check's labels as a map.
func (s *Service) storedLabelMap(ctx context.Context, checkUID string) (map[string]string, error) {
	labels, err := s.db.GetLabelsForCheck(ctx, checkUID)
	if err != nil {
		return nil, fmt.Errorf("failed to get labels: %w", err)
	}

	return checkversion.LabelMap(labels), nil
}

// templateRules runs the template rules of a PATCH against a check's stored
// labels: the reserved labels, enabling, and secrets.
func templateRules(ctx context.Context, check *models.Check, stored map[string]string, req *UpdateCheckRequest) error {
	if req.Labels != nil {
		if err := guardTemplateLabels(ctx, stored, *req.Labels); err != nil {
			return err
		}
	}

	if !isTemplateLabels(stored) {
		return nil
	}

	if req.Enabled != nil && *req.Enabled {
		return ErrTemplateCannotRun
	}

	if req.Config != nil {
		if key := templateSecretSet(check.Type, *req.Config); key != "" {
			return fmt.Errorf("%w: %q must stay empty", ErrTemplateSecret, key)
		}
	}

	return nil
}

func secretFieldsOf(checkType string) []string {
	cfg, ok := configregistry.ParseConfig(checkerdef.CheckType(checkType))
	if !ok {
		return nil
	}

	return credentials.SecretFieldsFor(cfg)
}

// templateSecretSet returns the first declared secret of config that holds a
// value, or "" when every secret is empty.
func templateSecretSet(checkType string, config map[string]any) string {
	for _, key := range sortedStrings(secretFieldsOf(checkType)) {
		value, present := config[key]
		if !present {
			continue
		}

		if nested, isMap := value.(map[string]any); isMap {
			for _, subKey := range sortedKeys(nested) {
				if hasSecretValue(nested[subKey]) {
					return key + "." + subKey
				}
			}

			continue
		}

		if hasSecretValue(value) {
			return key
		}
	}

	return ""
}

func sortedStrings(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)

	return out
}

// templateConfig empties the declared secrets of a config: a scalar secret
// becomes "", a map secret keeps its keys with empty values, so a reader
// knows which credentials the template expects.
func templateConfig(checkType string, config map[string]any) map[string]any {
	out := maps.Clone(config)
	if out == nil {
		out = map[string]any{}
	}

	for _, key := range secretFieldsOf(checkType) {
		value, present := out[key]
		if !present {
			continue
		}

		switch typed := value.(type) {
		case map[string]any:
			emptied := make(map[string]any, len(typed))
			for subKey := range typed {
				emptied[subKey] = ""
			}

			out[key] = emptied
		default:
			out[key] = ""
		}
	}

	return out
}

// expectedTemplateSecrets lists the secrets a template expects.
func expectedTemplateSecrets(checkType string, config map[string]any) []string {
	var out []string

	for _, key := range secretFieldsOf(checkType) {
		value, present := config[key]
		if !present {
			continue
		}

		if nested, isMap := value.(map[string]any); isMap {
			for subKey := range nested {
				out = append(out, key+"."+subKey)
			}

			continue
		}

		out = append(out, key)
	}

	sort.Strings(out)

	return out
}

// validationConfigForTemplate is a template config with a placeholder in
// every empty secret, so the checker's validation tolerates the secrets a
// template never holds (the `secrets: stripped` tolerance of a document).
func validationConfigForTemplate(checkType string, config map[string]any) map[string]any {
	out := maps.Clone(config)

	for _, key := range secretFieldsOf(checkType) {
		value, present := out[key]
		if !present {
			continue
		}

		if _, isMap := value.(map[string]any); isMap {
			continue
		}

		if !hasSecretValue(value) {
			delete(out, key)
			injectSecretPlaceholders(checkType, out, []string{key})
		}
	}

	return out
}

// applyTemplateProjection fills the read-only `template` and
// `templateSource` fields of a response from its labels.
func applyTemplateProjection(response *CheckResponse, check *models.Check) {
	labels := response.Labels

	if visibility, ok := labels[models.TemplateLabelKey]; ok {
		response.Template = &TemplateInfo{
			Visibility:      visibility,
			ExpectedSecrets: expectedTemplateSecrets(check.Type, check.Config),
		}
	}

	switch {
	case labels[models.TemplateLinkedLabelKey] != "":
		response.TemplateSource = &TemplateSourceInfo{
			Kind: TemplateSourceKindLinked,
			Ref:  labels[models.TemplateLinkedLabelKey],
			Hash: labels[models.TemplateHashLabelKey],
		}
	case labels[models.TemplateSourceLabelKey] != "":
		response.TemplateSource = &TemplateSourceInfo{
			Kind: TemplateSourceKindSource,
			Ref:  labels[models.TemplateSourceLabelKey],
			Hash: labels[models.TemplateHashLabelKey],
		}
	}
}

// templateHashOf returns the TemplateHash of a stored template.
func templateHashOf(check *models.Check) (string, error) {
	hash, err := checkversion.TemplateHash(checkversion.Build(check, nil))
	if err != nil {
		return "", fmt.Errorf("hash template: %w", err)
	}

	return hash, nil
}

// SaveAsTemplateRequest is the body of POST /checks/:checkUid/template.
type SaveAsTemplateRequest struct {
	Name        *string `json:"name,omitempty"`
	Slug        *string `json:"slug,omitempty"`
	Description *string `json:"description,omitempty"`
}

// assertTemplateSource refuses the checks a template cannot be made from.
func (s *Service) assertTemplateSource(ctx context.Context, source *models.Check, labels map[string]string) error {
	switch {
	case isTemplateLabels(labels):
		return ErrAlreadyTemplate
	case source.Internal:
		return fmt.Errorf("%w: an internal check is created by the system", ErrTemplateNotAllowed)
	case source.ConfigSealed != nil && *source.ConfigSealed != "":
		return fmt.Errorf("%w: its secrets are sealed and its config is bound to them", ErrTemplateNotAllowed)
	case checkerdef.CheckType(source.Type).IsPassive() ||
		len(s.serverManagedFieldsFor(ctx, source.OrganizationUID, source.Type)) > 0:
		return fmt.Errorf("%w: its config is minted by the server", ErrTemplateNotAllowed)
	default:
		return nil
	}
}

// SaveAsTemplate creates a template from a check: a copy with no secret,
// disabled, labeled `solidping-template: private`. The source check is not
// touched.
//
//nolint:cyclop,funlen // one linear gate per rule
func (s *Service) SaveAsTemplate(
	ctx context.Context, orgSlug, identifier string, req *SaveAsTemplateRequest,
) (CheckResponse, error) {
	ctx = withCallerChangeSource(ctx)

	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return CheckResponse{}, ErrOrganizationNotFound
	}

	source, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || source == nil {
		return CheckResponse{}, ErrCheckNotFound
	}

	if !teamaccess.FromContext(ctx).CanEditIn(source.CheckGroupUID) {
		return CheckResponse{}, teamaccess.ErrForbidden
	}

	sourceLabels, err := s.storedLabelMap(ctx, source.UID)
	if err != nil {
		return CheckResponse{}, err
	}

	if refuseErr := s.assertTemplateSource(ctx, source, sourceLabels); refuseErr != nil {
		return CheckResponse{}, refuseErr
	}

	if req == nil {
		req = &SaveAsTemplateRequest{}
	}

	baseSlug, userProvidedSlug := stripCopySuffix(derefOr(source.Slug, source.Type))+"-template", false

	if req.Slug != nil && *req.Slug != "" {
		if slugErr := validateSlug(*req.Slug); slugErr != nil {
			return CheckResponse{}, slugErr
		}

		baseSlug, userProvidedSlug = *req.Slug, true
	}

	finalSlug, err := s.ensureUniqueSlug(ctx, org.UID, baseSlug, userProvidedSlug)
	if err != nil {
		return CheckResponse{}, err
	}

	name := strings.TrimSpace(derefOr(req.Name, ""))
	if name == "" {
		name = derefOr(source.Name, finalSlug) + " (template)"
	}

	cloneReq := &CloneCheckRequest{Name: &name, Description: req.Description}
	template := s.cloneBuildCheck(org.UID, source, cloneReq, finalSlug)
	template.CreatedBy = createdByForCaller(ctx)
	template.Enabled = false

	decrypted, err := s.loadDecryptedConfig(ctx, source)
	if err != nil {
		return CheckResponse{}, err
	}

	template.Config = templateConfig(source.Type, decrypted)

	if demoErr := assertDemoCheckShape(
		ctx, template.Type, time.Duration(template.Period), template.Regions,
	); demoErr != nil {
		return CheckResponse{}, demoErr
	}

	if validateErr := s.firstConfigValidationError(
		ctx, org.UID, template.Type, validationConfigForTemplate(template.Type, template.Config), template.Regions,
	); validateErr != nil {
		return CheckResponse{}, validateErr
	}

	if createErr := s.insertCheckResolvingSlugRace(
		ctx, org.UID, baseSlug, userProvidedSlug, template,
	); createErr != nil {
		return CheckResponse{}, fmt.Errorf("create template: %w", createErr)
	}

	labels := withoutReservedTemplateLabels(sourceLabels)
	labels[models.TemplateLabelKey] = models.TemplateVisibilityPrivate

	if labelErr := s.attachLabels(withTemplateLabelWriter(ctx), org.UID, template.UID, labels); labelErr != nil {
		return CheckResponse{}, s.compensateFailedCreate(ctx, template, labelErr)
	}

	response := s.convertCheckToResponse(template)
	response.Labels = labels
	applyTemplateProjection(&response, template)

	return response, nil
}

// CreateFromTemplateRequest is the body of POST /checks/from-template: the
// normal create fields, the template reference and `linked`. Type and period
// come from the template; config is merged over the template's.
type CreateFromTemplateRequest struct {
	CreateCheckRequest

	Template string `json:"template"`
	Linked   *bool  `json:"linked,omitempty"`
	// Document and Hash carry a template from another instance, a URL or a
	// pasted document (spec 2026-12-17-32): the document the caller
	// reviewed, and its TemplateHash, recomputed and compared here.
	Document json.RawMessage `json:"document,omitempty"`
	Hash     string          `json:"hash,omitempty"`
}

// parseTemplateRef splits `<org>/<slug>`.
func parseTemplateRef(ref string) (string, string, error) {
	ref = strings.TrimSpace(ref)
	if strings.Contains(ref, "://") {
		return "", "", fmt.Errorf("%w: only templates of this instance are supported", ErrTemplateRefInvalid)
	}

	orgSlug, slug, found := strings.Cut(ref, "/")
	if !found || orgSlug == "" || slug == "" || strings.Contains(slug, "/") {
		return "", "", ErrTemplateRefInvalid
	}

	return orgSlug, slug, nil
}

// readableTemplate resolves a template reference the caller may read: a
// template of an organization the caller is a member of, or a template of
// this instance shared by link (spec 2026-12-17-32). Anything else is the
// same ErrTemplateNotFound. member reports the first case: a template of an
// organization the caller does not belong to is copied, never followed.
func (s *Service) readableTemplate(
	ctx context.Context, orgSlug, slug string,
) (*models.Organization, *models.Check, bool, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return nil, nil, false, ErrTemplateNotFound
	}

	if userUID, _ := callerChangeIdentity(ctx); userUID != "" {
		if member, memberErr := s.db.GetMemberByUserAndOrg(ctx, userUID, org.UID); memberErr == nil && member != nil {
			template, getErr := s.db.GetCheckByUidOrSlug(ctx, org.UID, slug)
			if getErr != nil || template == nil || !isTemplateLabelsOf(ctx, s, template.UID) {
				return nil, nil, false, ErrTemplateNotFound
			}

			return org, template, true, nil
		}
	}

	sharedOrg, template, err := s.sharedTemplate(ctx, orgSlug, slug)
	if err != nil {
		return nil, nil, false, err
	}

	return sharedOrg, template, false, nil
}

func isTemplateLabelsOf(ctx context.Context, s *Service, checkUID string) bool {
	labels, err := s.storedLabelMap(ctx, checkUID)

	return err == nil && isTemplateLabels(labels)
}

// CreateCheckFromTemplate creates a check from a template. It goes through
// CreateCheck, so the new check meets every rule a normal create does
// (validation, quota, period floor, demo).
func (s *Service) CreateCheckFromTemplate(
	ctx context.Context, orgSlug string, req *CreateFromTemplateRequest,
) (CheckResponse, error) {
	ctx = withCallerChangeSource(ctx)

	// A template from another instance, or a pasted one, travels as the
	// document the caller reviewed (spec 2026-12-17-32).
	if isDocumentTemplateRequest(req) {
		return s.createCheckFromDocument(ctx, orgSlug, req)
	}

	templateOrgSlug, templateSlug, err := parseTemplateRef(req.Template)
	if err != nil {
		return CheckResponse{}, err
	}

	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return CheckResponse{}, ErrOrganizationNotFound
	}

	// The caller's own labels never carry a reserved key.
	if guardErr := guardTemplateLabels(ctx, nil, req.Labels); guardErr != nil {
		return CheckResponse{}, guardErr
	}

	templateOrg, template, member, err := s.readableTemplate(ctx, templateOrgSlug, templateSlug)
	if err != nil {
		return CheckResponse{}, err
	}

	if !member && isTrue(req.Linked) {
		return CheckResponse{}, ErrTemplateLinkNotAllowed
	}

	if req.Type != "" && req.Type != template.Type {
		return CheckResponse{}, ErrInvalidCheckType
	}

	hash, err := templateHashOf(template)
	if err != nil {
		return CheckResponse{}, err
	}

	ref := templateOrg.Slug + "/" + derefOr(template.Slug, template.UID)

	linked := templateOrg.UID == org.UID
	if req.Linked != nil {
		linked = *req.Linked
	}

	create := req.CreateCheckRequest
	create.Type = template.Type
	period := checkversion.FormatPeriod(template.Period)
	create.Period = &period
	create.Config = deepMergeConfig(baseConfigWithoutEmptySecrets(template.Type, template.Config), req.Config)

	create.Labels = templateRefLabels(req.Labels, linked, ref, hash)

	if source := dbctx.ChangeSourceFromContext(ctx); source != nil {
		source.Reason = "created from template " + ref
	}

	response, err := s.CreateCheck(withTemplateLabelWriter(ctx), orgSlug, create)
	if err != nil {
		return CheckResponse{}, err
	}

	return response, nil
}

// templateRefLabels is the caller's labels plus the reserved labels of a
// check made from the template ref.
func templateRefLabels(labels map[string]string, linked bool, ref, hash string) map[string]string {
	out := make(map[string]string, len(labels)+2)
	maps.Copy(out, labels)

	refKey := models.TemplateSourceLabelKey
	if linked {
		refKey = models.TemplateLinkedLabelKey
	}

	out[refKey] = ref
	out[models.TemplateHashLabelKey] = hash

	return out
}

// attachResponseLabels fills a response's labels, and the template
// projections, from the stored labels of the check.
func (s *Service) attachResponseLabels(ctx context.Context, response *CheckResponse, check *models.Check) error {
	labels, err := s.storedLabelMap(ctx, check.UID)
	if err != nil {
		return err
	}

	if len(labels) > 0 {
		response.Labels = labels
		applyTemplateProjection(response, check)
	}

	return nil
}

// planTemplateLabels validates a document's labels for an update: the
// canonical label rule, then the template rules against the stored labels.
func (s *Service) planTemplateLabels(ctx context.Context, existing *models.Check, req *UpsertCheckRequest) error {
	if labelErr := models.ValidateLabels(req.Labels); labelErr != nil {
		return labelErr
	}

	storedLabels, err := s.storedLabelMap(ctx, existing.UID)
	if err != nil {
		return err
	}

	return templateRules(ctx, existing, storedLabels, &UpdateCheckRequest{
		Labels: &req.Labels, Enabled: req.Enabled, Config: &req.Config,
	})
}

// cloneTemplateRule keeps the clone of a template a template: never enabled.
func (s *Service) cloneTemplateRule(ctx context.Context, source, clone *models.Check, req *CloneCheckRequest) error {
	if !isTemplateLabelsOf(ctx, s, source.UID) {
		return nil
	}

	if req != nil && req.Enabled != nil && *req.Enabled {
		return ErrTemplateCannotRun
	}

	clone.Enabled = false

	return nil
}

// baseConfigWithoutEmptySecrets is a template's config without its empty
// scalar secrets, so a check that does not provide one fails the type's own
// validation naming the field.
func baseConfigWithoutEmptySecrets(checkType string, templateConfig map[string]any) map[string]any {
	config := maps.Clone(templateConfig)
	if config == nil {
		config = map[string]any{}
	}

	for _, key := range secretFieldsOf(checkType) {
		if value, present := config[key]; present {
			if _, isMap := value.(map[string]any); !isMap && !hasSecretValue(value) {
				delete(config, key)
			}
		}
	}

	return config
}

// deepMergeConfig merges over onto base: objects merge key by key, scalars
// and arrays are replaced.
func deepMergeConfig(base, over map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(over))
	maps.Copy(out, base)

	for key, value := range over {
		overMap, overIsMap := value.(map[string]any)
		baseMap, baseIsMap := out[key].(map[string]any)

		if overIsMap && baseIsMap {
			out[key] = deepMergeConfig(baseMap, overMap)

			continue
		}

		out[key] = value
	}

	return out
}

func derefOr(value *string, fallback string) string {
	if value == nil || *value == "" {
		return fallback
	}

	return *value
}

// The plan notes of an apply or import entry whose reserved template labels
// differ from the stored ones (spec 2026-12-17-30).
const (
	templateLabelsKeptNote    = "reserved template labels kept as stored"
	templateLabelsDroppedNote = "reserved template labels are not written by an apply or import; dropped"
)

// reconcileImportTemplateLabels makes a document entry carry the stored
// reserved template labels of the check it updates, and none on a check it
// creates: apply and import never write them, and never fail a document for
// them (spec 2026-12-17-30). It returns the plan note to report, or "".
func (s *Service) reconcileImportTemplateLabels(ctx context.Context, orgUID string, entry *ExportCheck) string {
	var stored map[string]string

	if existing, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, entry.Slug); err == nil && existing != nil {
		stored, _ = s.storedLabelMap(ctx, existing.UID)
	}

	reservedStored := map[string]string{}

	for key, value := range stored {
		if models.IsReservedTemplateLabelKey(key) {
			reservedStored[key] = value
		}
	}

	if guardTemplateLabels(ctx, reservedStored, entry.Labels) == nil {
		return ""
	}

	labels := withoutReservedTemplateLabels(entry.Labels)
	maps.Copy(labels, reservedStored)
	entry.Labels = labels

	if len(reservedStored) > 0 {
		return templateLabelsKeptNote
	}

	return templateLabelsDroppedNote
}
