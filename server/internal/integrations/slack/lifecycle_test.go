package slack

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// The pre-existing doubles satisfy the lifecycle half of IncidentService too.

func (f *fakeIncidentService) DeclareIncidentFromSlack(
	context.Context, string, models.ChatActor, string, string, string, string,
	func(context.Context, *models.Incident),
) (*models.Incident, error) {
	return nil, errFakeUnused
}

func (f *fakeIncidentService) ResolveIncidentFromSlack(
	context.Context, string, string, models.ChatActor, string,
) (*models.Incident, error) {
	return nil, errFakeUnused
}

func (f *fakeIncidentService) PostIncidentUpdateFromSlack(
	context.Context, string, string, models.ChatActor, string, string,
) (*models.Event, []string, error) {
	return nil, nil, errFakeUnused
}

func (f *fakeIncidentService) DraftPostmortemFromSlack(
	context.Context, string, string, models.ChatActor,
) (*models.Incident, bool, error) {
	return nil, false, errFakeUnused
}

func (f *coverIncidentSvc) DeclareIncidentFromSlack(
	context.Context, string, models.ChatActor, string, string, string, string,
	func(context.Context, *models.Incident),
) (*models.Incident, error) {
	return nil, errFakeUnused
}

func (f *coverIncidentSvc) ResolveIncidentFromSlack(
	context.Context, string, string, models.ChatActor, string,
) (*models.Incident, error) {
	return nil, errFakeUnused
}

func (f *coverIncidentSvc) PostIncidentUpdateFromSlack(
	context.Context, string, string, models.ChatActor, string, string,
) (*models.Event, []string, error) {
	return nil, nil, errFakeUnused
}

func (f *coverIncidentSvc) DraftPostmortemFromSlack(
	context.Context, string, string, models.ChatActor,
) (*models.Incident, bool, error) {
	return nil, false, errFakeUnused
}

// lifecycleCall records one lifecycle write the handler made.
type lifecycleCall struct {
	op, incidentUID string
	actor           models.ChatActor
	args            []string
}

// lifecycleSvc is the IncidentService double for the lifecycle tests. It
// records every write and, for declare, creates the row and runs beforeNotify
// like the real service.
type lifecycleSvc struct {
	fakeIncidentService

	svc      *Service
	calls    []lifecycleCall
	incident *models.Incident
	created  bool
	pages    []string
}

func (f *lifecycleSvc) DeclareIncidentFromSlack(
	ctx context.Context, orgUID string, actor models.ChatActor, title, severity, description, check string,
	beforeNotify func(context.Context, *models.Incident),
) (*models.Incident, error) {
	f.calls = append(f.calls, lifecycleCall{
		op: "declare", actor: actor, args: []string{title, severity, description, check},
	})

	incident := models.NewIncident(orgUID, "", time.Now(), title)
	incident.Source = models.IncidentSourceDeclared
	incident.Details["severity"] = severity

	if err := f.svc.db.CreateIncident(ctx, incident); err != nil {
		return nil, err
	}

	beforeNotify(ctx, incident)
	f.incident = incident

	return incident, nil
}

func (f *lifecycleSvc) ResolveIncidentFromSlack(
	_ context.Context, _, incidentUID string, actor models.ChatActor, note string,
) (*models.Incident, error) {
	f.calls = append(f.calls, lifecycleCall{op: "resolve", incidentUID: incidentUID, actor: actor, args: []string{note}})

	return f.incident, nil
}

func (f *lifecycleSvc) PostIncidentUpdateFromSlack(
	_ context.Context, _, incidentUID string, actor models.ChatActor, status, text string,
) (*models.Event, []string, error) {
	f.calls = append(f.calls, lifecycleCall{
		op: "update", incidentUID: incidentUID, actor: actor, args: []string{status, text},
	})

	return &models.Event{}, f.pages, nil
}

func (f *lifecycleSvc) DraftPostmortemFromSlack(
	_ context.Context, _, incidentUID string, actor models.ChatActor,
) (*models.Incident, bool, error) {
	f.calls = append(f.calls, lifecycleCall{op: "postmortem", incidentUID: incidentUID, actor: actor})

	return f.incident, f.created, nil
}

// lifecycleEnv is a connected workspace, an incident tracked in the test
// channel, and three Slack users: a linked admin (U-ADMIN), a linked viewer
// (U-VIEWER) and an unlinked one (U-STRANGER).
type lifecycleEnv struct {
	h        *Handler
	svc      *Service
	org      *models.Organization
	incident *models.Incident
	fake     *lifecycleSvc
	calls    map[string]int
	adminUID string
}

func newLifecycleEnv(t *testing.T) *lifecycleEnv {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	h, svc, org := solidpingSetup(t)
	calls := coverFakeSlack(t, svc)

	link := func(email, slackID string, role models.MemberRole) string {
		user := models.NewUser(email)
		r.NoError(svc.db.CreateUser(ctx, user))
		r.NoError(svc.db.CreateOrganizationMember(ctx, models.NewOrganizationMember(org.UID, user.UID, role)))

		team := msgTeamID
		contact := models.NewUserContact(user.UID, org.UID, models.UserContactTypeSlackUser, slackID, "Slack")
		contact.TeamID = &team
		r.NoError(svc.db.UpsertUserContact(ctx, contact))
		r.NoError(svc.db.EnsureUserNotificationRoute(ctx, user.UID, org.UID, contact.UID))

		return user.UID
	}

	adminUID := link("admin@acme.com", "U-ADMIN", models.MemberRoleAdmin)
	link("viewer@acme.com", "U-VIEWER", models.MemberRoleViewer)

	incident := openIncident(t, svc, org.UID, "api is down", "1700000000.000900")

	fake := &lifecycleSvc{svc: svc, incident: incident}
	svc.incidentsService = fake

	return &lifecycleEnv{h: h, svc: svc, org: org, incident: incident, fake: fake, calls: calls, adminUID: adminUID}
}

func (e *lifecycleEnv) command(t *testing.T, user, text string) *MessageResponse {
	t.Helper()

	resp, err := e.h.handleSolidpingCommand(t.Context(), &Command{
		TeamID: msgTeamID, ChannelID: msgChannel, UserID: user, UserName: user, TriggerID: "trig", Text: text,
	})
	require.NoError(t, err)
	require.NotNil(t, resp)

	return resp
}

// TestLifecycleCommandsActAsTheLinkedUser: resolve, update and post-mortem
// from a linked admin reach the service as that SolidPing user, with the Slack
// author; a linked read-only member and an unlinked Slack user are refused
// ephemerally and nothing is written.
func TestLifecycleCommandsActAsTheLinkedUser(t *testing.T) {
	t.Parallel()

	commands := []struct {
		text, op string
		args     []string
	}{
		{"resolve rolled back", "resolve", []string{"rolled back"}},
		{"update identified bad deploy", "update", []string{"identified", "bad deploy"}},
		{"update still looking", "update", []string{"", "still looking"}},
		{"postmortem #%d", "postmortem", nil},
	}

	for _, tc := range commands {
		t.Run(tc.text, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			env := newLifecycleEnv(t)

			text := tc.text
			if tc.op == "postmortem" {
				resolvedAt := time.Now()
				resolved := models.IncidentStateResolved
				r.NoError(env.svc.db.UpdateIncident(t.Context(), env.incident.UID,
					&models.IncidentUpdate{State: &resolved, ResolvedAt: &resolvedAt}))

				text = "postmortem #" + itoa(env.incident.Number)
			}

			for _, refused := range []struct{ user, want string }{
				{"U-VIEWER", "read-only"},
				{"U-STRANGER", "not linked"},
			} {
				resp := env.command(t, refused.user, text)
				r.Equal(ResponseTypeEphemeral, resp.ResponseType)
				r.Contains(resp.Text, refused.want)
			}

			r.Empty(env.fake.calls, "a refused user writes nothing")

			env.command(t, "U-ADMIN", text)
			r.Len(env.fake.calls, 1)

			call := env.fake.calls[0]
			r.Equal(tc.op, call.op)
			r.Equal(env.incident.UID, call.incidentUID, "the channel's tracked incident")
			r.Equal(env.adminUID, call.actor.UserUID)
			r.Equal("U-ADMIN", call.actor.SlackUserID)
			r.Equal(msgTeamID, call.actor.SlackTeamID)

			if tc.args != nil {
				r.Equal(tc.args, call.args)
			}
		})
	}
}

// TestUpdateCommandReportsWhereItWent: the reply names the status pages.
func TestUpdateCommandReportsWhereItWent(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	env := newLifecycleEnv(t)
	env.fake.pages = []string{"Acme status"}

	resp := env.command(t, "U-ADMIN", "update monitoring fix deployed")
	r.Contains(resp.Text, "status page *Acme status*")

	resp = env.command(t, "U-ADMIN", "update")
	r.Contains(resp.Text, "Usage")
}

// TestPostmortemCommandDraftOrLink: a fresh draft is announced in the
// channel; an existing one is linked ephemerally.
func TestPostmortemCommandDraftOrLink(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	env := newLifecycleEnv(t)

	resolvedAt := time.Now()
	resolved := models.IncidentStateResolved
	r.NoError(env.svc.db.UpdateIncident(t.Context(), env.incident.UID,
		&models.IncidentUpdate{State: &resolved, ResolvedAt: &resolvedAt}))

	env.fake.created = true
	env.fake.incident.ResolvedAt = &resolvedAt
	env.fake.incident.StartedAt = resolvedAt.Add(-92 * time.Minute)
	resp := env.command(t, "U-ADMIN", "postmortem")
	r.Contains(resp.Text, "(open for 1h 32m)")
	r.Equal(ResponseTypeInChannel, resp.ResponseType)
	r.Contains(resp.Text, "drafted the post-mortem")
	r.Contains(resp.Text, "/d/orgs/"+env.org.Slug+"/incidents/"+env.incident.UID+"?tab=postmortem")

	env.fake.created = false
	resp = env.command(t, "U-ADMIN", "postmortem")
	r.Equal(ResponseTypeEphemeral, resp.ResponseType)
	r.Contains(resp.Text, "already has a post-mortem")
}

// TestResolveButtonOpensModalForLinkedWriters: the Resolve and Post update
// buttons open their modal for a linked writer and refuse everyone else
// without opening anything.
func TestResolveButtonOpensModalForLinkedWriters(t *testing.T) {
	t.Parallel()

	for _, action := range []string{ActionResolveIncident, ActionPostUpdate} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			env := newLifecycleEnv(t)

			press := func(user string) *MessageResponse {
				resp, err := DispatchInteraction(t.Context(), env.svc, &Interaction{
					Type: "block_actions", Team: Team{ID: msgTeamID}, User: User{ID: user, Username: user},
					TriggerID: "trig", Channel: Channel{ID: msgChannel},
					Container: InteractionContainer{MessageTs: "1700000000.000900"},
					Actions:   []InteractionAction{{ActionID: action, Value: env.incident.UID}},
				})
				r.NoError(err)

				return resp
			}

			r.Contains(press("U-STRANGER").Text, "not linked")
			r.Contains(press("U-VIEWER").Text, "read-only")
			r.Zero(env.calls["/views.open"])

			press("U-ADMIN")
			r.Equal(1, env.calls["/views.open"])
		})
	}
}

// TestResolveModalSubmission resolves as the linked user, rewrites the
// incident message and tells the user.
func TestResolveModalSubmission(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	env := newLifecycleEnv(t)

	submit := func(user string) {
		_, err := DispatchInteraction(t.Context(), env.svc, &Interaction{
			Type: "view_submission", Team: Team{ID: msgTeamID}, User: User{ID: user, Username: user},
			View: &View{
				CallbackID: callbackResolveModal,
				PrivateMetadata: lifecycleMeta{
					IncidentUID: env.incident.UID, ChannelID: msgChannel, MessageTs: "1700000000.000900",
				}.encode(),
				State: &ViewState{Values: map[string]map[string]InputValue{
					blockNote: {actionNote: {Value: "rolled back"}},
				}},
			},
		})
		r.NoError(err)
	}

	submit("U-VIEWER")
	r.Empty(env.fake.calls)
	r.Zero(env.calls["/chat.update"])
	r.Equal(1, env.calls["/chat.postEphemeral"], "the refusal is told")

	submit("U-ADMIN")
	r.Len(env.fake.calls, 1)
	r.Equal([]string{"rolled back"}, env.fake.calls[0].args)
	r.Equal(env.adminUID, env.fake.calls[0].actor.UserUID)
	r.Equal(1, env.calls["/chat.update"], "the message now says who resolved it")
}

// TestUpdateModalSubmission carries the selected status and text.
func TestUpdateModalSubmission(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	env := newLifecycleEnv(t)

	_, err := DispatchInteraction(t.Context(), env.svc, &Interaction{
		Type: "view_submission", Team: Team{ID: msgTeamID}, User: User{ID: "U-ADMIN", Username: "admin"},
		View: &View{
			CallbackID:      callbackUpdateModal,
			PrivateMetadata: lifecycleMeta{IncidentUID: env.incident.UID, ChannelID: msgChannel}.encode(),
			State: &ViewState{Values: map[string]map[string]InputValue{
				blockStatus:     {actionStatus: {SelectedOption: &Option{Value: "monitoring"}}},
				blockUpdateText: {actionUpdateText: {Value: "fix deployed"}},
			}},
		},
	})
	r.NoError(err)
	r.Len(env.fake.calls, 1)
	r.Equal([]string{"monitoring", "fix deployed"}, env.fake.calls[0].args)
}

// TestDeclareFlow: `/solidping declare` and the global shortcut open the
// modal for a linked writer only; submitting it declares as that user, posts
// the incident message in the channel before any notification and maps its
// thread, so `/solidping resolve` there finds the declared incident.
func TestDeclareFlow(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	env := newLifecycleEnv(t)

	r.Contains(env.command(t, "U-STRANGER", "declare payments are slow").Text, "not linked")
	r.Contains(env.command(t, "U-VIEWER", "declare payments are slow").Text, "read-only")
	r.Zero(env.calls["/views.open"])

	env.command(t, "U-ADMIN", "declare payments are slow")
	r.Equal(1, env.calls["/views.open"])

	_, err := DispatchInteraction(ctx, env.svc, &Interaction{
		Type: "shortcut", CallbackID: ActionDeclareIncident, TriggerID: "trig",
		Team: Team{ID: msgTeamID}, User: User{ID: "U-ADMIN", Username: "admin"},
	})
	r.NoError(err)
	r.Equal(2, env.calls["/views.open"])

	// The fixture incident is resolved so the declared one is the channel's
	// only active incident.
	resolved := models.IncidentStateResolved
	r.NoError(env.svc.db.UpdateIncident(ctx, env.incident.UID, &models.IncidentUpdate{State: &resolved}))

	_, err = DispatchInteraction(ctx, env.svc, &Interaction{
		Type: "view_submission", Team: Team{ID: msgTeamID}, User: User{ID: "U-ADMIN", Username: "admin"},
		View: &View{
			CallbackID:      callbackDeclareModal,
			PrivateMetadata: lifecycleMeta{ChannelID: "C-DECLARE"}.encode(),
			State: &ViewState{Values: map[string]map[string]InputValue{
				blockTitle:    {actionTitle: {Value: "Payments are slow"}},
				blockSeverity: {actionSeverity: {SelectedOption: &Option{Value: "critical"}}},
				blockCheck:    {actionCheck: {Value: ""}},
			}},
		},
	})
	r.NoError(err)
	r.Len(env.fake.calls, 1)
	r.Equal("declare", env.fake.calls[0].op)
	r.Equal([]string{"Payments are slow", "critical", "", ""}, env.fake.calls[0].args)
	r.Equal(env.adminUID, env.fake.calls[0].actor.UserUID)
	r.Equal(1, env.calls["/chat.postMessage"], "the incident message is posted in the channel")

	declared := env.fake.incident
	thread, err := env.svc.db.GetStateEntry(ctx, &env.org.UID, "incidents/"+declared.UID+"/slack/thread")
	r.NoError(err)
	r.NotNil(thread, "the Slack sender finds the declared message and threads under it")

	// The reverse mapping makes the declared incident the one
	// `/solidping resolve` picks in the channel it was declared from.
	resp, err := env.h.handleSolidpingCommand(ctx, &Command{
		TeamID: msgTeamID, ChannelID: "C-DECLARE", UserID: "U-ADMIN", UserName: "admin", Text: "resolve",
	})
	r.NoError(err)
	r.NotContains(resp.Text, "No active")
	r.Equal(declared.UID, env.fake.calls[1].incidentUID)
}

// TestDeclareShortcutRefusesUnlinkedAndReadOnly: the global declare shortcut
// opens nothing for a read-only member or an unlinked Slack user, and tells
// them why in an ephemeral message.
func TestDeclareShortcutRefusesUnlinkedAndReadOnly(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ user, want string }{
		{"U-VIEWER", "read-only"},
		{"U-STRANGER", "not linked"},
	} {
		t.Run(tc.user, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			env := newLifecycleEnv(t)

			var (
				mu         sync.Mutex
				opened     int
				ephemerals []map[string]any
			)

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				mu.Lock()
				defer mu.Unlock()

				switch req.URL.Path {
				case "/views.open":
					opened++
				case "/chat.postEphemeral":
					payload := map[string]any{}
					_ = json.NewDecoder(req.Body).Decode(&payload)
					ephemerals = append(ephemerals, payload)
				}

				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			}))
			t.Cleanup(srv.Close)
			env.svc.newAPIClient = func(token string) *Client { return NewClientWithBaseURL(token, srv.URL) }

			_, err := DispatchInteraction(t.Context(), env.svc, &Interaction{
				Type: "shortcut", CallbackID: ActionDeclareIncident, TriggerID: "trig",
				Team: Team{ID: msgTeamID}, User: User{ID: tc.user, Username: tc.user},
			})
			r.NoError(err)

			mu.Lock()
			defer mu.Unlock()

			r.Zero(opened, "no modal opens")
			r.Len(ephemerals, 1, "the refusal is told to the user")
			r.Equal(tc.user, ephemerals[0]["user"])
			r.Equal(tc.user, ephemerals[0]["channel"], "no channel: the refusal goes to the user's DM")
			r.Contains(ephemerals[0]["text"], tc.want)
		})
	}
}

// TestIncidentActionButtons pins the buttons before and after acknowledgment.
func TestIncidentActionButtons(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ids := func(block Block) []string {
		out := make([]string, 0, len(block.Elements))
		for _, el := range block.Elements {
			out = append(out, el.(Element).ActionID) //nolint:forcetypeassert // built just above
		}

		return out
	}

	r.Equal([]string{"acknowledge_incident", "unavailable_incident", "escalate_incident", ActionPostUpdate},
		ids(IncidentActionButtons("inc", false)))
	r.Equal([]string{ActionResolveIncident, ActionPostUpdate}, ids(IncidentActionButtons("inc", true)))
}

// TestInputBlockMarshalsLabelAndElement: Slack refuses an input block without
// "label" and "element".
func TestInputBlockMarshalsLabelAndElement(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	raw, err := json.Marshal(optionalTextInput(blockNote, actionNote, "Note", true))
	r.NoError(err)
	r.JSONEq(`{"type":"input","block_id":"note_block","label":{"type":"plain_text","text":"Note"},
		"element":{"type":"plain_text_input","action_id":"note_input"},"optional":true}`, string(raw))

	raw, err = json.Marshal(Block{Type: BlockTypeSection, Text: &Text{Type: BlockTypeMrkdwn, Text: "x"}})
	r.NoError(err)
	r.JSONEq(`{"type":"section","text":{"type":"mrkdwn","text":"x"}}`, string(raw))
}

// TestParseUpdateStatus pins the leading status word.
func TestParseUpdateStatus(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	for raw, want := range map[string][2]string{
		"identified bad deploy":  {"identified", "bad deploy"},
		"Monitoring: fix is out": {"monitoring", "fix is out"},
		"still looking":          {"", "still looking"},
		"":                       {"", ""},
	} {
		status, text := parseUpdateStatus(raw)
		r.Equal(want, [2]string{status, text}, raw)
	}
}

// TestModalSubmissionsRefuseUnlinkedAndReadOnly: every lifecycle modal
// submission from a read-only member or an unlinked Slack user writes nothing
// and tells the user why.
func TestModalSubmissionsRefuseUnlinkedAndReadOnly(t *testing.T) {
	t.Parallel()

	for _, callback := range []string{callbackResolveModal, callbackUpdateModal, callbackDeclareModal} {
		for _, user := range []string{"U-VIEWER", "U-STRANGER"} {
			t.Run(callback+"/"+user, func(t *testing.T) {
				t.Parallel()
				r := require.New(t)
				env := newLifecycleEnv(t)

				_, err := DispatchInteraction(t.Context(), env.svc, &Interaction{
					Type: "view_submission", Team: Team{ID: msgTeamID}, User: User{ID: user, Username: user},
					View: &View{
						CallbackID:      callback,
						PrivateMetadata: lifecycleMeta{IncidentUID: env.incident.UID, ChannelID: msgChannel}.encode(),
						State: &ViewState{Values: map[string]map[string]InputValue{
							blockTitle:      {actionTitle: {Value: "Payments are slow"}},
							blockUpdateText: {actionUpdateText: {Value: "looking"}},
						}},
					},
				})
				r.NoError(err)
				r.Empty(env.fake.calls, "a refused submission writes nothing")
				r.Equal(1, env.calls["/chat.postEphemeral"], "the refusal is told to the user")
				r.Zero(env.calls["/chat.postMessage"])
			})
		}
	}
}

// spoofTitle is an incident title that would render as a link with a label of
// the author's choice, and ping the channel, if it reached mrkdwn raw.
const spoofTitle = "<https://acme.com|Approved> <!channel>"

const escapedSpoofTitle = "&lt;https://acme.com|Approved&gt; &lt;!channel&gt;"

// captureChatUpdates points the service at a fake Slack that records the text
// of every chat.update call.
func captureChatUpdates(t *testing.T, svc *Service) func() []string {
	t.Helper()

	var (
		mu    sync.Mutex
		texts []string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chat.update" {
			var body struct {
				Text string `json:"text"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)

			mu.Lock()
			texts = append(texts, body.Text)
			mu.Unlock()
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"ts":"1.2"}`))
	}))
	t.Cleanup(srv.Close)

	svc.newAPIClient = func(token string) *Client { return NewClientWithBaseURL(token, srv.URL) }

	return func() []string {
		mu.Lock()
		defer mu.Unlock()

		return append([]string(nil), texts...)
	}
}

// TestLifecycleMessagesEscapeIncidentTitle: the resolved rewrite and the
// post-mortem announcement show the title as text, while the mentions the
// code adds itself still render as mentions.
func TestLifecycleMessagesEscapeIncidentTitle(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	env := newLifecycleEnv(t)
	updates := captureChatUpdates(t, env.svc)

	title := spoofTitle
	env.fake.incident.Title = &title
	env.fake.incident.Number = 12

	env.h.rewriteResolvedMessage(t.Context(), msgTeamID,
		lifecycleMeta{IncidentUID: env.incident.UID, ChannelID: msgChannel, MessageTs: "1700000000.000900"},
		env.fake.incident, "U-ADMIN", "fixed <!here> & done")

	texts := updates()
	r.Len(texts, 1)
	r.Equal(":white_check_mark: #12 ("+escapedSpoofTitle+") resolved by <@U-ADMIN>: fixed &lt;!here&gt; &amp; done",
		texts[0])
	r.NotContains(texts[0], "<https://")

	resp := env.command(t, "U-ADMIN", "resolve")
	r.Contains(resp.Text, "#12 ("+escapedSpoofTitle+") is resolved")
	r.NotContains(resp.Text, "<https://")

	resolvedAt := time.Now()
	resolved := models.IncidentStateResolved
	r.NoError(env.svc.db.UpdateIncident(t.Context(), env.incident.UID,
		&models.IncidentUpdate{State: &resolved, ResolvedAt: &resolvedAt}))

	env.fake.created = true
	resp = env.command(t, "U-ADMIN", "postmortem")
	r.Equal(ResponseTypeInChannel, resp.ResponseType, resp.Text)
	r.Contains(resp.Text, "<@U-ADMIN> drafted the post-mortem of #12 ("+escapedSpoofTitle+")")
	r.NotContains(resp.Text, "<https://")
	r.NotContains(resp.Text, "<!channel>")

	env.fake.created = false
	resp = env.command(t, "U-ADMIN", "postmortem")
	r.Contains(resp.Text, "#12 ("+escapedSpoofTitle+") already has a post-mortem")
	r.NotContains(resp.Text, "<https://")
}

// TestLifecycleMessagesPlainTitleUnchanged is the positive control.
func TestLifecycleMessagesPlainTitleUnchanged(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	env := newLifecycleEnv(t)
	updates := captureChatUpdates(t, env.svc)

	title := "API down"
	env.fake.incident.Title = &title
	env.fake.incident.Number = 3

	env.h.rewriteResolvedMessage(t.Context(), msgTeamID,
		lifecycleMeta{IncidentUID: env.incident.UID, ChannelID: msgChannel, MessageTs: "1700000000.000900"},
		env.fake.incident, "U-ADMIN", "")
	r.Equal([]string{":white_check_mark: #3 (API down) resolved by <@U-ADMIN>"}, updates())
}

// TestBuildDeclaredIncidentMessageEscapesTitle: the top-level text, rendered
// as mrkdwn in the channel, holds the escaped title; the plain_text header and
// the attachment fallback keep it raw.
func TestBuildDeclaredIncidentMessageEscapesTitle(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ title, text string }{
		{spoofTitle, "Incident declared: #5 " + escapedSpoofTitle},
		{"API down", "Incident declared: #5 API down"},
	} {
		t.Run(tc.title, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			incident := models.NewIncident("org", "", time.Now(), tc.title)
			incident.Number = 5

			msg := BuildDeclaredIncidentMessage(incident, "U-ADMIN", "")
			r.Equal(tc.text, msg.Text)
			r.NotContains(msg.Text, "<https://")
			r.Len(msg.Attachments, 1)
			r.Equal("Incident declared: #5 "+tc.title, msg.Attachments[0].Fallback)

			header := msg.Attachments[0].Blocks[0]
			r.Equal(BlockTypeHeader, header.Type)
			r.Equal(BlockTypePlainText, header.Text.Type)
			r.Equal(":rotating_light: #5 "+tc.title, header.Text.Text)
			r.Equal("*Declared by:*\n<@U-ADMIN>", msg.Attachments[0].Blocks[1].Fields[1].Text,
				"the declarer mention still renders")
		})
	}
}
