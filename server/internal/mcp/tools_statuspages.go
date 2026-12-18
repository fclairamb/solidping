package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspages"
)

const (
	propPageIdentifier    = "pageIdentifier"
	propSectionIdentifier = "sectionIdentifier"
	propResourceUID       = "resourceUid"
	propPosition          = "position"
	propPublicName        = "publicName"
	propExplanation       = "explanation"
	propVisibility        = "visibility"
	propIsDefault         = "isDefault"
	propShowAvailability  = "showAvailability"
	propShowResponseTime  = "showResponseTime"
	propRefreshInterval   = "refreshIntervalSeconds"
	propHistoryDays       = "historyDays"
	propLanguage          = "language"
	propCustomCSS         = "customCss"
	propCheckUID          = "checkUid"
	propAutoPublish       = "autoPublish"
	propAutoPublishDelay  = "autoPublishDelaySeconds"
	propAutoResolve       = "autoResolve"
	propTheme             = "theme"
	propHideSubscriptions = "hideSubscriptions"
	propHideRecentUpdates = "hideRecentUpdates"
	propHidePastIncidents = "hidePastIncidents"
)

// themeProp is the `theme` input shared by create_status_page and
// update_status_page (spec 2026-11-29-01).
func themeProp() map[string]any {
	return objectProp(
		"Structured theme of the public page: {radius: 0..24 (px), light: {...}, dark: {...}}, where each " +
			"mode holds #rrggbb colors for brand, primary, background, foreground, card, cardForeground, " +
			"border, statusOk, statusWarning, statusPartial, statusError. Unset tokens keep the built-in value. On update " +
			"the object replaces the whole theme; pass null to reset it. Unknown keys are rejected.",
	)
}

// applySettingsArgs builds the settings input of create_status_page and
// update_status_page from their `theme`, `hideSubscriptions`,
// `hideRecentUpdates` and `hidePastIncidents` arguments, or returns nil when
// all are absent.
func applySettingsArgs(args map[string]any) (*statuspages.SettingsInput, error) {
	input, err := applyThemeArg(args)
	if err != nil {
		return nil, err
	}

	ensureInput := func() *statuspages.SettingsInput {
		if input == nil {
			input = &statuspages.SettingsInput{}
		}

		return input
	}

	if hide := getBoolArg(args, propHideSubscriptions); hide != nil {
		in := ensureInput()
		in.SubscriptionsSet = true
		in.Subscriptions = &models.SubscriptionsSettings{Hidden: *hide}
	}

	if hide := getBoolArg(args, propHideRecentUpdates); hide != nil {
		in := ensureInput()
		in.RecentUpdatesSet = true
		in.RecentUpdates = &models.RecentUpdatesSettings{Hidden: *hide}
	}

	if hide := getBoolArg(args, propHidePastIncidents); hide != nil {
		in := ensureInput()
		in.PastIncidentsSet = true
		in.PastIncidents = &models.PastIncidentsSettings{Hidden: *hide}
	}

	return input, nil
}

// applyThemeArg decodes the presence-based `theme` argument (strictly: unknown
// keys are errors) into a SettingsInput, or returns nil when absent.
func applyThemeArg(args map[string]any) (*statuspages.SettingsInput, error) {
	raw, ok := args[propTheme]
	if !ok {
		return nil, nil //nolint:nilnil // absent theme: nothing to apply
	}

	input := &statuspages.SettingsInput{ThemeSet: true}
	if raw == nil {
		return input, nil
	}

	data, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid theme: %w", err)
	}

	var theme models.ThemeSettings

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	if dErr := dec.Decode(&theme); dErr != nil {
		return nil, fmt.Errorf("invalid theme: %w", dErr)
	}

	input.Theme = &theme

	return input, nil
}

// autoPublishProps are the incident auto-publication settings (spec
// 2026-08-19-08), shared verbatim by create_status_page and update_status_page
// so the two descriptions can never drift.
func autoPublishProps(schema map[string]any) map[string]any {
	schema[propAutoPublish] = boolProp(
		"Automatically publish incidents affecting this page's resources as public incidents. " +
			"New pages default to true; pages that existed before this feature shipped default to false.")
	schema[propAutoPublishDelay] = intProp(
		"Debounce in seconds before an incident becomes public (default 60). 0 publishes immediately. " +
			"An incident that resolves inside the delay is never published at all.")
	schema[propAutoResolve] = stringProp(
		"What an auto-created publication does when its incident resolves. Allowed: \"always\", " +
			"\"if_untouched\" (default — a publication a human has edited is left for them to close), \"never\".")

	return schema
}

// --- Pages ---

func listStatusPagesDef() ToolDefinition {
	return ToolDefinition{
		Name: toolListStatusPages,
		Description: "List every status page of the organization, newest first, in one unpaginated " +
			"response: each page's UID, slug, name, default flag, enabled flag and visibility, without its " +
			"sections. Takes no parameters. Use get_status_page with the UID or slug for one page's " +
			"sections, resources or published incidents. Read-only: works with mcp:read tokens.",
		InputSchema: objectSchema(map[string]any{}, nil),
		OutputSchema: dataOutputSchema(
			"Status pages in the organization.",
			statusPageResponseOutputProps(),
		),
		Annotations: readOnlyAnnotations("List status pages"),
	}
}

func (h *Handler) toolListStatusPages(ctx context.Context, orgSlug string, _ map[string]any) ToolCallResult {
	pages, err := h.statusPagesSvc.ListStatusPages(ctx, orgSlug)
	if err != nil {
		return errorResult(err.Error())
	}
	return marshalResult(map[string]any{schemaKeyData: pages})
}

func getStatusPageDef() ToolDefinition {
	return ToolDefinition{
		Name: toolGetStatusPage,
		Description: "Get one status page by UID or slug. An unknown identifier fails with not found. " +
			"Alone, it returns the page settings. with=sections nests every section and its resources, " +
			"to render the page whole. include returns flat lists next to the page, unpaginated, to " +
			"work on one kind of item. include=resources lists one section: pass its sectionIdentifier. " +
			"state and active filter only include=incidents, combined with AND. Use list_status_pages " +
			"to browse pages, and manage_status_page_section, _resource or _incident to change them. " +
			"Read-only: works with mcp:read tokens.",
		InputSchema: objectSchema(map[string]any{
			propIdentifier: stringProp("Status page UID or URL-friendly slug, e.g. \"public\"."),
			propWith:       stringProp("\"sections\" to include nested sections and their resources"),
			propInclude: includeProp("Extra lists to return with the page. An unknown value is an error. "+
				"Do not combine \"sections\" with with=sections.",
				includeSections, includeResources, includeIncidents),
			propSectionIdentifier: stringProp(
				"Section UID or slug whose resources include=resources returns (required with it)."),
			propState: stringProp("With include=incidents: only publications in this public state. " +
				"Allowed: \"investigating\", \"identified\", \"monitoring\", \"resolved\"."),
			propActive: boolProp("With include=incidents: when true, only publications that are not resolved."),
		}, []string{propIdentifier}),
		OutputSchema: statusPageGetOutputSchema(),
		Annotations:  readOnlyAnnotations("Get status page"),
	}
}

func (h *Handler) toolGetStatusPage(ctx context.Context, orgSlug string, args map[string]any) ToolCallResult {
	identifier := getStringArg(args, propIdentifier)
	if identifier == "" {
		return errorResult("identifier is required")
	}
	include, err := parseInclude(args, includeSections, includeResources, includeIncidents)
	if err != nil {
		return errorResult(err.Error())
	}
	opts := statuspages.GetStatusPageOptions{}
	if v := getStringArg(args, propWith); v == "sections" {
		opts.IncludeSections = true
	}
	if opts.IncludeSections && include[includeSections] {
		return errorResult("with=sections already embeds the sections: drop include=sections or with")
	}
	if include[includeResources] && getStringArg(args, propSectionIdentifier) == "" {
		return errorResult("include=resources lists one section's resources: pass sectionIdentifier " +
			"(or with=sections for every section)")
	}
	page, err := h.statusPagesSvc.GetStatusPage(ctx, orgSlug, identifier, opts)
	if err != nil {
		return errorResult(err.Error())
	}
	if len(include) == 0 {
		return marshalResult(page)
	}
	return h.statusPageWithIncludes(ctx, orgSlug, identifier, page, include, args)
}

// statusPageWithIncludes adds the lists include names to the page, each one
// produced by the list tool it replaces (one code path per list).
func (h *Handler) statusPageWithIncludes(
	ctx context.Context, orgSlug, identifier string, page any, include map[string]bool, args map[string]any,
) ToolCallResult {
	out, err := toObject(page)
	if err != nil {
		return errorResult("Failed to marshal result: " + err.Error())
	}

	listArgs := map[string]any{
		propPageIdentifier:    identifier,
		propSectionIdentifier: getStringArg(args, propSectionIdentifier),
		propState:             getStringArg(args, propState),
	}
	if active := getBoolArg(args, propActive); active != nil {
		listArgs[propActive] = *active
	}

	lists := []struct {
		include string
		fn      toolFunc
	}{
		{includeSections, h.toolListStatusPageSections},
		{includeResources, h.toolListStatusPageResources},
		{includeIncidents, h.toolListStatusPageIncidents},
	}

	for _, list := range lists {
		if !include[list.include] {
			continue
		}
		res := list.fn(ctx, orgSlug, listArgs)
		if res.IsError {
			return res
		}
		out[list.include] = resultData(res)
	}

	return marshalResult(out)
}

func createStatusPageDef() ToolDefinition {
	return ToolDefinition{
		Name: toolCreateStatusPage,
		Description: "Create a status page and return it. A duplicate slug fails with a conflict. " +
			"The first page of an organization becomes its default, and isDefault:true moves the " +
			"default to the new page. A new page is enabled, public, and seeded with one \"Services\" " +
			"section. Add sections with manage_status_page_section and pin checks with " +
			"manage_status_page_resource. Not quota-limited, and reversible with delete_status_page. " +
			"Use update_status_page instead to change an existing page. Requires the mcp scope (mcp:read tokens are " +
			"refused) and at least the user role in the organization.",
		InputSchema: objectSchema(autoPublishProps(map[string]any{
			schemaKeyName:        stringProp("Status page display name (required), e.g. \"Public status\"."),
			schemaKeySlug:        stringProp("URL-friendly slug (required, unique per org), e.g. \"public\"."),
			schemaKeyDescription: stringProp("Optional free-text description shown in the UI."),
			propVisibility: stringProp(
				"Visibility setting. Allowed: \"public\" (world-readable), \"private\" (visible only to " +
					"signed-in members of the organization). Default \"public\".",
			),
			propIsDefault:        boolProp("Whether this is the org's default status page (only one allowed)."),
			propShowAvailability: boolProp("Display availability percentage on the public page."),
			propShowResponseTime: boolProp("Display response-time charts on the public page."),
			propHistoryDays:      historyDaysProp(),
			propRefreshInterval:  intProp("Public page refresh interval in seconds: 0 (off), 15, 30, 60 or 300. Default 30."),
			propLanguage:         stringProp("Language code, e.g. \"en\" or \"fr\"."),
			propCustomCSS: withMaxLength(stringProp(
				"Custom CSS injected into the public page as a <style> element. Overrides the theme's CSS "+
					"custom properties (--brand, --background, --foreground, --card, --border, the status "+
					"colors, and the .dark variant). Max 64 KB; @import is rejected.",
			), maxLongStringLength),
			propTheme:             themeProp(),
			propHideSubscriptions: boolProp("Hide the visitor subscription widget (email, RSS/Atom) on the public page."),
			propHideRecentUpdates: boolProp("Hide the recent-updates timeline (and Show older updates) on the public page."),
			propHidePastIncidents: boolProp("Hide the past-incidents history section on the public page."),
		}), []string{schemaKeyName, schemaKeySlug}),
		OutputSchema: statusPageOutputSchema(),
		Annotations:  createAnnotations("Create status page"),
	}
}

func (h *Handler) toolCreateStatusPage(ctx context.Context, orgSlug string, args map[string]any) ToolCallResult {
	name := getStringArg(args, schemaKeyName)
	slug := getStringArg(args, schemaKeySlug)
	if name == "" || slug == "" {
		return errorResult("name and slug are required")
	}
	req := &statuspages.CreateStatusPageRequest{
		Name: name,
		Slug: slug,
	}
	if v := getStringArg(args, schemaKeyDescription); v != "" {
		req.Description = &v
	}
	if v := getStringArg(args, propVisibility); v != "" {
		req.Visibility = &v
	}
	req.IsDefault = getBoolArg(args, propIsDefault)
	req.ShowAvailability = getBoolArg(args, propShowAvailability)
	req.ShowResponseTime = getBoolArg(args, propShowResponseTime)
	if _, ok := args[propHistoryDays]; ok {
		v := getIntArg(args, propHistoryDays, 0)
		req.HistoryDays = &v
	}
	if _, ok := args[propRefreshInterval]; ok {
		v := getIntArg(args, propRefreshInterval, 0)
		req.RefreshIntervalSeconds = &v
	}
	if v := getStringArg(args, propLanguage); v != "" {
		req.Language = &v
	}
	// Presence-based, not emptiness-based: an explicit "" is a legitimate
	// "no stylesheet" on create and a clear on update.
	if _, ok := args[propCustomCSS]; ok {
		v := getStringArg(args, propCustomCSS)
		req.CustomCSS = &v
	}
	req.AutoPublish = getBoolArg(args, propAutoPublish)
	if _, ok := args[propAutoPublishDelay]; ok {
		v := getIntArg(args, propAutoPublishDelay, 0)
		req.AutoPublishDelaySeconds = &v
	}
	if v := getStringArg(args, propAutoResolve); v != "" {
		req.AutoResolve = &v
	}
	settings, tErr := applySettingsArgs(args)
	if tErr != nil {
		return errorResult(tErr.Error())
	}
	req.Settings = settings
	page, err := h.statusPagesSvc.CreateStatusPage(ctx, orgSlug, req)
	if err != nil {
		return errorResult(err.Error())
	}
	return marshalResult(page)
}

func updateStatusPageDef() ToolDefinition {
	return ToolDefinition{
		Name: toolUpdateStatusPage,
		Description: "Update an existing status page by UID or slug and return the " +
			"updated page. PATCH semantics — only fields you pass change, omitted " +
			"fields keep their current values; the page must already exist and a " +
			"slug that collides with another page is rejected. Use " +
			"create_status_page to make a new page and delete_status_page to remove " +
			"one instead. Modifies the page in place without consuming any quota, so it is " +
			"reversible by updating again with the previous values. Requires the mcp scope (mcp:read tokens " +
			"are refused) and at least the user role in the organization.",
		InputSchema: objectSchema(autoPublishProps(map[string]any{
			propIdentifier:       stringProp("Status page UID or URL-friendly slug, e.g. \"public\"."),
			schemaKeyName:        stringProp("New display name, e.g. \"Public status page\"."),
			schemaKeySlug:        stringProp("New URL-friendly slug, e.g. \"public\"."),
			schemaKeyDescription: stringProp("New free-text description shown in the UI."),
			propVisibility: stringProp("Visibility setting. Allowed: \"public\" (world-readable), " +
				"\"private\" (visible only to signed-in members of the organization)."),
			propIsDefault:        boolProp("Mark as the org's default page (only one allowed)."),
			schemaKeyEnabled:     boolProp("Enable or disable the public-facing page."),
			propShowAvailability: boolProp("Toggle availability percentage on the public page."),
			propShowResponseTime: boolProp("Toggle response-time charts on the public page."),
			propHistoryDays:      historyDaysProp(),
			propRefreshInterval:  intProp("Public page refresh interval in seconds: 0 (off), 15, 30, 60 or 300. Default 30."),
			propLanguage:         stringProp("Language code, e.g. \"en\" or \"fr\"."),
			propCustomCSS: withMaxLength(stringProp(
				"Custom CSS injected into the public page as a <style> element (see create_status_page). "+
					"Max 64 KB; @import is rejected. Pass an empty string to clear it.",
			), maxLongStringLength),
			propTheme:             themeProp(),
			propHideSubscriptions: boolProp("Hide (true) or show (false) the visitor subscription widget on the public page."),
			propHideRecentUpdates: boolProp("Hide (true) or show (false) the recent-updates timeline on the public page."),
			propHidePastIncidents: boolProp(
				"Hide (true) or show (false) the past-incidents history section on the public page.",
			),
		}), []string{propIdentifier}),
		OutputSchema: statusPageOutputSchema(),
		Annotations:  updateAnnotations("Update status page"),
	}
}

func (h *Handler) toolUpdateStatusPage(ctx context.Context, orgSlug string, args map[string]any) ToolCallResult {
	identifier := getStringArg(args, propIdentifier)
	if identifier == "" {
		return errorResult("identifier is required")
	}
	req := buildUpdateStatusPageRequest(args)
	settings, tErr := applySettingsArgs(args)
	if tErr != nil {
		return errorResult(tErr.Error())
	}
	if settings != nil {
		req.Settings = settings
		req.SettingsPresent = true
	}
	page, err := h.statusPagesSvc.UpdateStatusPage(ctx, orgSlug, identifier, req)
	if err != nil {
		return errorResult(err.Error())
	}
	return marshalResult(page)
}

func buildUpdateStatusPageRequest(args map[string]any) *statuspages.UpdateStatusPageRequest {
	req := &statuspages.UpdateStatusPageRequest{}
	if v := getStringArg(args, schemaKeyName); v != "" {
		req.Name = &v
	}
	if v := getStringArg(args, schemaKeySlug); v != "" {
		req.Slug = &v
	}
	if v := getStringArg(args, schemaKeyDescription); v != "" {
		req.Description = &v
	}
	if v := getStringArg(args, propVisibility); v != "" {
		req.Visibility = &v
	}
	req.IsDefault = getBoolArg(args, propIsDefault)
	req.Enabled = getBoolArg(args, schemaKeyEnabled)
	req.ShowAvailability = getBoolArg(args, propShowAvailability)
	req.ShowResponseTime = getBoolArg(args, propShowResponseTime)
	if _, ok := args[propHistoryDays]; ok {
		v := getIntArg(args, propHistoryDays, 0)
		req.HistoryDays = &v
	}
	if _, ok := args[propRefreshInterval]; ok {
		v := getIntArg(args, propRefreshInterval, 0)
		req.RefreshIntervalSeconds = &v
	}
	if v := getStringArg(args, propLanguage); v != "" {
		req.Language = &v
	}
	if _, ok := args[propCustomCSS]; ok {
		v := getStringArg(args, propCustomCSS)
		req.CustomCSS = &v
	}
	req.AutoPublish = getBoolArg(args, propAutoPublish)
	if _, ok := args[propAutoPublishDelay]; ok {
		v := getIntArg(args, propAutoPublishDelay, 0)
		req.AutoPublishDelaySeconds = &v
	}
	if v := getStringArg(args, propAutoResolve); v != "" {
		req.AutoResolve = &v
	}
	return req
}

func deleteStatusPageDef() ToolDefinition {
	return ToolDefinition{
		Name: toolDeleteStatusPage,
		Description: "Delete one status page, named by its UID or slug as list_status_pages " +
			"returns. An unknown identifier fails with not found and changes nothing. The page " +
			"leaves the API and the public site with its sections and resources, and its " +
			"uploaded brand assets are erased. The deletion is permanent. To take a page offline " +
			"and keep it, use update_status_page with enabled:false. To remove only part of a " +
			"page, use manage_status_page_section or manage_status_page_resource with " +
			"action=delete. Requires the mcp scope (mcp:read tokens are refused) and at least " +
			"the user role in the organization.",
		InputSchema: objectSchema(map[string]any{
			propIdentifier: stringProp("Status page UID or URL-friendly slug, e.g. \"public\"."),
		}, []string{propIdentifier}),
		OutputSchema: objectSchema(map[string]any{
			schemaKeyDeleted: boolProp("Always true on success."),
			propIdentifier:   stringProp("The identifier that was deleted."),
		}, []string{schemaKeyDeleted, propIdentifier}),
		Annotations: deleteAnnotations("Delete status page"),
	}
}

func (h *Handler) toolDeleteStatusPage(ctx context.Context, orgSlug string, args map[string]any) ToolCallResult {
	identifier := getStringArg(args, propIdentifier)
	if identifier == "" {
		return errorResult("identifier is required")
	}
	if err := h.statusPagesSvc.DeleteStatusPage(ctx, orgSlug, identifier); err != nil {
		return errorResult(err.Error())
	}
	return marshalResult(map[string]any{schemaKeyDeleted: true, propIdentifier: identifier})
}

// --- Sections ---

func listStatusPageSectionsDef() ToolDefinition {
	return ToolDefinition{
		Name: toolListStatusPageSections,
		Description: "List the sections of one status page (UID or slug), in display " +
			"order, and return {data: [...]} — section metadata only, without their " +
			"resources. Use get_status_page with with=sections for the page with " +
			"sections and resources together, and list_status_page_resources for " +
			"one section's resources. Read-only: works with mcp:read tokens.",
		InputSchema: objectSchema(map[string]any{
			propPageIdentifier: stringProp("Status page UID or URL-friendly slug, e.g. \"public\"."),
		}, []string{propPageIdentifier}),
		OutputSchema: dataOutputSchema(
			"Sections of the status page, in display order.",
			sectionResponseOutputProps(),
		),
		Annotations: readOnlyAnnotations("List status page sections"),
	}
}

func (h *Handler) toolListStatusPageSections(
	ctx context.Context, orgSlug string, args map[string]any,
) ToolCallResult {
	pageID := getStringArg(args, propPageIdentifier)
	if pageID == "" {
		return errorResult("pageIdentifier is required")
	}
	sections, err := h.statusPagesSvc.ListSections(ctx, orgSlug, pageID)
	if err != nil {
		return errorResult(err.Error())
	}
	return marshalResult(map[string]any{schemaKeyData: sections})
}

func createStatusPageSectionDef() ToolDefinition {
	return ToolDefinition{
		Name: toolCreateStatusPageSection,
		Description: "Create a section on a status page and return the created " +
			"section; the page must already exist. A duplicate slug within the page " +
			"is rejected with a conflict, and without position the section is " +
			"appended last. Every new page ships with a default \"Services\" " +
			"section. Use update_status_page_section to rename or reposition a " +
			"section and create_status_page_resource to pin a check into one. " +
			"Requires the mcp scope (mcp:read tokens are refused) and at least the " +
			"user role in the organization.",
		InputSchema: objectSchema(map[string]any{
			propPageIdentifier: stringProp("Status page UID or URL-friendly slug, e.g. \"public\"."),
			schemaKeyName:      stringProp("Section display name (required), e.g. \"API services\"."),
			schemaKeySlug:      stringProp("URL-friendly slug (required, unique within the page), e.g. \"api\"."),
			propPosition:       intProp("Display position within the page (smaller renders earlier)."),
		}, []string{propPageIdentifier, schemaKeyName, schemaKeySlug}),
		OutputSchema: sectionOutputSchema(),
		Annotations:  createAnnotations("Create status page section"),
	}
}

func (h *Handler) toolCreateStatusPageSection(
	ctx context.Context, orgSlug string, args map[string]any,
) ToolCallResult {
	pageID := getStringArg(args, propPageIdentifier)
	name := getStringArg(args, schemaKeyName)
	slug := getStringArg(args, schemaKeySlug)
	if pageID == "" || name == "" || slug == "" {
		return errorResult("pageIdentifier, name, and slug are required")
	}
	req := statuspages.CreateSectionRequest{Name: name, Slug: slug}
	if _, ok := args[propPosition]; ok {
		pos := getIntArg(args, propPosition, 0)
		req.Position = &pos
	}
	section, err := h.statusPagesSvc.CreateSection(ctx, orgSlug, pageID, req)
	if err != nil {
		return errorResult(err.Error())
	}
	return marshalResult(section)
}

func updateStatusPageSectionDef() ToolDefinition {
	return ToolDefinition{
		Name: toolUpdateStatusPageSection,
		Description: "Update a section of a status page and return the updated " +
			"section; the section must already exist. PATCH semantics — only " +
			"fields you pass change, omitted fields keep their current values, and " +
			"a slug that collides with another section on the page is rejected. " +
			"Use create_status_page_section to add a section and " +
			"delete_status_page_section to remove one instead. Requires the mcp " +
			"scope (mcp:read tokens are refused) and at least the user role in the " +
			"organization.",
		InputSchema: objectSchema(map[string]any{
			propPageIdentifier:    stringProp("Status page UID or URL-friendly slug, e.g. \"public\"."),
			propSectionIdentifier: stringProp("Status page section UID or URL-friendly slug, e.g. \"api\"."),
			schemaKeyName:         stringProp("New section display name, e.g. \"API services\"."),
			schemaKeySlug:         stringProp("New URL-friendly slug, e.g. \"api\"."),
			propPosition:          intProp("New display position within the page (smaller renders earlier)."),
		}, []string{propPageIdentifier, propSectionIdentifier}),
		OutputSchema: sectionOutputSchema(),
		Annotations:  updateAnnotations("Update status page section"),
	}
}

func (h *Handler) toolUpdateStatusPageSection(
	ctx context.Context, orgSlug string, args map[string]any,
) ToolCallResult {
	pageID := getStringArg(args, propPageIdentifier)
	sectionID := getStringArg(args, propSectionIdentifier)
	if pageID == "" || sectionID == "" {
		return errorResult("pageIdentifier and sectionIdentifier are required")
	}
	req := statuspages.UpdateSectionRequest{}
	if v := getStringArg(args, schemaKeyName); v != "" {
		req.Name = &v
	}
	if v := getStringArg(args, schemaKeySlug); v != "" {
		req.Slug = &v
	}
	if _, ok := args[propPosition]; ok {
		pos := getIntArg(args, propPosition, 0)
		req.Position = &pos
	}
	section, err := h.statusPagesSvc.UpdateSection(ctx, orgSlug, pageID, sectionID, req)
	if err != nil {
		return errorResult(err.Error())
	}
	return marshalResult(section)
}

func deleteStatusPageSectionDef() ToolDefinition {
	return ToolDefinition{
		Name: toolDeleteStatusPageSection,
		Description: "Delete a section from a status page: the section and the " +
			"resources it displays disappear from the page. There is no undelete — " +
			"use delete_status_page_resource to remove a single pinned check while " +
			"keeping the section. Returns {deleted: true, identifier}. Requires the " +
			"mcp scope (mcp:read tokens are refused) and at least the user role in " +
			"the organization.",
		InputSchema: objectSchema(map[string]any{
			propPageIdentifier:    stringProp("Status page UID or URL-friendly slug, e.g. \"public\"."),
			propSectionIdentifier: stringProp("Status page section UID or URL-friendly slug, e.g. \"api\"."),
		}, []string{propPageIdentifier, propSectionIdentifier}),
		OutputSchema: objectSchema(map[string]any{
			schemaKeyDeleted: boolProp("Always true on success."),
			propIdentifier:   stringProp("The identifier that was deleted."),
		}, []string{schemaKeyDeleted, propIdentifier}),
		Annotations: deleteAnnotations("Delete status page section"),
	}
}

func (h *Handler) toolDeleteStatusPageSection(
	ctx context.Context, orgSlug string, args map[string]any,
) ToolCallResult {
	pageID := getStringArg(args, propPageIdentifier)
	sectionID := getStringArg(args, propSectionIdentifier)
	if pageID == "" || sectionID == "" {
		return errorResult("pageIdentifier and sectionIdentifier are required")
	}
	if err := h.statusPagesSvc.DeleteSection(ctx, orgSlug, pageID, sectionID); err != nil {
		return errorResult(err.Error())
	}
	return marshalResult(map[string]any{schemaKeyDeleted: true, propIdentifier: sectionID})
}

// --- Resources ---

func listStatusPageResourcesDef() ToolDefinition {
	return ToolDefinition{
		Name: toolListStatusPageResources,
		Description: "List the resources (pinned checks and check groups) of one " +
			"status page section, in display order, and return {data: [...]}. Use " +
			"list_status_page_sections to find the section first, or get_status_page " +
			"with with=sections for the whole page at once. Read-only: works with " +
			"mcp:read tokens.",
		InputSchema: objectSchema(map[string]any{
			propPageIdentifier:    stringProp("Status page UID or URL-friendly slug, e.g. \"public\"."),
			propSectionIdentifier: stringProp("Status page section UID or URL-friendly slug, e.g. \"api\"."),
		}, []string{propPageIdentifier, propSectionIdentifier}),
		OutputSchema: dataOutputSchema(
			"Resources pinned to the section, in display order.",
			resourceResponseOutputProps(),
		),
		Annotations: readOnlyAnnotations("List status page resources"),
	}
}

func (h *Handler) toolListStatusPageResources(
	ctx context.Context, orgSlug string, args map[string]any,
) ToolCallResult {
	pageID := getStringArg(args, propPageIdentifier)
	sectionID := getStringArg(args, propSectionIdentifier)
	if pageID == "" || sectionID == "" {
		return errorResult("pageIdentifier and sectionIdentifier are required")
	}
	resources, err := h.statusPagesSvc.ListResources(ctx, orgSlug, pageID, sectionID)
	if err != nil {
		return errorResult(err.Error())
	}
	return marshalResult(map[string]any{schemaKeyData: resources})
}

func createStatusPageResourceDef() ToolDefinition {
	return ToolDefinition{
		Name: toolCreateStatusPageResource,
		Description: "Pin a check, a whole check group, or an aggregate of checks to a " +
			"status-page section as a publicly displayed resource, and return the " +
			"created resource. The page and section must already exist, exactly one " +
			"of checkUid/checkGroupUid/selector must be given and resolve to this " +
			"organization (an aggregate also needs publicName), and pinning the same " +
			"target twice in one section is rejected (an existing selector-managed " +
			"row for it is replaced instead). Without position the resource " +
			"is appended last. Use update_status_page_resource to change its display " +
			"fields and delete_status_page_resource to unpin it. Requires the mcp " +
			"scope (mcp:read tokens are refused) and at least the user role in the " +
			"organization.",
		InputSchema: objectSchema(map[string]any{
			propPageIdentifier:    stringProp("Status page UID or URL-friendly slug, e.g. \"public\"."),
			propSectionIdentifier: stringProp("Status page section UID or URL-friendly slug, e.g. \"api\"."),
			propCheckUID: stringProp(
				"Check UID or slug to pin (for example api-health). " +
					"Mutually exclusive with checkGroupUid and selector; exactly one is required."),
			propCheckGroupUID: stringProp(
				"Check group UID or slug to pin as one aggregated component. " +
					"Mutually exclusive with checkUid and selector; exactly one is required."),
			propResourceSelector: resourceSelectorProp(),
			propPublicName:       stringProp("Display name for the public page (defaults to the check or group name)"),
			propExplanation:      stringProp("Short explanation rendered under the resource"),
			propPosition:         intProp("Display position within the section"),
		}, []string{propPageIdentifier, propSectionIdentifier}),
		OutputSchema: resourceOutputSchema(),
		Annotations:  createAnnotations("Create status page resource"),
	}
}

func (h *Handler) toolCreateStatusPageResource(
	ctx context.Context, orgSlug string, args map[string]any,
) ToolCallResult {
	pageID := getStringArg(args, propPageIdentifier)
	sectionID := getStringArg(args, propSectionIdentifier)
	checkUID := getStringArg(args, propCheckUID)
	checkGroupUID := getStringArg(args, propCheckGroupUID)

	if pageID == "" || sectionID == "" {
		return errorResult("pageIdentifier and sectionIdentifier are required")
	}

	selector, err := resourceSelectorArg(args)
	if err != nil {
		return errorResult(err.Error())
	}

	targets := 0

	for _, set := range []bool{checkUID != "", checkGroupUID != "", selector != nil} {
		if set {
			targets++
		}
	}

	if targets != 1 {
		return errorResult("exactly one of checkUid, checkGroupUid or selector is required")
	}

	req := statuspages.CreateResourceRequest{CheckUID: checkUID, CheckGroupUID: checkGroupUID, Selector: selector}
	if v := getStringArg(args, propPublicName); v != "" {
		req.PublicName = &v
	}
	if v := getStringArg(args, propExplanation); v != "" {
		req.Explanation = &v
	}
	if _, ok := args[propPosition]; ok {
		pos := getIntArg(args, propPosition, 0)
		req.Position = &pos
	}
	resource, err := h.statusPagesSvc.CreateResource(ctx, orgSlug, pageID, sectionID, req)
	if err != nil {
		return errorResult(err.Error())
	}
	return marshalResult(resource)
}

func updateStatusPageResourceDef() ToolDefinition {
	return ToolDefinition{
		Name: toolUpdateStatusPageResource,
		Description: "Update a pinned resource's display name, explanation, " +
			"position or aggregate selector and return the updated resource; the page, section and " +
			"resource must already exist. PATCH semantics — only fields you pass " +
			"change, omitted fields keep their current values, and a resource " +
			"managed by a section selector refuses position changes. Use " +
			"create_status_page_resource to pin a new check, list_status_page_resources " +
			"to find resource UIDs, and delete_status_page_resource to unpin. " +
			"Requires the mcp scope (mcp:read tokens are refused) and at least the " +
			"user role in the organization.",
		InputSchema: objectSchema(map[string]any{
			propPageIdentifier:    stringProp("Status page UID or URL-friendly slug, e.g. \"public\"."),
			propSectionIdentifier: stringProp("Status page section UID or URL-friendly slug, e.g. \"api\"."),
			propResourceUID:       stringProp("Status page resource UID (get_status_page include=resources lists them)."),
			propPublicName:        stringProp("New display name shown on the public page."),
			propExplanation:       stringProp("New short explanation rendered under the resource."),
			propPosition:          intProp("New display position within the section (smaller renders earlier)."),
			propResourceSelector:  resourceSelectorProp(),
		}, []string{propPageIdentifier, propSectionIdentifier, propResourceUID}),
		OutputSchema: resourceOutputSchema(),
		Annotations:  updateAnnotations("Update status page resource"),
	}
}

func (h *Handler) toolUpdateStatusPageResource(
	ctx context.Context, orgSlug string, args map[string]any,
) ToolCallResult {
	pageID := getStringArg(args, propPageIdentifier)
	sectionID := getStringArg(args, propSectionIdentifier)
	resourceUID := getStringArg(args, propResourceUID)
	if pageID == "" || sectionID == "" || resourceUID == "" {
		return errorResult("pageIdentifier, sectionIdentifier, and resourceUid are required")
	}
	selector, err := resourceSelectorArg(args)
	if err != nil {
		return errorResult(err.Error())
	}

	req := statuspages.UpdateResourceRequest{Selector: selector}
	if v := getStringArg(args, propPublicName); v != "" {
		req.PublicName = &v
	}
	if v := getStringArg(args, propExplanation); v != "" {
		req.Explanation = &v
	}
	if _, ok := args[propPosition]; ok {
		pos := getIntArg(args, propPosition, 0)
		req.Position = &pos
	}
	resource, err := h.statusPagesSvc.UpdateResource(ctx, orgSlug, pageID, sectionID, resourceUID, req)
	if err != nil {
		return errorResult(err.Error())
	}
	return marshalResult(resource)
}

func deleteStatusPageResourceDef() ToolDefinition {
	return ToolDefinition{
		Name: toolDeleteStatusPageResource,
		Description: "Remove a pinned resource from its section, returning " +
			"{deleted: true, identifier}; the underlying check or group itself is " +
			"untouched. The delete is permanent, a resource managed by a section " +
			"selector refuses it, and a matching selector re-adopts the freed check " +
			"right away. Use delete_status_page_section to remove a whole section " +
			"with all its resources instead. Requires the mcp scope (mcp:read " +
			"tokens are refused) and at least the user role in the organization.",
		InputSchema: objectSchema(map[string]any{
			propPageIdentifier:    stringProp("Status page UID or URL-friendly slug, e.g. \"public\"."),
			propSectionIdentifier: stringProp("Status page section UID or URL-friendly slug, e.g. \"api\"."),
			propResourceUID:       stringProp("Status page resource UID (get_status_page include=resources lists them)."),
		}, []string{propPageIdentifier, propSectionIdentifier, propResourceUID}),
		OutputSchema: objectSchema(map[string]any{
			schemaKeyDeleted: boolProp("Always true on success."),
			propIdentifier:   stringProp("The identifier that was deleted."),
		}, []string{schemaKeyDeleted, propIdentifier}),
		Annotations: deleteAnnotations("Delete status page resource"),
	}
}

func (h *Handler) toolDeleteStatusPageResource(
	ctx context.Context, orgSlug string, args map[string]any,
) ToolCallResult {
	pageID := getStringArg(args, propPageIdentifier)
	sectionID := getStringArg(args, propSectionIdentifier)
	resourceUID := getStringArg(args, propResourceUID)
	if pageID == "" || sectionID == "" || resourceUID == "" {
		return errorResult("pageIdentifier, sectionIdentifier, and resourceUid are required")
	}
	if err := h.statusPagesSvc.DeleteResource(ctx, orgSlug, pageID, sectionID, resourceUID); err != nil {
		return errorResult(err.Error())
	}
	return marshalResult(map[string]any{schemaKeyDeleted: true, propIdentifier: resourceUID})
}

// Output schemas (MCP 2025-06-18). Each one documents the fields agents rely
// on; the DTOs carry more (custom-domain state, availability thresholds,
// selector diagnostics…), and extra properties stay allowed by default, so
// this documents without freezing the whole DTO into the contract.

// statusPageResponseOutputProps is the shared page shape of the four
// single-page tools and the list's items.
func statusPageResponseOutputProps() map[string]any {
	return map[string]any{
		propUID:       stringProp("Status page UID."),
		schemaKeyName: stringProp("Display name."),
		schemaKeySlug: stringProp("URL-friendly slug."),
		"visibility": stringProp("\"public\" (world-readable), \"private\" (visible only to signed-in " +
			"members of the organization) or \"password\" (shared with a secret)."),
		propIsDefault:      boolProp("Whether this is the organization's default page."),
		schemaKeyEnabled:   boolProp("Whether the public page is served."),
		"historyPeriod":    stringProp("History window: \"24h\", \"7d\", \"30d\" or \"90d\"."),
		schemaKeyCreatedAt: stringProp("RFC3339 creation timestamp."),
		"settings": objectProp("Per-page settings: availability thresholds and whether planned maintenance " +
			"is excluded from availability (settings.availability.excludeMaintenance, default true), the structured theme " +
			"(settings.theme, see create_status_page's theme input), subscriptions.hidden, recentUpdates.hidden and " +
			"pastIncidents.hidden."),
	}
}

// statusPageOutputSchema is the output shape of create_status_page,
// update_status_page and the list items' element (via
// statusPageResponseOutputProps).
func statusPageOutputSchema() map[string]any {
	return objectSchema(statusPageResponseOutputProps(), []string{propUID})
}

// statusPageWithSectionsOutputSchema is get_status_page's output: the page
// plus its sections (and each section's resources) when with=sections was
// passed, absent otherwise.
func statusPageWithSectionsOutputSchema() map[string]any {
	sectionProps := sectionResponseOutputProps()
	sectionProps["resources"] = arrayOfObjectsProp(
		"Pinned checks and groups of the section.",
		resourceResponseOutputProps(),
	)

	props := statusPageResponseOutputProps()
	props["sections"] = arrayOfObjectsProp(
		"Sections; absent unless with=sections (nested resources included) or "+
			"include=sections (section metadata only) was passed.",
		sectionProps,
	)

	return objectSchema(props, []string{propUID})
}

// sectionResponseOutputProps is the section shape shared by the section list
// and the section write tools (and by the nested sections of get_status_page).
func sectionResponseOutputProps() map[string]any {
	return map[string]any{
		propUID:       stringProp("Section UID."),
		schemaKeyName: stringProp("Section display name."),
		schemaKeySlug: stringProp("URL-friendly slug, unique within the page."),
		"position":    intProp("Display position (smaller renders earlier)."),
		"selector": objectProp(
			"Dynamic membership rule; absent on hand-curated sections.",
		),
	}
}

// statusPageGetOutputSchema is get_status_page's output: the page, optionally
// with nested sections (with=sections) and the lists include adds.
func statusPageGetOutputSchema() map[string]any {
	schema := statusPageWithSectionsOutputSchema()
	props := schemaProps(schema)
	props[includeResources] = arrayOfObjectsProp(
		"Resources of the section named by sectionIdentifier; present with include=resources.",
		resourceResponseOutputProps(),
	)
	props[includeIncidents] = arrayOfObjectsProp(
		"Incident publications on the page; present with include=incidents.",
		incidentPublicationOutputProps(),
	)
	schema[schemaKeyProperties] = props

	return schema
}

func sectionOutputSchema() map[string]any {
	return objectSchema(sectionResponseOutputProps(), []string{propUID})
}

// resourceResponseOutputProps is the resource shape shared by the resource
// list and the resource write tools. Exactly one of checkUid/checkGroupUid/
// selector is set (specs 2026-08-01-03, 2026-12-06-02).
func resourceResponseOutputProps() map[string]any {
	return map[string]any{
		propUID:         stringProp("Resource UID."),
		propCheckUID:    stringProp("Pinned check UID, when the resource targets a check."),
		"checkGroupUid": stringProp("Pinned check group UID, when the resource targets a group."),
		propResourceSelector: objectProp(
			"Membership rule of an aggregate component ({labels} or {checkUids}); absent otherwise."),
		"memberCount": intProp("Number of checks an aggregate currently rolls up."),
		"publicName":  stringProp("Display name shown on the public page."),
		"explanation": stringProp("Short explanation rendered under the resource."),
		"position":    intProp("Display position within the section (smaller renders earlier)."),
	}
}

func resourceOutputSchema() map[string]any {
	return objectSchema(resourceResponseOutputProps(), []string{propUID})
}

// historyDaysProp is the historyDays input schema, bounded like the REST API:
// the service refuses a value outside 1..90 (spec 2026-11-16-01).
func historyDaysProp() map[string]any {
	prop := intProp("Days of history to show on the page, 1 to 90 (default 90).")
	prop["minimum"] = statuspages.MinHistoryDays
	prop["maximum"] = statuspages.MaxHistoryDays

	return prop
}

// propResourceSelector is the aggregate membership rule of a resource (spec
// 2026-12-06-02).
const propResourceSelector = "selector"

// resourceSelectorProp documents the aggregate selector input.
func resourceSelectorProp() map[string]any {
	return objectProp("Build ONE aggregated component from several checks: " +
		"{\"labels\": {\"tier\": \"core\"}} (every non-internal check carrying all these labels) or " +
		"{\"checkUids\": [\"api\", \"db\"]} (checks picked by UID or slug, up to 200). " +
		"Mutually exclusive with checkUid and checkGroupUid; an aggregate needs publicName. " +
		"A check can feed several aggregates while staying in one group.")
}

// resourceSelectorArg returns the selector argument as raw JSON, nil when
// absent. Agents may send it as an object or as a JSON string.
func resourceSelectorArg(args map[string]any) (*json.RawMessage, error) {
	value, ok := args[propResourceSelector]
	if !ok || value == nil {
		return nil, nil //nolint:nilnil // absent means "no selector"
	}

	if text, isString := value.(string); isString {
		if strings.TrimSpace(text) == "" {
			return nil, nil //nolint:nilnil // blank means "no selector"
		}

		raw := json.RawMessage(text)

		return &raw, nil
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("selector must be a JSON object: %w", err)
	}

	selector := json.RawMessage(raw)

	return &selector, nil
}
