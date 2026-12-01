import type { ConnectionType } from "@/api/hooks";

export interface ChatWebhookMatch {
  native: ConnectionType;
  label: string;
}

/**
 * Detects a chat webhook URL (Discord, Slack, Teams) that has a native
 * integration. A generic webhook posted there always fails, so the form
 * steers the user to the native type. Mirrors the backend check.
 */
export function detectChatWebhookUrl(raw: string): ChatWebhookMatch | null {
  let parsed: URL;
  try {
    parsed = new URL(raw.trim());
  } catch {
    return null;
  }
  if (parsed.protocol !== "https:") return null;
  const host = parsed.hostname.toLowerCase();
  if (
    (host === "discord.com" ||
      host === "discordapp.com" ||
      host === "ptb.discord.com" ||
      host === "canary.discord.com") &&
    parsed.pathname.startsWith("/api/webhooks/")
  ) {
    return { native: "discord", label: "Discord" };
  }
  if (host === "hooks.slack.com") {
    return { native: "slack-webhook", label: "Slack" };
  }
  if (
    host.endsWith(".webhook.office.com") ||
    host.endsWith(".logic.azure.com") ||
    host.endsWith(".powerplatform.com")
  ) {
    return { native: "msteams", label: "Microsoft Teams" };
  }
  return null;
}
