import { useState } from "react";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Logo } from "@/components/ui/logo";
import {
  AlertCircle,
  AlertTriangle,
  Loader2,
  LogOut,
  Mail,
  RotateCw,
} from "lucide-react";
import { ApiError, getToken } from "@/api/client";
import { useInviteInfo, useAcceptInvite } from "@/api/hooks";
import { useAuth } from "@/contexts/AuthContext";
import { isInviteInvalidError } from "@/lib/invite-error";
import { inviteReturnTo } from "@/lib/login-destination";
import { oauthErrorMessage } from "@/lib/oauth-error";
import { browserTimezone } from "@/lib/languages";

// App base path (build-time constant), the prefix of an invite returnTo.
const BASE_PATH = import.meta.env.VITE_BASE_URL || "";

// Server refusals of an acceptance by the wrong person (spec 2026-10-16-06).
const INVITE_LOGIN_REQUIRED = "INVITE_LOGIN_REQUIRED";
const INVITE_EMAIL_MISMATCH = "INVITE_EMAIL_MISMATCH";

export const Route = createFileRoute("/invite/$token")({
  // A provider sign-in started from this invitation comes back here when it
  // fails (the invitation is its redirect_uri), with the reason in
  // error_description: show it, or the visitor sees the page again with no
  // explanation.
  validateSearch: (search: Record<string, unknown>): { error?: string; error_description?: string } => ({
    error: typeof search.error === "string" ? search.error : undefined,
    error_description:
      typeof search.error_description === "string" ? search.error_description : undefined,
  }),
  component: AcceptInvitePage,
});

function AcceptInvitePage() {
  const { t, i18n } = useTranslation(["auth", "common"]);
  const { token } = Route.useParams();
  const { error: oauthErrorCode, error_description: oauthErrorDescription } = Route.useSearch();
  const oauthError = oauthErrorMessage(t, oauthErrorCode, oauthErrorDescription);
  const navigate = useNavigate();
  const {
    data: inviteInfo,
    isLoading: infoLoading,
    error: infoError,
    isRefetching: infoRefetching,
    refetch: refetchInviteInfo,
  } = useInviteInfo(token);
  // Keep the tab title in step with the card's title.
  useDocumentTitle(
    inviteInfo?.orgName ? t("auth:invite.joinTitle", { orgName: inviteInfo.orgName }) : undefined,
  );
  const acceptInvite = useAcceptInvite();
  const { acceptInviteSession, logout, user } = useAuth();

  const isAuthenticated = !!getToken();
  const returnTo = inviteReturnTo(BASE_PATH, token);

  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [emailMismatch, setEmailMismatch] = useState(false);
  const [signingOut, setSigningOut] = useState(false);

  // An invitation for an existing account is accepted only signed in as that
  // account: send the visitor to log in, then back here.
  const goToLogin = () => {
    navigate({
      to: "/login",
      search: { returnTo, notice: "invite_login_required" },
    });
  };

  const handleSignOutAndContinue = async () => {
    setSigningOut(true);
    await logout();
    window.location.replace(returnTo);
  };

  const handleAcceptAuthenticated = async () => {
    setError(null);
    setEmailMismatch(false);
    try {
      const result = await acceptInvite.mutateAsync({ token });
      acceptInviteSession(result);
      navigate({
        to: "/orgs/$org",
        params: { org: result.organization.slug },
      });
    } catch (err) {
      if (err instanceof ApiError && err.code === INVITE_EMAIL_MISMATCH) {
        setEmailMismatch(true);
      } else if (err instanceof ApiError) {
        setError(err.message);
      } else {
        setError(t("auth:unexpectedError"));
      }
    }
  };

  const handleAcceptNewUser = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);

    if (password.length < 8) {
      setError(t("auth:passwordTooShort"));
      return;
    }

    // A new account starts with this page's language and the browser's
    // timezone (spec 2026-10-21-01).
    const body = {
      token,
      name: name || undefined,
      password,
      locale: i18n.resolvedLanguage,
      timezone: browserTimezone(),
    };
    try {
      let result;
      try {
        result = await acceptInvite.mutateAsync(body);
      } catch (err) {
        // A stale HttpOnly session cookie the page cannot see makes the call
        // authenticated: the server refuses it with a 401 and clears that
        // cookie. Retry once, now anonymous.
        if (
          err instanceof ApiError &&
          err.status === 401 &&
          err.code !== INVITE_LOGIN_REQUIRED
        ) {
          result = await acceptInvite.mutateAsync(body);
        } else {
          throw err;
        }
      }
      acceptInviteSession(result);
      navigate({
        to: "/orgs/$org",
        params: { org: result.organization.slug },
      });
    } catch (err) {
      if (err instanceof ApiError && err.code === INVITE_LOGIN_REQUIRED) {
        goToLogin();
      } else if (err instanceof ApiError && err.code === INVITE_EMAIL_MISMATCH) {
        setEmailMismatch(true);
      } else if (err instanceof ApiError) {
        setError(err.message);
      } else {
        setError(t("auth:unexpectedError"));
      }
    }
  };

  if (infoLoading) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-background p-4">
        <Card className="w-full max-w-md border-t-4 border-t-brand">
          <CardContent className="flex items-center justify-center py-12">
            <Loader2 className="h-8 w-8 animate-spin text-primary" />
          </CardContent>
        </Card>
      </div>
    );
  }

  // Only a genuinely dead token (404 NOT_FOUND / 410 EXPIRED) means "invalid
  // or expired". A 429, a 5xx, or a network failure is transient — telling
  // someone their perfectly valid invitation has expired when the server
  // merely rate-limited them is a dead end they cannot recover from, so those
  // get a distinct, retryable state instead.
  if (infoError && !isInviteInvalidError(infoError)) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-background p-4">
        <Card className="w-full max-w-md border-t-4 border-t-brand">
          <CardHeader className="text-center">
            <div className="flex justify-center mb-4">
              <AlertTriangle className="h-12 w-12 text-destructive" />
            </div>
            <CardTitle className="text-2xl" data-testid="invite-temporary-error">
              {t("auth:invite.temporaryError")}
            </CardTitle>
          </CardHeader>
          <CardContent className="text-center space-y-4">
            <p className="text-muted-foreground">
              {t("auth:invite.temporaryErrorDescription")}
            </p>
            <Button onClick={() => void refetchInviteInfo()} disabled={infoRefetching}>
              {infoRefetching ? (
                <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              ) : (
                <RotateCw className="mr-2 h-4 w-4" />
              )}
              {t("common:retry")}
            </Button>
          </CardContent>
        </Card>
      </div>
    );
  }

  if (infoError || !inviteInfo) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-background p-4">
        <Card className="w-full max-w-md border-t-4 border-t-brand">
          <CardHeader className="text-center">
            <div className="flex justify-center mb-4">
              <AlertCircle className="h-12 w-12 text-destructive" />
            </div>
            <CardTitle className="text-2xl" data-testid="invite-invalid">
              {t("auth:invite.invalid")}
            </CardTitle>
          </CardHeader>
          <CardContent className="text-center">
            <p className="text-muted-foreground">
              {t("auth:invite.invalidDescription")}
            </p>
          </CardContent>
        </Card>
      </div>
    );
  }

  return (
    <div className="min-h-screen flex items-center justify-center bg-background p-4">
      <Card className="w-full max-w-md border-t-4 border-t-brand">
        <CardHeader className="text-center">
          <div className="flex justify-center mb-4">
            <Logo size={64} />
          </div>
          <CardTitle className="text-2xl">
            {t("auth:invite.joinTitle", { orgName: inviteInfo.orgName })}
          </CardTitle>
          <p className="text-sm text-muted-foreground mt-1">
            {t("auth:invite.invitedAs")}{" "}
            <span className="font-medium" data-testid="invite-role">
              {inviteInfo.role}
            </span>
          </p>
          {isAuthenticated ? (
            <p
              className="mt-3 text-sm text-muted-foreground"
              data-testid="invite-already-signed-in"
            >
              {t("auth:invite.alreadySignedIn")}
            </p>
          ) : inviteInfo.email ? (
            <div className="mt-3 flex items-center justify-center gap-2 text-sm">
              <Mail className="h-4 w-4 shrink-0 text-muted-foreground" />
              <span
                className="break-all"
                title={inviteInfo.email}
                data-testid="invite-email"
              >
                {t("auth:invite.creatingAccountFor", {
                  email: inviteInfo.email,
                })}
              </span>
            </div>
          ) : null}
        </CardHeader>
        <CardContent>
          {error && (
            <Alert variant="destructive" className="mb-4">
              <AlertCircle className="h-4 w-4" />
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}

          {!error && oauthError && (
            <Alert variant="destructive" className="mb-4" data-testid="invite-oauth-error">
              <AlertCircle className="h-4 w-4" />
              <AlertDescription>{oauthError}</AlertDescription>
            </Alert>
          )}

          {emailMismatch ? (
            <div className="space-y-4" data-testid="invite-email-mismatch">
              <Alert variant="destructive">
                <AlertCircle className="h-4 w-4" />
                <AlertDescription className="break-all">
                  {t("auth:invite.emailMismatch", {
                    inviteEmail: inviteInfo.email,
                    currentEmail: user?.email ?? "",
                  })}
                </AlertDescription>
              </Alert>
              <Button
                className="w-full"
                onClick={() => void handleSignOutAndContinue()}
                disabled={signingOut}
              >
                {signingOut ? (
                  <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                ) : (
                  <LogOut className="mr-2 h-4 w-4" />
                )}
                {t("auth:invite.signOutAndContinue")}
              </Button>
            </div>
          ) : isAuthenticated ? (
            <Button
              className="w-full"
              onClick={handleAcceptAuthenticated}
              disabled={acceptInvite.isPending}
            >
              {acceptInvite.isPending ? (
                <>
                  <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                  {t("auth:invite.joining")}
                </>
              ) : (
                t("auth:acceptInvitation")
              )}
            </Button>
          ) : (
            <form onSubmit={handleAcceptNewUser} className="space-y-4">
              <div className="space-y-2">
                <Label htmlFor="name">{t("auth:nameOptional")}</Label>
                <Input
                  id="name"
                  type="text"
                  placeholder={t("auth:yourNamePlaceholder")}
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  disabled={acceptInvite.isPending}
                />
              </div>

              <div className="space-y-2">
                <Label htmlFor="password">{t("common:password")}</Label>
                <PasswordInput
                  id="password"
                  autoComplete="new-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                  disabled={acceptInvite.isPending}
                />
              </div>

              <Button
                type="submit"
                className="w-full"
                disabled={acceptInvite.isPending}
              >
                {acceptInvite.isPending ? (
                  <>
                    <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                    {t("auth:invite.joining")}
                  </>
                ) : (
                  t("auth:invite.createAndJoin")
                )}
              </Button>

              <p className="text-center text-sm text-muted-foreground">
                {t("auth:invite.alreadyHaveAccount")}{" "}
                <Link
                  to="/login"
                  search={{ returnTo }}
                  className="font-medium text-primary underline underline-offset-4 hover:underline"
                  data-testid="invite-sign-in-link"
                >
                  {t("auth:invite.signInToAccept")}
                </Link>
              </p>
            </form>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
