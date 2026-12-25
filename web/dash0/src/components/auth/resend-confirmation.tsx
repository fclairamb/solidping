import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Loader2 } from "lucide-react";

import { ApiError } from "@/api/client";
import { useResendConfirmation } from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { signInError } from "@/lib/sign-in-error";
import { cn } from "@/lib/utils";

/** The server sends one email a minute to an address. */
const COOLDOWN_SECONDS = 60;

const inSeconds = (seconds: number) => Date.now() + seconds * 1000;

interface ResendConfirmationProps {
  /** The address the sign-up was submitted with, not what an input holds now. */
  email: string;
  /** An email just left: start with the countdown running. */
  justSent?: boolean;
  className?: string;
}

/**
 * "Send it again" for the confirmation email of a sign-up, with a line about
 * the spam folder. Shown after signing up, and at sign-in when the address is
 * not confirmed yet.
 *
 * The server answers the same whether or not it sent anything, so the status
 * line cannot say more than "sent".
 */
export function ResendConfirmation({ email, justSent = false, className }: ResendConfirmationProps) {
  const { t } = useTranslation("auth");
  const resend = useResendConfirmation();
  const [availableAt, setAvailableAt] = useState(() => (justSent ? inSeconds(COOLDOWN_SECONDS) : 0));
  const [now, setNow] = useState(() => Date.now());
  const secondsLeft = Math.max(0, Math.ceil((availableAt - now) / 1000));
  const waiting = secondsLeft > 0;

  // Counted against the clock, so a throttled background tab stays right.
  useEffect(() => {
    if (!waiting) return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [waiting]);

  const wait = (seconds: number) => {
    setNow(Date.now());
    setAvailableAt(inSeconds(seconds));
  };

  const send = () =>
    resend.mutate(
      { email },
      {
        onSuccess: () => wait(COOLDOWN_SECONDS),
        onError: (err) => {
          if (err instanceof ApiError && err.status === 429) wait(err.retryAfter ?? COOLDOWN_SECONDS);
        },
      },
    );

  let label = t("confirmEmail.sendAgain");
  if (resend.isPending) label = t("confirmEmail.sending");
  else if (waiting) label = t("confirmEmail.sendAgainIn", { seconds: secondsLeft });

  return (
    <div className={cn("space-y-3 text-center", className)}>
      <p className="text-sm text-muted-foreground" data-testid="confirmation-spam-hint">
        {t("confirmEmail.spamHint")}
      </p>
      <Button
        type="button"
        variant="outline"
        className="h-auto min-h-10 w-full whitespace-normal py-2 tabular-nums"
        onClick={send}
        disabled={resend.isPending || waiting}
        data-testid="resend-confirmation-button"
      >
        {resend.isPending && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
        {label}
      </Button>
      {/* Always mounted: a live region added with its text may not be read. */}
      <p
        role="status"
        className={cn("break-words text-sm empty:hidden", resend.isError ? "text-destructive" : "text-muted-foreground")}
        data-testid="resend-confirmation-status"
      >
        {resend.isSuccess && t("confirmEmail.sent", { email })}
        {resend.isError && signInError(t, resend.error)}
      </p>
    </div>
  );
}
