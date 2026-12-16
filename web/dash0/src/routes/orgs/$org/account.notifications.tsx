import { useEffect, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { useAuth } from "@/contexts/AuthContext";
import { createFileRoute, Link } from "@tanstack/react-router";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Badge } from "@/components/ui/badge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Switch } from "@/components/ui/switch";
import {
  AlertCircle,
  Mail,
  MessageCircle,
  MessageSquare,
  MessagesSquare,
  MonitorSmartphone,
  Phone,
  ShieldCheck,
  Trash2,
  Send,
  Loader2,
  X,
} from "lucide-react";
import { toast } from "sonner";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { WebPushEnableButton } from "@/components/notifications/WebPushEnableButton";
import { deriveDeviceLabel } from "@/lib/browser-detection";
import { contactCanTest } from "@/lib/notifications";
import {
  useNotificationRoutes,
  useCreateNotificationContact,
  useDeleteNotificationContact,
  usePatchNotificationRoute,
  useTestNotificationRoute,
  useVerifyContact,
  useConfirmVerifyContact,
  useCreateTelegramLink,
  useConnectDiscord,
  useCreateDiscordLink,
  useIntegrations,
  type NotificationRoute,
  type SlackSuggestion,
  type SlackMentionIdentity,
  type DiscordSuggestion,
  type DiscordMentionIdentity,
} from "@/api/hooks";
import {
  useDiscordBotEnabled,
  useTelegramEnabled,
  useTelegramLoginEnabled,
  useWhatsAppEnabled,
} from "@/api/public-config";
import {
  DirectChannelIcon,
  directChannelLabel,
} from "@/components/integrations/integration-icon";
import { useWebPushMigration } from "@/hooks/useWebPushMigration";
import { useQuery } from "@tanstack/react-query";
import { ApiError, apiFetch } from "@/api/client";
import { ReauthPasswordDialog, SignInAgainAlert } from "@/components/security/reauth";
import { isReauthRequired } from "@/components/security/reauth-errors";

export const Route = createFileRoute("/orgs/$org/account/notifications")({
  component: NotificationsPage,
});

// Icons and labels for the direct channels come from the shared
// integration-icon module, so one file stays the answer to "what does channel X
// look like" across the dashboard.
function contactTypeIcon(type: string) {
  return <DirectChannelIcon type={type} className="h-4 w-4" />;
}

const contactTypeLabel = directChannelLabel;

/**
 * Code round-trip dialog shared by the phone (SMS) and WhatsApp contact types.
 * Only the copy differs: an SMS text vs a WhatsApp authentication template, so
 * the strings are keyed off `contactType` rather than duplicating the dialog.
 */
function VerifyPhoneDialog({
  org,
  contactUid,
  contactType,
  phone,
  open,
  onOpenChange,
  onVerified,
}: {
  org: string;
  contactUid: string;
  contactType: string;
  phone: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onVerified: () => void;
}) {
  const { t } = useTranslation("account");
  const verify = useVerifyContact(org);
  const confirm = useConfirmVerifyContact(org);
  const [code, setCode] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [sent, setSent] = useState(false);
  const copyPrefix =
    contactType === "whatsapp"
      ? "notifications.whatsapp.verify"
      : contactType === "email"
        ? "notifications.email.verify"
        : "notifications.verify";

  const sendCode = async () => {
    setError(null);
    try {
      await verify.mutateAsync(contactUid);
      setSent(true);
      toast.success(t("notifications.verify.codeSent"));
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t("notifications.verify.sendFailed"));
    }
  };

  const handleConfirm = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    try {
      await confirm.mutateAsync({ contactUid, code: code.trim() });
      toast.success(t(`${copyPrefix}.verified`));
      onVerified();
      onOpenChange(false);
      setCode("");
      setSent(false);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t("notifications.verify.incorrectCode"));
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent data-testid="verify-phone-dialog">
        <DialogHeader>
          <DialogTitle>{t(`${copyPrefix}.dialogTitle`)}</DialogTitle>
          <DialogDescription data-testid="verify-phone-description">
            {t(`${copyPrefix}.dialogDescription`, { phone })}
          </DialogDescription>
        </DialogHeader>

        {error && (
          <Alert variant="destructive">
            <AlertCircle className="h-4 w-4" />
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}

        {!sent ? (
          <Button
            onClick={sendCode}
            disabled={verify.isPending}
            data-testid="verify-send-code"
          >
            {verify.isPending ? (
              <Loader2 className="h-4 w-4 animate-spin mr-2" />
            ) : (
              <Send className="h-4 w-4 mr-2" />
            )}
            {t("notifications.verify.sendCode")}
          </Button>
        ) : (
          <form onSubmit={handleConfirm} className="space-y-3">
            <Input
              inputMode="numeric"
              maxLength={6}
              placeholder="000000"
              className="font-mono"
              value={code}
              onChange={(e) => setCode(e.target.value.replace(/\D/g, ""))}
              data-testid="verify-code-input"
            />
            <DialogFooter className="gap-2 sm:gap-0">
              <Button
                type="button"
                variant="outline"
                onClick={sendCode}
                disabled={verify.isPending}
                data-testid="verify-resend-code"
              >
                {t("notifications.verify.resend")}
              </Button>
              <Button
                type="submit"
                disabled={confirm.isPending || code.length !== 6}
                data-testid="verify-confirm"
              >
                {confirm.isPending ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : (
                  t("notifications.verify.confirm")
                )}
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

/** How often the pending-connect poller re-reads the contacts list, in ms. */
const TELEGRAM_POLL_INTERVAL_MS = 3000;

/** Formats a remaining duration in ms as m:ss, floored at 0:00. */
function formatCountdown(remainingMs: number): string {
  const total = Math.max(0, Math.floor(remainingMs / 1000));
  const minutes = Math.floor(total / 60);
  const seconds = total % 60;

  return `${minutes}:${seconds.toString().padStart(2, "0")}`;
}

/**
 * The Telegram connect affordance — a button, not an input, because there is
 * nothing for the user to type: the contact is created by the webhook when they
 * press Start in Telegram, never from anything typed here.
 *
 * While a link is outstanding it shows a live expiry countdown and keeps
 * polling the contacts list, so the new contact appears on its own the moment
 * the user presses Start. Once the link lapses the only offer is a fresh one —
 * an expired link that still looks clickable is worse than no link.
 */
function TelegramConnect({
  org,
  connected,
  reconnect,
  onPoll,
}: {
  org: string;
  connected: boolean;
  reconnect?: boolean;
  onPoll: () => void;
}) {
  const { t } = useTranslation("account");
  const createLink = useCreateTelegramLink(org);
  const { data: routesData } = useNotificationRoutes(org);
  const notPaged = routesData?.paging?.coveredBy === "none";
  // With Sign in with Telegram on, a connected chat also signs in, so minting
  // a link needs a re-authentication (spec 2026-11-13-03), exactly like the
  // Discord link: the current password when the account has one, otherwise a
  // recent sign-in.
  const loginEnabled = useTelegramLoginEnabled();
  const { data: me, refetch: refetchMe } = useQuery({
    queryKey: ["telegramLinkMe"],
    queryFn: () => apiFetch<{ hasPassword: boolean }>("/api/v1/auth/me"),
    enabled: loginEnabled,
  });
  const [showReauth, setShowReauth] = useState(false);
  const [signInRequired, setSignInRequired] = useState(false);
  const [link, setLink] = useState<{
    url: string;
    expiresAt: number;
    /** Whether a Telegram contact was already connected when this link was minted. */
    wasConnected: boolean;
  } | null>(null);
  const [now, setNow] = useState(() => Date.now());
  const [error, setError] = useState<string | null>(null);

  // "Connected while we were waiting" is DERIVED, not stored: comparing against
  // the state captured when the link was minted means no effect has to write
  // state back, which is both simpler and avoids a cascading render.
  const justConnected = link !== null && connected && !link.wasConnected;
  const pending = link !== null && !justConnected;
  const remaining = link ? link.expiresAt - now : 0;
  const expired = pending && remaining <= 0;

  // Tick the countdown and poll the contacts list while a link is outstanding.
  useEffect(() => {
    if (!pending || expired) return;

    const tick = setInterval(() => setNow(Date.now()), 1000);
    const poll = setInterval(onPoll, TELEGRAM_POLL_INTERVAL_MS);

    return () => {
      clearInterval(tick);
      clearInterval(poll);
    };
  }, [pending, expired, onPoll]);

  // The contact showed up: say so once. No state is written here — `pending`
  // already went false the moment `justConnected` did.
  useEffect(() => {
    if (justConnected) {
      toast.success(t("notifications.telegram.connected"));
      if (notPaged) {
        toast.warning(t("notifications.paging.none"));
      }
    }
    // notPaged is read once, at the moment the chat connects.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [justConnected, t]);

  const mint = async (currentPassword?: string) => {
    const resp = await createLink.mutateAsync({ currentPassword });
    const expiresAt = new Date(resp.expiresAt).getTime();
    setNow(Date.now());
    setLink({ url: resp.url, expiresAt, wasConnected: connected });
    window.open(resp.url, "_blank", "noopener,noreferrer");
  };

  const start = async () => {
    setError(null);
    setSignInRequired(false);

    // Wait for /auth/me when it has not answered yet, so the password is asked
    // for before anything is requested rather than after a refused attempt.
    const profile = loginEnabled && !me ? (await refetchMe()).data : me;

    if (loginEnabled && profile?.hasPassword) {
      setShowReauth(true);
      return;
    }

    try {
      await mint();
    } catch (err: unknown) {
      if (isReauthRequired(err)) {
        setSignInRequired(true);
        return;
      }
      // /auth/me had not answered yet and the account has a password.
      if (err instanceof ApiError && err.code === "INVALID_CURRENT_PASSWORD") {
        setShowReauth(true);
        return;
      }
      setError(err instanceof Error ? err.message : t("notifications.telegram.linkFailed"));
    }
  };

  // The password dialog shows a refused password itself, so errors are
  // rethrown to it.
  const onReauth = async (password: string) => {
    await mint(password);
    setShowReauth(false);
  };

  return (
    <div className="space-y-2">
      {error && (
        <Alert variant="destructive" data-testid="telegram-connect-error">
          <AlertCircle className="h-4 w-4" />
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}

      {signInRequired && <SignInAgainAlert />}

      {showReauth && (
        <ReauthPasswordDialog
          open={showReauth}
          title={t("notifications.telegram.connectButton")}
          testIdPrefix="telegram-link"
          onClose={() => setShowReauth(false)}
          onSubmit={onReauth}
        />
      )}

      {!pending && (
        <Button
          type="button"
          variant={reconnect ? "outline" : "default"}
          size="sm"
          onClick={start}
          disabled={createLink.isPending}
          data-testid="telegram-connect-button"
        >
          {createLink.isPending ? (
            <Loader2 className="h-4 w-4 animate-spin mr-2" />
          ) : (
            <Send className="h-4 w-4 mr-2" />
          )}
          {reconnect
            ? t("notifications.telegram.reconnectButton")
            : t("notifications.telegram.connectButton")}
        </Button>
      )}

      {pending && !expired && (
        <Alert data-testid="telegram-connect-pending">
          <Loader2 className="h-4 w-4 animate-spin" />
          <AlertDescription className="flex flex-wrap items-center gap-2">
            <span className="flex-1 min-w-0">
              {t("notifications.telegram.waiting", { countdown: formatCountdown(remaining) })}
            </span>
            <Button asChild variant="outline" size="sm">
              <a href={link.url} target="_blank" rel="noopener noreferrer">
                {t("notifications.telegram.openAgain")}
              </a>
            </Button>
            <Button variant="ghost" size="sm" onClick={() => setLink(null)}>
              {t("notifications.telegram.cancel")}
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {expired && (
        <Alert data-testid="telegram-connect-expired">
          <AlertCircle className="h-4 w-4" />
          <AlertDescription className="flex flex-wrap items-center gap-2">
            <span className="flex-1 min-w-0">{t("notifications.telegram.expired")}</span>
            <Button
              variant="outline"
              size="sm"
              onClick={start}
              disabled={createLink.isPending}
              data-testid="telegram-connect-regenerate"
            >
              {t("notifications.telegram.regenerate")}
            </Button>
          </AlertDescription>
        </Alert>
      )}
    </div>
  );
}

function RouteRow({
  route,
  org,
  onTestSent,
}: {
  route: NotificationRoute;
  org: string;
  onTestSent: () => void;
}) {
  const { t } = useTranslation("account");
  const deleteContact = useDeleteNotificationContact(org);
  const patchRoute = usePatchNotificationRoute(org);
  const testRoute = useTestNotificationRoute(org);

  const [testPending, setTestPending] = useState(false);
  const [verifyOpen, setVerifyOpen] = useState(false);

  const handleToggle = async (enabled: boolean) => {
    try {
      await patchRoute.mutateAsync({ routeUid: route.uid, patch: { enabled } });
    } catch {
      toast.error(t("notifications.route.updateFailed"));
    }
  };

  const handleDelete = async () => {
    try {
      await deleteContact.mutateAsync(route.contact.uid);
      toast.success(t("notifications.route.removed"));
    } catch {
      toast.error(t("notifications.route.removeFailed"));
    }
  };

  const handleTest = async () => {
    setTestPending(true);
    try {
      await testRoute.mutateAsync(route.uid);
      toast.success(t("notifications.route.testSent"));
      onTestSent();
    } catch (err: unknown) {
      const msg =
        err instanceof Error ? err.message : t("notifications.route.testFailed");
      toast.error(msg);
    } finally {
      setTestPending(false);
    }
  };

  // Both phone (SMS) and WhatsApp contacts go through the same code
  // round-trip before they may be paged, so the row affordances key off
  // "needs verification" rather than the phone type specifically.
  const needsVerification =
    route.contact.type === "phone" || route.contact.type === "whatsapp";
  const isVerified = !!route.contact.verifiedAt;
  // An email contact for an address other than the sign-in email confirms an
  // emailed code before it is paged. Only the unverified state is shown: a
  // "Verified" badge on every plain email row would be noise.
  const codeVerifiable = needsVerification || route.contact.type === "email";

  // Telegram has no code round-trip: pressing Start in Telegram is the
  // verification. An UNverified telegram contact therefore means something took
  // the connection away — almost always the user blocking the bot — so it reads
  // as "reconnect needed" rather than as a generic unverified contact.
  const isTelegram = route.contact.type === "telegram";

  // Keep this client affordance aligned with the backend readiness rule. The
  // helper includes Discord alongside Telegram, whose setup is also completed
  // in its DM rather than through a code round-trip.
  const canTest = contactCanTest(route.contact.type, route.contact.verifiedAt);

  return (
    <div
      className="flex items-center gap-3 py-3 border-b last:border-0"
      data-testid="notification-route-row"
      data-contact-type={route.contact.type}
      data-contact-value={route.contact.value}
    >
      <div className="flex-none text-muted-foreground">
        {contactTypeIcon(route.contact.type)}
      </div>
      <div className="flex-1 min-w-0">
        <div className="font-medium text-sm" data-testid={`route-type-${route.contact.uid}`}>
          {contactTypeLabel(route.contact.type)}
        </div>
        <div className="text-sm text-muted-foreground truncate">
          {route.contact.type === "webpush"
            ? (route.contact.label || t("notifications.route.browserLabel"))
            : isTelegram
              ? // A bare numeric chat id is unreadable; the label is the
                // Telegram @username captured when the chat was connected.
                route.contact.label || route.contact.value
              : route.contact.value}
        </div>
        {route.contact.deliveryFailedAt && (
          <Badge
            variant="outline"
            className="mt-1 text-xs text-yellow-600 border-yellow-400 whitespace-normal"
            data-testid="contact-delivery-failed"
          >
            {t("notifications.deliveryFailedBadge", {
              code: (route.contact.deliveryFailureCode ?? "").replace(/_/g, " "),
            })}
          </Badge>
        )}
        {isTelegram && isVerified && (
          <Badge
            variant="outline"
            className="mt-1 text-xs text-green-600 border-green-400"
            data-testid={`telegram-connected-${route.contact.uid}`}
          >
            <ShieldCheck className="h-3 w-3 mr-1" /> {t("notifications.telegram.connectedBadge")}
          </Badge>
        )}
        {isTelegram && !isVerified && (
          <Badge
            variant="outline"
            className="mt-1 text-xs text-yellow-600 border-yellow-400"
            data-testid={`telegram-reconnect-${route.contact.uid}`}
          >
            {t("notifications.telegram.reconnectBadge")}
          </Badge>
        )}
        {needsVerification && isVerified && (
          <Badge
            variant="outline"
            className="mt-1 text-xs text-green-600 border-green-400"
            data-testid={`phone-verified-${route.contact.uid}`}
          >
            <ShieldCheck className="h-3 w-3 mr-1" /> {t("notifications.verifiedBadge")}
          </Badge>
        )}
        {codeVerifiable && !isVerified && (
          <Badge
            variant="outline"
            className="mt-1 text-xs text-yellow-600 border-yellow-400"
            data-testid={`route-unverified-${route.contact.uid}`}
          >
            {route.contact.type === "whatsapp"
              ? t("notifications.whatsapp.unverifiedBadge")
              : route.contact.type === "email"
                ? t("notifications.email.unverifiedBadge")
                : t("notifications.unverifiedBadge")}
          </Badge>
        )}
      </div>
      <div className="flex items-center gap-2 flex-none">
        {codeVerifiable && !isVerified && (
          <Button
            variant="outline"
            size="sm"
            onClick={() => setVerifyOpen(true)}
            data-testid={`verify-phone-${route.contact.uid}`}
          >
            {t("notifications.verifyButton")}
          </Button>
        )}
        {codeVerifiable && (
          <VerifyPhoneDialog
            org={org}
            contactUid={route.contact.uid}
            contactType={route.contact.type}
            phone={route.contact.value}
            open={verifyOpen}
            onOpenChange={setVerifyOpen}
            onVerified={onTestSent}
          />
        )}
        {isTelegram && !isVerified && (
          <TelegramConnect org={org} connected={isVerified} reconnect onPoll={onTestSent} />
        )}
        {canTest && (
          <Button
            variant="ghost"
            size="sm"
            onClick={handleTest}
            disabled={testPending || !route.enabled}
            title={t("notifications.route.sendTestNotification")}
            aria-label={t("notifications.route.sendTestNotification")}
            data-testid={`test-route-${route.uid}`}
          >
            {testPending ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Send className="h-4 w-4" />
            )}
          </Button>
        )}
        <Switch
          checked={route.enabled}
          onCheckedChange={handleToggle}
          disabled={patchRoute.isPending}
          data-testid={`toggle-route-${route.uid}`}
          aria-label={t("notifications.route.toggleAria", { channel: contactTypeLabel(route.contact.type) })}
        />
        <Button
          variant="ghost"
          size="sm"
          className="text-destructive hover:text-destructive"
          onClick={handleDelete}
          disabled={deleteContact.isPending}
          data-testid={`delete-contact-${route.contact.uid}`}
        >
          <Trash2 className="h-4 w-4" />
        </Button>
      </div>
    </div>
  );
}

/**
 * First-class "Connect Slack" row (spec 2026-08-12-03, phase 2).
 *
 * Slack DMs used to be reachable only through a post-sign-in banner that a
 * single stray click dismissed forever. It now sits permanently alongside the
 * other methods, and names the workspace it would connect to — "Slack" alone
 * is ambiguous the moment an org has more than one.
 */
function SlackConnectRow({
  org,
  suggestion,
  connectedWorkspace,
  mention,
}: {
  org: string;
  suggestion?: SlackSuggestion;
  connectedWorkspace?: string;
  mention?: SlackMentionIdentity;
}) {
  const { t } = useTranslation("account");
  const createContact = useCreateNotificationContact(org);

  const handleAdd = async () => {
    if (!suggestion) return;

    try {
      await createContact.mutateAsync({
        type: "slack_user",
        value: suggestion.slackUserId,
        label: `Slack DM (${suggestion.workspaceName})`,
      });
      toast.success(t("notifications.slack.added", "Slack DM notifications added"));
    } catch {
      toast.error(t("notifications.slack.addFailed", "Failed to add Slack DM contact"));
    }
  };

  const connected = Boolean(connectedWorkspace);

  return (
    <div
      className="flex flex-col gap-2 border-t py-3 sm:flex-row sm:items-center sm:justify-between"
      data-testid="slack-connect-row"
    >
      <div className="flex items-start gap-3 min-w-0">
        <MessageSquare className="h-4 w-4 mt-0.5 flex-none" />
        <div className="min-w-0">
          <p className="text-sm font-medium">
            {t("notifications.slack.title", "Slack direct messages")}
          </p>
          <p className="text-xs text-muted-foreground">
            {connected
              ? t("notifications.slack.connected", {
                  defaultValue: "Connected to {{workspace}}",
                  workspace: connectedWorkspace,
                })
              : suggestion
                ? t("notifications.slack.available", {
                    defaultValue: "Available on {{workspace}}",
                    workspace: suggestion.workspaceName,
                  })
                : t(
                    "notifications.slack.unavailable",
                    "Sign in with Slack, and have an admin connect a Slack workspace, to receive alerts as direct messages.",
                  )}
          </p>
          {/* How this member appears in CHANNEL alerts — read-only: the three
              things that can set it (an admin mapping, this Slack DM contact,
              a Slack sign-in) are all reached elsewhere. What was missing is
              any way to SEE which of them applied. */}
          {mention && (
            <p
              className="text-xs text-muted-foreground mt-1 break-words"
              data-testid="slack-mention-status"
            >
              {mention.linked
                ? t("notifications.slack.mentionedAs", {
                    defaultValue:
                      "Mentioned in channel alerts as {{handle}}",
                    handle: `<@${mention.externalId}>`,
                  })
                : t(
                    "notifications.slack.mentionNotLinked",
                    "Not linked — channel alerts name you without pinging you. Ask an admin to map you, or sign in with Slack.",
                  )}
            </p>
          )}
        </div>
      </div>
      {!connected && suggestion && (
        <Button
          size="sm"
          onClick={handleAdd}
          disabled={createContact.isPending}
          data-testid="slack-connect-button"
        >
          {createContact.isPending ? (
            <Loader2 className="h-4 w-4 animate-spin mr-2" />
          ) : (
            <MessageSquare className="h-4 w-4 mr-2" />
          )}
          {t("notifications.slack.connectButton", "Connect Slack")}
        </Button>
      )}
    </div>
  );
}

/**
 * First-class "Connect Discord" row — the Discord twin of SlackConnectRow.
 *
 * Two connect paths, and deliberately no third. There is no field to type a
 * Discord id into, because a Discord user id is PUBLIC: anyone can copy a
 * stranger's snowflake out of a Discord client, and the backend rejects a typed
 * one outright. So either the member already has a Discord sign-in on file (one
 * click) or they complete the OAuth link round trip (one redirect).
 *
 * Unlike Slack this needs no org integration at all: a Discord DM goes through
 * the INSTANCE bot, the way Telegram does, so the row is gated on the instance's
 * `discord.botEnabled` rather than on the org having a Discord channel.
 */
function DiscordConnectRow({
  org,
  suggestion,
  connected,
  mention,
  onConnected,
}: {
  org: string;
  suggestion?: DiscordSuggestion;
  connected: boolean;
  mention?: DiscordMentionIdentity;
  onConnected: () => void;
}) {
  const { t } = useTranslation("account");
  const connect = useConnectDiscord(org);
  const createLink = useCreateDiscordLink(org);
  const [error, setError] = useState<string | null>(null);
  // Linking binds an identity that signs in, so it needs a re-authentication
  // (spec 2026-11-01-03): the current password first when the account has
  // one, otherwise a recent sign-in. A dedicated key: this only needs
  // hasPassword.
  const { data: me } = useQuery({
    queryKey: ["discordLinkMe"],
    queryFn: () => apiFetch<{ hasPassword: boolean }>("/api/v1/auth/me"),
  });
  const [showLinkReauth, setShowLinkReauth] = useState(false);
  const [signInRequired, setSignInRequired] = useState(false);

  const accountPath = `/d/orgs/${org}/account/notifications`;

  const handleConnect = async () => {
    setError(null);

    try {
      await connect.mutateAsync();
      toast.success(t("notifications.discord.added", "Discord DM notifications added"));
      onConnected();
    } catch (err: unknown) {
      const message =
        err instanceof Error
          ? err.message
          : t("notifications.discord.addFailed", "Failed to add Discord DM contact");
      setError(message);
      toast.error(message);
    }
  };

  // Returning from the OAuth round trip: the callback wrote the user_providers
  // row and sent us back with ?discord_linked=1. Creating the contact is done
  // here, from an AUTHENTICATED call, rather than by the public callback.
  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    if (params.get("discord_linked") !== "1") return;

    // Strip the marker first, so a refresh does not replay it.
    params.delete("discord_linked");
    const query = params.toString();
    window.history.replaceState(
      {},
      "",
      window.location.pathname + (query ? `?${query}` : ""),
    );

    // Deferred to a microtask rather than called in the effect body: creating
    // the contact writes state (the mutation, the error line, the toast), and
    // doing that synchronously inside an effect is the cascading-render pattern
    // react-hooks/set-state-in-effect exists to stop. One tick later is exactly
    // as prompt and is a plain event, not a render cascade.
    queueMicrotask(() => {
      void handleConnect();
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps -- run once, on the return trip only
  }, []);

  const handleLink = async () => {
    setError(null);
    setSignInRequired(false);

    if (me?.hasPassword) {
      setShowLinkReauth(true);
      return;
    }

    try {
      const resp = await createLink.mutateAsync({ redirectUri: accountPath });
      window.location.assign(resp.url);
    } catch (err: unknown) {
      if (isReauthRequired(err)) {
        setSignInRequired(true);
        return;
      }
      // /auth/me had not answered yet and the account has a password.
      if (err instanceof ApiError && err.code === "INVALID_CURRENT_PASSWORD") {
        setShowLinkReauth(true);
        return;
      }
      setError(
        err instanceof Error
          ? err.message
          : t("notifications.discord.linkFailed", "Could not start the Discord link"),
      );
    }
  };

  // The password dialog shows a refused password itself, so errors are
  // rethrown to it.
  const onLinkReauth = async (password: string) => {
    const resp = await createLink.mutateAsync({
      redirectUri: accountPath,
      currentPassword: password,
    });
    setShowLinkReauth(false);
    window.location.assign(resp.url);
  };

  const busy = connect.isPending || createLink.isPending;

  return (
    <div
      className="flex flex-col gap-2 border-t py-3 sm:flex-row sm:items-center sm:justify-between"
      data-testid="discord-connect-row"
    >
      <div className="flex items-start gap-3 min-w-0">
        <MessagesSquare className="h-4 w-4 mt-0.5 flex-none" />
        <div className="min-w-0">
          <p className="text-sm font-medium">
            {t("notifications.discord.title", "Discord direct messages")}
          </p>
          <p className="text-xs text-muted-foreground">
            {connected
              ? t("notifications.discord.connected", "Connected")
              : suggestion
                ? t(
                    "notifications.discord.available",
                    "Your Discord account is linked — connect it to receive alerts as direct messages.",
                  )
                : t(
                    "notifications.discord.unavailable",
                    "Link your Discord account to receive alerts as direct messages.",
                  )}
          </p>
          {/* How this member appears in CHANNEL alerts. Read-only, for the same
              reason the Slack line is: the things that can set it are all
              reached elsewhere, and what was missing was any way to SEE which
              of them applied. */}
          {mention && (
            <p
              className="text-xs text-muted-foreground mt-1 break-words"
              data-testid="discord-mention-status"
            >
              {mention.linked
                ? t("notifications.discord.mentionedAs", {
                    defaultValue: "Mentioned in channel alerts as {{handle}}",
                    handle: `<@${mention.externalId}>`,
                  })
                : t(
                    "notifications.discord.mentionNotLinked",
                    "Nothing links you to this server — channel alerts name you without pinging you. Connect Discord below, or ask an admin to map you.",
                  )}
            </p>
          )}
          {signInRequired && (
            <div className="mt-2">
              <SignInAgainAlert />
            </div>
          )}
          {error && (
            <p
              className="text-xs text-destructive mt-1 break-words"
              data-testid="discord-connect-error"
            >
              {error}
            </p>
          )}
        </div>
      </div>
      {!connected && (
        <Button
          size="sm"
          onClick={suggestion ? handleConnect : handleLink}
          disabled={busy}
          data-testid={suggestion ? "discord-connect-button" : "discord-link-button"}
        >
          {busy ? (
            <Loader2 className="h-4 w-4 animate-spin mr-2" />
          ) : (
            <MessagesSquare className="h-4 w-4 mr-2" />
          )}
          {suggestion
            ? t("notifications.discord.connectButton", "Connect Discord")
            : t("notifications.discord.linkButton", "Link Discord")}
        </Button>
      )}
      {showLinkReauth && (
        <ReauthPasswordDialog
          open={showLinkReauth}
          title={t("notifications.discord.linkButton", "Link Discord")}
          testIdPrefix="discord-link"
          onClose={() => setShowLinkReauth(false)}
          onSubmit={onLinkReauth}
        />
      )}
    </div>
  );
}

function SlackBanner({
  suggestion,
  org,
  onDismiss,
}: {
  suggestion: SlackSuggestion;
  org: string;
  onDismiss: () => void;
}) {
  const { t } = useTranslation("account");
  const createContact = useCreateNotificationContact(org);

  const handleAdd = async () => {
    try {
      await createContact.mutateAsync({
        type: "slack_user",
        value: suggestion.slackUserId,
        label: `Slack DM (${suggestion.workspaceName})`,
      });
      toast.success(t("notifications.slack.added"));
      onDismiss();
    } catch {
      toast.error(t("notifications.slack.addFailed"));
    }
  };

  return (
    <Alert className="mb-4 flex items-center gap-3">
      <MessageSquare className="h-4 w-4 flex-none" />
      <AlertDescription className="flex-1">
        {t("notifications.slack.bannerIntro", { workspace: suggestion.workspaceName })}{" "}
        <strong>{t("notifications.slack.bannerCta")}</strong>{" "}
        {t("notifications.slack.bannerSuffix")}
      </AlertDescription>
      <div className="flex items-center gap-2 flex-none">
        <Button
          size="sm"
          onClick={handleAdd}
          disabled={createContact.isPending}
          data-testid="add-slack-dm-button"
        >
          {createContact.isPending ? (
            <Loader2 className="h-4 w-4 animate-spin mr-2" />
          ) : (
            <MessageSquare className="h-4 w-4 mr-2" />
          )}
          {t("notifications.slack.addButton")}
        </Button>
        <Button variant="ghost" size="sm" onClick={onDismiss}>
          <X className="h-4 w-4" />
        </Button>
      </div>
    </Alert>
  );
}

/** E.164, mirroring the backend's whatsapp.ValidE164 regexp. */
const E164 = /^\+[1-9]\d{6,14}$/;

function AddContactForm({
  org,
  smsAvailable,
  whatsAppAvailable,
  telegramAvailable,
  telegramConnected,
  onPoll,
  onSuccess,
}: {
  org: string;
  smsAvailable: boolean;
  whatsAppAvailable: boolean;
  telegramAvailable: boolean;
  telegramConnected: boolean;
  onPoll: () => void;
  onSuccess: () => void;
}) {
  const { t } = useTranslation("account");
  const [type, setType] = useState<"email" | "phone" | "whatsapp">("email");
  const [value, setValue] = useState("");
  const [error, setError] = useState<string | null>(null);
  const createContact = useCreateNotificationContact(org);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);

    if (!value.trim()) {
      setError(
        type === "email"
          ? t("notifications.addContact.emailRequired")
          : t("notifications.addContact.phoneRequired"),
      );
      return;
    }

    // The backend rejects non-E.164 WhatsApp numbers; catching it here gives a
    // useful message instead of a round-trip error.
    if (type === "whatsapp" && !E164.test(value.trim())) {
      setError(t("notifications.whatsapp.invalidNumber"));
      return;
    }

    try {
      await createContact.mutateAsync({ type, value: value.trim() });
      setValue("");
      toast.success(t("notifications.addContact.added"));
      onSuccess();
    } catch (err: unknown) {
      setError(
        err instanceof Error ? err.message : t("notifications.addContact.addFailed")
      );
    }
  };

  const handleWebPushSubscription = async (subscriptionJson: string) => {
    try {
      await createContact.mutateAsync({
        type: "webpush",
        value: subscriptionJson,
        label: deriveDeviceLabel(),
      });
      toast.success(t("notifications.addContact.browserPushEnabled"));
      onSuccess();
    } catch (err: unknown) {
      // 409 CONFLICT means the browser is already subscribed — silently ignore.
      const msg = err instanceof Error ? err.message : "";
      if (!msg.includes("409") && !msg.toLowerCase().includes("conflict")) {
        toast.error(t("notifications.addContact.browserPushFailed"));
      } else {
        onSuccess();
      }
    }
  };

  return (
    <div className="space-y-4 pt-4 border-t mt-4">
      <form onSubmit={handleSubmit} className="space-y-3">
        <div className="flex items-center gap-2">
          <Button
            type="button"
            variant={type === "email" ? "default" : "outline"}
            size="sm"
            onClick={() => setType("email")}
            data-testid="add-contact-type-email"
          >
            <Mail className="h-3 w-3 mr-1" /> {t("notifications.addContact.typeEmail")}
          </Button>
          <Button
            type="button"
            variant={type === "phone" ? "default" : "outline"}
            size="sm"
            onClick={() => setType("phone")}
            data-testid="add-contact-type-phone"
          >
            <Phone className="h-3 w-3 mr-1" /> {t("notifications.addContact.typePhone")}
          </Button>
          {whatsAppAvailable && (
            <Button
              type="button"
              variant={type === "whatsapp" ? "default" : "outline"}
              size="sm"
              onClick={() => setType("whatsapp")}
              data-testid="add-contact-type-whatsapp"
            >
              <MessageCircle className="h-3 w-3 mr-1" /> {t("common:channels.whatsapp")}
            </Button>
          )}
        </div>

        {type === "whatsapp" && (
          <p className="text-xs text-muted-foreground">
            {t("notifications.whatsapp.afterAddHint")}
          </p>
        )}

        {type === "phone" && !smsAvailable && (
          <Alert>
            <AlertCircle className="h-4 w-4" />
            <AlertDescription>
              {t("notifications.noProviderHint")}
            </AlertDescription>
          </Alert>
        )}

        {type === "phone" && smsAvailable && (
          <p className="text-xs text-muted-foreground">
            {t("notifications.phoneAfterAddHint")}
          </p>
        )}

        {/* Carrier-required (CTIA / A2P 10DLC) disclosure. This is the consent
            control for the SMS programme, so the four disclosures — message
            type, frequency, rates, and STOP/HELP — have to sit next to it and
            be visible before the user submits the number. Mirrored publicly at
            solidping.io/legal/sms-opt-in so campaign reviewers can inspect a
            flow that otherwise lives behind a login. */}
        {type === "phone" && (
          <p
            className="text-xs text-muted-foreground"
            data-testid="sms-consent-notice"
          >
            {t("notifications.smsConsentNotice")}{" "}
            <a
              href="https://www.solidping.io/legal/messaging"
              target="_blank"
              rel="noreferrer"
              className="underline"
            >
              {t("notifications.smsConsentPolicyLink")}
            </a>
            {" · "}
            <a
              href="https://www.solidping.io/saas/privacy"
              target="_blank"
              rel="noreferrer"
              className="underline"
            >
              {t("notifications.smsConsentPrivacyLink")}
            </a>
          </p>
        )}

        {error && (
          <Alert variant="destructive" data-testid="add-contact-error">
            <AlertCircle className="h-4 w-4" />
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}

        <div className="flex gap-2">
          <Input
            type={type === "email" ? "email" : "tel"}
            placeholder={
              type === "email"
                ? t("notifications.addContact.emailPlaceholder")
                : t("notifications.addContact.phonePlaceholderExample")
            }
            aria-label={
              type === "email"
                ? t("notifications.addContact.emailAddressLabel")
                : type === "whatsapp"
                  ? t("notifications.addContact.whatsappNumberLabel")
                  : t("notifications.addContact.phoneNumberLabel")
            }
            value={value}
            onChange={(e) => setValue(e.target.value)}
            className="flex-1"
            data-testid="add-contact-input"
          />
          <Button
            type="submit"
            disabled={createContact.isPending}
            data-testid="add-contact-submit"
          >
            {createContact.isPending ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              t("notifications.addContact.submit")
            )}
          </Button>
        </div>
      </form>

      {telegramAvailable && (
        <div className="flex flex-wrap items-center gap-3 pt-2 border-t">
          <Send className="h-4 w-4 text-muted-foreground flex-none" />
          <div className="flex-1 min-w-[12rem]">
            <p className="text-sm font-medium">{t("notifications.telegram.addTitle")}</p>
            <p className="text-xs text-muted-foreground">
              {t("notifications.telegram.addHint")}
            </p>
          </div>
          <TelegramConnect org={org} connected={telegramConnected} onPoll={onPoll} />
        </div>
      )}

      <div className="flex flex-wrap items-center gap-3 pt-2 border-t">
        <MonitorSmartphone className="h-4 w-4 text-muted-foreground flex-none" />
        <div className="flex-1 min-w-[12rem]">
          <p className="text-sm font-medium" data-testid="add-contact-browser-title">{t("notifications.addContact.addBrowserTitle")}</p>
          <p className="text-xs text-muted-foreground">
            {t("notifications.addContact.addBrowserDescription")}
          </p>
        </div>
        <WebPushEnableButton
          org={org}
          onSubscription={handleWebPushSubscription}
          data-testid="add-browser-push-button"
        />
      </div>
    </div>
  );
}

function NotificationsPage() {
  const { t } = useTranslation("account");
  const { org } = Route.useParams();
  const { user: authUser } = useAuth();
  const [dismissedSlack, setDismissedSlack] = useState(false);
  const [showAddForm, setShowAddForm] = useState(false);

  const { data, isLoading, isError, refetch } = useNotificationRoutes(org);
  const { data: integrations } = useIntegrations(org);
  // WhatsApp is an *instance*-level capability (one WABA for the whole
  // deployment), unlike SMS which is a per-org Twilio connection — hence the
  // public-config flag rather than the org integrations list.
  const whatsAppAvailable = useWhatsAppEnabled();
  // Telegram is instance-level too: one bot for the whole deployment, so the
  // capability comes from the public config rather than the org's integrations.
  const telegramAvailable = useTelegramEnabled();
  // Discord is instance-level too: one bot for the whole deployment, and a DM
  // contact needs no org integration — so the capability comes from the public
  // config, not from the org's channels.
  const discordAvailable = useDiscordBotEnabled();

  const routes = data?.data ?? [];

  // Repairs a browser-push contact orphaned by the /dash0 -> /d base-path move
  // (spec 2026-09-09-01 §5): the old service-worker registration was torn down
  // at boot, which killed its push subscription, so the stored row is replaced
  // with a fresh one rather than left to rot. No-op for everyone else.
  useWebPushMigration(org, data?.data);
  const slackSuggestion = !dismissedSlack ? data?.slackSuggestion : undefined;
  // SMS/voice is available once the org has an enabled Twilio (or, for SMS
  // only, SMS Factor) integration.
  const smsAvailable = (integrations ?? []).some(
    (i) => (i.type === "twilio" || i.type === "smsfactor") && i.enabled,
  );
  // A *verified* telegram contact is what "connected" means: a contact whose
  // verification was cleared by a block still needs reconnecting.
  const telegramConnected = routes.some(
    (route: NotificationRoute) =>
      route.contact.type === "telegram" && !!route.contact.verifiedAt,
  );
  // A Slack DM contact already exists → the row reports the workspace instead
  // of offering to connect it. The label carries the workspace name written at
  // connect time; the live suggestion is the fallback for older rows.
  const slackRoute = routes.find(
    (route: NotificationRoute) => route.contact.type === "slack_user",
  );
  const connectedSlackWorkspace = slackRoute
    ? slackRoute.contact.label || data?.slackSuggestion?.workspaceName || "Slack"
    : undefined;

  // A *verified* discord contact is what "connected" means, for the same reason
  // it does for Telegram: a contact whose verification was cleared needs
  // reconnecting before it can be paged.
  const discordConnected = routes.some(
    (route: NotificationRoute) =>
      route.contact.type === "discord" && !!route.contact.verifiedAt,
  );

  if (isLoading) {
    return (
      <Card>
        <CardContent className="py-8 text-center text-muted-foreground">
          <Loader2 className="h-6 w-6 animate-spin mx-auto mb-2" />
          {t("notifications.page.loading")}
        </CardContent>
      </Card>
    );
  }

  if (isError) {
    return (
      <Alert variant="destructive">
        <AlertCircle className="h-4 w-4" />
        <AlertDescription>
          {t("notifications.page.loadFailed")}
        </AlertDescription>
      </Alert>
    );
  }

  const coveredBy = data?.paging?.coveredBy;

  return (
    <div className="space-y-4">
      {coveredBy === "none" && (
        <Alert
          className="border-amber-500/50 bg-amber-50 text-amber-900 dark:bg-amber-950/30 dark:text-amber-200"
          data-testid="notifications-not-paged-alert"
        >
          <AlertCircle className="h-4 w-4" />
          <AlertDescription>
            {t("notifications.paging.none")}{" "}
            {authUser?.isAdmin ? (
              <Link
                to="/orgs/$org/escalation-policies"
                params={{ org }}
                className="underline"
                data-testid="notifications-not-paged-link"
              >
                {t("notifications.paging.adminLink")}
              </Link>
            ) : (
              t("notifications.paging.askAdmin")
            )}
          </AlertDescription>
        </Alert>
      )}
      {coveredBy === "some_checks" && (
        <Alert data-testid="notifications-some-paged-note">
          <AlertCircle className="h-4 w-4" />
          <AlertDescription>{t("notifications.paging.someChecks")}</AlertDescription>
        </Alert>
      )}

      {slackSuggestion && (
        <SlackBanner
          suggestion={slackSuggestion}
          org={org}
          onDismiss={() => setDismissedSlack(true)}
        />
      )}

      <Card>
        <CardHeader>
          <CardTitle>{t("notifications.page.methodsTitle")}</CardTitle>
          <CardDescription>
            {t("notifications.page.methodsSubtitle")}
          </CardDescription>
          <p
            className="text-sm text-muted-foreground"
            data-testid="notifications-history-hint"
          >
            <Trans
              t={t}
              i18nKey="notifications.page.historyHint"
              components={{
                alerts: (
                  <Link
                    to="/orgs/$org/me/notifications"
                    params={{ org }}
                    className="underline"
                  />
                ),
              }}
            />
          </p>
        </CardHeader>
        <CardContent>
          {routes.length === 0 ? (
            <p className="text-sm text-muted-foreground py-4 text-center">
              {t("notifications.page.noMethods")}
            </p>
          ) : (
            <div data-testid="notification-routes-list">
              {routes.map((route: NotificationRoute) => (
                <RouteRow
                  key={route.uid}
                  route={route}
                  org={org}
                  onTestSent={() => refetch()}
                />
              ))}
            </div>
          )}

          <SlackConnectRow
            org={org}
            suggestion={data?.slackSuggestion}
            connectedWorkspace={connectedSlackWorkspace}
            mention={data?.slackMention}
          />

          {discordAvailable && (
            <DiscordConnectRow
              org={org}
              suggestion={data?.discordSuggestion}
              connected={discordConnected}
              mention={data?.discordMention}
              onConnected={() => refetch()}
            />
          )}

          {showAddForm ? (
            <AddContactForm
              org={org}
              smsAvailable={smsAvailable}
              whatsAppAvailable={whatsAppAvailable}
              telegramAvailable={telegramAvailable}
              telegramConnected={telegramConnected}
              onPoll={() => refetch()}
              onSuccess={() => setShowAddForm(false)}
            />
          ) : (
            <Button
              variant="outline"
              size="sm"
              className="mt-4"
              onClick={() => setShowAddForm(true)}
              data-testid="add-contact-button"
            >
              {t("notifications.page.addMethodButton")}
            </Button>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
