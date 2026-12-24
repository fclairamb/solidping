import { useState } from "react";
import { createFileRoute, Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Logo } from "@/components/ui/logo";
import { cn } from "@/lib/utils";
import { AuthSplitLayout } from "@/components/layout/auth-split-layout";
import { AlertCircle, CheckCircle2, Loader2 } from "lucide-react";
import { ApiError } from "@/api/client";
import { useRequestPasswordReset } from "@/api/hooks";
import {
  loginLinkFor,
  readPendingLoginReturn,
  sanitizeLoginReturn,
  savePendingLoginReturn,
} from "@/lib/pending-login-return";

// Same base path the login page matches `returnTo` against.
const BASE_PATH = import.meta.env.VITE_BASE_URL || "";

export const Route = createFileRoute("/forgot-password")({
  validateSearch: (search: Record<string, unknown>) => ({
    email: typeof search.email === "string" ? search.email : undefined,
    // The deep link and org of the login page the visitor came from, so the
    // way back (and the emailed reset link) lands where they were going.
    returnTo: typeof search.returnTo === "string" ? search.returnTo : undefined,
    org: typeof search.org === "string" ? search.org : undefined,
  }),
  component: ForgotPasswordPage,
});

function ForgotPasswordPage() {
  const { t } = useTranslation("auth");
  const { email: emailParam, returnTo, org } = Route.useSearch();
  // From the URL when coming from a login page, else from a reset already in
  // progress (the "request a new link" path of an expired reset page).
  const [loginReturn] = useState(() => {
    const fromUrl = sanitizeLoginReturn({ returnTo, org }, BASE_PATH);
    return fromUrl.returnTo || fromUrl.org ? fromUrl : readPendingLoginReturn(BASE_PATH);
  });
  const backToLogin = loginLinkFor(loginReturn);
  const [email, setEmail] = useState(emailParam ?? "");
  const [submitted, setSubmitted] = useState(false);
  // The card's title doubles as the page heading; mirror it in the tab title.
  useDocumentTitle(submitted ? t("checkYourEmail") : t("resetYourPassword"));
  const [error, setError] = useState<string | null>(null);
  const requestReset = useRequestPasswordReset();

  // Anti-enumeration is the *server's* job — it returns 200 for both valid
  // and invalid emails. Real network / 429 / 500 failures must surface so
  // the user knows to retry; swallowing them as success is misleading.
  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    try {
      await requestReset.mutateAsync({ email });
      // The reset link opens in a new tab with only the token: keep the deep
      // link where the reset page can find it.
      savePendingLoginReturn(loginReturn, BASE_PATH);
      setSubmitted(true);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || t("resetSendFailed"));
      } else {
        setError(t("resetSendFailed"));
      }
    }
  };

  return (
    <AuthSplitLayout>
      <Card className="w-full max-w-md border-t-4 border-t-brand">
        <CardHeader className="text-center">
          {/* Below lg the layout shows the wordmark above the card: the card's
              own mark only appears on lg+, so a phone sees one mark. */}
          <div className={cn("mb-4 justify-center", submitted ? "flex" : "hidden lg:flex")}>
            {submitted ? (
              <CheckCircle2 className="h-12 w-12 text-green-500" />
            ) : (
              <Logo size={64} />
            )}
          </div>
          <CardTitle className="text-2xl" asChild>
            <h1>{submitted ? t("checkYourEmail") : t("resetYourPassword")}</h1>
          </CardTitle>
        </CardHeader>
        <CardContent>
          {submitted ? (
            <div className="text-center space-y-4">
              <p className="text-muted-foreground">{t("resetLinkSent")}</p>
              <Link
                {...backToLogin}
                className="text-primary underline underline-offset-4 hover:underline text-sm"
              >
                {t("backToLogin")}
              </Link>
            </div>
          ) : (
            <form onSubmit={handleSubmit} className="space-y-4">
              {error && (
                <Alert variant="destructive">
                  <AlertCircle className="h-4 w-4" />
                  <AlertDescription>{error}</AlertDescription>
                </Alert>
              )}
              <div className="space-y-2">
                <Label htmlFor="email">{t("email", { ns: "common" })}</Label>
                <Input
                  id="email"
                  type="email"
                  autoComplete="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  required
                  disabled={requestReset.isPending}
                />
              </div>
              <Button
                type="submit"
                className="w-full"
                disabled={requestReset.isPending}
              >
                {requestReset.isPending ? (
                  <>
                    <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                    {t("sendingResetLink")}
                  </>
                ) : (
                  t("sendResetLink")
                )}
              </Button>
              <div className="text-center">
                <Link
                  {...backToLogin}
                  className="text-sm text-muted-foreground underline underline-offset-4 hover:underline"
                >
                  {t("backToLogin")}
                </Link>
              </div>
            </form>
          )}
        </CardContent>
      </Card>
    </AuthSplitLayout>
  );
}
