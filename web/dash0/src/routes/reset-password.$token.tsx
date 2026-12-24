import { useState } from "react";
import { createFileRoute, Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { AlertCircle, CheckCircle2, Loader2 } from "lucide-react";

import { Logo } from "@/components/ui/logo";
import { cn } from "@/lib/utils";
import { AuthSplitLayout } from "@/components/layout/auth-split-layout";
import { useResetPassword } from "@/api/hooks";
import { loginLinkFor, readPendingLoginReturn } from "@/lib/pending-login-return";

// Same base path the login page matches `returnTo` against.
const BASE_PATH = import.meta.env.VITE_BASE_URL || "";

export const Route = createFileRoute("/reset-password/$token")({
  component: ResetPasswordPage,
});

function ResetPasswordPage() {
  const { t } = useTranslation("auth");
  const { token } = Route.useParams();
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [success, setSuccess] = useState(false);
  // The card's title doubles as the page heading; mirror it in the tab title.
  useDocumentTitle(success ? t("passwordResetSuccess") : t("resetYourPassword"));
  const resetPassword = useResetPassword();
  // Where the visitor was going when they asked for the reset (saved by the
  // forgot-password page in this browser), so "Sign in" lands there.
  const [loginReturn] = useState(() => readPendingLoginReturn(BASE_PATH));

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);

    if (password.length < 8) {
      setError(t("passwordTooShort", { ns: "common" }));
      return;
    }

    try {
      await resetPassword.mutateAsync({ token, password });
      setSuccess(true);
    } catch (err) {
      const apiErr = err as { code?: string; message?: string };
      if (apiErr.code === "PASSWORD_RESET_EXPIRED") {
        setError(t("passwordResetExpired"));
      } else {
        setError(apiErr.message || t("passwordResetExpired"));
      }
    }
  };

  return (
    <AuthSplitLayout>
      <Card className="w-full max-w-md border-t-4 border-t-brand">
        <CardHeader className="text-center">
          {/* Below lg the layout shows the wordmark above the card: the card's
              own mark only appears on lg+, so a phone sees one mark. */}
          <div className={cn("mb-4 justify-center", success || error ? "flex" : "hidden lg:flex")}>
            {success ? (
              <CheckCircle2 className="h-12 w-12 text-green-500" />
            ) : error ? (
              <AlertCircle className="h-12 w-12 text-destructive" />
            ) : (
              <Logo size={64} />
            )}
          </div>
          <CardTitle className="text-2xl" asChild>
            <h1>{success ? t("passwordResetSuccess") : t("resetYourPassword")}</h1>
          </CardTitle>
        </CardHeader>
        <CardContent>
          {success ? (
            <div className="text-center space-y-4">
              <p className="text-muted-foreground">{t("canNowLogin")}</p>
              <Link
                {...loginLinkFor(loginReturn)}
                className="text-primary underline underline-offset-4 hover:underline text-sm"
              >
                {t("signIn")}
              </Link>
            </div>
          ) : (
            <form onSubmit={handleSubmit} className="space-y-4">
              {error && (
                <Alert variant="destructive">
                  <AlertCircle className="h-4 w-4" />
                  <AlertDescription>
                    {error}
                    {error === t("passwordResetExpired") && (
                      <>
                        {" "}
                        <Link
                          to="/forgot-password"
                          search={{
                            email: undefined,
                            returnTo: loginReturn.returnTo,
                            org: loginReturn.org,
                          }}
                          className="underline"
                        >
                          {t("requestNewReset")}
                        </Link>
                      </>
                    )}
                  </AlertDescription>
                </Alert>
              )}
              <div className="space-y-2">
                <Label htmlFor="password">{t("newPassword")}</Label>
                <PasswordInput
                  id="password"
                  autoComplete="new-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                  disabled={resetPassword.isPending}
                />
              </div>
              <Button
                type="submit"
                className="w-full"
                disabled={resetPassword.isPending}
              >
                {resetPassword.isPending ? (
                  <>
                    <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                    {t("resettingPassword")}
                  </>
                ) : (
                  t("resetPassword")
                )}
              </Button>
            </form>
          )}
        </CardContent>
      </Card>
    </AuthSplitLayout>
  );
}
