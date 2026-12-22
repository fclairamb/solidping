package sealingswitch

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/i18n/recipient"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/sealing"
)

// Notifications of the switch (issue #1177 part C), to the org's owners and
// admins like the outdated-agent digest (part A). Per window and per org, at
// most three emails, counted in RegionWindow.EmailsSent:
//
//  1. 24 h after the window opened and still open: the agents to update and
//     the switch date;
//  2. 7 days before the switch date;
//  3. at the switch, when an agent is out of sync.
//
// Once per org (ParamKeyClassicNoticeSent), 24 h after the server first saw a
// classic shared region key or an agent that cannot convert on its own.

// Email variants of the agents-sealing-keys.html template.
const (
	VariantWindowOpen    = "window_open"
	VariantWindowClosing = "window_closing"
	VariantOutOfSync     = "out_of_sync"
	VariantClassicNotice = "classic_notice"
)

const (
	// firstEmailDelay is how long a window stays open before the first email.
	firstEmailDelay = 24 * time.Hour
	// closingEmailLead is how long before the switch date the second goes.
	closingEmailLead = 7 * 24 * time.Hour
	// classicNoticeDelay is how long after the first classic key the notice goes.
	classicNoticeDelay = 24 * time.Hour
)

// AgentRow is one agent an email lists.
type AgentRow struct {
	Name   string
	Region string
}

// EmailData is the agents-sealing-keys.html view model, without the org
// branding. The email preview builds its fixture through it too.
func EmailData(
	variant string, agents []AgentRow, regionKeys []string, switchAt time.Time, locationsURL string,
) map[string]any {
	items := make([]map[string]any, 0, len(agents))
	for i := range agents {
		items = append(items, map[string]any{"Name": agents[i].Name, "Region": agents[i].Region})
	}

	data := map[string]any{
		"Variant":       variant,
		"Agents":        items,
		"RegionKeys":    regionKeys,
		"RegionKeyList": strings.Join(regionKeys, ", "),
		"MinVersion":    agentcrypto.MinAgentVersion,
		"LocationsURL":  locationsURL,
	}

	if !switchAt.IsZero() {
		data["SwitchDate"] = switchAt.UTC().Format("2006-01-02")
	}

	return data
}

// Sweep is the hourly pass: it evaluates every open window (the 30-day
// deadline), sends the window emails that are due, and the once-per-org
// classic notice.
func (s *Service) Sweep(ctx context.Context) error {
	agents, err := s.db.ListAllAgents(ctx)
	if err != nil {
		return fmt.Errorf("list agents: %w", err)
	}

	byOrg := map[string][]*models.Agent{}

	for _, agent := range agents {
		if agent.IsSystem() || agent.OrgUID() == "" || agent.Status != models.AgentStatusActive {
			continue
		}

		byOrg[agent.OrgUID()] = append(byOrg[agent.OrgUID()], agent)
	}

	orgs := make([]string, 0, len(byOrg))
	for orgUID := range byOrg {
		orgs = append(orgs, orgUID)
	}

	sort.Strings(orgs)

	caps, err := s.capabilitiesByAgent(ctx)
	if err != nil {
		return err
	}

	for _, orgUID := range orgs {
		if err := s.sweepOrg(ctx, orgUID, byOrg[orgUID], caps); err != nil {
			s.logger.WarnContext(ctx, "Sealing switch sweep failed for an organization", "org", orgUID, "error", err)
		}
	}

	return nil
}

// sweepOrg is Sweep for one org.
func (s *Service) sweepOrg(ctx context.Context, orgUID string, agents []*models.Agent, caps map[string][]string) error {
	regionSet := map[string]struct{}{}
	for _, agent := range agents {
		regionSet[agent.Region] = struct{}{}
	}

	windows, err := sealing.RegionWindows(ctx, s.db, orgUID)
	if err != nil {
		return err
	}

	for region := range windows {
		regionSet[region] = struct{}{}
	}

	for region := range regionSet {
		if _, err := s.Evaluate(ctx, orgUID, region); err != nil {
			return err
		}
	}

	if err := s.sendWindowEmails(ctx, orgUID); err != nil {
		return err
	}

	return s.maybeClassicNotice(ctx, orgUID, agents, caps)
}

// sendWindowEmails sends the first and second emails of every open window
// that are due.
func (s *Service) sendWindowEmails(ctx context.Context, orgUID string) error {
	windows, err := sealing.RegionWindows(ctx, s.db, orgUID)
	if err != nil || len(windows) == 0 {
		return err
	}

	now := s.Now()
	changed := false

	for region := range windows {
		window := windows[region]
		switchAt := window.StartedAt.Add(s.Window)

		var variant string

		switch {
		case window.EmailsSent < 2 && !now.Before(switchAt.Add(-closingEmailLead)):
			variant = VariantWindowClosing
			window.EmailsSent = 2
		case window.EmailsSent < 1 && !now.Before(window.StartedAt.Add(firstEmailDelay)):
			variant = VariantWindowOpen
			window.EmailsSent = 1
		default:
			continue
		}

		pending, err := s.agentsWithoutHybridKey(ctx, orgUID, region)
		if err != nil {
			return err
		}

		s.sendEmail(ctx, orgUID, variant, pending, nil, switchAt)

		windows[region] = window
		changed = true
	}

	if !changed {
		return nil
	}

	return sealing.SetRegionWindows(ctx, s.db, orgUID, windows)
}

// agentsWithoutHybridKey lists the region's active agents with no hybrid key.
func (s *Service) agentsWithoutHybridKey(ctx context.Context, orgUID, region string) ([]AgentRow, error) {
	agents, err := s.db.ListActiveAgentsByRegion(ctx, orgUID, region)
	if err != nil {
		return nil, fmt.Errorf("list active agents for %s: %w", region, err)
	}

	var out []AgentRow

	for _, agent := range agents {
		if agent.HybridSealingKey() == "" {
			out = append(out, AgentRow{Name: agent.Name, Region: agent.Region})
		}
	}

	return out, nil
}

// sendOutOfSyncEmail is the third window email, at the switch.
func (s *Service) sendOutOfSyncEmail(ctx context.Context, orgUID, region string, outcome *Outcome) {
	agents, err := s.db.ListActiveAgentsByRegion(ctx, orgUID, region)
	if err != nil {
		s.logger.WarnContext(ctx, "Out of sync email: cannot list the agents", "org", orgUID, "error", err)

		return
	}

	var rows []AgentRow

	for _, agent := range agents {
		if slices.Contains(outcome.OutOfSync, agent.UID) {
			rows = append(rows, AgentRow{Name: agent.Name, Region: agent.Region})
		}
	}

	s.sendEmail(ctx, orgUID, VariantOutOfSync, rows, nil, s.Now())
}

// maybeClassicNotice sends the once-per-org notice 24 h after the server
// first saw a classic shared region key or an agent with a classic key that
// cannot convert on its own (no rotate-key capability: a read-only identity).
func (s *Service) maybeClassicNotice(
	ctx context.Context, orgUID string, agents []*models.Agent, caps map[string][]string,
) error {
	var stuck []AgentRow

	for _, agent := range agents {
		if agent.SealingKeyUpdateNeeded() && !slices.Contains(caps[agent.UID], agentcrypto.RotateKeyCapability) {
			stuck = append(stuck, AgentRow{Name: agent.Name, Region: agent.Region})
		}
	}

	keys, err := sealing.RegionKeys(ctx, s.db, orgUID)
	if err != nil {
		return err
	}

	var classicKeys []string

	for region := range keys {
		if models.IsClassicSealingKey(keys[region].Recipient) {
			classicKeys = append(classicKeys, region)
		}
	}

	sort.Strings(classicKeys)

	if len(stuck) == 0 && len(classicKeys) == 0 {
		return nil
	}

	notice, err := sealing.GetClassicNotice(ctx, s.db, orgUID)
	if err != nil {
		return err
	}

	now := s.Now()

	if notice == nil {
		return sealing.SetClassicNotice(ctx, s.db, orgUID, sealing.ClassicNotice{FirstSeenAt: now.UTC()})
	}

	if !notice.SentAt.IsZero() || now.Before(notice.FirstSeenAt.Add(classicNoticeDelay)) {
		return nil
	}

	s.sendEmail(ctx, orgUID, VariantClassicNotice, stuck, classicKeys, time.Time{})

	notice.SentAt = now.UTC()

	return sealing.SetClassicNotice(ctx, s.db, orgUID, *notice)
}

// capabilitiesByAgent maps each agent UID to its worker's capabilities.
func (s *Service) capabilitiesByAgent(ctx context.Context) (map[string][]string, error) {
	workers, err := s.db.ListWorkers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list workers: %w", err)
	}

	bySlug := make(map[string][]string, len(workers))
	for _, worker := range workers {
		bySlug[worker.Slug] = worker.Capabilities
	}

	agents, err := s.db.ListAllAgents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}

	out := make(map[string][]string, len(agents))
	for _, agent := range agents {
		out[agent.UID] = bySlug[agentcrypto.WorkerSlug(agent.UID)]
	}

	return out, nil
}

// sendEmail queues one email per org owner and admin.
func (s *Service) sendEmail(
	ctx context.Context, orgUID, variant string, agents []AgentRow, regionKeys []string, switchAt time.Time,
) {
	if s.jobs == nil {
		return
	}

	org, err := s.db.GetOrganization(ctx, orgUID)
	if err != nil || org == nil {
		s.logger.WarnContext(ctx, "Sealing key email: cannot load the organization", "org", orgUID, "error", err)

		return
	}

	members, err := s.db.ListMembersByOrg(ctx, orgUID)
	if err != nil {
		s.logger.WarnContext(ctx, "Sealing key email: cannot list the admins", "org", orgUID, "error", err)

		return
	}

	locationsURL := ""
	if base := strings.TrimSpace(s.baseURL); base != "" {
		locationsURL = fmt.Sprintf("%s%s/orgs/%s/organization/private-locations",
			strings.TrimRight(base, "/"), config.DashboardBasePath, org.Slug)
	}

	data := EmailData(variant, agents, regionKeys, switchAt, locationsURL)
	email.ApplyOrgBranding(data, org.Name, org.Slug, org.LogoURL)

	for _, member := range members {
		if !member.Role.AtLeast(models.MemberRoleAdmin) || member.User == nil ||
			!email.CanReceive(ctx, s.logger, member.User.Email,
				"template", email.TemplateAgentsSealingKeys, "org", orgUID) {
			continue
		}

		loc := recipient.ForUser(member.User)

		raw, err := json.Marshal(map[string]any{
			"to":           []string{member.User.Email},
			"template":     email.TemplateAgentsSealingKeys,
			"templateData": data,
			"locale":       loc.Lang(),
			"timezone":     loc.Timezone(),
		})
		if err != nil {
			s.logger.ErrorContext(ctx, "Sealing key email: cannot marshal", "error", err)

			return
		}

		if _, err := s.jobs.CreateJob(ctx, orgUID, string(jobdef.JobTypeEmail), raw, nil); err != nil {
			s.logger.ErrorContext(ctx, "Sealing key email: cannot enqueue", "org", orgUID, "error", err)
		}
	}
}
