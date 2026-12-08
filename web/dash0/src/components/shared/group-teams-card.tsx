import { Link } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { Users } from "lucide-react";

import { useCheckGroupTeams } from "@/api/hooks";
import { Badge } from "@/components/ui/badge";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { useAuth } from "@/contexts/AuthContext";

/**
 * The teams with a right on a check group (spec 2026-12-08-03): its own links,
 * then the ones it inherits from its parents, each marked with the group it
 * comes from. Read-only here: teams are managed by admins on the Teams page.
 */
export function GroupTeamsCard({ org, groupUid }: { org: string; groupUid: string }) {
  const { t } = useTranslation("checks");
  const { user } = useAuth();
  const { data: teams, isLoading } = useCheckGroupTeams(org, groupUid);

  return (
    <Card data-testid="group-teams-card">
      <CardHeader>
        <CardTitle>{t("groupForm.teamsTitle")}</CardTitle>
        <CardDescription>{t("groupForm.teamsDescription")}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {isLoading ? (
          <Skeleton className="h-10 rounded-lg" />
        ) : !teams || teams.length === 0 ? (
          <p className="text-sm text-muted-foreground" data-testid="group-teams-empty">
            {t("groupForm.teamsEmpty")}
          </p>
        ) : (
          <ul className="divide-y rounded-lg border">
            {teams.map((team) => (
              <li
                key={`${team.teamUid}-${team.inheritedFrom?.uid ?? "own"}`}
                className="flex flex-wrap items-center gap-2 px-3 py-2"
                data-testid="group-team-row"
              >
                <Users className="h-4 w-4 shrink-0 text-muted-foreground" />
                <span className="font-medium">{team.teamName}</span>
                <Badge variant={team.access === "edit" ? "default" : "secondary"}>
                  {t(`groupForm.access.${team.access}`)}
                </Badge>
                {team.inheritedFrom && (
                  <span className="text-xs text-muted-foreground">
                    {t("groupForm.teamsInherited", { group: team.inheritedFrom.name })}
                  </span>
                )}
              </li>
            ))}
          </ul>
        )}
        {user?.isAdmin && (
          <Link
            to="/orgs/$org/organization/teams"
            params={{ org }}
            className="inline-block text-sm text-primary hover:underline"
            data-testid="group-teams-manage"
          >
            {t("groupForm.teamsManage")}
          </Link>
        )}
      </CardContent>
    </Card>
  );
}
