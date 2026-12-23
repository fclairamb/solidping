package jobtypes

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/i18n/recipient"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/version"
)

const (
	// agentOutdatedSweepInterval is how often the sweep runs.
	agentOutdatedSweepInterval = time.Hour
	// agentOutdatedEmailAfter is how long an agent must have been outdated
	// before the org's admins are mailed: time for the agent to upgrade itself.
	agentOutdatedEmailAfter = 24 * time.Hour
	// agentOutdatedEmailSeenWithin is how recently an agent must have been seen
	// to be worth mailing about: a dead machine is not a call to action.
	agentOutdatedEmailSeenWithin = 7 * 24 * time.Hour

	// ParamKeyOutdatedEmailMinVersion is the org parameter holding the minimum
	// agent version the org was last mailed about: the once-per-org-and-minimum
	// dedup of the digest.
	ParamKeyOutdatedEmailMinVersion = "agents.outdated_email_min_version"

	reasonBelowMinimum = "below_minimum"
)

// AgentOutdatedSweepJobDefinition is the factory for the outdated-agent sweep.
type AgentOutdatedSweepJobDefinition struct{}

// Type returns the job type.
func (d *AgentOutdatedSweepJobDefinition) Type() jobdef.JobType {
	return jobdef.JobTypeAgentOutdatedSweep
}

// CreateJobRun builds an executable instance.
func (d *AgentOutdatedSweepJobDefinition) CreateJobRun(config json.RawMessage) (jobdef.JobRunner, error) {
	if len(config) > 0 {
		var ignored struct{}
		if err := json.Unmarshal(config, &ignored); err != nil {
			return nil, err
		}
	}

	return &AgentOutdatedSweepJobRun{serverVersion: func() string { return version.Get().Version }}, nil
}

// AgentOutdatedSweepJobRun is the runtime state of one sweep.
type AgentOutdatedSweepJobRun struct {
	// serverVersion is the server's own version; a dev server flags nothing.
	serverVersion func() string
}

// outdatedAgent is one org agent found outdated by the sweep.
type outdatedAgent struct {
	agent  *models.Agent
	worker *models.Worker
}

// Run applies the outdated state to every active org agent, writes the
// agent.outdated events, mails the orgs due a digest, then reschedules itself.
func (r *AgentOutdatedSweepJobRun) Run(ctx context.Context, jctx *jobdef.JobContext) error {
	if jctx.DBService == nil {
		jctx.Logger.InfoContext(ctx, "Skipping agent outdated sweep (database service not available)")

		return nil
	}

	agentList, err := jctx.DBService.ListAllAgents(ctx)
	if err != nil {
		return jobdef.NewRetryableError(fmt.Errorf("list agents: %w", err))
	}

	workers, err := jctx.DBService.ListWorkers(ctx)
	if err != nil {
		return jobdef.NewRetryableError(fmt.Errorf("list workers: %w", err))
	}

	bySlug := make(map[string]*models.Worker, len(workers))
	for _, worker := range workers {
		bySlug[worker.Slug] = worker
	}

	now := jctx.ClockNow()
	byOrg := map[string][]outdatedAgent{}

	for _, agent := range agentList {
		worker := bySlug[agentcrypto.WorkerSlug(agent.UID)]
		if agent.IsSystem() || agent.OrgUID() == "" || agent.Status != models.AgentStatusActive || worker == nil ||
			!agent.Can(models.CapabilityServerVersion) {
			continue
		}

		if r.sweepAgent(ctx, jctx, agent, worker, now) {
			byOrg[agent.OrgUID()] = append(byOrg[agent.OrgUID()], outdatedAgent{agent: agent, worker: worker})
		}
	}

	for orgUID, outdated := range byOrg {
		r.mailOrg(ctx, jctx, orgUID, outdated, now)
	}

	r.rescheduleSelf(ctx, jctx)

	return nil
}

// sweepAgent maintains one agent's outdated_since clock and its event, and
// reports whether the agent is outdated.
func (r *AgentOutdatedSweepJobRun) sweepAgent(
	ctx context.Context, jctx *jobdef.JobContext, agent *models.Agent, worker *models.Worker, now time.Time,
) bool {
	log := jctx.Logger
	db := jctx.DBService.DB()

	reported := ""
	if worker.Version != nil {
		reported = *worker.Version
	}

	if !agentcrypto.AgentOutdatedAgainst(reported, r.serverVersion()) {
		if worker.OutdatedSince != nil {
			if _, err := db.NewUpdate().Model((*models.Worker)(nil)).
				Set("outdated_since = NULL").Where("uid = ?", worker.UID).Exec(ctx); err != nil {
				log.WarnContext(ctx, "Failed to clear outdated_since", "agent", agent.UID, "error", err)
			}
		}

		return false
	}

	if worker.OutdatedSince == nil {
		worker.OutdatedSince = &now

		if _, err := db.NewUpdate().Model((*models.Worker)(nil)).
			Set("outdated_since = ?", now).Where("uid = ?", worker.UID).Exec(ctx); err != nil {
			log.WarnContext(ctx, "Failed to set outdated_since", "agent", agent.UID, "error", err)
		}
	}

	if worker.OutdatedEventMinVersion == nil || *worker.OutdatedEventMinVersion != agentcrypto.MinAgentVersion {
		// Claim the event atomically: replicas racing on the same agent write one.
		claimed, err := db.NewUpdate().Model((*models.Worker)(nil)).
			Set("outdated_event_min_version = ?", agentcrypto.MinAgentVersion).
			Where("uid = ?", worker.UID).
			Where("(outdated_event_min_version IS NULL OR outdated_event_min_version <> ?)",
				agentcrypto.MinAgentVersion).
			Exec(ctx)
		if err != nil {
			log.WarnContext(ctx, "Failed to record the agent.outdated event", "agent", agent.UID, "error", err)

			return true
		}

		if n, rowsErr := claimed.RowsAffected(); rowsErr == nil && n > 0 {
			audit.Record(ctx, jctx.DBService, agent.OrgUID(), models.EventTypeAgentOutdated,
				audit.Target{Type: "agent", UID: agent.UID, Name: agent.Name},
				models.JSONMap{
					"agent":       agent.Name,
					"version":     reported,
					"min_version": agentcrypto.MinAgentVersion,
					"reason":      reasonBelowMinimum,
				})
		}
	}

	return true
}

// dueForDigest keeps the agents outdated for 24 h and seen in the last 7 days.
func dueForDigest(outdated []outdatedAgent, now time.Time) []outdatedAgent {
	due := make([]outdatedAgent, 0, len(outdated))

	for _, entry := range outdated {
		since, seen := entry.worker.OutdatedSince, entry.agent.LastSeenAt
		if since != nil && !since.After(now.Add(-agentOutdatedEmailAfter)) &&
			seen != nil && !seen.Before(now.Add(-agentOutdatedEmailSeenWithin)) {
			due = append(due, entry)
		}
	}

	return due
}

// mailOrg sends the org's admins one digest when an agent has been outdated for
// 24 h and was seen in the last 7 days, once per minimum version.
func (r *AgentOutdatedSweepJobRun) mailOrg(
	ctx context.Context, jctx *jobdef.JobContext, orgUID string, outdated []outdatedAgent, now time.Time,
) {
	log := jctx.Logger

	due := dueForDigest(outdated, now)
	if len(due) == 0 || jctx.Services == nil || jctx.Services.Jobs == nil {
		return
	}

	param, err := jctx.DBService.GetOrgParameter(ctx, orgUID, ParamKeyOutdatedEmailMinVersion)
	if err != nil {
		log.WarnContext(ctx, "Outdated agents digest: cannot read the org parameter", "orgUID", orgUID, "error", err)

		return
	}

	if param != nil && param.Value[models.ParameterValueKey] == agentcrypto.MinAgentVersion {
		return
	}

	org, err := jctx.DBService.GetOrganization(ctx, orgUID)
	if err != nil || org == nil {
		log.WarnContext(ctx, "Outdated agents digest: cannot load the organization", "orgUID", orgUID, "error", err)

		return
	}

	members, err := jctx.DBService.ListMembersByOrg(ctx, orgUID)
	if err != nil {
		log.WarnContext(ctx, "Outdated agents digest: cannot list the admins", "orgUID", orgUID, "error", err)

		return
	}

	locationsURL := ""
	if base := strings.TrimSpace(appBaseURL(jctx)); base != "" {
		locationsURL = fmt.Sprintf("%s%s/orgs/%s/organization/private-locations",
			strings.TrimRight(base, "/"), config.DashboardBasePath, org.Slug)
	}

	data := AgentsBelowMinimumEmailData(digestRows(due), agentcrypto.MinAgentVersion, locationsURL)
	email.ApplyOrgBranding(data, org.Name, org.Slug, org.LogoURL)

	for _, member := range members {
		if member.Role.AtLeast(models.MemberRoleAdmin) && member.User != nil {
			enqueueDigest(ctx, jctx, orgUID, member.User, data)
		}
	}

	if err := jctx.DBService.SetOrgParameter(
		ctx, orgUID, ParamKeyOutdatedEmailMinVersion, agentcrypto.MinAgentVersion, false,
	); err != nil {
		log.WarnContext(ctx, "Outdated agents digest: cannot record the notice", "orgUID", orgUID, "error", err)
	}
}

// digestRows is the digest's agent list.
func digestRows(due []outdatedAgent) []AgentBelowMinimumRow {
	rows := make([]AgentBelowMinimumRow, 0, len(due))

	for _, entry := range due {
		row := AgentBelowMinimumRow{Name: entry.agent.Name, Region: entry.agent.Region}
		if entry.worker.Version != nil {
			row.Version = *entry.worker.Version
		}

		rows = append(rows, row)
	}

	return rows
}

// enqueueDigest queues one email job for an admin, in their language and zone.
func enqueueDigest(
	ctx context.Context, jctx *jobdef.JobContext, orgUID string, admin *models.User, data map[string]any,
) {
	if !email.CanReceive(ctx, jctx.Logger, admin.Email,
		"template", email.TemplateAgentsBelowMinimum, "orgUID", orgUID) {
		return
	}

	loc := recipient.ForUser(admin)

	raw, err := json.Marshal(EmailJobConfig{
		To:           []string{admin.Email},
		Template:     email.TemplateAgentsBelowMinimum,
		TemplateData: data,
		Locale:       loc.Lang(),
		Timezone:     loc.Timezone(),
	})
	if err != nil {
		jctx.Logger.ErrorContext(ctx, "Outdated agents digest: cannot marshal the email", "error", err)

		return
	}

	if _, err := jctx.Services.Jobs.CreateJob(ctx, orgUID, string(jobdef.JobTypeEmail), raw, nil); err != nil {
		jctx.Logger.ErrorContext(ctx, "Outdated agents digest: cannot enqueue the email", "orgUID", orgUID, "error", err)
	}
}

// AgentBelowMinimumRow is one agent listed by the digest email.
type AgentBelowMinimumRow struct {
	Name    string
	Region  string
	Version string
}

// AgentsBelowMinimumEmailData is the agents-below-minimum.html view model,
// without the org branding. The email preview builds its fixture through it
// too.
func AgentsBelowMinimumEmailData(rows []AgentBelowMinimumRow, minVersion, locationsURL string) map[string]any {
	items := make([]map[string]any, 0, len(rows))

	for i := range rows {
		reported := rows[i].Version
		if reported == "" {
			reported = "?"
		}

		items = append(items, map[string]any{"Name": rows[i].Name, "Region": rows[i].Region, "Version": reported})
	}

	return map[string]any{
		"Agents":       items,
		"Count":        len(items),
		"MinVersion":   minVersion,
		"LocationsURL": locationsURL,
	}
}

func (r *AgentOutdatedSweepJobRun) rescheduleSelf(ctx context.Context, jctx *jobdef.JobContext) {
	if jctx.Services == nil || jctx.Services.Jobs == nil {
		return
	}

	scheduledAt := time.Now().Add(agentOutdatedSweepInterval)

	if _, err := jctx.Services.Jobs.CreateJob(
		ctx, "", string(jobdef.JobTypeAgentOutdatedSweep), nil, &jobsvc.JobOptions{ScheduledAt: &scheduledAt},
	); err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to reschedule agent outdated sweep", "error", err)
	}
}
