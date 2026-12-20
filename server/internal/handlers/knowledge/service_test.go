package knowledge_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/knowledge"
	kn "github.com/fclairamb/solidping/server/internal/knowledge"
	"github.com/fclairamb/solidping/server/internal/teamaccess"
)

type setup struct {
	svc   *knowledge.Service
	db    *sqlite.Service
	org   *models.Organization
	user  *models.User
	group *models.CheckGroup
	sub   *models.CheckGroup
	check *models.Check
	ctx   context.Context //nolint:containedctx // Test fixture.
}

func newSetup(t *testing.T) *setup {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	user := models.NewUser("ops@acme.test")
	user.Name = "Ops Person"
	r.NoError(dbSvc.CreateUser(ctx, user))

	group := models.NewCheckGroup(org.UID, "Core", "core")
	r.NoError(dbSvc.CreateCheckGroup(ctx, group))

	sub := models.NewCheckGroup(org.UID, "Core API", "core-api")
	sub.ParentUID = &group.UID
	r.NoError(dbSvc.CreateCheckGroup(ctx, sub))

	check := models.NewCheck(org.UID, "api-health", "http")
	check.CheckGroupUID = &sub.UID
	r.NoError(dbSvc.CreateCheck(ctx, check))

	return &setup{
		svc: knowledge.NewService(dbSvc), db: dbSvc, org: org, user: user,
		group: group, sub: sub, check: check,
		ctx: kn.WithOrgEditor(audit.WithUser(ctx, user.UID, models.ActorTypeUser), true),
	}
}

func (s *setup) create(t *testing.T, req *knowledge.CreateRequest) *knowledge.EntryResponse {
	t.Helper()

	entry, err := s.svc.Create(s.ctx, s.org.Slug, req)
	require.NoError(t, err)

	return entry
}

func (s *setup) events(t *testing.T, eventType models.EventType) []*models.Event {
	t.Helper()

	events, err := s.db.ListEvents(t.Context(), &models.ListEventsFilter{
		OrganizationUID: s.org.UID, EventTypes: []models.EventType{eventType},
	})
	require.NoError(t, err)

	return events
}

func strPtr(value string) *string { return &value }

func TestOneLiveContextPerScope(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)

	first := s.create(t, &knowledge.CreateRequest{
		ScopeType: "group", ScopeUID: "core", Kind: "context", Body: "Runs on web-01",
		Fields: map[string]any{"owner": "team-a", "criticality": "high"},
	})
	r.Equal("group", first.ScopeType)
	r.Equal(s.group.UID, first.ScopeUID)
	r.Equal("Ops Person", first.AuthorName)
	r.True(first.CanEdit)

	_, err := s.svc.Create(s.ctx, s.org.Slug, &knowledge.CreateRequest{
		ScopeType: "group", ScopeUID: s.group.UID, Kind: "context", Body: "again",
	})
	r.ErrorIs(err, knowledge.ErrContextExists)

	// The unique index holds even without the service's own check.
	dup := models.NewKnowledgeEntry(s.org.UID, models.KnowledgeKindContext)
	dup.CheckGroupUID = &s.group.UID
	r.Error(s.db.CreateKnowledgeEntry(t.Context(), dup))

	// After a delete, the scope takes a new context.
	r.NoError(s.svc.Delete(s.ctx, s.org.Slug, first.UID))
	s.create(t, &knowledge.CreateRequest{ScopeType: "group", ScopeUID: "core", Kind: "context", Body: "new"})

	// Other scopes are independent.
	s.create(t, &knowledge.CreateRequest{ScopeType: "org", Kind: "context", Body: "org"})
	s.create(t, &knowledge.CreateRequest{ScopeType: "check", ScopeUID: s.check.UID, Kind: "context", Body: "chk"})

	_, err = s.svc.Create(s.ctx, s.org.Slug, &knowledge.CreateRequest{ScopeType: "org", Kind: "context", Body: "2"})
	r.ErrorIs(err, knowledge.ErrContextExists)
}

func TestBothScopeColumnsRefused(t *testing.T) {
	t.Parallel()

	s := newSetup(t)
	entry := models.NewKnowledgeEntry(s.org.UID, models.KnowledgeKindNote)
	entry.CheckGroupUID = &s.group.UID
	entry.CheckUID = &s.check.UID

	require.Error(t, s.db.CreateKnowledgeEntry(t.Context(), entry))
}

func TestVersionsAndRevert(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)

	entry := s.create(t, &knowledge.CreateRequest{ScopeType: "check", ScopeUID: "api-health", Kind: "context", Body: "v1"})
	r.Equal(1, entry.Version)

	updated, err := s.svc.Update(s.ctx, s.org.Slug, entry.UID, &knowledge.UpdateRequest{Body: strPtr("v2")})
	r.NoError(err)
	r.Equal(2, updated.Version)

	fields := map[string]any{"logs": "/var/log/api"}
	updated, err = s.svc.Update(s.ctx, s.org.Slug, entry.UID, &knowledge.UpdateRequest{Fields: &fields})
	r.NoError(err)
	r.Equal(3, updated.Version)
	r.Equal("/var/log/api", updated.Fields["logs"])

	// No change: no version.
	same, err := s.svc.Update(s.ctx, s.org.Slug, entry.UID, &knowledge.UpdateRequest{Body: strPtr("v2")})
	r.NoError(err)
	r.Equal(3, same.Version)

	versions, err := s.svc.Versions(s.ctx, s.org.Slug, entry.UID)
	r.NoError(err)
	r.Len(versions, 3)
	r.True(versions[0].Current)
	r.Equal([]int{3, 2, 1}, []int{versions[0].Version, versions[1].Version, versions[2].Version})
	r.Equal("v1", versions[2].Body)
	r.Equal("Ops Person", versions[2].AuthorName)

	reverted, err := s.svc.Revert(s.ctx, s.org.Slug, entry.UID, 1)
	r.NoError(err)
	r.Equal(4, reverted.Version)
	r.Equal("v1", reverted.Body)
	r.Empty(reverted.Fields)

	_, err = s.svc.Revert(s.ctx, s.org.Slug, entry.UID, 4)
	r.ErrorIs(err, kn.ErrValidation)

	_, err = s.svc.Revert(s.ctx, s.org.Slug, entry.UID, 99)
	r.ErrorIs(err, knowledge.ErrVersionNotFound)

	r.Len(s.events(t, models.EventTypeKnowledgeReverted), 1)
}

func TestFiftyFirstVersionDropsTheOldest(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)

	entry := s.create(t, &knowledge.CreateRequest{ScopeType: "org", Kind: "context", Body: "b0"})

	for i := 1; i <= models.KnowledgeVersionRetention; i++ {
		_, err := s.svc.Update(s.ctx, s.org.Slug, entry.UID, &knowledge.UpdateRequest{
			Body: strPtr("b" + strings.Repeat("x", i)),
		})
		r.NoError(err)
	}

	versions, err := s.db.ListKnowledgeEntryVersions(t.Context(), entry.UID)
	r.NoError(err)
	r.Len(versions, models.KnowledgeVersionRetention)
	r.Equal(1, versions[len(versions)-1].Version, "50 updates keep every previous version")

	_, err = s.svc.Update(s.ctx, s.org.Slug, entry.UID, &knowledge.UpdateRequest{Body: strPtr("one more")})
	r.NoError(err)

	versions, err = s.db.ListKnowledgeEntryVersions(t.Context(), entry.UID)
	r.NoError(err)
	r.Len(versions, models.KnowledgeVersionRetention)
	r.Equal(2, versions[len(versions)-1].Version, "the 51st version dropped the oldest")
}

func TestSoftDeleteWithScope(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)

	onCheck := s.create(t, &knowledge.CreateRequest{
		ScopeType: "check", ScopeUID: s.check.UID, Kind: "note",
		Title: strPtr("Restart"), Body: "restart nginx",
	})
	onSub := s.create(t, &knowledge.CreateRequest{ScopeType: "group", ScopeUID: "core-api", Kind: "context", Body: "x"})
	onOrg := s.create(t, &knowledge.CreateRequest{ScopeType: "org", Kind: "context", Body: "org"})

	r.NoError(s.db.DeleteCheck(t.Context(), s.check.UID))

	_, err := s.svc.Get(s.ctx, s.org.Slug, onCheck.UID)
	r.ErrorIs(err, knowledge.ErrEntryNotFound)

	r.NoError(s.db.DeleteCheckGroup(t.Context(), s.sub.UID))

	_, err = s.svc.Get(s.ctx, s.org.Slug, onSub.UID)
	r.ErrorIs(err, knowledge.ErrEntryNotFound)

	_, err = s.svc.Get(s.ctx, s.org.Slug, onOrg.UID)
	r.NoError(err)
}

func TestHardDeleteOfGroupRemovesEntries(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)

	entry := s.create(t, &knowledge.CreateRequest{ScopeType: "group", ScopeUID: "core", Kind: "context", Body: "x"})
	_, err := s.svc.Update(s.ctx, s.org.Slug, entry.UID, &knowledge.UpdateRequest{Body: strPtr("y")})
	r.NoError(err)

	_, err = s.db.DB().ExecContext(t.Context(),
		"update check_groups set parent_uid = null where parent_uid = ?", s.group.UID)
	r.NoError(err)
	_, err = s.db.DB().ExecContext(t.Context(), "delete from check_groups where uid = ?", s.group.UID)
	r.NoError(err)

	var count int
	r.NoError(s.db.DB().QueryRowContext(t.Context(),
		"select count(*) from knowledge_entries where uid = ?", entry.UID).Scan(&count))
	r.Zero(count)
	r.NoError(s.db.DB().QueryRowContext(t.Context(),
		"select count(*) from knowledge_entry_versions where entry_uid = ?", entry.UID).Scan(&count))
	r.Zero(count)
}

func TestRightsOnScopes(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)

	groups, err := s.db.ListCheckGroups(t.Context(), s.org.UID)
	r.NoError(err)

	// A viewer whose team edits "core": the sub-group and its check, not the org.
	teamCtx := teamaccess.WithScope(kn.WithOrgEditor(s.ctx, false),
		teamaccess.ForLinkedGroups(groups, []string{s.group.UID}))

	sub, err := s.svc.Create(teamCtx, s.org.Slug, &knowledge.CreateRequest{
		ScopeType: "group", ScopeUID: "core-api", Kind: "context", Body: "sub",
	})
	r.NoError(err)

	_, err = s.svc.Create(teamCtx, s.org.Slug, &knowledge.CreateRequest{
		ScopeType: "check", ScopeUID: s.check.UID, Kind: "note", Title: strPtr("n"), Body: "b",
	})
	r.NoError(err)

	_, err = s.svc.Create(teamCtx, s.org.Slug, &knowledge.CreateRequest{ScopeType: "org", Kind: "context", Body: "o"})
	r.ErrorIs(err, knowledge.ErrOrgAdminRequired)

	list, err := s.svc.List(teamCtx, s.org.Slug, &knowledge.ListRequest{ScopeType: "org"})
	r.NoError(err)
	r.False(*list.CanEdit)
	r.NotEmpty(list.ReadOnlyReason)

	// A viewer without a team right reads, and edits nothing.
	noneCtx := teamaccess.WithScope(kn.WithOrgEditor(s.ctx, false), teamaccess.None())

	_, err = s.svc.Update(noneCtx, s.org.Slug, sub.UID, &knowledge.UpdateRequest{Body: strPtr("no")})
	r.ErrorIs(err, knowledge.ErrForbidden)
	r.ErrorIs(s.svc.Delete(noneCtx, s.org.Slug, sub.UID), knowledge.ErrForbidden)
	_, err = s.svc.Revert(noneCtx, s.org.Slug, sub.UID, 1)
	r.ErrorIs(err, knowledge.ErrForbidden)

	got, err := s.svc.Get(noneCtx, s.org.Slug, sub.UID)
	r.NoError(err)
	r.False(got.CanEdit)

	list, err = s.svc.List(noneCtx, s.org.Slug, &knowledge.ListRequest{ScopeType: "group", ScopeUID: "core-api"})
	r.NoError(err)
	r.Len(list.Data, 1)
	r.False(*list.CanEdit)
}

func TestArchiveAndEvents(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)

	note := s.create(t, &knowledge.CreateRequest{
		ScopeType: "group", ScopeUID: "core", Kind: "note",
		Title: strPtr("Disk"), Body: "SECRET-FREE-BODY",
	})

	archived, err := s.svc.Update(s.ctx, s.org.Slug, note.UID, &knowledge.UpdateRequest{Status: strPtr("archived")})
	r.NoError(err)
	r.Equal("archived", archived.Status)
	r.Equal(1, archived.Version, "a status change is not a version")

	_, err = s.svc.Update(s.ctx, s.org.Slug, note.UID,
		&knowledge.UpdateRequest{Status: strPtr("active"), Title: strPtr("Disk 2")})
	r.NoError(err)
	r.NoError(s.svc.Delete(s.ctx, s.org.Slug, note.UID))

	for _, eventType := range []models.EventType{
		models.EventTypeKnowledgeCreated, models.EventTypeKnowledgeArchived,
		models.EventTypeKnowledgeUpdated, models.EventTypeKnowledgeDeleted,
	} {
		events := s.events(t, eventType)
		r.Len(events, 1, eventType)

		payload := events[0].Payload
		r.Equal(note.UID, payload["entryUid"])
		r.Equal("group", payload["scopeType"])
		r.Equal(s.group.UID, payload["scopeUid"])
		r.Equal("note", payload["kind"])
		r.Contains(payload, "version")
		r.NotContains(payload, "body")

		for _, value := range payload {
			if text, ok := value.(string); ok {
				r.NotContains(text, "SECRET-FREE-BODY")
			}
		}

		r.Equal(s.user.UID, *events[0].ActorUID)
	}
}

func TestListFiltersAndErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)

	s.create(t, &knowledge.CreateRequest{ScopeType: "org", Kind: "context", Body: "org"})
	note := s.create(t, &knowledge.CreateRequest{ScopeType: "org", Kind: "note", Title: strPtr("n"), Body: "b"})
	_, err := s.svc.Update(s.ctx, s.org.Slug, note.UID, &knowledge.UpdateRequest{Status: strPtr("archived")})
	r.NoError(err)

	all, err := s.svc.List(s.ctx, s.org.Slug, &knowledge.ListRequest{})
	r.NoError(err)
	r.Len(all.Data, 2)
	r.Nil(all.CanEdit)

	notes, err := s.svc.List(s.ctx, s.org.Slug, &knowledge.ListRequest{Kind: "note", Status: "archived"})
	r.NoError(err)
	r.Len(notes.Data, 1)

	for _, req := range []knowledge.ListRequest{{Kind: "playbook"}, {Status: "gone"}, {ScopeType: "host"}} {
		_, err = s.svc.List(s.ctx, s.org.Slug, &req)
		r.ErrorIs(err, kn.ErrValidation, req)
	}

	_, err = s.svc.List(s.ctx, s.org.Slug, &knowledge.ListRequest{ScopeType: "group", ScopeUID: "nope"})
	r.ErrorIs(err, knowledge.ErrScopeNotFound)
	_, err = s.svc.List(s.ctx, s.org.Slug, &knowledge.ListRequest{ScopeType: "check"})
	r.ErrorIs(err, knowledge.ErrScopeNotFound)
	_, err = s.svc.List(s.ctx, "nope", &knowledge.ListRequest{})
	r.ErrorIs(err, knowledge.ErrOrganizationNotFound)

	for _, req := range []*knowledge.CreateRequest{
		{ScopeType: "org", Kind: "playbook", Body: "x"},
		{ScopeType: "org", Kind: "note", Body: "no title"},
		{ScopeType: "org", Kind: "note", Title: strPtr("t"), Body: "-----BEGIN PRIVATE KEY-----"},
		{ScopeType: "org", Kind: "note", Title: strPtr("t"), Body: "x", Fields: map[string]any{"owner": "a"}},
	} {
		_, err = s.svc.Create(s.ctx, s.org.Slug, req)
		r.ErrorIs(err, kn.ErrValidation, req)
	}

	_, err = s.svc.Update(s.ctx, s.org.Slug, note.UID, &knowledge.UpdateRequest{Status: strPtr("gone")})
	r.ErrorIs(err, kn.ErrValidation)
	_, err = s.svc.Update(s.ctx, s.org.Slug, note.UID, &knowledge.UpdateRequest{Body: strPtr(strings.Repeat("x", 3000))})
	r.ErrorIs(err, kn.ErrValidation)
	_, err = s.svc.Get(s.ctx, s.org.Slug, "00000000-0000-0000-0000-000000000000")
	r.ErrorIs(err, knowledge.ErrEntryNotFound)
	_, err = s.svc.Versions(s.ctx, s.org.Slug, "00000000-0000-0000-0000-000000000000")
	r.ErrorIs(err, knowledge.ErrEntryNotFound)
	r.ErrorIs(s.svc.Delete(s.ctx, "nope", note.UID), knowledge.ErrOrganizationNotFound)

	// A stale write is refused.
	stale, err := s.db.GetKnowledgeEntry(t.Context(), s.org.UID, note.UID)
	r.NoError(err)
	next := *stale
	next.Version = stale.Version + 1
	r.NoError(s.db.UpdateKnowledgeEntry(t.Context(), stale, &next))
	r.Error(s.db.UpdateKnowledgeEntry(t.Context(), stale, &next))
}

func TestNotesPerScopeLimit(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)

	for range kn.MaxNotesPerScope {
		entry := models.NewKnowledgeEntry(s.org.UID, models.KnowledgeKindNote)
		entry.CheckUID = &s.check.UID
		entry.Title = strPtr("t")
		r.NoError(s.db.CreateKnowledgeEntry(t.Context(), entry))
	}

	_, err := s.svc.Create(s.ctx, s.org.Slug, &knowledge.CreateRequest{
		ScopeType: "check", ScopeUID: s.check.UID, Kind: "note", Title: strPtr("one more"), Body: "b",
	})
	r.ErrorIs(err, knowledge.ErrTooManyNotes)
}

func TestContextEndpoints(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)

	s.create(t, &knowledge.CreateRequest{ScopeType: "group", ScopeUID: "core", Kind: "context", Body: "CORE-CONTEXT"})

	out, err := s.svc.CheckContext(s.ctx, s.org.Slug, "api-health")
	r.NoError(err)
	r.Contains(out.Markdown, "CORE-CONTEXT")

	incident := models.NewIncident(s.org.UID, s.check.UID, s.check.CreatedAt, "down")
	r.NoError(s.db.CreateIncident(t.Context(), incident))

	out, err = s.svc.IncidentContext(s.ctx, s.org.Slug, incident.UID)
	r.NoError(err)
	r.Contains(out.Markdown, "CORE-CONTEXT")

	_, err = s.svc.CheckContext(s.ctx, s.org.Slug, "nope")
	r.ErrorIs(err, knowledge.ErrScopeNotFound)
	_, err = s.svc.IncidentContext(s.ctx, s.org.Slug, "00000000-0000-0000-0000-000000000000")
	r.ErrorIs(err, knowledge.ErrIncidentNotFound)
	_, err = s.svc.CheckContext(s.ctx, "nope", "x")
	r.ErrorIs(err, knowledge.ErrOrganizationNotFound)
	_, err = s.svc.IncidentContext(s.ctx, "nope", "x")
	r.ErrorIs(err, knowledge.ErrOrganizationNotFound)
}
