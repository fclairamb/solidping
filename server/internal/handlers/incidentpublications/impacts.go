package incidentpublications

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/statusupdates"
)

// Per-component impact levels of a publication (spec 2026-12-03-03).
//
// A publication can declare, per component of its page, how badly that
// component is affected. People set levels through the publication endpoints;
// the auto-publish pipeline sets them from the incidents it tracks and never
// overwrites a person's (see automation.go).

var (
	// ErrInvalidImpact is returned when a component impact level is not one
	// of the four known ones.
	ErrInvalidImpact = errors.New("invalid component impact")
	// ErrResourceNotOnPage is returned when a component is not a resource of
	// the publication's page.
	ErrResourceNotOnPage = errors.New("component is not a resource of this status page")
)

// ComponentImpactRequest sets one component's impact level. `operational`
// removes the component from the incident.
type ComponentImpactRequest struct {
	ResourceUID string `json:"resourceUid"`
	Impact      string `json:"impact"`
}

// PublicComponentImpact is one component's current impact level, as the public
// page shows it.
type PublicComponentImpact struct {
	ResourceUID string                 `json:"resourceUid"`
	Name        string                 `json:"name"`
	Impact      models.ComponentImpact `json:"impact"`
	Since       time.Time              `json:"since"`
}

// ComponentImpactResponse is PublicComponentImpact plus who set it, for the
// operator. SetByKind is absent when the automation set the level, `user`
// (SetBy and SetByUID name them) or `api_token` (a caller without a user)
// otherwise.
type ComponentImpactResponse struct {
	PublicComponentImpact

	SetBy     *string `json:"setBy,omitempty"`
	SetByUID  *string `json:"setByUid,omitempty"`
	SetByKind *string `json:"setByKind,omitempty"`
}

// ComponentChangeResponse is one impact change a timeline update made. From
// is `operational` when the component was not affected yet; To is
// `operational` when it was removed.
type ComponentChangeResponse struct {
	ResourceUID string                 `json:"resourceUid"`
	Name        string                 `json:"name"`
	From        models.ComponentImpact `json:"from"`
	To          models.ComponentImpact `json:"to"`
}

// pageResource is one component of a page, as the publication sees it.
type pageResource struct {
	uid      string
	name     string
	checkUID *string
	groupUID *string
}

// impactWrite is an impact write threaded on a status update.
type impactWrite struct {
	changes []models.ImpactChange
	// setBy is the user; nil for the automation and for a caller without one.
	setBy *string
	// setByKind is the kind of caller (models.ImpactSetBy*); nil for the
	// automation only, so every caller's level is safe from the automation.
	setByKind *string
	// automaticOnly leaves a person's level alone (the automation).
	automaticOnly bool
	// closeAll closes every open level (on resolve).
	closeAll bool
	// publication patches the publication row in the same transaction.
	publication *models.IncidentPublicationUpdate
	// updateOnlyIfChanged writes the threaded update only when a level
	// changes.
	updateOnlyIfChanged bool
}

// callerWrite is a write by the caller of a publication endpoint. A caller
// without a user (an API token through MCP) is stamped api_token: still a
// caller, never mistaken for the automation.
func callerWrite(actorUID string, changes []models.ImpactChange) *impactWrite {
	kind := models.ImpactSetByAPIToken
	write := &impactWrite{changes: changes, setByKind: &kind}

	if actorUID != "" {
		kind = models.ImpactSetByUser
		write.setBy = &actorUID
	}

	return write
}

func (w *impactWrite) empty() bool {
	return w == nil || (len(w.changes) == 0 && !w.closeAll)
}

// pageResources indexes the resources of a page by UID, with the PUBLIC name
// the page renders: the resource's public name, else the group's or the
// check's name — the fallback resourceNamesOnPage uses, never a slug.
func (s *Service) pageResources(ctx context.Context, orgUID, pageUID string) map[string]pageResource {
	out := map[string]pageResource{}

	sections, err := s.db.ListStatusPageSections(ctx, pageUID)
	if err != nil {
		s.logger.WarnContext(ctx, "impacts: failed to list page sections", "statusPageUid", pageUID, "error", err)

		return out
	}

	for _, section := range sections {
		resources, resErr := s.db.ListStatusPageResources(ctx, section.UID)
		if resErr != nil {
			continue
		}

		for _, resource := range resources {
			out[resource.UID] = pageResource{
				uid:      resource.UID,
				name:     s.resourceDisplayName(ctx, orgUID, resource),
				checkUID: resource.CheckUID,
				groupUID: resource.CheckGroupUID,
			}
		}
	}

	return out
}

// resourceDisplayName is the public name of one page resource.
func (s *Service) resourceDisplayName(ctx context.Context, orgUID string, resource *models.StatusPageResource) string {
	if resource.PublicName != nil && *resource.PublicName != "" {
		return *resource.PublicName
	}

	if resource.CheckGroupUID != nil {
		if group, err := s.db.GetCheckGroup(ctx, orgUID, *resource.CheckGroupUID); err == nil && group != nil {
			return group.Name
		}

		return ""
	}

	if resource.CheckUID != nil {
		if check, err := s.db.GetCheck(ctx, orgUID, *resource.CheckUID); err == nil && check != nil &&
			check.Name != nil {
			return *check.Name
		}
	}

	return ""
}

// validateComponents turns a request's components into impact changes. Every
// component must be a resource of the page: a UID from another page is
// refused without saying whether it exists elsewhere.
func (s *Service) validateComponents(
	ctx context.Context, orgUID, pageUID string, reqs []ComponentImpactRequest,
) ([]models.ImpactChange, error) {
	if len(reqs) == 0 {
		return nil, nil
	}

	resources := s.pageResources(ctx, orgUID, pageUID)
	changes := make([]models.ImpactChange, 0, len(reqs))

	for idx := range reqs {
		req := &reqs[idx]
		impact := models.ComponentImpact(req.Impact)
		if !impact.IsValid() {
			return nil, ErrInvalidImpact
		}

		if _, ok := resources[req.ResourceUID]; !ok {
			return nil, ErrResourceNotOnPage
		}

		changes = append(changes, models.ImpactChange{ResourceUID: req.ResourceUID, Impact: impact})
	}

	return changes, nil
}

// writeImpacts applies an impact write, threaded on update when it is set
// (the update is then inserted in the same transaction). With nothing to
// write it only inserts the update. Evicts the page either way.
func (s *Service) writeImpacts(
	ctx context.Context, pub *models.IncidentPublication, write *impactWrite, update *models.StatusUpdate,
) ([]models.ImpactTransition, error) {
	if write.empty() {
		if update == nil {
			return nil, nil
		}

		return nil, s.createPageStatusUpdate(ctx, pub, update)
	}

	transitions, err := s.db.SetPublicationImpacts(ctx, pub.OrganizationUID, pub.UID, write.changes,
		models.ImpactWriteOptions{
			At:                        s.clock.Now(),
			SetByUID:                  write.setBy,
			SetBy:                     write.setByKind,
			AutomaticOnly:             write.automaticOnly,
			CloseAll:                  write.closeAll,
			Publication:               write.publication,
			StatusUpdate:              update,
			StatusUpdateOnlyIfChanged: write.updateOnlyIfChanged,
		})
	if err != nil {
		return nil, err
	}

	s.invalidatePageMemo(pub.StatusPageUID)

	return transitions, nil
}

// applyImpactsNow writes the automation's impacts outside any timeline update,
// logging a failure: the impact is secondary to the incident event that
// triggered it. A caller's write goes through writeImpacts and fails the call.
func (s *Service) applyImpactsNow(
	ctx context.Context, pub *models.IncidentPublication, write *impactWrite,
) []models.ImpactTransition {
	transitions, err := s.writeImpacts(ctx, pub, write, nil)
	if err != nil {
		s.logger.WarnContext(ctx, "impacts: failed to write component impacts",
			"publicationUid", pub.UID, "error", err)
	}

	return transitions
}

// impactView is a publication's impact history, resolved against its page.
type impactView struct {
	rows      []*models.IncidentPublicationImpact
	resources map[string]pageResource
}

// loadImpacts reads a publication's impact rows. A publication without rows
// costs one query and renders exactly as before.
func (s *Service) loadImpacts(ctx context.Context, pub *models.IncidentPublication) *impactView {
	rows, err := s.db.ListPublicationImpacts(ctx, pub.OrganizationUID, pub.UID)
	if err != nil {
		s.logger.WarnContext(ctx, "impacts: failed to load component impacts",
			"publicationUid", pub.UID, "error", err)

		return &impactView{}
	}

	view := &impactView{rows: rows}
	if len(rows) > 0 {
		view.resources = s.pageResources(ctx, pub.OrganizationUID, pub.StatusPageUID)
	}

	return view
}

// name is the public name of a component, empty for one no longer on the page.
func (v *impactView) name(resourceUID string) string {
	return v.resources[resourceUID].name
}

// public returns the current levels, worst first then by name.
func (v *impactView) public() []PublicComponentImpact {
	var out []PublicComponentImpact

	for _, row := range v.rows {
		if row.EndedAt != nil || row.Impact == models.ComponentImpactOperational {
			continue
		}

		if _, onPage := v.resources[row.StatusPageResourceUID]; !onPage {
			continue
		}

		out = append(out, PublicComponentImpact{
			ResourceUID: row.StatusPageResourceUID,
			Name:        v.name(row.StatusPageResourceUID),
			Impact:      row.Impact,
			Since:       row.StartedAt,
		})
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Impact.Rank() != out[j].Impact.Rank() {
			return out[i].Impact.Rank() > out[j].Impact.Rank()
		}

		return out[i].Name < out[j].Name
	})

	return out
}

// current returns the current levels with who set them, for the operator.
func (v *impactView) current(names func(uid string) string) []ComponentImpactResponse {
	public := v.public()
	if len(public) == 0 {
		return nil
	}

	openRows := make(map[string]*models.IncidentPublicationImpact, len(public))

	for _, row := range v.rows {
		if row.EndedAt == nil {
			openRows[row.StatusPageResourceUID] = row
		}
	}

	out := make([]ComponentImpactResponse, 0, len(public))

	for idx := range public {
		component := &public[idx]
		entry := ComponentImpactResponse{PublicComponentImpact: *component}

		// public() only lists open rows: the lookup always hits.
		row := openRows[component.ResourceUID]
		entry.SetByKind = row.SetBy
		if uid := row.SetByUID; uid != nil {
			entry.SetByUID = uid
			name := names(*uid)
			entry.SetBy = &name
		}

		out = append(out, entry)
	}

	return out
}

// changesFor returns the impact changes a timeline update made.
func (v *impactView) changesFor(updateUID string) []ComponentChangeResponse {
	var out []ComponentChangeResponse

	for _, row := range v.rows {
		if row.StatusUpdateUID == nil || *row.StatusUpdateUID != updateUID {
			continue
		}

		if _, onPage := v.resources[row.StatusPageResourceUID]; !onPage {
			continue
		}

		out = append(out, ComponentChangeResponse{
			ResourceUID: row.StatusPageResourceUID,
			Name:        v.name(row.StatusPageResourceUID),
			From:        row.PreviousImpact,
			To:          row.Impact,
		})
	}

	return out
}

// names returns the current components' names, for affectedResources.
func (v *impactView) names() []string {
	public := v.public()
	out := make([]string, 0, len(public))

	for idx := range public {
		component := &public[idx]
		out = append(out, component.Name)
	}

	return out
}

// userName resolves a user's display name: the name, else the email.
func (s *Service) userName(ctx context.Context, uid string) string {
	user, err := s.db.GetUser(ctx, uid)
	if err != nil || user == nil {
		return ""
	}

	if user.Name != "" {
		return user.Name
	}

	return user.Email
}

// transitionChanges names the transitions of a write.
func transitionChanges(
	transitions []models.ImpactTransition, resources map[string]pageResource,
) []ComponentChangeResponse {
	if len(transitions) == 0 {
		return nil
	}

	out := make([]ComponentChangeResponse, 0, len(transitions))
	for idx := range transitions {
		tr := &transitions[idx]
		out = append(out, ComponentChangeResponse{
			ResourceUID: tr.ResourceUID,
			Name:        resources[tr.ResourceUID].name,
			From:        tr.From,
			To:          tr.To,
		})
	}

	return out
}

// subscriberChanges turns component changes into the subscriber event shape.
func subscriberChanges(changes []ComponentChangeResponse) []statusupdates.ComponentChange {
	if len(changes) == 0 {
		return nil
	}

	out := make([]statusupdates.ComponentChange, 0, len(changes))
	for idx := range changes {
		change := &changes[idx]
		out = append(out, statusupdates.ComponentChange{
			Name: change.Name, From: string(change.From), To: string(change.To),
		})
	}

	return out
}

// subscriberComponents turns current components into the subscriber event shape.
func subscriberComponents(components []PublicComponentImpact) []statusupdates.ComponentChange {
	if len(components) == 0 {
		return nil
	}

	out := make([]statusupdates.ComponentChange, 0, len(components))
	for idx := range components {
		component := &components[idx]
		out = append(out, statusupdates.ComponentChange{Name: component.Name, To: string(component.Impact)})
	}

	return out
}

// mergeNames returns base plus every name of extra not already in it.
func mergeNames(base, extra []string) []string {
	if len(extra) == 0 {
		return base
	}

	seen := make(map[string]struct{}, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))

	for _, name := range append(append([]string{}, extra...), base...) {
		if name == "" {
			continue
		}

		if _, dup := seen[name]; dup {
			continue
		}

		seen[name] = struct{}{}
		out = append(out, name)
	}

	return out
}
