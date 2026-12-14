import { useState } from "react";
import { useTranslation } from "react-i18next";
import { createFileRoute, Link } from "@tanstack/react-router";
import { toast } from "sonner";
import { ArrowLeft, Download, FileArchive, Loader2, ShieldCheck } from "lucide-react";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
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
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { TimeAgoOrDash } from "@/components/ui/time-ago";
import { QueryErrorView } from "@/components/shared/error-views";
import { ApiError } from "@/api/client";
import {
  type AccessReviewRow,
  downloadAccessReviewCSV,
  useAccessReview,
  useCompleteAccessReview,
} from "@/api/hooks";

// Lives beside the organization layout (the `organization_` escape), not under
// it: that layout bounces non-admins to the dashboard, while this page must
// answer them with "Permission Denied" (the API's 403) and never a redirect.
export const Route = createFileRoute("/orgs/$org/organization_/access-review")({
  component: AccessReviewPage,
});

const MAX_NOTE_LENGTH = 2000;

function TwoFactorBadge({ row }: { row: AccessReviewRow }) {
  const { t } = useTranslation("org");

  return row.twoFactor.enabled ? (
    <Badge variant="success" data-testid="access-review-2fa-on">
      {t("accessReview.twoFactorOn")}
    </Badge>
  ) : (
    <Badge variant="destructive" data-testid="access-review-2fa-off">
      {t("accessReview.twoFactorOff")}
    </Badge>
  );
}

function AccessReviewPage() {
  const { t } = useTranslation("org");
  const { org } = Route.useParams();
  const { data, isLoading, error, refetch } = useAccessReview(org);
  const complete = useCompleteAccessReview(org);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [note, setNote] = useState("");
  const [exporting, setExporting] = useState(false);

  if (error) {
    return (
      <QueryErrorView
        error={error as Error}
        org={org}
        onRetry={() => void refetch()}
      />
    );
  }

  const rows = data?.data ?? [];
  const withoutTwoFactor = rows.filter((row) => !row.twoFactor.enabled).length;
  const activeTokens = rows.reduce((sum, row) => sum + row.tokens.active, 0);
  const last = data?.lastReview;

  const exportCsv = async () => {
    setExporting(true);
    try {
      await downloadAccessReviewCSV(org);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t("accessReview.exportFailed"));
    } finally {
      setExporting(false);
    }
  };

  const markDone = async () => {
    try {
      await complete.mutateAsync(note.trim());
      toast.success(t("accessReview.completed"));
      setConfirmOpen(false);
      setNote("");
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t("accessReview.completeFailed"));
    }
  };

  const methods = (row: AccessReviewRow) => row.signInMethods.join(", ") || "—";

  return (
    <div className="space-y-4">
      <Link
        to="/orgs/$org/organization/members"
        params={{ org }}
        className="text-sm text-muted-foreground hover:text-foreground inline-flex items-center gap-1"
        data-testid="access-review-back-link"
      >
        <ArrowLeft className="h-3.5 w-3.5" />
        {t("layout.title")}
      </Link>

      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <CardTitle className="flex items-center gap-2">
                <ShieldCheck className="h-5 w-5" />
                {t("accessReview.title")}
              </CardTitle>
              <CardDescription>{t("accessReview.subtitle")}</CardDescription>
            </div>
            <div className="flex gap-2">
              <Button
                variant="outline"
                onClick={() => void exportCsv()}
                disabled={exporting || isLoading}
                data-testid="access-review-export-csv"
              >
                <Download className="h-4 w-4 mr-1" />
                {t("accessReview.exportCsv")}
              </Button>
              <Button variant="outline" asChild data-testid="access-review-compliance-link">
                <Link
                  to="/orgs/$org/organization/compliance"
                  params={{ org }}
                  data-testid="access-review-compliance-link-anchor"
                >
                  <FileArchive className="h-4 w-4 mr-1" />
                  {t("compliance.link")}
                </Link>
              </Button>
              <Button
                onClick={() => setConfirmOpen(true)}
                disabled={isLoading}
                data-testid="access-review-complete"
              >
                {t("accessReview.markDone")}
              </Button>
            </div>
          </div>
        </CardHeader>
        <CardContent className="space-y-4">
          {isLoading ? (
            <div className="flex items-center justify-center py-8">
              <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
            </div>
          ) : (
            <>
              <p className="text-sm text-muted-foreground" data-testid="access-review-last">
                {last
                  ? t("accessReview.lastReview", {
                      date: new Date(last.completedAt).toLocaleString(),
                      email: last.completedBy?.email ?? "—",
                    })
                  : t("accessReview.neverReviewed")}
              </p>

              <div className="grid grid-cols-3 gap-3" data-testid="access-review-summary">
                <div>
                  <div className="text-2xl font-semibold" data-testid="access-review-members-count">
                    {rows.length}
                  </div>
                  <div className="text-xs text-muted-foreground">{t("accessReview.members")}</div>
                </div>
                <div>
                  <div className="text-2xl font-semibold" data-testid="access-review-no-2fa-count">
                    {withoutTwoFactor}
                  </div>
                  <div className="text-xs text-muted-foreground">{t("accessReview.withoutTwoFactor")}</div>
                </div>
                <div>
                  <div className="text-2xl font-semibold" data-testid="access-review-tokens-count">
                    {activeTokens}
                  </div>
                  <div className="text-xs text-muted-foreground">{t("accessReview.activeTokens")}</div>
                </div>
              </div>

              <div className="hidden md:block">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t("accessReview.email")}</TableHead>
                      <TableHead>{t("accessReview.role")}</TableHead>
                      <TableHead>{t("accessReview.signIn")}</TableHead>
                      <TableHead>{t("accessReview.twoFactor")}</TableHead>
                      <TableHead>{t("accessReview.lastSignIn")}</TableHead>
                      <TableHead>{t("accessReview.tokens")}</TableHead>
                      <TableHead>{t("accessReview.grants")}</TableHead>
                      <TableHead>{t("accessReview.invitedBy")}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {rows.map((row) => (
                      <TableRow key={row.userUid} data-testid="access-review-row">
                        <TableCell>
                          <div className="font-medium">{row.name || row.email}</div>
                          {row.name && (
                            <div className="text-xs text-muted-foreground">{row.email}</div>
                          )}
                        </TableCell>
                        <TableCell>{row.role}</TableCell>
                        <TableCell>{methods(row)}</TableCell>
                        <TableCell>
                          <TwoFactorBadge row={row} />
                        </TableCell>
                        <TableCell>
                          <TimeAgoOrDash date={row.lastSignInAt} emptyLabel={t("accessReview.never")} />
                        </TableCell>
                        <TableCell>{row.tokens.active}</TableCell>
                        <TableCell>{row.oauthGrants.active}</TableCell>
                        <TableCell>{row.invitedBy?.email ?? "—"}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>

              <div className="space-y-3 md:hidden">
                {rows.map((row) => (
                  <div
                    key={row.userUid}
                    className="rounded-lg border p-3 space-y-1 text-sm"
                    data-testid="access-review-card"
                  >
                    <div className="font-medium">{row.name || row.email}</div>
                    <div className="text-xs text-muted-foreground">
                      {row.email} · {row.role}
                    </div>
                    <div>{methods(row)}</div>
                    <TwoFactorBadge row={row} />
                    <div className="text-xs text-muted-foreground">
                      {t("accessReview.tokens")}: {row.tokens.active} · {t("accessReview.grants")}:{" "}
                      {row.oauthGrants.active}
                    </div>
                  </div>
                ))}
              </div>
            </>
          )}
        </CardContent>
      </Card>

      <AlertDialog open={confirmOpen} onOpenChange={setConfirmOpen}>
        <AlertDialogContent data-testid="access-review-confirm-dialog">
          <AlertDialogHeader>
            <AlertDialogTitle>{t("accessReview.confirmTitle")}</AlertDialogTitle>
            <AlertDialogDescription>{t("accessReview.confirmDescription")}</AlertDialogDescription>
          </AlertDialogHeader>
          <label className="text-sm font-medium" htmlFor="access-review-note">
            {t("accessReview.noteLabel")}
          </label>
          <Textarea
            id="access-review-note"
            value={note}
            maxLength={MAX_NOTE_LENGTH}
            placeholder={t("accessReview.notePlaceholder")}
            onChange={(event) => setNote(event.target.value)}
            data-testid="access-review-note"
          />
          <AlertDialogFooter>
            <AlertDialogCancel>{t("cancel", { ns: "common" })}</AlertDialogCancel>
            <Button
              onClick={() => void markDone()}
              disabled={complete.isPending}
              data-testid="access-review-confirm"
            >
              {complete.isPending && <Loader2 className="h-4 w-4 mr-1 animate-spin" />}
              {t("accessReview.confirm")}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
