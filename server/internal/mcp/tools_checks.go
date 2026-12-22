package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkfilter"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/regionquorum"
)

func listChecksDef() ToolDefinition {
	return ToolDefinition{
		Name: toolListChecks,
		Description: "List the organization's monitoring checks, newest first. Returns one page in " +
			"data, with pagination.total counting every match and pagination.cursor absent on the " +
			"last page. q, labels and checkGroupUid combine with AND, and no filter returns every " +
			"check. For the next page, pass pagination.cursor back as cursor with the same filters. " +
			"For one check's full health, use diagnose_check. With a known UID or slug, get_check " +
			"is more direct. Read-only: works with mcp:read tokens.",
		InputSchema: objectSchema(map[string]any{
			"q": stringProp(
				"Case-insensitive substring match on check name or slug; several words must all match, e.g. \"api prod\".",
			),
			propLabels: objectProp(
				"Label filter as a JSON object. Returns checks that have ALL of the " +
					"given labels with matching values (AND semantics), at most 20 labels. " +
					"Example: {\"env\": \"production\", \"team\": \"api\"}.",
			),
			propCheckGroupUID: stringProp(
				"Filter to checks in this group: a UID or slug from list_check_groups, e.g. \"core-services\".",
			),
			propWith: stringProp(
				"Comma-separated extra fields:\n" +
					"  lastResult       — most recent result for each check (spares a list_results call per check)\n" +
					"  lastStatusChange — when each check last changed status\n" +
					"Example: \"lastResult,lastStatusChange\".",
			),
			propLimit:  intProp(descLimit),
			propCursor: stringProp(descCursor),
		}, nil),
		OutputSchema: objectSchema(map[string]any{
			schemaKeyData: arrayOfObjectsProp(
				"Checks on this page.",
				checkResponseOutputProps(),
			),
			schemaKeyPagination: map[string]any{
				schemaKeyType:        schemaTypeObject,
				schemaKeyDescription: "Cursor pagination state for the filter.",
				schemaKeyProperties: map[string]any{
					"total":    intProp("Total checks matching the filter."),
					propCursor: stringProp("Opaque cursor for the next page; absent on the last page."),
					"limit":    intProp("Page size used for this response."),
				},
			},
		}, nil),
		Annotations: readOnlyAnnotations("List checks"),
	}
}

func (h *Handler) toolListChecks(ctx context.Context, orgSlug string, args map[string]any) ToolCallResult {
	opts := checks.ListChecksOptions{
		Query:  strings.Join(checkfilter.SearchTerms(getStringArg(args, "q")), " "),
		Cursor: getStringArg(args, propCursor),
		Limit:  getIntArg(args, "limit", 20),
	}

	if opts.Limit < 1 {
		opts.Limit = 1
	}
	if opts.Limit > 100 {
		opts.Limit = 100
	}

	if v, ok := args[propLabels]; ok && v != nil {
		labels, errMsg := parseLabelsArg(v)
		if errMsg != "" {
			return errorResult(errMsg)
		}
		opts.Labels = labels
	}

	if checkGroupUID := getStringArg(args, "checkGroupUid"); checkGroupUID != "" {
		opts.CheckGroupUID = &checkGroupUID
	}

	if withParam := getStringArg(args, "with"); withParam != "" {
		for _, part := range strings.Split(withParam, ",") {
			switch strings.TrimSpace(part) {
			case "lastResult":
				opts.IncludeLastResult = true
			case "lastStatusChange":
				opts.IncludeLastStatusChange = true
			}
		}
	}

	result, err := h.checksSvc.ListChecks(ctx, orgSlug, opts)
	if err != nil {
		return errorResult(err.Error())
	}

	return marshalResult(result)
}

// parseLabelsArg validates and converts the typed-any labels arg into the
// service-layer map[string]string. Returns explicit error messages so the
// LLM gets actionable feedback instead of silently-skipped malformed pairs.
func parseLabelsArg(raw any) (map[string]string, string) {
	labelsMap, isMap := raw.(map[string]any)
	if !isMap {
		return nil, "labels must be a JSON object, e.g. {\"env\":\"production\"}"
	}
	if err := checkfilter.CheckLabelPairs(len(labelsMap)); err != nil {
		return nil, err.Error()
	}
	out := make(map[string]string, len(labelsMap))
	for k, val := range labelsMap {
		strVal, isStr := val.(string)
		if !isStr {
			return nil, fmt.Sprintf("labels.%s must be a string", k)
		}
		out[k] = strVal
	}
	return out, ""
}

func getCheckDef() ToolDefinition {
	return ToolDefinition{
		Name: toolGetCheck,
		Description: "Get one check by identifier (its UID or its slug, e.g. \"api-prod\"); an unknown " +
			"identifier fails with not found. Returns the check object only: type, config, regions, " +
			"labels, group, period and status, with no result history. with=lastResult adds the most " +
			"recent result and with=lastStatusChange the time the status last changed; the two " +
			"combine. Use " +
			"diagnose_check for a triage briefing (recent results and incidents), list_results for " +
			"history, and list_checks to search by name or label. Read-only: works with mcp:read tokens.",
		InputSchema: objectSchema(map[string]any{
			propIdentifier: stringProp(descIdentifier),
			propWith: stringProp(
				"Comma-separated extra fields:\n" +
					"  lastResult       — most recent result\n" +
					"  lastStatusChange — when status last changed\n" +
					"Example: \"lastResult,lastStatusChange\".",
			),
		}, []string{propIdentifier}),
		OutputSchema: checkOutputSchema(),
		Annotations:  readOnlyAnnotations("Get check"),
	}
}

func (h *Handler) toolGetCheck(ctx context.Context, orgSlug string, args map[string]any) ToolCallResult {
	identifier := getStringArg(args, propIdentifier)
	if identifier == "" {
		return errorResult("identifier is required")
	}

	opts := checks.GetCheckOptions{}
	if withParam := getStringArg(args, "with"); withParam != "" {
		for _, part := range strings.Split(withParam, ",") {
			switch strings.TrimSpace(part) {
			case "lastResult":
				opts.IncludeLastResult = true
			case "lastStatusChange":
				opts.IncludeLastStatusChange = true
			}
		}
	}

	result, err := h.checksSvc.GetCheck(ctx, orgSlug, identifier, opts)
	if err != nil {
		return errorResult(err.Error())
	}

	return marshalResult(result)
}

// invertedProp is the create_check schema property for the inverted flag
// (issue #1732), shared so the long description lives in one place.
func invertedProp() map[string]any {
	return boolProp(
		"Flip the check's meaning (issue #1732): up reports as down, down/timeout report as up, " +
			"warning reports as down, error stays error. Default false.",
	)
}

func createCheckDef() ToolDefinition {
	return ToolDefinition{
		Name: toolCreateCheck,
		Description: "Create a monitoring check and return it, with its uid, slug, placement and resolved " +
			"periods. It needs the mcp scope and at least the user role: mcp:read tokens are refused. " +
			"If you don't know a type's config shape, start from list_check_types with type, then " +
			"dry-run it with validate_check. An enabled check runs on its next tick and opens an " +
			"incident once its confirmation period fails; enabled:false creates it paused. A " +
			"duplicate slug fails with a conflict and is never merged: use update_check for an " +
			"existing check. A create over the organization's MaxChecks quota is refused. Reversible " +
			"with delete_check.",
		InputSchema: objectSchema(map[string]any{
			schemaKeyName: stringProp(
				"Human-readable name, e.g. \"API production\". Auto-generated from URL if omitted.",
			),
			schemaKeySlug: stringProp(
				"URL-friendly slug (3-20 lowercase letters/digits/hyphens), e.g. \"api-prod\". " +
					"Auto-generated if omitted.",
			),
			schemaKeyType: stringProp(
				"Check type. Allowed: " + allowedCheckTypes() + ". " +
					"Inferred from config if omitted.",
			),
			"sealedSecrets": sealedSecretsProp(),
			schemaKeyConfig: objectProp(
				"Check-specific config. Shape depends on type. Example for http: " +
					"{\"url\": \"https://example.com\", \"method\": \"GET\"}. " +
					"Use list_check_types with type to discover the shape for other types.",
			),
			schemaKeyRegions: arrayOfStringsProp(
				"Region slugs to pin the check to, e.g. [\"eu-west-1\",\"us-east-1\"]. An explicit list " +
					"means placement \"pinned\": the check runs from exactly these regions and is never " +
					"moved. When omitted, the check is placed automatically (placement \"auto\"): the " +
					"scheduler picks regionCount healthy regions from the org's default_regions, then the " +
					"system default, then every other declared region, and moves the check off a region " +
					"that goes dark. (An org whose own default_regions names a private location keeps " +
					"pinned checks on those defaults.)",
			),
			schemaKeyPlacement: stringProp(
				"\"pinned\" or \"auto\". Omit to infer it: regions given means pinned, otherwise auto. " +
					"\"auto\" cannot be combined with regions. Private (@) regions are pinned-only.",
			),
			"regionCount": intProp(
				"Automatic placement only: how many regions run the check (default 2, capped by the " +
					"eligible regions and the org's checks-per-minute limit; the response carries a " +
					"PLACEMENT_REGION_COUNT_REDUCED warning when reduced). Implies placement auto.",
			),
			"regionPool": arrayOfStringsProp(
				"Automatic placement only: the cloud region slugs the scheduler may choose from, e.g. " +
					"[\"paris\",\"gravelines\"]. Omit for any cloud region. Implies placement auto.",
			),
			schemaKeyEnabled:  boolProp("Whether the check should run. Default true."),
			schemaKeyInverted: invertedProp(),
			schemaKeyPeriod: stringProp(
				"Check interval as HH:MM:SS, e.g. \"00:00:30\" for 30 seconds, " +
					"\"00:01:00\" for 1 minute (default).",
			),
			propLabels: objectProp(
				"Key-value labels for organization and filtering, " +
					"e.g. {\"env\":\"production\",\"team\":\"api\"}.",
			),
			schemaKeyDescription: stringProp("Free-text description shown in the UI."),
			propCheckGroupUID: stringProp(
				"Assign the check to a check group (UID or slug), e.g. \"core-services\".",
			),
			"confirmationPeriodSeconds": intProp(
				"Wall-clock seconds to wait after the first failure before opening an incident. " +
					"0 = open immediately on the first failure. Range 0–2592000 (30 days). Default 120.",
			),
			"recoveryPeriodSeconds": intProp(
				"Wall-clock seconds the check must stay UP before auto-resolving an incident. " +
					"Any failure inside the window resets the recovery clock. " +
					"0 = resolve immediately. Range 0–2592000 (30 days). Default 120.",
			),
			"failQuorum": stringProp(failQuorumDescription +
				" Omit for the default."),
		}, []string{schemaKeyConfig}),
		OutputSchema: checkOutputSchema(),
		Annotations:  createAnnotations("Create check"),
	}
}

func (h *Handler) toolCreateCheck(ctx context.Context, orgSlug string, args map[string]any) ToolCallResult {
	config := getMapArg(args, "config")
	if config == nil {
		return errorResult("config is required")
	}

	req := checks.CreateCheckRequest{
		Name:        getStringArg(args, schemaKeyName),
		Slug:        getStringArg(args, schemaKeySlug),
		Type:        getStringArg(args, schemaKeyType),
		Config:      config,
		Regions:     getStringSliceArg(args, schemaKeyRegions),
		Enabled:     getBoolArg(args, schemaKeyEnabled),
		Inverted:    getBoolArg(args, schemaKeyInverted),
		Description: getStringArg(args, schemaKeyDescription),
		Labels:      getStringMapArg(args, "labels"),
	}

	if p := getStringArg(args, schemaKeyPeriod); p != "" {
		req.Period = &p
	}

	if g := getStringArg(args, "checkGroupUid"); g != "" {
		req.CheckGroupUID = &g
	}

	req.Placement, req.RegionCount = placementArgs(args)
	req.RegionPool = getStringSliceArg(args, "regionPool")
	req.SealedSecrets = sealedSecretsArg(args)

	if _, ok := args["confirmationPeriodSeconds"]; ok {
		v := getIntArg(args, "confirmationPeriodSeconds", 0)
		req.ConfirmationPeriodSeconds = &v
	}
	if _, ok := args["recoveryPeriodSeconds"]; ok {
		v := getIntArg(args, "recoveryPeriodSeconds", 0)
		req.RecoveryPeriodSeconds = &v
	}

	req.FailQuorum = failQuorumArg(args)

	// Versions written through MCP say so (spec 2026-10-03-06).
	result, err := h.checksSvc.CreateCheck(checks.WithChangeOrigin(ctx, models.CheckVersionOriginMCP), orgSlug, req)
	if err != nil {
		return errorResult(err.Error())
	}

	return marshalResult(result)
}

func updateCheckDef() ToolDefinition {
	return ToolDefinition{
		Name: toolUpdateCheck,
		Description: "Update an existing check by UID or slug and return the updated check. " +
			"PATCH semantics — only the fields you pass are modified, others stay as-is, " +
			"except config, which is replaced whole rather than merged. " +
			"Use create_check to make a new check and delete_check to remove one; to " +
			"pause without deleting, set enabled:false instead. A change of regions, period, " +
			"config or enabled reschedules the check's runs, and every update is recorded as one " +
			"version in its history. A non-empty regions pins the check, and regionCount or " +
			"regionPool switch it to automatic placement. Mixing the two, or placement=pinned with " +
			"regionCount, is refused. No quota is consumed; reversible by updating again with " +
			"the previous values. " +
			"Requires the mcp scope (mcp:read tokens are refused) and at least the user role in the organization.",
		InputSchema: objectSchema(map[string]any{
			propIdentifier:  stringProp(descIdentifier),
			schemaKeyName:   stringProp("New human-readable name, e.g. \"API production\"."),
			schemaKeySlug:   stringProp("New URL-friendly slug, e.g. \"api-prod\"."),
			schemaKeyConfig: objectProp("Replace check-specific config (full object — not merged)."),
			"sealedSecrets": sealedSecretsProp(),
			schemaKeyRegions: arrayOfStringsProp(
				"Pin the check to exactly these regions, e.g. [\"eu-west-1\",\"us-east-1\"] " +
					"(placement becomes \"pinned\"). An empty array puts the check back on the default " +
					"placement: automatic across regionCount healthy regions (unless the org's own " +
					"default_regions names a private location, which pins it to those defaults). The " +
					"check keeps running either way; use enabled: false to stop it.",
			),
			schemaKeyPlacement: stringProp(
				"Switch the placement: \"auto\" lets the scheduler place the check (keeping its current " +
					"region count and every current region still healthy) and move it off a region that " +
					"goes dark; \"pinned\" freezes the current regions unless regions is also given.",
			),
			"regionCount": intProp(
				"Automatic placement only: how many regions run the check. Implies placement auto.",
			),
			"regionPool": arrayOfStringsProp(
				"Automatic placement only: candidate cloud region slugs; an empty array means any. " +
					"Implies placement auto.",
			),
			schemaKeyInverted: boolProp(
				"Flip the check's meaning (issue #1732): up reports as down, down/timeout report as up, " +
					"warning reports as down, error stays error. Omit to leave unchanged.",
			),
			schemaKeyEnabled: boolProp(
				"Toggle whether the check runs. Set to false to pause the check, true to resume it.",
			),
			"resolveOpenIncidents": boolProp(
				"With enabled:false, also close the check's open incidents (resolution type check_disabled).",
			),
			schemaKeyPeriod: stringProp(
				"New check interval as HH:MM:SS, e.g. \"00:00:30\" for 30 seconds.",
			),
			propLabels: objectProp(
				"Replace labels object (empty object clears all). " +
					"Example: {\"env\":\"staging\"}.",
			),
			schemaKeyDescription: stringProp("Updated free-text description shown in the UI."),
			propCheckGroupUID: stringProp(
				"Move to a different group (UID or slug). Pass an empty string to ungroup.",
			),
			"confirmationPeriodSeconds": intProp(
				"Wall-clock seconds to wait after the first failure before opening an incident. " +
					"0 = open immediately. Range 0–2592000 (30 days).",
			),
			"recoveryPeriodSeconds": intProp(
				"Wall-clock seconds the check must stay UP before auto-resolving. Any failure " +
					"inside the window resets the recovery clock. 0 = resolve immediately. Range 0–2592000 (30 days).",
			),
			"failQuorum": stringProp(failQuorumDescription +
				" Pass \"default\" to put the check back on the default."),
		}, []string{propIdentifier}),
		OutputSchema: checkOutputSchema(),
		Annotations:  updateAnnotations("Update check"),
	}
}

func (h *Handler) toolUpdateCheck(ctx context.Context, orgSlug string, args map[string]any) ToolCallResult {
	identifier := getStringArg(args, propIdentifier)
	if identifier == "" {
		return errorResult("identifier is required")
	}

	req := checks.UpdateCheckRequest{}

	if v := getStringArg(args, schemaKeyName); v != "" {
		req.Name = &v
	}
	if v := getStringArg(args, schemaKeySlug); v != "" {
		req.Slug = &v
	}
	if v := getStringArg(args, schemaKeyDescription); v != "" {
		req.Description = &v
	}
	if v := getMapArg(args, "config"); v != nil {
		req.Config = &v
	}
	req.SealedSecrets = sealedSecretsArg(args)
	if v := getStringSliceArg(args, schemaKeyRegions); v != nil {
		req.Regions = &v
	}
	req.Placement, req.RegionCount = placementArgs(args)
	if v := getStringSliceArg(args, "regionPool"); v != nil {
		req.RegionPool = &v
	}
	req.Enabled = getBoolArg(args, schemaKeyEnabled)
	req.Inverted = getBoolArg(args, schemaKeyInverted)
	req.ResolveOpenIncidents = getBoolArg(args, "resolveOpenIncidents")
	if v := getStringArg(args, schemaKeyPeriod); v != "" {
		req.Period = &v
	}
	if v := getStringMapArg(args, "labels"); v != nil {
		req.Labels = &v
	}
	if _, ok := args["checkGroupUid"]; ok {
		g := getStringArg(args, "checkGroupUid")
		req.CheckGroupUID = &g
	}
	if _, ok := args["confirmationPeriodSeconds"]; ok {
		v := getIntArg(args, "confirmationPeriodSeconds", 0)
		req.ConfirmationPeriodSeconds = &v
	}
	if _, ok := args["recoveryPeriodSeconds"]; ok {
		v := getIntArg(args, "recoveryPeriodSeconds", 0)
		req.RecoveryPeriodSeconds = &v
	}

	req.FailQuorum = failQuorumArg(args)

	result, err := h.checksSvc.UpdateCheck(
		checks.WithChangeOrigin(ctx, models.CheckVersionOriginMCP), orgSlug, identifier, &req)
	if err != nil {
		return checkWriteErrorResult(err)
	}

	return marshalResult(result)
}

func deleteCheckDef() ToolDefinition {
	return ToolDefinition{
		Name: toolDeleteCheck,
		Description: "Soft-delete one check, named by identifier (its UID or slug, as list_checks returns; " +
			"an unknown one fails with not found and changes nothing). The check stops running " +
			"immediately, its active incidents are resolved and its scheduling jobs removed; historical " +
			"results are kept. A check that other checks tunnel through is refused. The deletion is " +
			"permanent: there is no undelete, though it frees a slot in the MaxChecks quota. To stop a " +
			"check without losing it, use update_check with enabled:false instead. Requires " +
			"the mcp scope (mcp:read tokens are refused) and at least the user role in " +
			"the organization.",
		InputSchema: objectSchema(map[string]any{
			propIdentifier: stringProp(descIdentifier),
		}, []string{propIdentifier}),
		OutputSchema: objectSchema(map[string]any{
			schemaKeyDeleted: boolProp("Always true on success."),
			propIdentifier:   stringProp("The UID or slug that was deleted."),
		}, []string{schemaKeyDeleted, propIdentifier}),
		Annotations: deleteAnnotations("Delete check"),
	}
}

func (h *Handler) toolDeleteCheck(ctx context.Context, orgSlug string, args map[string]any) ToolCallResult {
	identifier := getStringArg(args, propIdentifier)
	if identifier == "" {
		return errorResult("identifier is required")
	}

	if err := h.checksSvc.DeleteCheck(ctx, orgSlug, identifier); err != nil {
		return checkWriteErrorResult(err)
	}

	return marshalResult(map[string]any{
		schemaKeyDeleted: true,
		propIdentifier:   identifier,
	})
}

// checkResponseOutputProps documents the check fields agents rely on. The
// DTO carries more (scheduling telemetry, flapping state, resolved
// degraded-detection values…); extra properties stay allowed by default, so
// this documents without freezing the whole DTO into the contract.
func checkResponseOutputProps() map[string]any {
	return map[string]any{
		propUID:          stringProp("Check UID."),
		schemaKeyName:    stringProp("Human-readable name."),
		schemaKeySlug:    stringProp("URL-friendly slug."),
		schemaKeyType:    stringProp("Check type, e.g. \"http\"."),
		"config":         objectProp("Check-specific configuration for the type."),
		schemaKeyEnabled: boolProp("Whether the check runs."),
		schemaKeyInverted: boolProp(
			"True when the check's meaning is flipped (issue #1732): up reports as down, down/timeout as up.",
		),
		schemaKeyPeriod:      stringProp("Check interval as HH:MM:SS."),
		propStatus:           stringProp("Synthesized status: up, down, validating, created or degraded."),
		schemaKeyRegions:     arrayOfStringsProp("Regions the check runs from."),
		schemaKeyPlacement:   stringProp("\"pinned\" or \"auto\"."),
		"labels":             objectProp("Key-value labels."),
		"checkGroupUid":      stringProp("Check group UID, when the check belongs to a group."),
		schemaKeyDescription: stringProp("Free-text description."),
		"statusChangedAt":    stringProp("RFC3339 timestamp of the last status change."),
		"lastResultAt":       stringProp("RFC3339 timestamp of the newest real result."),
		schemaKeyCreatedAt:   stringProp("RFC3339 creation timestamp."),
	}
}

// checkOutputSchema is the output shape of the single-check tools
// (get_check, create_check, update_check): the check object itself.
func checkOutputSchema() map[string]any {
	return objectSchema(checkResponseOutputProps(), []string{propUID})
}

// marshalResult wraps a typed value as a tool call result. It populates both
// content (stringified JSON for older MCP clients) and structuredContent
// (the typed object for clients that consume it directly). The dual-form
// is the spec-recommended pattern during the 2025-03-26 → 2025-06-18
// transition.
func marshalResult(value any) ToolCallResult {
	data, err := json.Marshal(value)
	if err != nil {
		return errorResult("Failed to marshal result: " + err.Error())
	}
	return ToolCallResult{
		Content:           []ContentBlock{{Type: contentTypeText, Text: string(data)}},
		StructuredContent: value,
	}
}

// failQuorumDescription documents the multi-region quorum argument of
// create_check / update_check (spec 2026-09-25-10).
const failQuorumDescription = "Multi-region quorum: how many of the check's regions must be failing, " +
	"for the confirmation period, before it is down and an incident opens. \"all\", \"majority\" or a " +
	"whole number such as \"2\" (clamped to the region count). The default is all regions for 1-2 " +
	"regions and a majority for 3+. Fewer failing regions than the quorum is a \"regional issue\": " +
	"the check shows warning and no incident opens. \"all\" keeps the per-result rule: any passing " +
	"region resets the confirmation."

// failQuorumArg reads the failQuorum argument, as a string or a number
// (clients differ); nil when absent. Validation happens in the service.
func failQuorumArg(args map[string]any) *regionquorum.Value {
	raw, ok := args["failQuorum"]
	if !ok || raw == nil {
		return nil
	}

	var value regionquorum.Value

	switch typed := raw.(type) {
	case string:
		value = regionquorum.Value(typed)
	case float64:
		value = regionquorum.Value(strconv.FormatFloat(typed, 'f', -1, 64))
	default:
		value = regionquorum.Value(fmt.Sprint(typed))
	}

	return &value
}

// placementArgs reads the placement and regionCount arguments of
// create_check / update_check (spec 2026-09-25-06); nil when absent.
func placementArgs(args map[string]any) (*string, *int) {
	var placement *string
	if v := getStringArg(args, schemaKeyPlacement); v != "" {
		placement = &v
	}

	var count *int
	if _, ok := args["regionCount"]; ok {
		v := getIntArg(args, "regionCount", 0)
		count = &v
	}

	return placement, count
}

// sealedSecretsArg decodes the optional sealedSecrets object as is (spec
// 2026-11-08-01 §9). A malformed one is left for the service to refuse.
func sealedSecretsArg(args map[string]any) *checks.SealedSecretsRequest {
	raw, ok := args["sealedSecrets"]
	if !ok || raw == nil {
		return nil
	}

	encoded, err := json.Marshal(raw)
	if err != nil {
		return &checks.SealedSecretsRequest{}
	}

	var sealed checks.SealedSecretsRequest
	if err := json.Unmarshal(encoded, &sealed); err != nil {
		return &checks.SealedSecretsRequest{}
	}

	return &sealed
}

// sealedSecretsProp describes the sealedSecrets argument of create_check and
// update_check.
func sealedSecretsProp() map[string]any {
	return objectProp(
		"Check secrets sealed for the org's agents (private regions only): " +
			"{\"keys\":[\"basicAuth\"],\"fingerprints\":[\"…\"],\"ct\":\"<base64 age file>\"}. " +
			"Fetch the recipients from GET /api/v1/orgs/{org}/sealing-recipients and seal with the " +
			"age CLI or dash0. Prefer it to plaintext secrets: an org in browser sealing mode " +
			"`required` refuses plaintext ones. Seal a `_binding` (type and target digest) next to the " +
			"secrets and send \"bound\":true, or use `solidping seal --type --config-json`: the agents " +
			"refuse the secrets once the check's URL, host or port changes (409 SEALED_TARGET_CHANGED).",
	)
}
