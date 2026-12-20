# AI ops agents: shared knowledge and autonomy (industry scan, 2026-12)

Research behind spec `2026-12-11-10-ops-knowledge-and-agent-autonomy` (`specs/backlog/`). What the
"AI SRE" products do with (1) the knowledge an agent reads about a system and
(2) how far the agent may act on it. Read when changing that spec or positioning
SolidPing's AI features.

## Summary

Everyone converges on the same three layers, and SolidPing has none of the first
two yet:

1. **A human-written context document per scope**, loaded in full into every
   investigation. Kept small (one vendor caps it under 10 KB), describes the
   *why* (dependencies, constraints, configuration choices), not step-by-step
   commands.
2. **Runbooks and learned memory**, retrieved when the incident matches. Memory
   is learned from past incidents, scoped per service, and editable/redactable
   by humans.
3. **A remediation ladder** gated by an admin-written policy that names *both*
   the action and the resource: manual (copy the command) → one-click approve →
   autonomous within an allowlist. Every action, manual or automatic, lands in
   an audit log linked to the investigation.

Nobody lets the model decide its own autonomy: the policy is data an admin
writes, scoped to clusters/services/namespaces, and checked outside the model.

## Vendors

### PagerDuty (SRE Agent "Paige", Runbook Automation / Rundeck)
- Context: runbooks and SOPs (uploaded, or pulled from wiki/git), past and
  related incidents, change events, logs from connected observability tools.
- **Memory scoped to a service**: an incident playbook ("scratchpad") learned
  from past incidents, a human-supplied runbook, incident summaries written at
  resolution, a service profile (cloud, region, log queries). A Memory API lets
  humans view, update or **redact** memory; an "Update memory" button after
  resolution asks the agent to save what it learned.
- Deployed as a **virtual responder** inside schedules and escalation policies,
  investigating in parallel or before a human is paged.
- Admins set agent permissions and choose whether recommended remediations run
  automatically or wait for approval.
- Rundeck MCP server: the AI can run jobs; high-risk calls (deletes, ACL
  changes, credential regeneration) pause for a confirmation the assistant
  itself cannot answer, even when tool calls are auto-approved. Scope comes
  from the API token and ACLs; the server adds no permission.
- Sources: [docs](https://docs.pagerduty.com/ai-automation/advance/sre-agent),
  [Spring 26](https://www.pagerduty.com/blog/product/the-path-to-autonomous-operations-pagerduty-spring-26-release/),
  [Rundeck MCP](https://www.pagerduty.com/eng/bringing-ai-assistants-into-rundeck-what-the-mcp-server-actually-lets-you-do/).

### Datadog (Bits AI SRE + Bits Remediation)
- Three approval modes: **manual** (copy the command), **one-click** (Approve in
  the investigation or in Slack), **autonomous** (preview) when an *Allow
  guardrail* covers both the action and the target resource.
- Actions: code fix PRs, triage actions (tickets, pages, messages),
  infrastructure actions (roll back a deployment, reboot an instance).
- After the action, **verify resolution** against the monitor.
- Action History: every action with initiator, governing guardrail and link to
  the investigation.
- Source: [docs](https://docs.datadoghq.com/bits_ai/bits_ai_sre/remediate_issues/).

### Komodor (Klaudia)
- Four tiers: manual command, suggestion needing input, one-click fix,
  **autonomous** once an admin authorizes a self-healing policy.
- Policy = scope (clusters, namespaces, services) + allowed actions from a fixed
  whitelist (restart, scale, rollback, job rerun). Single-command actions only;
  multi-step fixes stay suggestions. Executes with platform or user RBAC: if the
  user lacks the permission, the action does not run.
- Knowledge: an **"organization blueprint"** (one human-written document, under
  10 KB, loaded in full in every session: dependencies, compliance boundaries,
  why things are configured that way), a knowledge base indexing runbooks and
  postmortems from wikis, and a **memory** learned from past investigations
  (failure correlations, fixes that worked, benign signals).
- Every action: self-healing events page, general audit log, and the affected
  resource's timeline.
- Sources: [self-healing](https://help.komodor.com/hc/en-us/articles/32313630528786-Self-Healing),
  [organizational knowledge](https://komodor.com/blog/contextualizing-ai-sre-how-klaudia-leverages-organizational-knowledge/),
  [memory](https://komodor.com/blog/klaudia-memory-launch/).

### incident.io (AI SRE)
- Investigates on alert: past incidents (reusable queries, commands, who to
  escalate to), recent code changes, Slack, dashboards. Recommends act-now vs
  defer, suggests commands and who to page, drafts the postmortem.
- Fix PRs only on a human request. No documented autonomous infrastructure
  action. Source: [page](https://incident.io/resolve-incidents-while-you-sleep).

### HolmesGPT (open source, CNCF)
- Read-only by default, respects RBAC. An optional remediation toolset (scale,
  rollback, edits) and PR mode are opt-in. Runbooks come from wikis.
- Source: [repo](https://github.com/HolmesGPT/holmesgpt).

### Keep (open-source AIOps / alert management)
- Alert correlation and YAML workflows triggered by alerts; an AI layer on top
  for correlation and summaries. A user who studied it for his own tool
  (user `14be0e2d`) found it a useful reference for escalation workflows.
- Source: [repo](https://github.com/keephq/keep).

### Service catalogs (OpsLevel and similar)
- One catalog record per service, read by humans in the UI and by agents over
  MCP: owner, on-call, dependencies, custom properties. No copy to drift.
- Source: [OpsLevel](https://www.opslevel.com/resources/richer-context-for-humans-and-ai-agents).

## Autonomy frameworks

- *Levels of Autonomy for AI Agents* (arXiv 2506.12469) defines levels by the
  **user's role**: operator, collaborator, consultant, **approver** (agent asks
  only for risky or prespecified situations), observer. The useful idea: the
  level is a property of the deployment, set from outside the agent, not
  something the agent claims. [paper](https://arxiv.org/pdf/2506.12469).
- Vendor ladders map cleanly onto it: manual ≈ operator, one-click ≈ approver
  per action, guardrail-allowed autonomous ≈ observer within a scope.

## What this means for SolidPing

- SolidPing already has the trigger (incident → A2A handoff), the read side
  (MCP `diagnose_check`, `get_incident`, `list_results`), the hierarchy (nested
  check groups, dependencies), rights (teams on groups) and the audit trail
  (events, incident timeline). The missing parts are the **context documents**,
  the **memory/runbooks**, and the **policy + approval broker**.
- Unlike the vendors above, SolidPing does not hold credentials to the
  customer's hosts and its deported agents can only run checks. So the policy is
  enforced **at the approval broker** (the agent must ask SolidPing before a
  non-read action and gets allowed / needs approval / denied), and enforceable
  execution only exists for actions SolidPing itself performs (a predefined
  HTTP call, later). That limit must be stated plainly in the docs.
