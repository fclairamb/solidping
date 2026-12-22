import { useState } from "react";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { Trans, useTranslation } from "react-i18next";
import {
  AlertCircle,
  CheckCircle2,
  MonitorSmartphone,
  ShieldAlert,
  Terminal,
} from "lucide-react";
import { toast } from "sonner";

import {
  useDeviceConsent,
  useRespondToDeviceConsent,
} from "@/api/hooks";
import { useAuth } from "@/contexts/AuthContext";
import { TOKEN_EXPIRY_OPTIONS } from "@/lib/token-expiry";
import { PageHeader } from "@/components/shared/page-header";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";

/**
 * Consent page for the OAuth 2.0 Device Authorization Grant (RFC 8628,
 * spec 2026-08-08-02) — the browser half of `sp auth login`.
 *
 * The CLI prints a short code and the org-less `/d/device` URL. That route
 * sends a logged-out visitor to /login with ITSELF as `returnTo` (org-less, so
 * the code survives the round trip for any org slug — see
 * `isDeviceVerificationReturnTo`), and forwards an authenticated one here, into
 * the `/orgs/$org` layout. The code arrives in `?user_code=` when the CLI's
 * `verification_uri_complete` was followed, and is typed by hand otherwise.
 *
 * Approving mints a Personal Access Token scoped to the organization SELECTED
 * here — not implicitly to the current session's org — so a member of several
 * orgs picks which one the CLI ends up talking to.
 *
 * Device-code phishing guard (RFC 8628 §5.4, spec 2026-10-27-01): anyone can
 * open a request and send a member the pre-filled link. The authorize card
 * therefore shows who opened the request (when, from which IP, with which
 * client), warns against approving a code someone sent, labels the client name
 * as self-reported, and asks for an "I started this myself" tick when the code
 * arrived pre-filled in the URL rather than typed here.
 *
 * Redirect mode (spec 2026-12-18-01): a first-party app such as the browser
 * extension opens the request with a redirect URI only it can receive, and the
 * server sends the code there. A phished link then gives the attacker nothing,
 * so the page drops the code card, the warning and the tick, and after the
 * decision follows the server's `redirectTo`, which closes the app's window.
 * Any extension may do this; one the server does not know (`redirectVerified`
 * false) gets an "unverified" warning with its extension ID, since its name is
 * self-declared.
 *
 * The whole page is single-column and touch-sized: approving from a phone,
 * while the CLI runs on a headless box, is the entire point of the flow.
 */

type DeviceConsentSearch = {
  /** RFC 8628 names this parameter `user_code`; kept verbatim (see above). */
  user_code?: string;
};

export const Route = createFileRoute("/orgs/$org/account/device")({
  validateSearch: (search: Record<string, unknown>): DeviceConsentSearch => ({
    user_code:
      typeof search.user_code === "string" ? search.user_code : undefined,
  }),
  component: DeviceConsentPage,
});

/** A complete user code is 8 alphanumeric characters (RFC 8628 short code). */
function isCompleteUserCode(raw: string): boolean {
  return raw.replace(/[^A-Za-z0-9]/g, "").length === 8;
}

/** Uppercases and re-inserts the display dash: "wdjp4kxr" -> "WDJP-4KXR". */
function formatUserCode(raw: string): string {
  const canonical = raw.toUpperCase().replace(/[^A-Z0-9]/g, "");
  if (canonical.length <= 4) return canonical;
  return `${canonical.slice(0, 4)}-${canonical.slice(4, 8)}`;
}

function DeviceConsentPage() {
  const { t } = useTranslation("account");
  const { org } = Route.useParams();
  const search = Route.useSearch();
  const navigate = useNavigate();
  const { organizations } = useAuth();

  // The URL is the source of truth for the code, so both a plain refresh and
  // the /device -> /login -> /device bounce restore it. `code` is only the
  // input draft; it re-syncs whenever the URL changes, using React's
  // adjust-state-during-render pattern rather than an effect.
  const urlCode = formatUserCode(search.user_code ?? "");
  const [code, setCode] = useState(urlCode);
  const [lastUrlCode, setLastUrlCode] = useState(urlCode);

  if (urlCode !== lastUrlCode) {
    setLastUrlCode(urlCode);
    setCode(urlCode);
  }

  // Only a complete code is looked up — no half-typed lookups, which would
  // burn the consent endpoint's (deliberately tight) rate limit.
  const submitted = isCompleteUserCode(urlCode) ? urlCode : "";

  // The code the user typed and submitted on this page. A code that is in the
  // URL but was not typed here arrived pre-filled from a link, which is exactly
  // how a phishing code arrives, so approving it needs an explicit tick.
  const [typedCode, setTypedCode] = useState<string | null>(null);
  const [confirmedStarted, setConfirmedStarted] = useState(false);
  const consent = useDeviceConsent(submitted);
  const redirectMode = consent.data?.redirectMode === true;
  // Any browser extension may connect, but only a registered one has a name
  // the server vouches for; any other shows its ID and a warning.
  const unverifiedApp =
    redirectMode && consent.data?.redirectVerified !== true;
  const needsConfirmation =
    !redirectMode && submitted !== "" && submitted !== typedCode;

  const [selectedOrg, setSelectedOrg] = useState(org);
  const [expiryDays, setExpiryDays] = useState("90");
  const [decision, setDecision] = useState<
    "approved" | "denied" | "redirecting" | null
  >(null);

  const respond = useRespondToDeviceConsent();

  const orgOptions = organizations.length > 0
    ? organizations
    : [{ slug: org, name: org, role: "" }];
  const isSingleOrg = orgOptions.length === 1;

  function lookUp() {
    setTypedCode(formatUserCode(code));
    void navigate({
      to: ".",
      search: { user_code: formatUserCode(code) },
      replace: true,
    });
  }

  function decide(approve: boolean) {
    respond.mutate(
      {
        userCode: submitted,
        org: selectedOrg,
        approve,
        expiresInDays: expiryDays === "none" ? 0 : Number(expiryDays),
      },
      {
        onSuccess: (result) => {
          if (result.redirectTo) {
            // Back to the app: its window closes on this navigation.
            setDecision("redirecting");
            window.location.assign(result.redirectTo);
            return;
          }
          setDecision(approve ? "approved" : "denied");
          toast.success(
            approve
              ? t("device.approvedToast")
              : t("device.deniedTitle"),
          );
        },
        onError: () => {
          toast.error(t("device.decisionFailed"));
        },
      },
    );
  }

  return (
    <div className="mx-auto flex w-full max-w-lg flex-col gap-4">
      <PageHeader
        icon={MonitorSmartphone}
        title={
          redirectMode
            ? t("device.appTitle", { clientName: consent.data?.clientName })
            : t("device.title")
        }
        description={
          redirectMode ? t("device.appDescription") : t("device.description")
        }
      />

      {decision === null && !redirectMode && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("device.codeCardTitle")}</CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            <div className="flex flex-col gap-2">
              <Label htmlFor="device-user-code">{t("device.codeLabel")}</Label>
              <Input
                id="device-user-code"
                data-testid="device-user-code"
                autoFocus
                autoComplete="off"
                autoCapitalize="characters"
                spellCheck={false}
                placeholder={t("device.codePlaceholder")}
                className="font-mono text-lg tracking-widest"
                value={code}
                onChange={(event) => setCode(formatUserCode(event.target.value))}
                onKeyDown={(event) => {
                  if (event.key === "Enter") lookUp();
                }}
              />
            </div>
            <Button
              type="button"
              data-testid="device-lookup"
              className="w-full"
              disabled={!isCompleteUserCode(code)}
              onClick={lookUp}
            >
              {t("device.continue")}
            </Button>
          </CardContent>
        </Card>
      )}

      {decision === null && submitted !== "" && consent.isLoading && (
        <Card>
          <CardContent className="flex flex-col gap-3 pt-[var(--card-pad,1.5rem)]">
            <Skeleton className="h-5 w-2/3" />
            <Skeleton className="h-5 w-1/2" />
          </CardContent>
        </Card>
      )}

      {decision === null && submitted !== "" && consent.isError && (
        <Alert variant="destructive" data-testid="device-not-found">
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>{t("device.notFoundTitle")}</AlertTitle>
          <AlertDescription>
            <Trans
              i18nKey="account:device.notFoundDescription"
              components={{ code: <code className="font-mono" /> }}
            />
          </AlertDescription>
        </Alert>
      )}

      {decision === null && consent.data && consent.data.status !== "pending" && (
        <Alert data-testid="device-already-decided">
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>{t("device.alreadyHandledTitle")}</AlertTitle>
          <AlertDescription>
            {t("device.alreadyHandledDescription")}
          </AlertDescription>
        </Alert>
      )}

      {decision === null && consent.data?.status === "pending" && (
        <Card data-testid="device-consent-card">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <Terminal className="h-4 w-4" />
              {t("device.authorizeTitle")}
            </CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            <p className="text-sm text-muted-foreground">
              <Trans
                i18nKey={
                  redirectMode
                    ? "account:device.appAuthorizeDescription"
                    : "account:device.authorizeDescription"
                }
                values={{ clientName: consent.data.clientName }}
                components={{
                  strong: (
                    <span
                      className="font-medium text-foreground"
                      data-testid="device-client-name"
                    />
                  ),
                }}
              />
            </p>

            <div className="flex flex-col gap-2">
              <Label htmlFor="device-org">{t("device.organization")}</Label>
              {isSingleOrg ? (
                <p
                  className="text-sm font-medium"
                  data-testid="device-org-readonly"
                >
                  {orgOptions[0].name || orgOptions[0].slug}
                </p>
              ) : (
                <Select value={selectedOrg} onValueChange={setSelectedOrg}>
                  <SelectTrigger id="device-org" data-testid="device-org-select">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {orgOptions.map((option) => (
                      <SelectItem key={option.slug} value={option.slug}>
                        {option.name || option.slug}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}
              <p className="text-xs text-muted-foreground">
                {t("device.organizationHint")}
              </p>
            </div>

            <div className="flex flex-col gap-2">
              <Label htmlFor="device-expiry">{t("tokens.expiration")}</Label>
              <Select value={expiryDays} onValueChange={setExpiryDays}>
                <SelectTrigger
                  id="device-expiry"
                  data-testid="device-expiry-select"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {TOKEN_EXPIRY_OPTIONS.map((option) => (
                    <SelectItem key={option.value} value={option.value}>
                      {t(option.labelKey)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <p className="text-xs text-muted-foreground">
              {t("device.expires", {
                time: new Date(consent.data.expiresAt).toLocaleTimeString(),
              })}
            </p>

            <dl
              className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 rounded-md border p-3 text-sm"
              data-testid="device-request-details"
              aria-label={t("device.requestDetails")}
            >
              <dt className="text-muted-foreground">{t("device.requestedAt")}</dt>
              <dd data-testid="device-requested-at">
                {new Date(consent.data.requestedAt).toLocaleString()}
              </dd>
              <dt className="text-muted-foreground">{t("device.requesterIp")}</dt>
              <dd className="break-all font-mono" data-testid="device-requester-ip">
                {consent.data.requesterIp || t("device.unknownValue")}
              </dd>
              <dt className="text-muted-foreground">{t("device.requesterClient")}</dt>
              <dd className="break-all" data-testid="device-requester-agent">
                {consent.data.requesterUserAgent || t("device.unknownValue")}
              </dd>
              {consent.data.approverIp && (
                <>
                  <dt className="text-muted-foreground">{t("device.approverIp")}</dt>
                  <dd className="break-all font-mono" data-testid="device-approver-ip">
                    {consent.data.approverIp}
                  </dd>
                </>
              )}
            </dl>

            {consent.data.requesterIp &&
              consent.data.approverIp &&
              consent.data.requesterIp !== consent.data.approverIp && (
                <p
                  className="text-sm text-destructive"
                  data-testid="device-different-network"
                >
                  {t("device.differentNetwork")}
                </p>
              )}

            {!redirectMode && (
              <Alert variant="destructive" data-testid="device-phishing-warning">
                <ShieldAlert className="h-4 w-4" />
                <AlertTitle>{t("device.phishingTitle")}</AlertTitle>
                <AlertDescription>{t("device.phishingWarning")}</AlertDescription>
              </Alert>
            )}

            {unverifiedApp && (
              <Alert variant="destructive" data-testid="device-unverified-app">
                <ShieldAlert className="h-4 w-4" />
                <AlertTitle>{t("device.unverifiedTitle")}</AlertTitle>
                <AlertDescription className="break-all">
                  {t("device.unverifiedWarning", {
                    extensionId:
                      consent.data.extensionId || t("device.unknownValue"),
                  })}
                </AlertDescription>
              </Alert>
            )}

            {needsConfirmation && (
              <label className="flex min-h-11 items-center gap-3 text-sm">
                <Checkbox
                  data-testid="device-confirm-started"
                  checked={confirmedStarted}
                  onCheckedChange={(value) => setConfirmedStarted(value === true)}
                />
                {t("device.confirmStarted")}
              </label>
            )}

            <div className="flex flex-col gap-2 sm:flex-row sm:justify-end">
              <Button
                type="button"
                variant="outline"
                className="w-full sm:w-auto"
                data-testid="device-deny"
                disabled={respond.isPending}
                onClick={() => decide(false)}
              >
                {t("device.deny")}
              </Button>
              <Button
                type="button"
                className="w-full sm:w-auto"
                data-testid="device-approve"
                disabled={
                  respond.isPending || (needsConfirmation && !confirmedStarted)
                }
                onClick={() => decide(true)}
              >
                {t("device.approve")}
              </Button>
            </div>
          </CardContent>
        </Card>
      )}

      {decision === "redirecting" && (
        <Alert data-testid="device-redirecting">
          <CheckCircle2 className="h-4 w-4" />
          <AlertTitle>
            {t("device.redirecting", { clientName: consent.data?.clientName })}
          </AlertTitle>
        </Alert>
      )}

      {decision === "approved" && (
        <Alert data-testid="device-approved">
          <CheckCircle2 className="h-4 w-4" />
          <AlertTitle>{t("device.approvedTitle")}</AlertTitle>
          <AlertDescription>
            {t("device.approvedDescription")}
          </AlertDescription>
        </Alert>
      )}

      {decision === "denied" && (
        <Alert variant="destructive" data-testid="device-denied">
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>{t("device.deniedTitle")}</AlertTitle>
          <AlertDescription>
            {t("device.deniedDescription")}
          </AlertDescription>
        </Alert>
      )}
    </div>
  );
}
