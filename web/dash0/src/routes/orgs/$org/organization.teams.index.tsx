import { useState } from "react";
import { createFileRoute, Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { Pencil, Plus, Trash2, Users } from "lucide-react";
import { toast } from "sonner";

import { ApiError } from "@/api/client";
import { useDeleteTeam, useTeams, type Team } from "@/api/hooks";
import { QueryErrorView } from "@/components/shared/error-views";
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
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";

export const Route = createFileRoute("/orgs/$org/organization/teams/")({
  component: TeamsIndexPage,
});

function TeamsIndexPage() {
  const { t } = useTranslation(["org", "common"]);
  const { org } = Route.useParams();
  const { data: teams, isLoading, error, refetch } = useTeams(org);
  const deleteTeam = useDeleteTeam(org);
  const [pendingDelete, setPendingDelete] = useState<Team | null>(null);

  if (error) {
    return <QueryErrorView error={error} org={org} onRetry={() => refetch()} />;
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <p className="max-w-2xl text-sm text-muted-foreground">{t("teams.subtitle")}</p>
        <Button asChild data-testid="team-new">
          <Link to="/orgs/$org/organization/teams/new" params={{ org }} data-testid="team-new-link">
            <Plus className="mr-1 h-4 w-4" />
            {t("teams.new")}
          </Link>
        </Button>
      </div>

      {isLoading ? (
        <div className="space-y-2">
          {[...Array(3)].map((_, i) => (
            <Skeleton key={i} className="h-14 rounded-lg" />
          ))}
        </div>
      ) : !teams || teams.length === 0 ? (
        <div
          className="space-y-3 rounded-xl border bg-card p-12 text-center shadow-card"
          data-testid="team-empty"
        >
          <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-muted">
            <Users className="h-6 w-6 text-muted-foreground" />
          </div>
          <p className="text-sm font-medium text-foreground">{t("teams.empty")}</p>
          <p className="mx-auto max-w-sm text-xs text-muted-foreground">
            {t("teams.emptyHint")}
          </p>
        </div>
      ) : (
        <div className="overflow-hidden rounded-xl border bg-card shadow-card">
          <div className="overflow-x-auto">
            <Table data-testid="team-table">
              <TableHeader className="bg-muted/30">
                <TableRow>
                  <TableHead>{t("teams.columns.name")}</TableHead>
                  <TableHead>{t("teams.columns.members")}</TableHead>
                  <TableHead>{t("teams.columns.rights")}</TableHead>
                  <TableHead />
                </TableRow>
              </TableHeader>
              <TableBody>
                {teams.map((team) => (
                  <TableRow
                    key={team.uid}
                    data-testid="team-row"
                    data-team-name={team.name}
                    className="transition-colors hover:bg-muted/40"
                  >
                    <TableCell>
                      <div className="flex items-center gap-3">
                        <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-muted/60">
                          <Users className="h-3.5 w-3.5 text-muted-foreground/70" />
                        </span>
                        <div className="min-w-0">
                          <Link
                            to="/orgs/$org/organization/teams/$team"
                            params={{ org, team: team.slug }}
                            data-testid="team-row-link"
                            className="font-medium text-foreground transition-colors hover:text-primary hover:underline"
                          >
                            {team.name}
                          </Link>
                          {team.description && (
                            <p className="truncate text-xs text-muted-foreground">
                              {team.description}
                            </p>
                          )}
                        </div>
                      </div>
                    </TableCell>
                    <TableCell className="tabular-nums">{team.members.length}</TableCell>
                    <TableCell>
                      {team.links.length === 0 ? (
                        <span className="text-muted-foreground">{t("teams.noRights")}</span>
                      ) : (
                        <div className="flex flex-wrap gap-1">
                          {team.links.map((link) => (
                            <Badge
                              key={link.uid}
                              variant={link.access === "edit" ? "default" : "secondary"}
                              className="font-normal"
                            >
                              {t(`teams.access.${link.access}`)}: {link.entityName ?? link.entityUid}
                            </Badge>
                          ))}
                        </div>
                      )}
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="flex justify-end gap-1">
                        <Button
                          asChild
                          variant="ghost"
                          size="icon"
                          aria-label={t("common:edit")}
                          data-testid="team-row-edit"
                        >
                          <Link
                            to="/orgs/$org/organization/teams/$team"
                            params={{ org, team: team.slug }}
                            data-testid="team-row-edit-link"
                          >
                            <Pencil className="h-4 w-4" />
                          </Link>
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon"
                          className="text-destructive hover:text-destructive"
                          aria-label={t("common:delete")}
                          data-testid="team-row-delete"
                          onClick={() => setPendingDelete(team)}
                        >
                          <Trash2 className="h-4 w-4" />
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        </div>
      )}

      <AlertDialog
        open={!!pendingDelete}
        onOpenChange={(open) => !open && setPendingDelete(null)}
      >
        <AlertDialogContent data-testid="team-delete-dialog">
          <AlertDialogHeader>
            <AlertDialogTitle>{t("teams.delete.title")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("teams.delete.description", { name: pendingDelete?.name ?? "" })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("common:cancel")}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              data-testid="team-delete-confirm"
              onClick={async () => {
                if (!pendingDelete) return;
                try {
                  await deleteTeam.mutateAsync(pendingDelete.uid);
                  toast.success(t("teams.delete.deleted"));
                } catch (err) {
                  toast.error(err instanceof ApiError ? err.message : t("teams.delete.failed"));
                } finally {
                  setPendingDelete(null);
                }
              }}
            >
              <Trash2 className="mr-1.5 h-4 w-4" />
              {t("common:delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
