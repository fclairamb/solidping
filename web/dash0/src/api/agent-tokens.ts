/**
 * The MCP tokens of an AI agent (A2A) integration (spec 2026-12-11-12): its
 * own identity, "AI agent (A2A): <name>", which reads through MCP and writes
 * notes. Admin only.
 */
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "./client";

export interface AgentToken {
  uid: string;
  name: string;
  createdAt: string;
  lastActiveAt?: string;
}

export interface AgentTokenList {
  data: AgentToken[];
  agentName?: string;
  mcpUrl: string;
}

export interface CreatedAgentToken {
  uid: string;
  name: string;
  token: string;
  scopes: string[];
  mcpUrl: string;
  createdAt: string;
}

const key = (org: string, integrationUid: string) => ["agent-tokens", org, integrationUid];

export function useAgentTokens(org: string, integrationUid: string) {
  return useQuery({
    queryKey: key(org, integrationUid),
    queryFn: () =>
      apiFetch<AgentTokenList>(`/api/v1/orgs/${org}/integrations/${integrationUid}/agent-tokens`),
    enabled: !!org && !!integrationUid,
  });
}

export function useAgentTokenMutations(org: string, integrationUid: string) {
  const qc = useQueryClient();
  const onSuccess = () => qc.invalidateQueries({ queryKey: key(org, integrationUid) });

  const create = useMutation({
    mutationFn: (name?: string) =>
      apiFetch<CreatedAgentToken>(`/api/v1/orgs/${org}/integrations/${integrationUid}/agent-tokens`, {
        method: "POST",
        body: JSON.stringify({ name: name ?? "" }),
      }),
    onSuccess,
  });

  const revoke = useMutation({
    mutationFn: (tokenUid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/integrations/${integrationUid}/agent-tokens/${tokenUid}`, {
        method: "DELETE",
      }),
    onSuccess,
  });

  return { create, revoke };
}
