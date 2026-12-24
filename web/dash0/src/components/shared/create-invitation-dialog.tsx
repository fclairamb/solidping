import { useEffect, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import {
  AlertCircle,
  AlertTriangle,
  Check,
  Copy,
  Loader2,
  Mail,
  Plus,
} from "lucide-react";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  useCreateInvitation,
  type CreateInvitationResponse,
} from "@/api/hooks";
import { accountRefusal } from "@/lib/account-refusal";
import { copyTextOrToast } from "@/lib/clipboard";

interface CreateInvitationDialogProps {
  org: string;
  trigger?: ReactNode;
  onCreated?: (inviteUrl: string) => void;
}

export function CreateInvitationDialog({
  org,
  trigger,
  onCreated,
}: CreateInvitationDialogProps) {
  const { t } = useTranslation("org");
  const { t: tc } = useTranslation("common");
  const { t: ta } = useTranslation("auth");
  const createInvitation = useCreateInvitation(org);

  const [dialogOpen, setDialogOpen] = useState(false);
  const [email, setEmail] = useState("");
  const [role, setRole] = useState("user");
  const [error, setError] = useState<string | null>(null);
  const [emailError, setEmailError] = useState<string | null>(null);
  const emailRef = useRef<HTMLInputElement>(null);
  const [result, setResult] = useState<CreateInvitationResponse | null>(null);
  // The recipient email survives independently of the `email` field above,
  // which is cleared on success so a re-opened dialog starts blank — the
  // success state still needs it to render "sent to alice@acme.com".
  const [sentEmail, setSentEmail] = useState("");
  const [copied, setCopied] = useState(false);

  // The input is disabled while the request runs: focus it once it is not.
  useEffect(() => {
    if (emailError && !createInvitation.isPending) emailRef.current?.focus();
  }, [emailError, createInvitation.isPending]);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setEmailError(null);
    setResult(null);

    try {
      const created = await createInvitation.mutateAsync({ email, role });
      setResult(created);
      setSentEmail(email);
      setEmail("");
      setRole("user");
      onCreated?.(created.inviteUrl);
    } catch (err) {
      const refusal = accountRefusal(ta, err);
      if (refusal.field === "email") setEmailError(refusal.message);
      else setError(refusal.message);
    }
  };

  const handleCopy = async (url: string) => {
    if (!(await copyTextOrToast(url))) return;
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  const handleDialogClose = () => {
    setDialogOpen(false);
    setError(null);
    setEmailError(null);
    setResult(null);
    setSentEmail("");
    setEmail("");
    setRole("user");
  };

  return (
    <Dialog
      open={dialogOpen}
      onOpenChange={(open) => {
        if (!open) handleDialogClose();
        else setDialogOpen(true);
      }}
    >
      <DialogTrigger asChild>
        {trigger ?? (
          <Button>
            <Plus className="mr-2 h-4 w-4" />
            {t("invitations.invite")}
          </Button>
        )}
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("invitations.inviteMember")}</DialogTitle>
          <DialogDescription>
            {t("invitations.sendDescription")}
          </DialogDescription>
        </DialogHeader>

        {result ? (
          <div className="space-y-4">
            {result.emailSent ? (
              <>
                <Alert variant="success" data-testid="invitation-email-sent">
                  <Mail className="h-4 w-4" />
                  <AlertDescription>
                    {t("invitations.emailSentTo", { email: sentEmail })}
                  </AlertDescription>
                </Alert>
                <div className="space-y-2">
                  <p className="text-sm text-muted-foreground">
                    {t("invitations.shareLinkFallback")}
                  </p>
                  <div className="flex gap-2">
                    <Input
                      value={result.inviteUrl}
                      readOnly
                      className="font-mono text-xs"
                    />
                    <Button
                      variant="outline"
                      size="icon"
                      onClick={() => handleCopy(result.inviteUrl)}
                      aria-label={copied ? tc("copied") : tc("copyToClipboard")}
                    >
                      {copied ? (
                        <Check className="h-4 w-4" />
                      ) : (
                        <Copy className="h-4 w-4" />
                      )}
                    </Button>
                  </div>
                </div>
              </>
            ) : (
              <>
                <Alert variant="warning" data-testid="invitation-email-not-configured">
                  <AlertTriangle className="h-4 w-4" />
                  <AlertDescription>
                    {t("invitations.emailNotConfigured")}
                  </AlertDescription>
                </Alert>
                <div className="flex gap-2">
                  <Input
                    value={result.inviteUrl}
                    readOnly
                    className="font-mono text-xs"
                  />
                  <Button
                    variant="outline"
                    size="icon"
                    onClick={() => handleCopy(result.inviteUrl)}
                    aria-label={copied ? tc("copied") : tc("copyToClipboard")}
                  >
                    {copied ? (
                      <Check className="h-4 w-4" />
                    ) : (
                      <Copy className="h-4 w-4" />
                    )}
                  </Button>
                </div>
              </>
            )}
            <DialogFooter>
              <Button variant="outline" onClick={handleDialogClose}>
                {tc("close")}
              </Button>
            </DialogFooter>
          </div>
        ) : (
          <form onSubmit={handleCreate}>
            <div className="space-y-4">
              {error && (
                <Alert variant="destructive">
                  <AlertCircle className="h-4 w-4" />
                  <AlertDescription>{error}</AlertDescription>
                </Alert>
              )}

              <div className="space-y-2">
                <Label htmlFor="inviteEmail">{tc("email")}</Label>
                <Input
                  ref={emailRef}
                  id="inviteEmail"
                  data-testid="invitation-email-input"
                  type="email"
                  placeholder={t("invitations.emailPlaceholder")}
                  value={email}
                  onChange={(e) => {
                    setEmail(e.target.value);
                    setEmailError(null);
                  }}
                  required
                  disabled={createInvitation.isPending}
                  aria-invalid={emailError ? true : undefined}
                  aria-describedby={emailError ? "inviteEmail-error" : undefined}
                />
                {emailError && (
                  <p
                    id="inviteEmail-error"
                    role="alert"
                    className="text-xs text-destructive"
                    data-testid="invitation-email-error"
                  >
                    {emailError}
                  </p>
                )}
              </div>

              <div className="space-y-2">
                <Label htmlFor="inviteRole">{t("invitations.role")}</Label>
                <Select value={role} onValueChange={setRole}>
                  <SelectTrigger id="inviteRole">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="user">{tc("user")}</SelectItem>
                    <SelectItem value="admin">{tc("administrator")}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>

            <DialogFooter className="mt-4">
              <Button
                type="button"
                variant="outline"
                onClick={handleDialogClose}
              >
                {tc("cancel")}
              </Button>
              <Button type="submit" disabled={createInvitation.isPending}>
                {createInvitation.isPending ? (
                  <>
                    <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                    {t("invitations.sending")}
                  </>
                ) : (
                  t("invitations.sendInvitation")
                )}
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
