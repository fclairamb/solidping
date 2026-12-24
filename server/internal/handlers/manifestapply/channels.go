package manifestapply

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
	"github.com/fclairamb/solidping/server/internal/notifications"
	"github.com/fclairamb/solidping/server/internal/secretref"
)

// maskedValue stands in for a secret setting in a plan diff.
const maskedValue = "***"

// planChannels plans the manifest's channels. Secret references in the
// settings are resolved here (and again by the service on write) because the
// notification senders do not resolve references at dispatch time: the stored
// value is the resolved one, encrypted by the integrations service like any
// other channel secret. The plan never prints a resolved value.
//
// A `${param:}` / `${env:}` reference is only accepted under a key the channel
// type declares secret (credentials.ConnectionSecretFields): any other key is
// stored in the public `settings` column, which the integrations list and the
// export return in clear, so a resolved value there would be readable.
func (s *Service) planChannels(
	ctx context.Context, org *models.Organization, doc *checks.ExportDocument, manifest string,
	resolve secretref.ResolveFunc,
) (*kindPlan, error) {
	plan := &kindPlan{}
	if len(doc.Channels) == 0 {
		return plan, nil
	}

	rows, err := s.db.ListChannels(ctx, &models.ListIntegrationsFilter{OrganizationUID: org.UID})
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}

	streams, err := s.auditStreamsByIntegration(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	bySlug, byName := indexChannels(rows)
	seen := map[string]bool{}

	for i := range doc.Channels {
		channel := doc.Channels[i]

		if err := validateSlug(checks.KindChannel, channel.Slug, seen); err != nil {
			return nil, err
		}

		upsert, err := s.planChannel(ctx, org, &channel, matchChannel(&channel, bySlug, byName),
			streams, manifest, resolve)
		if err != nil {
			return nil, err
		}

		plan.upserts = append(plan.upserts, upsert)
	}

	plan.deletes = deleteOps(checks.KindChannel, "managed channel absent from manifest", manifest, bySlug, seen,
		func(row *models.Integration) *string { return row.ManagedBy },
		func(row *models.Integration) string { return row.UID },
		func(ctx context.Context, uid string) error {
			return s.integrations.DeleteIntegration(ctx, org.Slug, uid)
		})

	return plan, nil
}

// indexChannels indexes the stored channels by slug, and the slugless,
// unmanaged ones by name.
func indexChannels(
	rows []*models.Integration,
) (map[string]*models.Integration, map[string][]*models.Integration) {
	bySlug := map[string]*models.Integration{}
	byName := map[string][]*models.Integration{}

	for _, row := range rows {
		if row.Slug != nil {
			bySlug[*row.Slug] = row
		} else if row.ManagedBy == nil {
			byName[row.Name] = append(byName[row.Name], row)
		}
	}

	return bySlug, byName
}

// matchChannel returns the stored channel the manifest entry stands for, nil
// when the entry creates one.
func matchChannel(
	channel *checks.ExportChannel, bySlug map[string]*models.Integration, byName map[string][]*models.Integration,
) *models.Integration {
	if existing := bySlug[channel.Slug]; existing != nil {
		return existing
	}

	// A bootstrap export gives a slug to a channel that has none; the first
	// apply adopts it by its exact name (and type) when that is unambiguous,
	// instead of creating a duplicate.
	if cands := byName[channel.Name]; len(cands) == 1 && string(cands[0].Type) == channel.Type {
		return cands[0]
	}

	return nil
}

// planChannel plans the create or update of one manifest channel, against the
// stored channel it matched (nil for a create).
func (s *Service) planChannel(
	ctx context.Context, org *models.Organization, channel *checks.ExportChannel, existing *models.Integration,
	streams map[string]*models.AuditStream, manifest string, resolve secretref.ResolveFunc,
) (op, error) {
	if channel.Name == "" || channel.Type == "" {
		return op{}, invalidf("channel %q needs a name and a type", channel.Slug)
	}

	refKeys, err := channelRefKeys(channel)
	if err != nil {
		return op{}, err
	}

	settings, _, err := secretref.ResolveConfig(ctx, channel.Settings, resolve)
	if err != nil {
		return op{}, fmt.Errorf("channel %q: %w", channel.Slug, err)
	}

	entry := checks.ApplyPlanEntry{Kind: checks.KindChannel, Slug: channel.Slug}

	if existing == nil {
		entry.Action = checks.ApplyActionCreate

		if err = rejectMaskedCredentialURLs(channel, settings); err != nil {
			return op{}, err
		}

		// Nothing is stored yet, so any masked header is refused.
		if settings, err = substituteMaskedHeaders(channel, settings, nil); err != nil {
			return op{}, err
		}

		return op{entry: entry, do: s.createChannel(org, channel, settings, manifest)}, nil
	}

	if string(existing.Type) != channel.Type {
		return op{}, invalidf("channel %q: type cannot change from %s to %s (use a new slug)",
			channel.Slug, existing.Type, channel.Type)
	}

	// A masked credential URL or header in the manifest stands for the stored
	// one: substitute it so both the diff and the write see the stored value
	// and re-applying an export is a no-op (MergePatch would otherwise take the
	// masked literal as a change — or a deletion, for a non-secret key).
	urlKeys := credentials.ConnectionURLCredentialFields(existing.Type)
	if len(urlKeys)+len(credentials.ConnectionCredentialHeaderFields(existing.Type)) > 0 {
		current, currentErr := s.integrations.EffectiveSettings(ctx, existing)
		if currentErr != nil {
			return op{}, fmt.Errorf("channel %q: read stored settings: %w", channel.Slug, currentErr)
		}

		settings = substituteMaskedCredentialURLs(urlKeys, settings, current)

		if settings, err = substituteMaskedHeaders(channel, settings, current); err != nil {
			return op{}, err
		}
	}

	changes, err := s.diffChannel(ctx, existing, channel, settings, refKeys)
	if err != nil {
		return op{}, err
	}

	changes = append(changes, diffAuditStream(streams[existing.UID], channel.AuditStream)...)

	classify(&entry, existing.ManagedBy, manifest, changes)

	return op{entry: entry, do: s.updateChannel(org, existing.UID, channel, settings, manifest)}, nil
}

func (s *Service) createChannel(
	org *models.Organization, channel *checks.ExportChannel, settings map[string]any, manifest string,
) func(context.Context) error {
	req := integrations.CreateIntegrationRequest{
		Type: channel.Type, Name: channel.Name, Enabled: channel.Enabled, IsDefault: channel.IsDefault,
		Settings: settings, Slug: ptr(channel.Slug), ManagedBy: ptr(manifest),
		AuditStream: auditStreamRequest(channel.AuditStream),
	}

	return func(ctx context.Context) error {
		_, err := s.integrations.CreateIntegration(ctx, org.Slug, req)

		return err
	}
}

func (s *Service) updateChannel(
	org *models.Organization, uid string, channel *checks.ExportChannel, settings map[string]any, manifest string,
) func(context.Context) error {
	req := integrations.UpdateIntegrationRequest{
		Name: ptr(channel.Name), Enabled: channel.Enabled, IsDefault: channel.IsDefault,
		Settings: settings, ManagedBy: ptr(manifest), Slug: ptr(channel.Slug),
		AuditStream: auditStreamRequest(channel.AuditStream),
	}

	return func(ctx context.Context) error {
		_, err := s.integrations.UpdateIntegration(ctx, org.Slug, uid, req)

		return err
	}
}

// diffChannel compares the manifest entry with the stored channel. Only the
// settings keys the manifest names are compared (the server adds others, e.g. a
// webhook signing secret). A value is masked in the diff when its key is
// declared secret for the type, when the manifest fed it from a reference
// (refKeys), or when the stored row keeps it in its private settings.
func (s *Service) diffChannel(
	ctx context.Context, existing *models.Integration, channel *checks.ExportChannel, settings map[string]any,
	refKeys map[string]bool,
) ([]checks.CheckFieldChange, error) {
	var changes []checks.CheckFieldChange

	if existing.Name != channel.Name {
		changes = append(changes, checks.CheckFieldChange{Field: "name", From: existing.Name, To: channel.Name})
	}

	if channel.Enabled != nil && existing.Enabled != *channel.Enabled {
		changes = append(changes, boolChange("enabled", existing.Enabled, *channel.Enabled))
	}

	if channel.IsDefault != nil && existing.IsDefault != *channel.IsDefault {
		changes = append(changes, boolChange("isDefault", existing.IsDefault, *channel.IsDefault))
	}

	if len(settings) == 0 {
		return changes, nil
	}

	current, err := s.integrations.EffectiveSettings(ctx, existing)
	if err != nil {
		return nil, fmt.Errorf("channel %q: read stored settings: %w", channel.Slug, err)
	}

	secrets := maskedKeys(existing, current, refKeys)

	keys := make([]string, 0, len(settings))
	for key := range settings {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	for _, key := range keys {
		if jsonEqual(current[key], settings[key]) {
			continue
		}

		change := checks.CheckFieldChange{
			Field: "settings." + key, From: renderValue(current[key]), To: renderValue(settings[key]),
		}
		if secrets[key] {
			change.From, change.To = maskedValue, maskedValue
		}

		changes = append(changes, change)
	}

	return changes, nil
}

// maskedKeys returns the settings keys whose values a plan diff never prints:
// the type's declared secret keys, the credential URL keys (a webhook URL is a
// bearer credential even though it lives in the public column), the plain header
// maps (one can carry an Authorization), the keys the manifest fed from a
// reference, and any key of the effective settings that is not in the public
// column (it comes from the encrypted private one, e.g. a key no longer in the
// registry).
func maskedKeys(existing *models.Integration, current map[string]any, refKeys map[string]bool) map[string]bool {
	secrets := map[string]bool{}
	for _, key := range credentials.ConnectionSecretFields(existing.Type) {
		secrets[key] = true
	}

	for _, key := range credentials.ConnectionURLCredentialFields(existing.Type) {
		secrets[key] = true
	}

	for _, key := range credentials.ConnectionCredentialHeaderFields(existing.Type) {
		secrets[key] = true
	}

	for key := range refKeys {
		secrets[key] = true
	}

	for key := range current {
		if _, public := existing.Settings[key]; !public {
			secrets[key] = true
		}
	}

	return secrets
}

// channelRefKeys returns the top-level settings keys whose value carries a
// `${param:}` / `${env:}` reference (`${var:}` carries no secret and stays
// visible, as in the checks differ). It refuses a reference under a key the
// channel type does not declare secret or credential-URL: only those reach
// the encrypted private column or are treated as secrets on read, any other
// one would land in clear in the public settings.
func channelRefKeys(channel *checks.ExportChannel) (map[string]bool, error) {
	refKeys := map[string]bool{}

	secretref.VisitStrings(channel.Settings, func(key, value string) {
		if secretref.ContainsSecretRef(value) {
			refKeys[key] = true
		}
	})

	if len(refKeys) == 0 {
		return refKeys, nil
	}

	connType := models.ConnectionType(channel.Type)
	declared := sortedCopy(credentials.ConnectionSecretFields(connType))
	allowed := map[string]bool{}

	for _, key := range declared {
		allowed[key] = true
	}

	for _, key := range credentials.ConnectionURLCredentialFields(connType) {
		allowed[key] = true
	}

	var refused []string

	for key := range refKeys {
		if !allowed[key] {
			refused = append(refused, key)
		}
	}

	if len(refused) == 0 {
		return refKeys, nil
	}

	sort.Strings(refused)

	if len(declared) == 0 && len(credentials.ConnectionURLCredentialFields(connType)) == 0 {
		return nil, invalidf("channel %q: settings %v hold a ${param:} / ${env:} reference, "+
			"but a %s channel has no secret setting to take one", channel.Slug, refused, channel.Type)
	}

	hint := ""

	for _, key := range credentials.ConnectionCredentialHeaderFields(connType) {
		if slices.Contains(refused, key) {
			hint = fmt.Sprintf("; move a header that takes a reference from %s to %s",
				key, notifications.SettingsKeySecretHeaders)
		}
	}

	return nil, invalidf("channel %q: settings %v hold a ${param:} / ${env:} reference, "+
		"which a %s channel only accepts in its secret settings %v%s",
		channel.Slug, refused, channel.Type, declared, hint)
}

func boolChange(field string, from, to bool) checks.CheckFieldChange {
	return checks.CheckFieldChange{Field: field, From: strconv.FormatBool(from), To: strconv.FormatBool(to)}
}

// isMaskedCredentialURL reports whether the value has the exact shape of a
// notifications.MaskCredentialURL output: the mask alone (a value that did
// not parse as an absolute URL) or "scheme://host/" followed by the mask.
func isMaskedCredentialURL(value any) bool {
	str, ok := value.(string)
	if !ok {
		return false
	}

	return str == notifications.CredentialURLMask || strings.HasSuffix(str, "/"+notifications.CredentialURLMask)
}

// substituteMaskedCredentialURLs replaces every masked credential URL in the
// manifest settings with the stored value, so re-applying an export neither
// changes the channel nor erases the URL. A key the stored settings lack is
// skipped untouched: the masked literal is never written back.
func substituteMaskedCredentialURLs(urlKeys []string, settings, current map[string]any) map[string]any {
	out := make(map[string]any, len(settings))
	for key, value := range settings {
		out[key] = value
	}

	for _, key := range urlKeys {
		if !isMaskedCredentialURL(out[key]) {
			continue
		}

		if stored, ok := current[key].(string); ok && stored != "" {
			out[key] = stored
		}
	}

	return out
}

// rejectMaskedCredentialURLs refuses a manifest that would create a channel
// whose credential URL is the masked literal: the export never carries the
// real URL, so a create needs a real URL or a ${env:} / ${param:} reference.
func rejectMaskedCredentialURLs(channel *checks.ExportChannel, settings map[string]any) error {
	for _, key := range credentials.ConnectionURLCredentialFields(models.ConnectionType(channel.Type)) {
		if isMaskedCredentialURL(settings[key]) {
			return invalidf("channel %q: settings.%s is a masked webhook URL; "+
				"supply a real URL or a ${env:} / ${param:} reference", channel.Slug, key)
		}
	}

	return nil
}

// substituteMaskedHeaders replaces, in the header maps of the manifest settings,
// every value that is exactly the mask with the stored value of the header of
// the same name. It works per header, so a manifest can change one and leave the
// others masked. A masked header with nothing stored behind it (always the case
// on a create, where current is nil) is refused: the mask is never written. So
// is one under secretHeaders, which an export never carries: it comes from a
// masked line moved there by hand, and would seal the mask as the credential.
func substituteMaskedHeaders(
	channel *checks.ExportChannel, settings, current map[string]any,
) (map[string]any, error) {
	fields := credentials.ConnectionCredentialHeaderFields(models.ConnectionType(channel.Type))
	if len(fields) == 0 {
		return settings, nil
	}

	out := maps.Clone(settings)

	for _, key := range append(fields, notifications.SettingsKeySecretHeaders) {
		headers, ok := out[key].(map[string]any)
		if !ok {
			continue
		}

		var stored map[string]any
		if key != notifications.SettingsKeySecretHeaders {
			stored, _ = current[key].(map[string]any)
		}

		resolved := maps.Clone(headers)

		for _, name := range slices.Sorted(maps.Keys(headers)) {
			if headers[name] != notifications.CredentialURLMask {
				continue
			}

			value, found := storedHeader(stored, name)
			if !found {
				return nil, invalidf("channel %q: settings.%s.%s is a masked header value with no stored value "+
					"behind it; give a real value, or a ${env:} / ${param:} reference under %s",
					channel.Slug, key, name, notifications.SettingsKeySecretHeaders)
			}

			resolved[name] = value
		}

		out[key] = resolved
	}

	return out, nil
}

// storedHeader returns the stored value of a header: the exact name first, then
// the first one that matches without regard to case. A stored mask is no value.
func storedHeader(stored map[string]any, name string) (any, bool) {
	value, found := stored[name]

	if !found {
		for _, candidate := range slices.Sorted(maps.Keys(stored)) {
			if strings.EqualFold(candidate, name) {
				value, found = stored[candidate], true

				break
			}
		}
	}

	return value, found && value != notifications.CredentialURLMask
}

func jsonEqual(a, b any) bool {
	left, errL := json.Marshal(a)
	right, errR := json.Marshal(b)

	return errL == nil && errR == nil && bytes.Equal(left, right)
}

func renderValue(value any) string {
	if value == nil {
		return ""
	}

	if str, ok := value.(string); ok {
		return str
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}

	return string(raw)
}

// auditStreamsByIntegration maps the org's audit streams by integration uid.
func (s *Service) auditStreamsByIntegration(
	ctx context.Context, orgUID string,
) (map[string]*models.AuditStream, error) {
	streams, err := s.db.ListAuditStreamsByOrganization(ctx, orgUID)
	if err != nil {
		return nil, fmt.Errorf("list audit streams: %w", err)
	}

	out := make(map[string]*models.AuditStream, len(streams))

	for _, stream := range streams {
		if stream.IntegrationUID != nil {
			out[*stream.IntegrationUID] = stream
		}
	}

	return out, nil
}

// auditStreamRequest turns the manifest block into the API one.
func auditStreamRequest(stream *checks.ExportAuditStream) *integrations.AuditStreamRequest {
	if stream == nil {
		return nil
	}

	enabled := stream.Enabled

	return &integrations.AuditStreamRequest{Enabled: &enabled, Categories: stream.Categories}
}

// diffAuditStream compares the manifest's audit stream with the stored one.
// An absent block is untouched; omitted categories are not compared (they
// default on enable and are kept otherwise).
func diffAuditStream(stored *models.AuditStream, wanted *checks.ExportAuditStream) []checks.CheckFieldChange {
	if wanted == nil {
		return nil
	}

	active := stored != nil && stored.Enabled &&
		(stored.StopReason == nil || *stored.StopReason != models.AuditStreamStopDisabled)

	var changes []checks.CheckFieldChange

	if active != wanted.Enabled {
		changes = append(changes, boolChange("auditStream.enabled", active, wanted.Enabled))
	}

	if wanted.Categories == nil {
		return changes
	}

	var current []string
	if stored != nil {
		current = auditstream.NormalizeCategories(stored.Categories)
	}

	next := auditstream.NormalizeCategories(wanted.Categories)
	if !slices.Equal(current, next) {
		changes = append(changes, checks.CheckFieldChange{
			Field: "auditStream.categories", From: strings.Join(current, ","), To: strings.Join(next, ","),
		})
	}

	return changes
}
