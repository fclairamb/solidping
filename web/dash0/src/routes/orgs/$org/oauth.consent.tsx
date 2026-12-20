import { createFileRoute } from "@tanstack/react-router";
import { Trans, useTranslation } from "react-i18next";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import {
  ShieldCheck,
  Eye,
  Pencil,
  AlertCircle,
  AlertTriangle,
  ExternalLink,
} from "lucide-react";
import { isLoopbackRedirect, redirectHost } from "@/lib/oauth-redirect";

// Consent screen for the embedded MCP OAuth 2.1 authorization server
// (spec 2026-06-20-03). The server-side /authorize endpoint validates every
// parameter and redirects a logged-in user here with the validated values in the
// query string. The user reviews the requested scope and either approves —
// submitting a native POST form to /api/v1/oauth/authorize, which mints the
// single-use code and redirects back to the client — or denies, returning to the
// client's redirect_uri with an access_denied error.
//
// The form is a native browser submit (not an apiFetch) so the access_token
// cookie rides along and the browser follows the server's 302 to the client.
// Auth is enforced by the parent /orgs/$org layout, which redirects to login
// with returnTo when there is no session (frontend 401 convention).
//
// Consent-phishing guard (spec 2026-12-13-05): anyone can register a client,
// so the page shows the client's self-declared name as such, the host the code
// will be sent to, and a warning when that host is not a loopback listener.

interface ConsentSearch {
  client_id?: string;
  client_name?: string;
  redirect_uri?: string;
  response_type?: string;
  scope?: string;
  state?: string;
  resource?: string;
  code_challenge?: string;
  code_challenge_method?: string;
}

function str(v: unknown): string | undefined {
  return typeof v === "string" ? v : undefined;
}

export const Route = createFileRoute("/orgs/$org/oauth/consent")({
  validateSearch: (search: Record<string, unknown>): ConsentSearch => ({
    client_id: str(search.client_id),
    client_name: str(search.client_name),
    redirect_uri: str(search.redirect_uri),
    response_type: str(search.response_type),
    scope: str(search.scope),
    state: str(search.state),
    resource: str(search.resource),
    code_challenge: str(search.code_challenge),
    code_challenge_method: str(search.code_challenge_method),
  }),
  component: ConsentPage,
});

const AUTHORIZE_ENDPOINT = "/api/v1/oauth/authorize";

// The client name is attacker-controlled, so it never goes through <Trans>,
// which parses its interpolated string as markup. The translation is rendered
// with a marker instead, and the value is inserted as a plain text node.
const VALUE_MARKER = "\u0000VALUE\u0000";

function WithValue({
  template,
  value,
  className,
  testId,
}: {
  template: string;
  value: string;
  className: string;
  testId: string;
}) {
  const [before, ...rest] = template.split(VALUE_MARKER);
  return (
    <>
      {before}
      <span className={className} data-testid={testId}>
        {value}
      </span>
      {rest.join("")}
    </>
  );
}

function ConsentPage() {
  const { t } = useTranslation("auth");
  const search = Route.useSearch();
  const { org } = Route.useParams();

  const scope = search.scope ?? "mcp";
  const isReadOnly = scope.split(/\s+/).every((s) => s === "mcp:read");
  const clientName = search.client_name?.trim() ?? "";
  const host = redirectHost(search.redirect_uri ?? "");
  const isLoopback = isLoopbackRedirect(search.redirect_uri ?? "");

  // Missing required params means the user landed here without going through the
  // validated /authorize endpoint — refuse rather than render a misleading form.
  const missingRequired =
    !search.client_id ||
    !search.redirect_uri ||
    !host ||
    !search.code_challenge ||
    !search.resource;

  if (missingRequired) {
    return (
      <div className="mx-auto flex max-w-lg flex-col gap-4 p-4">
        <Alert variant="destructive">
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>{t("oauthConsent.invalidTitle")}</AlertTitle>
          <AlertDescription>
            {t("oauthConsent.invalidDescription")}
          </AlertDescription>
        </Alert>
      </div>
    );
  }

  // Hidden fields mirror the validated query params straight back to the server,
  // which re-validates them — the consent UI cannot alter the grant.
  const hidden: Array<[string, string | undefined]> = [
    ["client_id", search.client_id],
    ["redirect_uri", search.redirect_uri],
    ["response_type", search.response_type ?? "code"],
    ["scope", scope],
    ["state", search.state],
    ["resource", search.resource],
    ["code_challenge", search.code_challenge],
    ["code_challenge_method", search.code_challenge_method ?? "S256"],
  ];

  return (
    <div className="mx-auto flex max-w-lg flex-col gap-4 p-4">
      <Card data-testid="oauth-consent-card">
        <CardHeader>
          <div className="flex items-center gap-2">
            <ShieldCheck className="h-5 w-5 text-primary" />
            <CardTitle>{t("oauthConsent.title")}</CardTitle>
          </div>
          <CardDescription>
            <Trans
              i18nKey="auth:oauthConsent.description"
              values={{ org }}
              components={{ strong: <span className="font-medium" /> }}
            />
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          <div className="flex flex-col gap-1 text-sm">
            <p data-testid="oauth-consent-client-name">
              {clientName ? (
                <WithValue
                  template={t("oauthConsent.clientName", { name: VALUE_MARKER })}
                  value={clientName}
                  className="font-medium"
                  testId="oauth-consent-client-name-value"
                />
              ) : (
                t("oauthConsent.clientNameMissing")
              )}
            </p>
            <p
              className="break-all text-xs text-muted-foreground"
              data-testid="oauth-consent-client-id"
            >
              {t("oauthConsent.clientId", { clientId: search.client_id })}
            </p>
          </div>

          <div
            className="flex items-center gap-2 rounded-md border p-3 text-base"
            data-testid="oauth-consent-redirect-host"
          >
            <ExternalLink className="h-4 w-4 shrink-0" />
            <span className="break-all">
              <WithValue
                template={t("oauthConsent.redirectHost", { host: VALUE_MARKER })}
                value={host}
                className="font-semibold"
                testId="oauth-consent-redirect-host-value"
              />
            </span>
          </div>

          {!isLoopback && (
            <Alert variant="destructive" data-testid="oauth-consent-remote-warning">
              <AlertTriangle className="h-4 w-4" />
              <AlertTitle>{t("oauthConsent.remoteWarningTitle")}</AlertTitle>
              <AlertDescription>
                {t("oauthConsent.remoteWarningDescription", { host })}
              </AlertDescription>
            </Alert>
          )}

          <Alert>
            {isReadOnly ? (
              <Eye className="h-4 w-4" />
            ) : (
              <Pencil className="h-4 w-4" />
            )}
            <AlertTitle>
              {isReadOnly
                ? t("oauthConsent.readOnlyTitle")
                : t("oauthConsent.readWriteTitle")}
            </AlertTitle>
            <AlertDescription>
              {isReadOnly
                ? t("oauthConsent.readOnlyDescription")
                : t("oauthConsent.readWriteDescription")}
            </AlertDescription>
          </Alert>

          <div className="flex flex-col gap-2 sm:flex-row sm:justify-end">
            {/* Deny: POST with deny=1 so the server redirects back with access_denied. */}
            <form method="POST" action={AUTHORIZE_ENDPOINT} className="w-full sm:w-auto">
              {hidden.map(([name, value]) => (
                <input key={name} type="hidden" name={name} value={value ?? ""} />
              ))}
              <input type="hidden" name="decision" value="deny" />
              <Button
                type="submit"
                variant="outline"
                className="w-full"
                data-testid="oauth-consent-deny"
              >
                {t("oauthConsent.deny")}
              </Button>
            </form>
            {/* Approve: POST mints the auth code and redirects to the client. */}
            <form method="POST" action={AUTHORIZE_ENDPOINT} className="w-full sm:w-auto">
              {hidden.map(([name, value]) => (
                <input key={name} type="hidden" name={name} value={value ?? ""} />
              ))}
              <input type="hidden" name="decision" value="approve" />
              <Button type="submit" className="w-full" data-testid="oauth-consent-approve">
                {t("oauthConsent.approve")}
              </Button>
            </form>
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
