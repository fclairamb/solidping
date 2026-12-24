import { useState } from "react";
import { createFileRoute } from "@tanstack/react-router";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { AlertCircle, CheckCircle2, Loader2, Smartphone } from "lucide-react";
import { ApiError } from "@/api/client";
import { AuthSplitLayout } from "@/components/layout/auth-split-layout";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { type AppSignInDecision, decideAppSignIn, fetchAppSignIn } from "@/lib/app-sign-in";

interface ConfirmSearch {
  requestId?: string;
}

// Where a sign-in started by a mobile app stops and asks (spec 2026-12-22-01).
// Any app on the phone can start one, so Continue must stay a deliberate tap:
// never submit it automatically.
export const Route = createFileRoute("/auth/app/confirm")({
  validateSearch: (search: Record<string, unknown>): ConfirmSearch => ({
    requestId:
      typeof search.requestId === "string" && search.requestId ? search.requestId : undefined,
  }),
  component: AppSignInConfirmPage,
});

function isUnusable(error: unknown): boolean {
  return error instanceof ApiError && error.status === 401;
}

function AppSignInConfirmPage() {
  const { t } = useTranslation("auth");
  const { t: tc } = useTranslation("common");
  const { requestId = "" } = Route.useSearch();
  const [answered, setAnswered] = useState<{
    decision: AppSignInDecision;
    redirectUrl: string;
  } | null>(null);
  // Keep the tab title in step with the card's title.
  useDocumentTitle(answered ? t("appSignIn.title") : t("appSignIn.loading"));

  const signIn = useQuery({
    queryKey: ["app-sign-in", requestId],
    queryFn: () => fetchAppSignIn(requestId),
    // Answering consumes the request: a refetch would replace the outcome.
    enabled: requestId !== "" && answered === null,
    retry: false,
    refetchOnWindowFocus: false,
  });

  const decide = useMutation({
    mutationFn: (decision: AppSignInDecision) => decideAppSignIn(requestId, decision),
    onSuccess: (redirectUrl, decision) => {
      setAnswered({ decision, redirectUrl });
      window.location.assign(redirectUrl);
    },
  });

  const failed = requestId === "" || signIn.isError || isUnusable(decide.error);
  const account = signIn.data ? signIn.data.email || signIn.data.name || "" : "";

  let icon = <Loader2 className="h-12 w-12 animate-spin text-primary" />;
  let title = t("appSignIn.loading");
  if (answered) {
    icon = <CheckCircle2 className="h-12 w-12 text-primary" />;
    title =
      answered.decision === "confirm" ? t("appSignIn.confirmedTitle") : t("appSignIn.cancelledTitle");
  } else if (failed) {
    icon = <AlertCircle className="h-12 w-12 text-destructive" />;
    title = t("authComplete.failedTitle");
  } else if (signIn.data) {
    icon = <Smartphone className="h-12 w-12 text-primary" />;
    title = t("appSignIn.title");
  }

  return (
    <AuthSplitLayout>
      <Card className="w-full max-w-md border-t-4 border-t-brand" data-testid="app-sign-in-card">
        <CardHeader className="text-center">
          <div className="mb-4 flex justify-center">{icon}</div>
          <CardTitle className="text-2xl" data-testid="app-sign-in-title">
            {title}
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-4 text-center">
          {answered ? (
            <>
              <p className="text-sm text-muted-foreground">{t("appSignIn.returnToApp")}</p>
              {/* A button, not a link: the address carries a live code, which must
                  not sit in the page. */}
              <Button
                variant="outline"
                size="lg"
                className="w-full"
                onClick={() => window.location.assign(answered.redirectUrl)}
                data-testid="app-sign-in-open-app"
              >
                {t("appSignIn.openApp")}
              </Button>
            </>
          ) : failed ? (
            <Alert variant="destructive" className="text-left" data-testid="app-sign-in-failed">
              <AlertCircle className="h-4 w-4" />
              <AlertDescription>{t("appSignIn.failedDescription")}</AlertDescription>
            </Alert>
          ) : signIn.data ? (
            <>
              <p className="break-words" data-testid="app-sign-in-question">
                {t("appSignIn.question", { account })}
              </p>
              <p className="text-sm text-muted-foreground" data-testid="app-sign-in-warning">
                {t("appSignIn.warning")}
              </p>
              {decide.isError && (
                <Alert variant="destructive" className="text-left" data-testid="app-sign-in-error">
                  <AlertCircle className="h-4 w-4" />
                  <AlertDescription>{tc("unexpectedError")}</AlertDescription>
                </Alert>
              )}
              <div className="flex flex-col gap-3">
                <Button
                  size="lg"
                  className="w-full"
                  disabled={decide.isPending}
                  onClick={() => decide.mutate("confirm")}
                  data-testid="app-sign-in-continue"
                >
                  {t("appSignIn.continue")}
                </Button>
                <Button
                  variant="outline"
                  size="lg"
                  className="w-full"
                  disabled={decide.isPending}
                  onClick={() => decide.mutate("cancel")}
                  data-testid="app-sign-in-cancel"
                >
                  {tc("cancel")}
                </Button>
              </div>
            </>
          ) : null}
        </CardContent>
      </Card>
    </AuthSplitLayout>
  );
}
