/**
 * Knowledge API (spec 2026-12-11-11): the context and notes humans write about
 * the organization, a check group or a check, and the effective context an
 * agent reads. Split out of `hooks.ts` like `support.ts`.
 */
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "./client";

export type KnowledgeScopeType = "org" | "group" | "check";
export type KnowledgeKind = "context" | "note";
export type KnowledgeStatus = "active" | "archived";

export interface KnowledgeFields {
  owner?: string;
  access?: string;
  logs?: string;
  criticality?: "low" | "medium" | "high" | "critical";
}

export interface KnowledgeEntry {
  uid: string;
  scopeType: KnowledgeScopeType;
  scopeUid?: string;
  kind: KnowledgeKind;
  title?: string;
  body: string;
  fields?: KnowledgeFields;
  status: KnowledgeStatus;
  authorType: string;
  authorUid?: string;
  authorName?: string;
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
  status?: KnowledgeStatus;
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

  return { create, update, revert, remove };
}
