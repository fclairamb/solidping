/**
 * Knowledge API (spec 2026-12-11-11): the context and notes humans write about
 * the organization, a check group or a check, and the effective context an
 * agent reads. Split out of `hooks.ts` like `support.ts`.
 */
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "./client";

export type KnowledgeScopeType = "org" | "group" | "check";
export type KnowledgeKind = "context" | "note" | "runbook";
export type KnowledgeStatus = "active" | "archived";

export interface KnowledgeFields {
  owner?: string;
  access?: string;
  logs?: string;
  criticality?: "low" | "medium" | "high" | "critical";
}

/** When a runbook applies (spec 2026-12-11-12): every key given must match. */
export interface KnowledgeTrigger {
  checkTypes?: string[];
  failureReasonContains?: string[];
  labels?: string[];
  on?: "incident" | "degraded" | "any";
}

export interface KnowledgeEntry {
  uid: string;
  scopeType: KnowledgeScopeType;
  scopeUid?: string;
  kind: KnowledgeKind;
  title?: string;
  body: string;
  fields?: KnowledgeFields;
  trigger?: KnowledgeTrigger;
  status: KnowledgeStatus;
  /** "agent" for a note an AI agent wrote. */
  authorType: string;
  authorUid?: string;
  authorName?: string;
  validatedAt?: string;
  /** An AI agent wrote it and no person validated it yet. */
  unverified?: boolean;
  version: number;
  canEdit: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface KnowledgeList {
  data: KnowledgeEntry[];
  canEdit?: boolean;
  readOnlyReason?: string;
}

export interface KnowledgeVersion {
  version: number;
  current: boolean;
  title?: string;
  body: string;
  fields?: KnowledgeFields;
  authorName?: string;
  createdAt: string;
}

export interface KnowledgeContext {
  markdown: string;
  budgetBytes: number;
  truncated: string[];
  sources: { uid: string; scopeType: KnowledgeScopeType; scopeUid?: string; kind: KnowledgeKind; title?: string }[];
}

export interface KnowledgeScope {
  scopeType: KnowledgeScopeType;
  scopeUid?: string;
}

function scopeQuery(scope: KnowledgeScope): string {
  const params = new URLSearchParams({ scopeType: scope.scopeType });
  if (scope.scopeUid) params.set("scopeUid", scope.scopeUid);
  return params.toString();
}

const knowledgeKey = (org: string) => ["knowledge", org];

export function useKnowledge(org: string, scope: KnowledgeScope) {
  return useQuery({
    queryKey: [...knowledgeKey(org), scope.scopeType, scope.scopeUid ?? ""],
    queryFn: () => apiFetch<KnowledgeList>(`/api/v1/orgs/${org}/knowledge?${scopeQuery(scope)}`),
    enabled: !!org && (scope.scopeType === "org" || !!scope.scopeUid),
  });
}

export function useKnowledgeVersions(org: string, uid: string | undefined) {
  return useQuery({
    queryKey: [...knowledgeKey(org), "versions", uid],
    queryFn: () => apiFetch<{ data: KnowledgeVersion[] }>(`/api/v1/orgs/${org}/knowledge/${uid}/versions`),
    enabled: !!org && !!uid,
  });
}

export function useCheckContext(org: string, checkUid: string) {
  return useQuery({
    queryKey: [...knowledgeKey(org), "check-context", checkUid],
    queryFn: () => apiFetch<KnowledgeContext>(`/api/v1/orgs/${org}/checks/${checkUid}/context`),
    enabled: !!org && !!checkUid,
  });
}

export interface KnowledgeWrite {
  title?: string;
  body?: string;
  fields?: KnowledgeFields;
  trigger?: KnowledgeTrigger;
  status?: KnowledgeStatus;
}

/**
 * The notes AI agents wrote that no person validated yet (spec
 * 2026-12-11-12), of one scope or of the whole organization.
 */
export function useToValidate(org: string, scope?: KnowledgeScope) {
  const query = new URLSearchParams({ unvalidated: "true" });
  if (scope) {
    query.set("scopeType", scope.scopeType);
    if (scope.scopeUid) query.set("scopeUid", scope.scopeUid);
  }
  return useQuery({
    queryKey: [...knowledgeKey(org), "to-validate", scope?.scopeType ?? "", scope?.scopeUid ?? ""],
    queryFn: () => apiFetch<KnowledgeList>(`/api/v1/orgs/${org}/knowledge?${query.toString()}`),
    enabled: !!org && (!scope || scope.scopeType === "org" || !!scope.scopeUid),
  });
}

/** The notes AI agents wrote while an incident was open. */
export function useIncidentAgentNotes(org: string, incidentUid: string) {
  return useQuery({
    queryKey: [...knowledgeKey(org), "incident-notes", incidentUid],
    queryFn: () =>
      apiFetch<KnowledgeList>(
        `/api/v1/orgs/${org}/knowledge?incidentUid=${encodeURIComponent(incidentUid)}`,
      ),
    enabled: !!org && !!incidentUid,
  });
}

export interface TriggerMatches {
  data: { uid: string; name: string; slug?: string; type: string }[];
  total: number;
}

/** The checks of a scope a runbook trigger matches today. */
export function useTriggerMatches(org: string, scope: KnowledgeScope, trigger: KnowledgeTrigger) {
  return useQuery({
    queryKey: [...knowledgeKey(org), "trigger-matches", scope.scopeType, scope.scopeUid ?? "", trigger],
    queryFn: () =>
      apiFetch<TriggerMatches>(`/api/v1/orgs/${org}/knowledge/trigger-matches`, {
        method: "POST",
        body: JSON.stringify({ ...scope, trigger }),
      }),
    enabled: !!org,
  });
}

/** Create (no uid) or update (uid) an entry, revert, or delete. */
export function useKnowledgeMutations(org: string) {
  const qc = useQueryClient();
  const onSuccess = () => qc.invalidateQueries({ queryKey: knowledgeKey(org) });

  const create = useMutation({
    mutationFn: (req: KnowledgeScope & KnowledgeWrite & { kind: KnowledgeKind }) =>
      apiFetch<KnowledgeEntry>(`/api/v1/orgs/${org}/knowledge`, {
        method: "POST",
        body: JSON.stringify(req),
      }),
    onSuccess,
  });

  const update = useMutation({
    mutationFn: ({ uid, ...req }: KnowledgeWrite & { uid: string }) =>
      apiFetch<KnowledgeEntry>(`/api/v1/orgs/${org}/knowledge/${uid}`, {
        method: "PATCH",
        body: JSON.stringify(req),
      }),
    onSuccess,
  });

  const revert = useMutation({
    mutationFn: ({ uid, version }: { uid: string; version: number }) =>
      apiFetch<KnowledgeEntry>(`/api/v1/orgs/${org}/knowledge/${uid}/revert`, {
        method: "POST",
        body: JSON.stringify({ version }),
      }),
    onSuccess,
  });

  const remove = useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/knowledge/${uid}`, { method: "DELETE" }),
    onSuccess,
  });

  const validate = useMutation({
    mutationFn: (uid: string) =>
      apiFetch<KnowledgeEntry>(`/api/v1/orgs/${org}/knowledge/${uid}/validate`, { method: "POST" }),
    onSuccess,
  });

  return { create, update, revert, remove, validate };
}
