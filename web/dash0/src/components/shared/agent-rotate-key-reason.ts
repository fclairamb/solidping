import type { AgentInfo } from "@/api/hooks";

/** Why the "Rotate key" action is disabled for an agent (an i18n key under
 * org:privateLocations.rotateKey), or null when it is available. Mirrors the
 * API's 409 reasons (issue #1177 part B). */
export function rotateKeyDisabledReason(
  agent: Pick<AgentInfo, "status" | "online" | "canRotateKey" | "previousRecipientFingerprint">,
): "revoked" | "offline" | "cannotRotate" | "inProgress" | null {
  if (agent.status !== "active") return "revoked";
  if (!agent.online) return "offline";
  if (!agent.canRotateKey) return "cannotRotate";
  if (agent.previousRecipientFingerprint) return "inProgress";

  return null;
}
