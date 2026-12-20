package manifestapply_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

func knowledgeManifest(groupSlug string) *checks.ExportDocument {
	doc := manifest("kb")

	api := check("api")
	api.Knowledge = &checks.ExportKnowledge{
		Context: &checks.ExportKnowledgeContext{Body: "Runs on web-01", Fields: map[string]string{"owner": "core"}},
		Notes:   []checks.ExportKnowledgeNote{{Title: "Disk", Body: "fills on Sunday"}},
	}
	doc.Checks = []checks.ExportCheck{api}
	doc.Groups = []checks.ExportGroupKnowledge{{
		Slug: groupSlug,
		Knowledge: &checks.ExportKnowledge{
			Context: &checks.ExportKnowledgeContext{Body: "Datacenter one"},
			Notes:   []checks.ExportKnowledgeNote{{Title: "Old", Body: "gone", Archived: true}},
		},
	}}

	return doc
}

func TestApplyKnowledge(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	e := setup(t)
	group := models.NewCheckGroup(e.org.UID, "Datacenter", "dc1")
	r.NoError(e.db.CreateCheckGroup(t.Context(), group))

	doc := knowledgeManifest("dc1")

	// A dry run plans and writes nothing.
	res := e.mustApply(t, doc, checks.ApplyOptions{DryRun: true})
	r.Equal(map[string]string{
		"check:api/context":   checks.ApplyActionCreate,
		"check:api/note:Disk": checks.ApplyActionCreate,
		"group:dc1/context":   checks.ApplyActionCreate,
		"group:dc1/note:Old":  checks.ApplyActionCreate,
	}, actions(res, "knowledge"))

	all, err := e.db.ListKnowledgeEntries(t.Context(), &models.KnowledgeFilter{OrganizationUID: e.org.UID})
	r.NoError(err)
	r.Empty(all)

	// The real apply creates the check, then its knowledge.
	e.mustApply(t, doc, checks.ApplyOptions{})

	all, err = e.db.ListKnowledgeEntries(t.Context(), &models.KnowledgeFilter{OrganizationUID: e.org.UID})
	r.NoError(err)
	r.Len(all, 4)

	archived, err := e.db.ListKnowledgeEntries(t.Context(), &models.KnowledgeFilter{
		OrganizationUID: e.org.UID, Status: models.KnowledgeStatusArchived,
	})
	r.NoError(err)
	r.Len(archived, 1)

	// Applying again changes nothing.
	res = e.mustApply(t, doc, checks.ApplyOptions{})
	for slug, action := range actions(res, "knowledge") {
		r.Equal(checks.ApplyActionUnchanged, action, slug)
	}

	// A changed body is an update, a new note a create; absent entries stay.
	doc.Checks[0].Knowledge.Context.Body = "Runs on web-02"
	doc.Checks[0].Knowledge.Notes = []checks.ExportKnowledgeNote{{Title: "Certs", Body: "renewed by cron"}}
	res = e.mustApply(t, doc, checks.ApplyOptions{})
	r.Equal(checks.ApplyActionUpdate, actions(res, "knowledge")["check:api/context"])
	r.Equal(checks.ApplyActionCreate, actions(res, "knowledge")["check:api/note:Certs"])

	// A runbook and an AI agent's unvalidated note stay out of the export.
	for _, kind := range []models.KnowledgeKind{models.KnowledgeKindRunbook, models.KnowledgeKindNote} {
		extra := models.NewKnowledgeEntry(e.org.UID, kind)
		extra.CheckUID = all[0].CheckUID
		extra.CheckGroupUID = all[0].CheckGroupUID
		title := "NOT-EXPORTED " + string(kind)
		extra.Title = &title

		if kind == models.KnowledgeKindNote {
			extra.AuthorType = models.KnowledgeAuthorAgent
		}

		r.NoError(e.db.CreateKnowledgeEntry(t.Context(), extra))
	}

	// Export carries it back, and the document survives the v2 round trip.
	exported, err := e.svc.Export(t.Context(), orgSlug)
	r.NoError(err)
	r.Len(exported.Groups, 1)
	r.Equal("dc1", exported.Groups[0].Slug)
	r.Equal("Datacenter one", exported.Groups[0].Knowledge.Context.Body)
	r.True(exported.Groups[0].Knowledge.Notes[0].Archived)

	var api *checks.ExportCheck

	for i := range exported.Checks {
		if exported.Checks[i].Slug == "api" {
			api = &exported.Checks[i]
		}
	}

	r.NotNil(api)
	r.Equal("Runs on web-02", api.Knowledge.Context.Body)
	r.Equal(map[string]string{"owner": "core"}, api.Knowledge.Context.Fields)
	r.Len(api.Knowledge.Notes, 2)

	exported.Version = checks.ExportVersionV2
	raw, err := checks.MarshalExportDocument(exported)
	r.NoError(err)

	var back checks.ExportDocument
	r.NoError(json.Unmarshal(raw, &back))
	r.Len(back.Groups, 1)
	r.NotNil(back.Groups[0].Knowledge)

	found := false

	for i := range back.Checks {
		if back.Checks[i].Slug == "api" {
			found = back.Checks[i].Knowledge != nil
		}
	}

	r.True(found, "a check's knowledge survives the v2 wire format")
	r.NotContains(string(raw), "NOT-EXPORTED")
}

func TestApplyKnowledgeRefusals(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	e := setup(t)

	_, err := e.apply(t, knowledgeManifest("missing-group"), checks.ApplyOptions{})
	r.Error(err)
	r.Contains(err.Error(), "missing-group")

	doc := manifest("kb")
	doc.Groups = []checks.ExportGroupKnowledge{{Slug: "nope"}}
	api := check("api")
	api.Knowledge = &checks.ExportKnowledge{Notes: []checks.ExportKnowledgeNote{{Body: "no title"}}}
	doc.Checks = []checks.ExportCheck{api}

	_, err = e.apply(t, doc, checks.ApplyOptions{})
	r.Error(err)

	// A secret is refused at write time and reported, the rest goes on.
	api.Knowledge = &checks.ExportKnowledge{Notes: []checks.ExportKnowledgeNote{
		{Title: "Key", Body: "-----BEGIN RSA PRIVATE KEY-----"},
		{Title: "Fine", Body: "password: see the vault"},
	}}
	doc.Checks = []checks.ExportCheck{api}
	doc.Groups = nil

	res, err := e.apply(t, doc, checks.ApplyOptions{})
	r.NoError(err)
	r.Len(res.Errors, 1)
	r.Contains(res.Errors[0].Error, "knowledge")
}
