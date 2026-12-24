import { useCallback, useEffect, useRef, useState } from "react";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { AlertCircle, Loader2, ShieldCheck } from "lucide-react";
import { toast } from "sonner";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { AuthSplitLayout } from "@/components/layout/auth-split-layout";
import { useAuth, type LoginResult } from "@/contexts/AuthContext";
import { TwoFactorChallenge } from "@/components/shared/two-factor-challenge";
import { ApiError } from "@/api/client";
import { DASH_BASE } from "@/lib/base-path";
import {
  exchangeHandoffCode,
  HANDOFF_COMPLETE_PATH,
  handoffVerifier,
  handoffLandingState,
  type HandoffLanding,
  membershipPendingNotice,
  resolveHandoffLanding,
} from "@/lib/auth-handoff";

interface CompleteSearch {
  code?: string;
  membershipPending?: string;
}

// Landing route of every federated login (spec 2026-09-25-12). The provider
// callback redirects here with a single-use handoff code instead of the
// session tokens; see lib/auth-handoff.ts.
export const Route = createFileRoute("/auth/complete")({
  validateSearch: (search: Record<string, unknown>): CompleteSearch => ({
    code: typeof search.code === "string" && search.code ? search.code : undefined,
    membershipPending:
      typeof search.membershipPending === "string" && search.membershipPending
        ? search.membershipPending
        : undefined,
  }),
  component: AuthCompletePage,
});

function AuthCompletePage() {
  const { t } = useTranslation("auth");
  const { t: tc } = useTranslation("common");
  const { code, membershipPending } = Route.useSearch();
  const navigate = useNavigate();
  const { applyLoginResponse, isAuthenticated, isLoading, org, user } = useAuth();
  const [exchangeFailed, setExchangeFailed] = useState(false);
  // The in-app landing, once the exchanged session is stored. Followed from an
  // effect below, not straight from the exchange: see there.
  const [landing, setLanding] = useState<
    Exclude<HandoffLanding, { href: string }> | null
  >(null);
  // A user with TOTP enabled: the exchange handed over a 2FA challenge, not a
  // session (spec 2026-10-16-14). Where to land is kept until the code passes.
  const [challenge, setChallenge] = useState<{
    tempToken: string;
    returnTo?: string;
    membershipPending?: string;
  } | null>(null);
  const [challengeError, setChallengeError] = useState<string | null>(null);
  const firedCodeRef = useRef<string | null>(null);
  const landingState = handoffLandingState(landing !== null, { isAuthenticated, isLoading });
  // Whether the page was opened with a code. The effect below strips the code
  // from the address bar right away, and the router may then hand back an
  // empty search: that must not read as "opened without a code" while the
  // exchange, or the 2FA code step that follows it, is still on screen.
  const [openedWithCode] = useState(() => Boolean(code));
  // Opened without a code, the page has nothing to exchange: usually a tab
  // reloaded or restored after its sign-in, since the code left the address bar.
  // A live session lands as it did after the login (effect below); only a
  // signed-out visitor sees the failure card.
  const signedOutWithoutCode = !openedWithCode && !isLoading && !isAuthenticated;
  // A session that was stored and then lost before the landing could be followed
  // is a failure too: the page would otherwise spin forever.
  const failed = signedOutWithoutCode || exchangeFailed || landingState === "stranded";
  // Keep the tab title in step with the card's title (same conditions).
  useDocumentTitle(
    failed
      ? t("authComplete.failedTitle")
      : challenge !== null && landing === null
        ? t("authComplete.twoFactorTitle")
        : t("authComplete.finishing"),
  );

  const followLanding = useCallback((resolved: HandoffLanding) => {
    if ("href" in resolved) {
      // An in-app deep path (or the MCP consent bounce through the login
      // page) outside this router's param shapes: a full navigation, as the
      // login page does.
      window.location.replace(resolved.href);
    } else {
      setLanding(resolved);
    }
  }, []);

  useEffect(() => {
    if (!code || firedCodeRef.current === code) return;
    firedCodeRef.current = code;

    const verifier = handoffVerifier(window.location.hash);

    // The code is single use and about to be spent, but until then it is a
    // credential: take it out of the address bar and this history entry right
    // away. Only the non-secret flag stays.
    const cleanSearch = membershipPending
      ? `?membershipPending=${encodeURIComponent(membershipPending)}`
      : "";
    window.history.replaceState(
      window.history.state,
      "",
      `${DASH_BASE}${HANDOFF_COMPLETE_PATH}${cleanSearch}`,
    );

    void (async () => {
      try {
        const data = await exchangeHandoffCode(code, verifier);

        // TOTP user: no session yet. Ask for the code, then land through the
        // same resolver with what the exchange said.
        if (data.requires2Fa && data.tempToken) {
          setChallenge({
            tempToken: data.tempToken,
            returnTo: data.returnTo,
            membershipPending: data.membershipPending || membershipPending,
          });
          return;
        }

        if (!data.user || !data.accessToken) {
          throw new Error("handoff exchange returned no session");
        }

        // Same funnel as a password login: stores the session, and sends a
        // flagged account straight to the forced password rotation.
        await applyLoginResponse({ ...data, user: data.user, accessToken: data.accessToken });
        if (
          data.user.mustChangePassword ||
          data.user.twoFactorEnrollmentRequired ||
          data.user.twoFactorStepUpRequired
        ) {
          return;
        }

        // Refused by the org the login started from, but landed on one the
        // user belongs to: /no-org's request-sent alert never renders on this
        // path, so say it here (spec 2026-09-25-15).
        const notice = membershipPendingNotice(data, membershipPending);
        if (notice) {
          // Longer than the default: it explains why the user is not where
          // they asked to go, and the dashboard is still loading under it.
          toast.info(t("authComplete.membershipPendingToast", notice), { duration: 10_000 });
        }

        followLanding(resolveHandoffLanding(data, membershipPending, DASH_BASE));
      } catch {
        setExchangeFailed(true);
      }
    })();
  }, [code, membershipPending, applyLoginResponse, followLanding, t]);

  // The second factor passed: verify2FA / useRecoveryCode already fed the
  // response to applyLoginResponse, so land like a session exchanged directly.
  const onChallengeVerified = (result: LoginResult) => {
    if (!challenge || result.mustChangePassword || result.twoFactorEnrollmentRequired) return;
    const notice = membershipPendingNotice(
      {
        organization: result.resolvedOrg ? { uid: "", slug: result.resolvedOrg } : undefined,
        membershipPending: challenge.membershipPending,
      },
      membershipPending,
    );
    if (notice) {
      toast.info(t("authComplete.membershipPendingToast", notice), { duration: 10_000 });
    }
    followLanding(
      resolveHandoffLanding(
        {
          organization: result.resolvedOrg ? { uid: "", slug: result.resolvedOrg } : undefined,
          returnTo: challenge.returnTo,
          membershipPending: challenge.membershipPending,
        },
        membershipPending,
        DASH_BASE,
      ),
    );
  };

  const goToLanding = useCallback(
    (target: Exclude<HandoffLanding, { href: string }>) => {
      if (target.to === "/no-org") {
        navigate({ to: "/no-org", search: target.search, replace: true });
      } else {
        navigate({ to: target.to, params: target.params, replace: true });
      }
    },
    [navigate],
  );

  // An in-app landing waits until the stored session has been rendered. The
  // router reads auth from its context, which only catches up when the app
  // re-renders; navigating in the same tick as applyLoginResponse let the org
  // route's beforeLoad see the previous, signed-out session and bounce the
  // fresh sign-in through /orgs/<org>/login (a full reload that also dropped
  // the membership-pending toast; spec 2026-09-25-15).
  useEffect(() => {
    if (!landing || landingState !== "go") return;
    goToLanding(landing);
  }, [landing, landingState, goToLanding]);

  // Opened without a code while signed in. An account that must rotate its
  // password is already on its way to that screen (AuthContext).
  const mustChangePassword = user?.mustChangePassword ?? false;
  useEffect(() => {
    if (openedWithCode || isLoading || !isAuthenticated || mustChangePassword) return;
    const target = resolveHandoffLanding(
      { organization: org ? { uid: "", slug: org } : undefined },
      membershipPending,
      DASH_BASE,
    );
    if (!("href" in target)) goToLanding(target);
  }, [
    openedWithCode,
    isLoading,
    isAuthenticated,
    mustChangePassword,
    org,
    membershipPending,
    goToLanding,
  ]);

  // The code step shows until the session it mints has a landing to follow.
  const showChallenge = !failed && challenge !== null && landing === null;

  return (
    <AuthSplitLayout>
      <Card className="w-full max-w-md border-t-4 border-t-brand">
        <CardHeader className="text-center">
          <div className="flex justify-center mb-4">
            {failed ? (
              <AlertCircle className="h-12 w-12 text-destructive" />
            ) : showChallenge ? (
              <ShieldCheck className="h-12 w-12 text-primary" />
            ) : (
              <Loader2 className="h-12 w-12 animate-spin text-primary" />
            )}
          </div>
          <CardTitle className="text-2xl">
            {failed
              ? t("authComplete.failedTitle")
              : showChallenge
                ? t("authComplete.twoFactorTitle")
                : t("authComplete.finishing")}
          </CardTitle>
        </CardHeader>
        <CardContent className={showChallenge ? undefined : "text-center"}>
          {showChallenge && (
            <div className="space-y-4">
              {challengeError && (
                <Alert variant="destructive" data-testid="login-error">
                  <AlertCircle className="h-4 w-4" />
                  <AlertDescription>{challengeError}</AlertDescription>
                </Alert>
              )}
              <TwoFactorChallenge
                tempToken={challenge.tempToken}
                onAttempt={() => setChallengeError(null)}
                onVerified={onChallengeVerified}
                onError={(err, message) =>
                  setChallengeError(
                    message ?? (err instanceof ApiError ? err.message : tc("unexpectedError")),
                  )
                }
                onBack={() => navigate({ to: "/login", search: { returnTo: undefined } })}
              />
            </div>
          )}
          {failed && (
            <div className="space-y-4">
              <Alert variant="destructive">
                <AlertCircle className="h-4 w-4" />
                <AlertDescription>{t("authComplete.failedDescription")}</AlertDescription>
              </Alert>
              <Link
                to="/login"
                search={{ returnTo: undefined }}
                className="text-primary underline underline-offset-4 hover:underline text-sm"
                data-testid="auth-complete-back-to-login"
              >
                {t("backToLogin")}
              </Link>
            </div>
          )}
        </CardContent>
      </Card>
    </AuthSplitLayout>
  );
}
