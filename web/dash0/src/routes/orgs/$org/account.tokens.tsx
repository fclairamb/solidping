import { useState } from "react";
import { useTranslation } from "react-i18next";
import { formatRelativeTime } from "@/lib/time-ago";
import { createFileRoute } from "@tanstack/react-router";
import {
  Plus,
  Search,
  RefreshCw,
  Trash2,
  Copy,
  Check,
  KeyRound,
} from "lucide-react";
import { toast } from "sonner";
import {
  useTokens,
  useCreateToken,
  useRevokeToken,
  EVIDENCE_SCOPE,
  type CreateTokenRequest,
  type TokenInfo,
  type CreateTokenResponse,
} from "@/api/hooks";
import { useAuth } from "@/contexts/AuthContext";
import { TOKEN_EXPIRY_OPTIONS } from "@/lib/token-expiry";
import { Badge } from "@/components/ui/badge";
import { ApiError } from "@/api/client";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { QueryErrorView } from "@/components/shared/error-views";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { DocsLink } from "@/components/shared/docs-link";
import { SecretText } from "@/components/ui/secret-text";
import { copyTextOrToast } from "@/lib/clipboard";

export const Route = createFileRoute("/orgs/$org/account/tokens")({
  component: TokensPage,
});

function formatExpiry(dateStr: string | undefined, never: string, expired: string): string {
  if (!dateStr) return never;
  const date = new Date(dateStr);
  const now = new Date();
  if (date < now) return expired;
  return date.toLocaleDateString();
}

// The scope a token was created with, as the list shows it.
function TokenScope({ scopes }: { scopes?: string[] }) {
  const { t } = useTranslation("account");
  if (!scopes || scopes.length === 0) {
    return <span data-testid="token-scope" data-scope="full">{t("tokens.typeFull")}</span>;
  }
  if (scopes.length === 1 && scopes[0] === EVIDENCE_SCOPE) {
    return (
      <Badge variant="secondary" data-testid="token-scope" data-scope="evidence">
        {t("tokens.typeEvidence")}
      </Badge>
    );
  }
  return (
    <Badge variant="outline" data-testid="token-scope" data-scope={scopes.join(" ")}>
      {scopes.join(", ")}
    </Badge>
  );
}

function TokenRow({
  token,
  onRevoke,
}: {
  token: TokenInfo;
  onRevoke: (uid: string) => void;
}) {
  const { t } = useTranslation("account");
  const { t: tCommon } = useTranslation("common");
  return (
    <TableRow data-testid="token-row" data-token-name={token.name}>
      <TableCell className="font-medium">{token.name || t("tokens.unnamed")}</TableCell>
      <TableCell>
        <TokenScope scopes={token.scopes} />
      </TableCell>
      <TableCell className="text-muted-foreground">
        {formatRelativeTime(new Date(token.createdAt), tCommon)}
      </TableCell>
      <TableCell className="text-muted-foreground">
        {token.lastUsedAt ? formatRelativeTime(new Date(token.lastUsedAt), tCommon) : t("tokens.never")}
      </TableCell>
      <TableCell data-testid="token-expiry" className="text-muted-foreground">
        {formatExpiry(token.expiresAt, t("tokens.never"), t("tokens.expired"))}
      </TableCell>
      <TableCell>
        <Button
          data-testid="token-revoke-button"
          variant="ghost"
          size="icon"
          className="h-8 w-8 text-destructive hover:text-destructive"
          aria-label={tCommon("revoke")}
          onClick={() => onRevoke(token.uid)}
        >
          <Trash2 className="h-4 w-4" />
        </Button>
      </TableCell>
    </TableRow>
  );
}

function TokensPage() {
  const { t } = useTranslation("account");
  const { t: tc } = useTranslation("common");
  const { org } = Route.useParams();
  const [search, setSearch] = useState("");
  const [revokeUid, setRevokeUid] = useState<string | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [tokenName, setTokenName] = useState("");
  const [expiryDays, setExpiryDays] = useState("90");
  const [tokenType, setTokenType] = useState<"full" | "evidence">("full");
  const { user } = useAuth();
  const [createdToken, setCreatedToken] = useState<CreateTokenResponse | null>(
    null
  );
  const [copied, setCopied] = useState(false);

  const {
    data: tokens,
    isLoading,
    error,
    refetch,
    isRefetching,
  } = useTokens(org);

  const createToken = useCreateToken(org);
  const revokeToken = useRevokeToken();

  const filteredTokens =
    tokens?.filter((token) =>
      token.name?.toLowerCase().includes(search.toLowerCase())
    ) ?? [];

  const handleRevoke = async () => {
    if (!revokeUid) return;
    try {
      await revokeToken.mutateAsync(revokeUid);
      toast.success(t("tokens.revoked"));
      setRevokeUid(null);
    } catch (err) {
      toast.error(
        err instanceof ApiError ? err.message : t("tokens.failedRevoke")
      );
    }
  };

  const handleCreate = async () => {
    if (!tokenName.trim()) return;

    const request: CreateTokenRequest = {
      name: tokenName.trim(),
    };

    if (tokenType === "evidence") {
      request.scopes = [EVIDENCE_SCOPE];
    }

    if (expiryDays !== "none") {
      const date = new Date();
      date.setDate(date.getDate() + parseInt(expiryDays));
      request.expiresAt = date.toISOString();
    }

    try {
      const result = await createToken.mutateAsync(request);
      setCreatedToken(result);
    } catch (err) {
      toast.error(
        err instanceof ApiError ? err.message : t("tokens.failedCreate")
      );
    }
  };

  const handleCopy = async (text: string) => {
    if (!(await copyTextOrToast(text))) return;
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  const handleCloseCreate = () => {
    setCreateOpen(false);
    setTokenName("");
    setExpiryDays("90");
    setTokenType("full");
    setCreatedToken(null);
    setCopied(false);
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center gap-4">
        <div className="relative flex-1 min-w-[160px] max-w-sm">
          <Search className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground" />
          <Input
            placeholder={t("tokens.searchPlaceholder")}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            className="pl-9"
          />
        </div>
        <Button
          variant="outline"
          onClick={() => refetch()}
          disabled={isRefetching}
          aria-label={t("common:refresh")}
        >
          <RefreshCw
            className={`h-4 w-4 sm:mr-2 ${isRefetching ? "animate-spin" : ""}`}
          />
          <span className="hidden sm:inline">{t("common:refresh")}</span>
        </Button>
        <Button data-testid="new-token-button" onClick={() => setCreateOpen(true)}>
          <Plus className="mr-2 h-4 w-4" />
          {t("tokens.newToken")}
        </Button>
        <DocsLink href="https://docs.solidping.io/api" />
      </div>

      {error ? (
        <QueryErrorView error={error} org={org} onRetry={() => refetch()} />
      ) : isLoading ? (
        <div className="space-y-2">
          {[...Array(4)].map((_, i) => (
            <Skeleton key={i} className="h-12 rounded-lg" />
          ))}
        </div>
      ) : filteredTokens.length > 0 ? (
        <div className="rounded-md border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{tc("name")}</TableHead>
                <TableHead>{t("tokens.typeColumn")}</TableHead>
                <TableHead>{t("tokens.createdColumn")}</TableHead>
                <TableHead>{t("tokens.lastUsed")}</TableHead>
                <TableHead>{t("tokens.expiresAt")}</TableHead>
                <TableHead className="w-[50px]" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {filteredTokens.map((token) => (
                <TokenRow
                  key={token.uid}
                  token={token}
                  onRevoke={setRevokeUid}
                />
              ))}
            </TableBody>
          </Table>
        </div>
      ) : tokens && tokens.length > 0 ? (
        <div className="text-center py-12 text-muted-foreground">
          <Search className="h-8 w-8 mx-auto mb-2 opacity-50" />
          <p>{t("tokens.noMatch")}</p>
        </div>
      ) : (
        <div className="text-center py-12 text-muted-foreground">
          <KeyRound className="h-8 w-8 mx-auto mb-2 opacity-50" />
          <p className="mb-2">{t("tokens.noTokens")}</p>
          <Button onClick={() => setCreateOpen(true)}>
            <Plus className="mr-2 h-4 w-4" />
            {t("tokens.createFirst")}
          </Button>
        </div>
      )}

      {/* Revoke confirmation */}
      <AlertDialog open={!!revokeUid} onOpenChange={() => setRevokeUid(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("tokens.revokeTitle")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("tokens.revokeDescription")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{tc("cancel")}</AlertDialogCancel>
            <AlertDialogAction
              data-testid="token-revoke-confirm"
              onClick={handleRevoke}
              variant="destructive"
            >
              {t("tokens.revoke")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Create token dialog */}
      <Dialog open={createOpen} onOpenChange={handleCloseCreate}>
        <DialogContent>
          {createdToken ? (
            <>
              <DialogHeader>
                <DialogTitle>{t("tokens.tokenCreatedTitle")}</DialogTitle>
                <DialogDescription>
                  {t("tokens.tokenCreatedDescription")}
                </DialogDescription>
              </DialogHeader>
              <Alert>
                <AlertDescription className="flex items-center gap-2">
                  <SecretText data-testid="token-created-value" className="flex-1 break-all text-sm">
                    {createdToken.token}
                  </SecretText>
                  <Button
                    variant="ghost"
                    size="icon"
                    className="shrink-0"
                    onClick={() => handleCopy(createdToken.token)}
                    aria-label={copied ? tc("copied") : tc("copyToClipboard")}
                    data-testid="token-created-copy"
                  >
                    {copied ? (
                      <Check className="h-4 w-4" />
                    ) : (
                      <Copy className="h-4 w-4" />
                    )}
                  </Button>
                </AlertDescription>
              </Alert>
              <DialogFooter>
                <Button data-testid="token-created-done" onClick={handleCloseCreate}>{t("tokens.done")}</Button>
              </DialogFooter>
            </>
          ) : (
            <>
              <DialogHeader>
                <DialogTitle>{t("tokens.createTitle")}</DialogTitle>
                <DialogDescription>
                  {t("tokens.createDescription")}
                </DialogDescription>
              </DialogHeader>
              <div className="space-y-4">
                <div className="space-y-2">
                  <Label htmlFor="token-name">{tc("name")}</Label>
                  {/* eslint-disable-next-line secret-local/require-secret-input -- the token label, not the token */}
                  <Input
                    id="token-name"
                    data-testid="token-name-input"
                    placeholder={t("tokens.namePlaceholder")}
                    value={tokenName}
                    onChange={(e) => setTokenName(e.target.value)}
                  />
                </div>
                {user?.isAdmin && (
                  <div className="space-y-2">
                    <Label>{t("tokens.type")}</Label>
                    <Select
                      value={tokenType}
                      onValueChange={(value) => {
                        const next = value === "evidence" ? "evidence" : "full";
                        setTokenType(next);
                        // A collector runs for a whole observation window: one
                        // year preselected, never forced (spec 2026-12-16-33).
                        setExpiryDays(next === "evidence" ? "365" : "90");
                      }}
                    >
                      <SelectTrigger data-testid="token-type-select">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="full" data-testid="token-type-full">
                          {t("tokens.typeFull")}
                        </SelectItem>
                        <SelectItem value="evidence" data-testid="token-type-evidence">
                          {t("tokens.typeEvidence")}
                        </SelectItem>
                      </SelectContent>
                    </Select>
                    {tokenType === "evidence" && (
                      <p className="text-sm text-muted-foreground" data-testid="token-type-evidence-hint">
                        {t("tokens.typeEvidenceHint")}
                      </p>
                    )}
                  </div>
                )}
                <div className="space-y-2">
                  <Label>{t("tokens.expiration")}</Label>
                  <Select value={expiryDays} onValueChange={setExpiryDays}>
                    <SelectTrigger data-testid="token-expiry-select">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {TOKEN_EXPIRY_OPTIONS.map((opt) => (
                        <SelectItem key={opt.value} value={opt.value}>
                          {t(opt.labelKey)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              </div>
              <DialogFooter>
                <Button variant="outline" onClick={handleCloseCreate}>
                  {tc("cancel")}
                </Button>
                <Button
                  data-testid="token-create-button"
                  onClick={handleCreate}
                  disabled={!tokenName.trim() || createToken.isPending}
                >
                  {createToken.isPending ? t("tokens.creating") : tc("create")}
                </Button>
              </DialogFooter>
            </>
          )}
        </DialogContent>
      </Dialog>
    </div>
  );
}
