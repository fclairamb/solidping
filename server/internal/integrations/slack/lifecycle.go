package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/identitylink"
)

// The incident lifecycle from Slack (spec 2026-11-29-04): declare, resolve,
// post a status update and draft the post-mortem, from `/solidping`
// subcommands, the incident message's buttons, a global shortcut and their
// modals. Every one of them acts as the SolidPing user the Slack account is
// linked to, with that user's role: an unlinked or read-only Slack user gets
// an ephemeral refusal, never a silent success.

// Action, callback and block identifiers.
const (
	ActionResolveIncident = "resolve_incident"
	ActionPostUpdate      = "post_update_incident"
	// ActionDeclareIncident is the global shortcut's callback id.
	ActionDeclareIncident = "declare_incident"

	callbackResolveModal = "resolve_incident_modal"
	callbackUpdateModal  = "post_update_modal"
	callbackDeclareModal = "declare_incident_modal"

	blockNote        = "note_block"
	actionNote       = "note_input"
	blockStatus      = "status_block"
	actionStatus     = "status_input"
	blockUpdateText  = "update_block"
	actionUpdateText = "update_input"
	blockTitle       = "title_block"
	actionTitle      = "title_input"
	blockSeverity    = "severity_block"
	actionSeverity   = "severity_input"
	blockCheck       = "check_block"
	actionCheck      = "check_input"
	blockDescription = "description_block"
	actionDesc       = "description_input"

	cmdResolve    = "resolve"
	cmdDeclare    = "declare"
	cmdUpdate     = "update"
	cmdPostmortem = "postmortem"

	colorResolved = "#36a64f"
	colorDeclared = "#E01E5A"
)

// The usage lines shown on a malformed command.
const (
	resolveUsage    = "*Usage:* `/solidping resolve [#N] [note]`"
	updateUsage     = "*Usage:* `/solidping update [#N] [investigating|identified|monitoring] <text>`"
	postmortemUsage = "*Usage:* `/solidping postmortem [#N]`"
)

// lifecycleMeta is the private_metadata a lifecycle modal carries from the
// click that opened it to its submission.
type lifecycleMeta struct {
	IncidentUID string `json:"incidentUid,omitempty"`
	ChannelID   string `json:"channelId,omitempty"`
	MessageTs   string `json:"messageTs,omitempty"`
}

func (m lifecycleMeta) encode() string {
	raw, _ := json.Marshal(m) //nolint:errchkjson // three strings always marshal

	return string(raw)
}

func decodeLifecycleMeta(raw string) lifecycleMeta {
	var meta lifecycleMeta

	_ = json.Unmarshal([]byte(raw), &meta)

	return meta
}

// slackWriter resolves the workspace's connection and the SolidPing user the
// Slack user is linked to, and checks that user may write in the org. The
// refusal, when non-nil, is the ephemeral reply to send instead.
func (h *Handler) slackWriter(
	ctx context.Context, teamID, slackUserID, slackUsername string,
) (*models.Integration, models.ChatActor, *MessageResponse) {
	return h.slackMember(ctx, teamID, slackUserID, slackUsername, models.MemberRoleUser, "change incidents")
}

// slackMember resolves the workspace's connection and the SolidPing user the
// Slack user is linked to, and checks that user is a joined member of the org
// with at least minRole. action completes the role refusal ("ask an admin for
// the `user` role to <action>"). The refusal, when non-nil, is the ephemeral
// reply to send instead.
func (h *Handler) slackMember(
	ctx context.Context, teamID, slackUserID, slackUsername string, minRole models.MemberRole, action string,
) (*models.Integration, models.ChatActor, *MessageResponse) {
	conn, err := h.svc.GetConnectionByTeamID(ctx, teamID)
	if err != nil || conn == nil {
		return nil, models.ChatActor{}, ephemeral(
			"This Slack workspace is not connected to SolidPing. Please reconnect the app.")
	}

	actor := models.ChatActor{SlackUserID: slackUserID, SlackUsername: slackUsername, SlackTeamID: teamID}

	userUID := identitylink.SlackUserToMember(ctx, h.svc.db, conn, slackUserID)
	if userUID == "" {
		return conn, actor, ephemeral(fmt.Sprintf(
			":lock: Your Slack account is not linked to a SolidPing user, so SolidPing cannot act on your behalf. "+
				"Add your Slack account in %s, then try again.",
			h.dashLink(ctx, conn.OrganizationUID, "/account/notifications", "Account → Notifications")))
	}

	switch err := h.svc.requireChatMember(ctx, conn.OrganizationUID, userUID, minRole); {
	case errors.Is(err, ErrChatRoleTooLow):
		member, _ := h.svc.db.GetMemberByUserAndOrg(ctx, userUID, conn.OrganizationUID)

		role := models.MemberRole("")
		if member != nil {
			role = member.Role
		}

		if minRole == models.MemberRoleUser {
			return conn, actor, ephemeral(fmt.Sprintf(
				":lock: Your SolidPing role (%s) is read-only: ask an admin for the `%s` role to %s.",
				role, minRole, action))
		}

		return conn, actor, ephemeral(fmt.Sprintf(
			":lock: Your SolidPing role (%s) is not enough: ask an admin for the `%s` role to %s.",
			role, minRole, action))
	case err != nil:
		return conn, actor, ephemeral(":lock: Your SolidPing account is not a member of this organization.")
	}

	actor.UserUID = userUID

	return conn, actor, nil
}

// dashLink renders a Slack link into the dashboard of the org, or the bare
// label when no base URL is configured.
func (h *Handler) dashLink(ctx context.Context, orgUID, path, label string) string {
	url := h.dashURL(ctx, orgUID, path)
	if url == "" {
		return label
	}

	return fmt.Sprintf("<%s|%s>", url, label)
}

func (h *Handler) dashURL(ctx context.Context, orgUID, path string) string {
	if h.svc.cfg == nil || h.svc.cfg.Server.BaseURL == "" {
		return ""
	}

	org, err := h.svc.db.GetOrganization(ctx, orgUID)
	if err != nil || org == nil {
		return ""
	}

	return strings.TrimRight(h.svc.cfg.Server.BaseURL, "/") + config.DashboardBasePath + "/orgs/" + org.Slug + path
}

func incidentPath(incident *models.Incident) string {
	return "/incidents/" + incident.UID
}

// IncidentActionButtons is the actions block of an incident message. Before
// acknowledgment it offers acknowledge, "I'm unavailable" and escalate; once
// acknowledged, resolve. "Post update" is always there.
func IncidentActionButtons(incidentUID string, acknowledged bool) Block {
	elements := make([]any, 0, 4)

	if acknowledged {
		elements = append(elements, Element{
			Type: BlockTypeButton, ActionID: ActionResolveIncident, Value: incidentUID, Style: ButtonStylePrimary,
			Text: &Text{Type: BlockTypePlainText, Text: "Resolve", Emoji: true},
		})
	} else {
		elements = append(elements,
			Element{
				Type: BlockTypeButton, ActionID: "acknowledge_incident", Value: incidentUID, Style: ButtonStylePrimary,
				Text: &Text{Type: BlockTypePlainText, Text: "Acknowledge", Emoji: true},
			},
			Element{
				Type: BlockTypeButton, ActionID: "unavailable_incident", Value: incidentUID,
				Text: &Text{Type: BlockTypePlainText, Text: "I'm unavailable", Emoji: true},
			},
			Element{
				Type: BlockTypeButton, ActionID: "escalate_incident", Value: incidentUID, Style: "danger",
				Text: &Text{Type: BlockTypePlainText, Text: "Escalate", Emoji: true},
			},
		)
	}

	elements = append(elements, Element{
		Type: BlockTypeButton, ActionID: ActionPostUpdate, Value: incidentUID,
		Text: &Text{Type: BlockTypePlainText, Text: "Post update", Emoji: true},
	})

	return Block{Type: "actions", BlockID: "incident_actions", Elements: elements}
}

// interactionChannelAndTs returns where the clicked message lives.
func interactionChannelAndTs(interaction *Interaction) (string, string) {
	channel := interaction.Channel.ID
	if channel == "" {
		channel = interaction.Container.ChannelID
	}

	ts := interaction.Container.MessageTs
	if interaction.Message != nil && interaction.Message.Ts != "" {
		ts = interaction.Message.Ts
	}

	return channel, ts
}

// --- Resolve -----------------------------------------------------------------

// handleResolveButton opens the resolve modal for the clicked incident.
func (h *Handler) handleResolveButton(
	ctx context.Context, interaction *Interaction, action *InteractionAction,
) (*MessageResponse, error) {
	if refusal := h.refuseWriter(ctx, interaction); refusal != nil {
		return refusal, nil
	}

	channel, ts := interactionChannelAndTs(interaction)
	meta := lifecycleMeta{IncidentUID: action.Value, ChannelID: channel, MessageTs: ts}

	return h.openModal(ctx, interaction, &ModalView{
		Type:            ViewTypeModal,
		Title:           Text{Type: BlockTypePlainText, Text: "Resolve incident"},
		Submit:          &Text{Type: BlockTypePlainText, Text: "Resolve"},
		Close:           &Text{Type: BlockTypePlainText, Text: textCancel},
		CallbackID:      callbackResolveModal,
		PrivateMetadata: meta.encode(),
		Blocks: []Block{
			optionalTextInput(blockNote, actionNote, "Resolution note (optional)", true),
		},
	})
}

// refuseWriter returns the refusal for a button press by a user who may not
// write, or nil.
func (h *Handler) refuseWriter(ctx context.Context, interaction *Interaction) *MessageResponse {
	_, _, refusal := h.slackWriter(ctx, interaction.Team.ID, interaction.User.ID, interaction.User.Username)

	return refusal
}

func (h *Handler) openModal(ctx context.Context, interaction *Interaction, modal *ModalView) (*MessageResponse, error) {
	client, err := h.svc.GetClient(ctx, interaction.Team.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to get client: %w", err)
	}

	if err := client.OpenModal(ctx, interaction.TriggerID, modal); err != nil {
		return nil, fmt.Errorf("failed to open modal: %w", err)
	}

	return &MessageResponse{}, nil
}

// handleResolveSubmission resolves the incident from the resolve modal and
// rewrites the incident message to "Resolved by @x".
func (h *Handler) handleResolveSubmission(ctx context.Context, interaction *Interaction) (*MessageResponse, error) {
	meta := decodeLifecycleMeta(interaction.View.PrivateMetadata)
	note := viewValue(interaction.View, blockNote, actionNote)

	incident, msg := h.resolveAs(ctx, interaction.Team.ID, interaction.User.ID, interaction.User.Username,
		meta.IncidentUID, note)

	if incident != nil && meta.ChannelID != "" && meta.MessageTs != "" {
		h.rewriteResolvedMessage(ctx, interaction.Team.ID, meta, incident, interaction.User.ID, note)
	}

	h.tellUser(ctx, interaction.Team.ID, meta.ChannelID, interaction.User.ID, msg)

	return &MessageResponse{}, nil
}

// resolveAs runs a resolve as the linked user. Returns the resolved incident
// (nil on refusal or failure) and the reply for the user.
func (h *Handler) resolveAs(
	ctx context.Context, teamID, slackUserID, slackUsername, incidentUID, note string,
) (*models.Incident, *MessageResponse) {
	conn, actor, refusal := h.slackWriter(ctx, teamID, slackUserID, slackUsername)
	if refusal != nil {
		return nil, refusal
	}

	incident, err := h.svc.incidentsService.ResolveIncidentFromSlack(
		ctx, conn.OrganizationUID, incidentUID, actor, note)
	if err != nil {
		slog.WarnContext(ctx, "Failed to resolve incident from Slack", "incident_uid", incidentUID, "error", err)

		return nil, ephemeral("Could not resolve the incident: " + err.Error())
	}

	return incident, ephemeral(fmt.Sprintf(":white_check_mark: %s is resolved.", incidentLabel(incident)))
}

func (h *Handler) rewriteResolvedMessage(
	ctx context.Context, teamID string, meta lifecycleMeta, incident *models.Incident, slackUserID, note string,
) {
	client, err := h.svc.GetClient(ctx, teamID)
	if err != nil {
		return
	}

	text := fmt.Sprintf(":white_check_mark: %s resolved by <@%s>", incidentLabel(incident), slackUserID)
	if strings.TrimSpace(note) != "" {
		text += ": " + slackEscape(note)
	}

	if err := client.UpdateMessage(ctx, UpdateMessageOptions{
		Channel: meta.ChannelID, TS: meta.MessageTs,
		Message: &MessageResponse{
			Text: text,
			Attachments: []Attachment{{Color: colorResolved, Fallback: text, Blocks: []Block{
				{Type: BlockTypeSection, Text: &Text{Type: BlockTypeMrkdwn, Text: text}},
			}}},
		},
	}); err != nil {
		slog.WarnContext(ctx, "Failed to rewrite the resolved incident message", "error", err)
	}
}

// tellUser posts an ephemeral reply to a modal submitter, who has no
// response_url to answer on.
func (h *Handler) tellUser(ctx context.Context, teamID, channelID, slackUserID string, msg *MessageResponse) {
	if msg == nil {
		return
	}

	client, err := h.svc.GetClient(ctx, teamID)
	if err != nil {
		return
	}

	channel := channelID
	if channel == "" {
		channel = slackUserID
	}

	if err := client.PostEphemeral(ctx, channel, slackUserID, msg); err != nil {
		slog.WarnContext(ctx, "Failed to send the Slack lifecycle reply", "error", err)
	}
}

// handleResolveCommand implements `/solidping resolve [#N] [note]`.
func (h *Handler) handleResolveCommand(ctx context.Context, cmd *Command) (*MessageResponse, error) {
	ref, note := parseCommentArgs(cmd.Text)

	incident, problem := h.commandIncident(ctx, cmd, ref, resolveUsage, false)
	if problem != nil {
		return problem, nil
	}

	_, msg := h.resolveAs(ctx, cmd.TeamID, cmd.UserID, cmd.UserName, incident.UID, note)

	return msg, nil
}

// commandIncident resolves the incident a lifecycle command targets: `#N`, or
// the one active incident tracked in this channel (the newest resolved one
// for a post-mortem).
func (h *Handler) commandIncident(
	ctx context.Context, cmd *Command, ref, usage string, resolved bool,
) (*models.Incident, *MessageResponse) {
	conn, err := h.svc.GetConnectionByTeamID(ctx, cmd.TeamID)
	if err != nil || conn == nil {
		return nil, ephemeral("This Slack workspace is not connected to SolidPing. Please reconnect the app.")
	}

	if ref != "" {
		incident, problem := h.incidentByRef(ctx, conn.OrganizationUID, ref)
		if problem != "" {
			return nil, ephemeral(problem)
		}

		return incident, nil
	}

	if resolved {
		candidates := h.resolvedChannelIncidents(ctx, conn.OrganizationUID, cmd.TeamID, cmd.ChannelID)
		if len(candidates) == 0 {
			return nil, ephemeral("No resolved SolidPing incident is tracked in this channel. Name one:\n" + usage)
		}

		return candidates[0], nil
	}

	candidates := h.activeChannelIncidents(ctx, conn.OrganizationUID, cmd.TeamID, cmd.ChannelID)

	switch len(candidates) {
	case 0:
		return nil, ephemeral("No active SolidPing incident is tracked in this channel. Name one explicitly:\n" + usage)
	case 1:
		return candidates[0], nil
	default:
		return nil, ephemeral(fmt.Sprintf(
			"Several active incidents are tracked in this channel — say which one:\n%s\n\n%s",
			strings.Join(candidateLines(candidates), "\n"), usage))
	}
}

// resolvedChannelIncidents lists the resolved incidents tracked in a channel,
// most recently resolved first.
func (h *Handler) resolvedChannelIncidents(
	ctx context.Context, orgUID, teamID, channelID string,
) []*models.Incident {
	prefix := reverseThreadStatePrefix + teamID + "/" + channelID + "/"

	entries, err := h.svc.db.ListStateEntries(ctx, nil, prefix)
	if err != nil {
		return nil
	}

	seen := map[string]bool{}
	out := make([]*models.Incident, 0, len(entries))

	for _, entry := range entries {
		if entry.Value == nil {
			continue
		}

		incidentUID, _ := (*entry.Value)[ThreadIncidentUIDKey].(string)
		entryOrgUID, _ := (*entry.Value)[ThreadOrgUIDKey].(string)

		if incidentUID == "" || entryOrgUID != orgUID || seen[incidentUID] {
			continue
		}

		seen[incidentUID] = true

		incident, incErr := h.svc.db.GetIncident(ctx, orgUID, incidentUID)
		if incErr != nil || incident == nil || incident.State != models.IncidentStateResolved {
			continue
		}

		out = append(out, incident)
	}

	sort.SliceStable(out, func(i, j int) bool {
		return resolvedAt(out[i]).After(resolvedAt(out[j]))
	})

	return out
}

func resolvedAt(incident *models.Incident) time.Time {
	if incident.ResolvedAt != nil {
		return *incident.ResolvedAt
	}

	return incident.StartedAt
}

// --- Update ------------------------------------------------------------------

// handlePostUpdateButton opens the "Post update" modal.
func (h *Handler) handlePostUpdateButton(
	ctx context.Context, interaction *Interaction, action *InteractionAction,
) (*MessageResponse, error) {
	if refusal := h.refuseWriter(ctx, interaction); refusal != nil {
		return refusal, nil
	}

	channel, ts := interactionChannelAndTs(interaction)
	meta := lifecycleMeta{IncidentUID: action.Value, ChannelID: channel, MessageTs: ts}

	return h.openModal(ctx, interaction, &ModalView{
		Type:            ViewTypeModal,
		Title:           Text{Type: BlockTypePlainText, Text: "Post an update"},
		Submit:          &Text{Type: BlockTypePlainText, Text: "Post"},
		Close:           &Text{Type: BlockTypePlainText, Text: textCancel},
		CallbackID:      callbackUpdateModal,
		PrivateMetadata: meta.encode(),
		Blocks: []Block{
			staticSelect(blockStatus, actionStatus, "Status", []string{"investigating", "identified", "monitoring"}),
			optionalTextInput(blockUpdateText, actionUpdateText, "Update", false),
		},
	})
}

// handleUpdateSubmission posts the update from the modal.
func (h *Handler) handleUpdateSubmission(ctx context.Context, interaction *Interaction) (*MessageResponse, error) {
	meta := decodeLifecycleMeta(interaction.View.PrivateMetadata)
	status := viewSelected(interaction.View, blockStatus, actionStatus)
	text := viewValue(interaction.View, blockUpdateText, actionUpdateText)

	msg := h.updateAs(ctx, interaction.Team.ID, interaction.User.ID, interaction.User.Username,
		meta.IncidentUID, status, text)

	h.tellUser(ctx, interaction.Team.ID, meta.ChannelID, interaction.User.ID, msg)

	return &MessageResponse{}, nil
}

// updateAs posts a status update as the linked user and says where it went.
func (h *Handler) updateAs(
	ctx context.Context, teamID, slackUserID, slackUsername, incidentUID, status, text string,
) *MessageResponse {
	conn, actor, refusal := h.slackWriter(ctx, teamID, slackUserID, slackUsername)
	if refusal != nil {
		return refusal
	}

	_, pages, err := h.svc.incidentsService.PostIncidentUpdateFromSlack(
		ctx, conn.OrganizationUID, incidentUID, actor, status, text)
	if err != nil {
		return ephemeral("Could not post the update: " + err.Error())
	}

	where := "the incident timeline and its channels"
	if len(pages) > 0 {
		where += ", and the status page" + plural(len(pages)) + " " + strings.Join(quoteAll(pages), ", ")
	}

	return ephemeral(":mega: Update posted to " + where + ".")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}

	return "s"
}

func quoteAll(names []string) []string {
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = "*" + slackEscape(name) + "*"
	}

	return out
}

// handleUpdateCommand implements `/solidping update [#N] [status] <text>`.
func (h *Handler) handleUpdateCommand(ctx context.Context, cmd *Command) (*MessageResponse, error) {
	ref, rest := parseCommentArgs(cmd.Text)
	status, text := parseUpdateStatus(rest)

	if text == "" {
		return ephemeral(updateUsage), nil
	}

	incident, problem := h.commandIncident(ctx, cmd, ref, updateUsage, false)
	if problem != nil {
		return problem, nil
	}

	return h.updateAs(ctx, cmd.TeamID, cmd.UserID, cmd.UserName, incident.UID, status, text), nil
}

// parseUpdateStatus splits a leading status word off the update text:
// "identified bad deploy" -> ("identified", "bad deploy"). Without one the
// status is empty (investigating).
func parseUpdateStatus(raw string) (string, string) {
	head, tail := splitFirstWord(strings.TrimSpace(raw))
	switch strings.ToLower(strings.TrimSuffix(head, ":")) {
	case "investigating", "identified", "monitoring":
		return strings.ToLower(strings.TrimSuffix(head, ":")), tail
	default:
		return "", strings.TrimSpace(raw)
	}
}

// --- Post-mortem -------------------------------------------------------------

// handlePostmortemCommand implements `/solidping postmortem [#N]`: drafts the
// post-mortem of a resolved incident, or links the existing one.
func (h *Handler) handlePostmortemCommand(ctx context.Context, cmd *Command) (*MessageResponse, error) {
	ref, _ := parseCommentArgs(cmd.Text)

	incident, problem := h.commandIncident(ctx, cmd, ref, postmortemUsage, true)
	if problem != nil {
		return problem, nil
	}

	conn, actor, refusal := h.slackWriter(ctx, cmd.TeamID, cmd.UserID, cmd.UserName)
	if refusal != nil {
		return refusal, nil
	}

	drafted, created, err := h.svc.incidentsService.DraftPostmortemFromSlack(
		ctx, conn.OrganizationUID, incident.UID, actor)
	if err != nil {
		return ephemeral("Could not draft the post-mortem: " + err.Error()), nil //nolint:nilerr // the failure is the reply
	}

	link := h.dashLink(ctx, conn.OrganizationUID, incidentPath(drafted)+"?tab=postmortem", "open it in SolidPing")
	if !created {
		return ephemeral(fmt.Sprintf(":memo: %s already has a post-mortem: %s.", incidentLabel(drafted), link)), nil
	}

	// A new draft is news for the channel: say so in public, with a summary
	// and the link.
	return &MessageResponse{
		ResponseType: ResponseTypeInChannel,
		Text: fmt.Sprintf(
			":memo: <@%s> drafted the post-mortem of %s%s from its timeline. "+
				"Root cause, impact and action items are still to be written: %s.",
			cmd.UserID, incidentLabel(drafted), openFor(drafted), link),
	}, nil
}

// openFor renders " (open for 1h 32m)" for a resolved incident, "" otherwise.
func openFor(incident *models.Incident) string {
	if incident.ResolvedAt == nil {
		return ""
	}

	elapsed := incident.ResolvedAt.Sub(incident.StartedAt).Round(time.Minute)
	if elapsed < time.Minute {
		return " (open for less than a minute)"
	}

	hours := int(elapsed / time.Hour)
	minutes := int((elapsed % time.Hour) / time.Minute)

	if hours > 0 {
		return fmt.Sprintf(" (open for %dh %dm)", hours, minutes)
	}

	return fmt.Sprintf(" (open for %dm)", minutes)
}

// --- Declare -----------------------------------------------------------------

// handleDeclareCommand implements `/solidping declare [title]`: opens the
// declare modal, prefilled with the title.
func (h *Handler) handleDeclareCommand(ctx context.Context, cmd *Command) (*MessageResponse, error) {
	if _, _, refusal := h.slackWriter(ctx, cmd.TeamID, cmd.UserID, cmd.UserName); refusal != nil {
		return refusal, nil
	}

	if cmd.TriggerID == "" {
		return ephemeral("Slack did not send a trigger to open the form. Try again."), nil
	}

	client, err := h.svc.GetClient(ctx, cmd.TeamID)
	if err != nil {
		return ephemeral( //nolint:nilerr // the failure is the reply
			"This Slack workspace is not connected to SolidPing. Please reconnect the app."), nil
	}

	if err := client.OpenModal(ctx, cmd.TriggerID, declareModal(cmd.ChannelID, cmd.Text)); err != nil {
		slog.WarnContext(ctx, "Failed to open the declare modal", "error", err)

		return ephemeral("Could not open the declare form: " + err.Error()), nil
	}

	return &MessageResponse{}, nil
}

// handleDeclareShortcut opens the declare modal from the global shortcut.
// There is no channel: the incident message goes to the workspace's default
// channel.
func (h *Handler) handleDeclareShortcut(ctx context.Context, interaction *Interaction) (*MessageResponse, error) {
	if refusal := h.refuseWriter(ctx, interaction); refusal != nil {
		h.tellUser(ctx, interaction.Team.ID, "", interaction.User.ID, refusal)

		return &MessageResponse{}, nil
	}

	return h.openModal(ctx, interaction, declareModal("", ""))
}

func declareModal(channelID, title string) *ModalView {
	titleInput := optionalTextInput(blockTitle, actionTitle, "What is happening?", false)
	if element, ok := titleInput.Elements[0].(Element); ok && strings.TrimSpace(title) != "" {
		titleInput.Elements[0] = inputWithInitial{Element: element, InitialValue: strings.TrimSpace(title)}
	}

	return &ModalView{
		Type:            ViewTypeModal,
		Title:           Text{Type: BlockTypePlainText, Text: "Declare an incident"},
		Submit:          &Text{Type: BlockTypePlainText, Text: "Declare"},
		Close:           &Text{Type: BlockTypePlainText, Text: textCancel},
		CallbackID:      callbackDeclareModal,
		PrivateMetadata: lifecycleMeta{ChannelID: channelID}.encode(),
		Blocks: []Block{
			titleInput,
			staticSelect(blockSeverity, actionSeverity, "Severity", []string{"major", "critical", "minor"}),
			optionalTextInput(blockCheck, actionCheck, "Check or check group slug (optional)", true),
			optionalTextInput(blockDescription, actionDesc, "Description (optional)", true),
		},
	}
}

// handleDeclareSubmission declares the incident and posts its message, with
// the action buttons, in the channel the declaration came from.
func (h *Handler) handleDeclareSubmission(ctx context.Context, interaction *Interaction) (*MessageResponse, error) {
	meta := decodeLifecycleMeta(interaction.View.PrivateMetadata)

	conn, actor, refusal := h.slackWriter(ctx, interaction.Team.ID, interaction.User.ID, interaction.User.Username)
	if refusal != nil {
		h.tellUser(ctx, interaction.Team.ID, meta.ChannelID, interaction.User.ID, refusal)

		return &MessageResponse{}, nil
	}

	channel := meta.ChannelID
	if channel == "" {
		if settings, err := models.SlackSettingsFromJSONMap(conn.Settings); err == nil {
			channel = settings.ChannelID
		}
	}

	title := viewValue(interaction.View, blockTitle, actionTitle)
	severity := viewSelected(interaction.View, blockSeverity, actionSeverity)
	check := viewValue(interaction.View, blockCheck, actionCheck)
	description := viewValue(interaction.View, blockDescription, actionDesc)

	incident, err := h.svc.incidentsService.DeclareIncidentFromSlack(
		ctx, conn.OrganizationUID, actor, title, severity, description, check,
		func(ctx context.Context, incident *models.Incident) {
			h.postDeclaredMessage(ctx, conn, channel, incident, interaction.User.ID)
		})
	if err != nil {
		h.tellUser(ctx, interaction.Team.ID, meta.ChannelID, interaction.User.ID,
			ephemeral("Could not declare the incident: "+err.Error()))

		return &MessageResponse{}, nil //nolint:nilerr // the user was told; Slack wants an empty ack
	}

	slog.InfoContext(ctx, "Incident declared from Slack",
		"incident_uid", incident.UID, "slack_user_id", interaction.User.ID)

	return &MessageResponse{}, nil
}

// postDeclaredMessage posts the declared incident's message and records its
// thread both ways, so the Slack notification sender threads under it (and
// does not post it a second time) and `/solidping resolve` in this channel
// finds it.
func (h *Handler) postDeclaredMessage(
	ctx context.Context, conn *models.Integration, channel string, incident *models.Incident, slackUserID string,
) {
	if channel == "" {
		return
	}

	settings, err := models.SlackSettingsFromJSONMap(conn.Settings)
	if err != nil {
		return
	}

	client, err := h.svc.GetClient(ctx, settings.TeamID)
	if err != nil {
		return
	}

	result, err := client.PostMessage(ctx, PostMessageOptions{
		Channel: channel,
		Message: BuildDeclaredIncidentMessage(incident, slackUserID,
			h.dashURL(ctx, incident.OrganizationUID, incidentPath(incident))),
	})
	if err != nil {
		slog.WarnContext(ctx, "Failed to post the declared incident message", "channel", channel, "error", err)

		return
	}

	posted := result.Channel
	if posted == "" {
		posted = channel
	}

	threadKey := "incidents/" + incident.UID + "/slack/thread"
	if err := h.svc.db.SetStateEntry(ctx, &incident.OrganizationUID, threadKey, &models.JSONMap{
		"channel_id": posted, "message_id": result.TS, "thread_ts": result.TS,
	}, nil); err != nil {
		slog.WarnContext(ctx, "Failed to store the declared incident thread", "error", err)
	}

	if err := h.svc.db.SetStateEntry(ctx, nil, ReverseThreadStateKey(settings.TeamID, posted, result.TS),
		&models.JSONMap{ThreadIncidentUIDKey: incident.UID, ThreadOrgUIDKey: incident.OrganizationUID}, nil); err != nil {
		slog.WarnContext(ctx, "Failed to store the declared incident reverse thread", "error", err)
	}
}

// BuildDeclaredIncidentMessage renders a declared incident's channel message.
func BuildDeclaredIncidentMessage(incident *models.Incident, declarerSlackID, dashboardURL string) *MessageResponse {
	title := "Declared incident"
	if incident.Title != nil && *incident.Title != "" {
		title = *incident.Title
	}

	ref := ""
	if incident.Number > 0 {
		ref = fmt.Sprintf("#%d ", incident.Number)
	}

	severity, _ := incident.Details["severity"].(string)
	if severity == "" {
		severity = "major"
	}

	fields := []Text{
		{Type: BlockTypeMrkdwn, Text: "*Severity:*\n" + severity},
		{Type: BlockTypeMrkdwn, Text: fmt.Sprintf("*Declared by:*\n<@%s>", declarerSlackID)},
	}

	blocks := []Block{
		{Type: BlockTypeHeader, Text: &Text{Type: BlockTypePlainText, Text: ":rotating_light: " + ref + title, Emoji: true}},
		{Type: BlockTypeSection, Fields: fields},
	}

	if incident.Description != nil && *incident.Description != "" {
		blocks = append(blocks, Block{
			Type: BlockTypeSection, Text: &Text{Type: BlockTypeMrkdwn, Text: slackEscape(*incident.Description)},
		})
	}

	blocks = append(blocks, IncidentActionButtons(incident.UID, false))

	if dashboardURL != "" {
		blocks = append(blocks, Block{Type: BlockTypeContext, Elements: []any{
			ContextElement{Type: BlockTypeMrkdwn, Text: fmt.Sprintf("<%s|:warning: Open in SolidPing>", dashboardURL)},
		}})
	}

	// The top-level text is rendered as mrkdwn in the channel, so it carries
	// the escaped title; the attachment fallback is plain text and stays raw.
	fallback := fmt.Sprintf("Incident declared: %s%s", ref, title)

	return &MessageResponse{
		Text:        slackEscape(fallback),
		Attachments: []Attachment{{Color: colorDeclared, Fallback: fallback, Blocks: blocks}},
	}
}

// --- Modal helpers -----------------------------------------------------------

// inputWithInitial is a plain_text_input with a prefilled value.
type inputWithInitial struct {
	Element

	InitialValue string `json:"initial_value,omitempty"` //nolint:tagliatelle // Slack's field name
}

// optionalTextInput builds an input block holding a plain-text input (see
// Block.MarshalJSON for how an input block is serialized).
func optionalTextInput(blockID, actionID, label string, optional bool) Block {
	return Block{
		Type: BlockTypeInput, BlockID: blockID, Text: &Text{Type: BlockTypePlainText, Text: label},
		Elements: []any{Element{Type: ElementPlainTextInput, ActionID: actionID}},
		Optional: optional,
	}
}

// staticSelect builds an input block with a static select, the first option
// preselected.
func staticSelect(blockID, actionID, label string, values []string) Block {
	options := make([]Option, len(values))
	for i, v := range values {
		options[i] = Option{Text: Text{Type: BlockTypePlainText, Text: v}, Value: v}
	}

	return Block{
		Type: BlockTypeInput, BlockID: blockID, Text: &Text{Type: BlockTypePlainText, Text: label},
		Elements: []any{selectElement{
			Type: "static_select", ActionID: actionID, Options: options, InitialOption: &options[0],
		}},
	}
}

// selectElement is a static_select element.
type selectElement struct {
	Type          string   `json:"type"`
	ActionID      string   `json:"action_id"` //nolint:tagliatelle // Slack's field name
	Options       []Option `json:"options"`
	InitialOption *Option  `json:"initial_option,omitempty"` //nolint:tagliatelle // Slack's field name
}

func viewValue(view *View, blockID, actionID string) string {
	if view == nil || view.State == nil {
		return ""
	}

	return strings.TrimSpace(view.State.Values[blockID][actionID].Value)
}

func viewSelected(view *View, blockID, actionID string) string {
	if view == nil || view.State == nil {
		return ""
	}

	if option := view.State.Values[blockID][actionID].SelectedOption; option != nil {
		return option.Value
	}

	return ""
}
