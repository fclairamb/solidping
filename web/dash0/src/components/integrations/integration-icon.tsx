import i18n from "@/i18n";
import {
  Bell,
  BellRing,
  Boxes,
  Hash,
  Mail,
  MessageCircle,
  MessageCircleDashed,
  MessageSquare,
  MessageSquareText,
  MessagesSquare,
  MonitorSmartphone,
  Phone,
  RadioTower,
  Router,
  Send,
  Siren,
  Smartphone,
  Users,
  Webhook,
  Bot,
  Sparkles,
  ScrollText,
  ServerCog,
} from "lucide-react";
import type { ConnectionType } from "@/api/hooks";

interface IntegrationIconProps {
  type: ConnectionType;
  className?: string;
}

const ICONS: Record<ConnectionType, typeof Webhook> = {
  slack: MessagesSquare,
  "slack-webhook": MessagesSquare,
  discord: MessageCircle,
  webhook: Webhook,
  email: Mail,
  googlechat: MessageSquare,
  mattermost: Hash,
  msteams: Users,
  "msteams-bot": Bot,
  "telegram-bot": Send,
  ntfy: Bell,
  gotify: Bell,
  waha: MessageCircleDashed,
  mqtt: RadioTower,
  matrix: MessageSquareText,
  zulip: Hash,
  pagerduty: Siren,
  pushover: Bell,
  freebox: Router,
  webpush: BellRing,
  kubernetes: Boxes,
  twilio: Phone,
  smsfactor: Smartphone,
  a2a: Sparkles,
  "otlp-logs": ScrollText,
  syslog: ServerCog,
};

export function IntegrationIcon({ type, className }: IntegrationIconProps) {
  const Icon = ICONS[type] ?? Webhook;
  return <Icon className={className} aria-hidden="true" />;
}

export function integrationIconComponent(type: ConnectionType) {
  return ICONS[type] ?? Webhook;
}

/** A channel label that is an ordinary word rather than a brand, in the UI
 * language. A plain function (not a hook) like the rest of this module, so it
 * reads the shared i18n instance. */
function channelLabel(key: string): string {
  return i18n.t(`integrations:channelLabels.${key}`);
}

export function integrationLabel(type: ConnectionType): string {
  switch (type) {
    case "slack":
      return "Slack";
    case "slack-webhook":
      return "Slack (webhook)";
    case "discord":
      return "Discord";
    case "webhook":
      return "Webhook";
    case "email":
      return channelLabel("email");
    case "googlechat":
      return "Google Chat";
    case "mattermost":
      return "Mattermost";
    case "msteams":
      return "Teams (webhook)";
    case "msteams-bot":
      return "Teams (bot)";
    case "telegram-bot":
      return i18n.t("common:channels.telegram-bot");
    case "ntfy":
      return "ntfy";
    case "gotify":
      return "Gotify";
    case "waha":
      return "WAHA";
    case "mqtt":
      return "MQTT";
    case "matrix":
      return "Matrix";
    case "zulip":
      return "Zulip";
    case "pagerduty":
      return "PagerDuty";
    case "pushover":
      return "Pushover";
    case "freebox":
      return "Freebox";
    case "webpush":
      return channelLabel("webpush");
    case "kubernetes":
      return "Kubernetes";
    case "twilio":
      return "Twilio (SMS / Voice)";
    case "smsfactor":
      return "SMS Factor (SMS)";
    case "a2a":
      return "AI agent (A2A)";
    case "otlp-logs":
      return "OpenTelemetry (OTLP logs)";
    case "syslog":
      return "Syslog (TCP / TLS)";
    default:
      // A ConnectionType without a case above fails the build here. At runtime,
      // a type newer than this bundle still shows its raw name.
      return type satisfies never;
  }
}

/**
 * Icons for the **direct channels** — the per-user contact types that page a
 * person rather than an org connection (`email`, `phone`, `whatsapp`,
 * `telegram`, `slack_user`, `webpush`).
 *
 * They live here, next to the connection-type icons, so one file answers "what
 * does channel X look like" for every channel SolidPing can deliver on. They
 * are deliberately a separate map: a direct channel is NOT a ConnectionType —
 * there is no `telegram` integration row to configure, only an instance-level
 * bot and a per-user connected chat.
 */
const DIRECT_CHANNEL_ICONS: Record<string, typeof Webhook> = {
  email: Mail,
  phone: Phone,
  whatsapp: MessageCircle,
  telegram: Send,
  slack_user: MessageSquare,
  discord: MessagesSquare,
  webpush: MonitorSmartphone,
};

/** Returns the icon component for a direct-channel contact type. */
export function directChannelIconComponent(contactType: string) {
  return DIRECT_CHANNEL_ICONS[contactType] ?? BellRing;
}

/** Renders the icon for a direct-channel contact type. */
export function DirectChannelIcon({
  type,
  className,
}: {
  type: string;
  className?: string;
}) {
  const Icon = DIRECT_CHANNEL_ICONS[type] ?? BellRing;

  return <Icon className={className} aria-hidden="true" />;
}

/**
 * Brand-correct label for a direct-channel contact type. Exists for the same
 * reason channel-labels.ts does: CSS `capitalize` would render "Whatsapp".
 */
export function directChannelLabel(contactType: string): string {
  switch (contactType) {
    case "email":
      return channelLabel("email");
    case "phone":
      return channelLabel("phone");
    case "whatsapp":
      return "WhatsApp";
    case "telegram":
      return "Telegram";
    case "slack_user":
      return channelLabel("slackDm");
    case "discord":
      return channelLabel("discordDm");
    case "webpush":
      return channelLabel("webpush");
    default:
      return contactType;
  }
}
