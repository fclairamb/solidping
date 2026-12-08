import { useMemo, useState } from "react";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { ArrowLeft, Loader2, Plus, Trash2, Users } from "lucide-react";
import { toast } from "sonner";

import { ApiError } from "@/api/client";
import {
  useAddTeamMember,
  useMembers,
  useRemoveTeamLink,
  useRemoveTeamMember,
  useSetTeamLink,
  useTeam,
  useUpdateTeam,
  type Team,
  type TeamAccess,
} from "@/api/hooks";
import { CheckGroupPicker } from "@/components/shared/check-group-picker";
import { QueryErrorView } from "@/components/shared/error-views";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";

export const Route = createFileRoute("/orgs/$org/organization/teams/$team")({
  component: TeamEditPage,
});

function TeamEditPage() {
  const { t } = useTranslation(["org", "common"]);
  const { org, team: teamParam } = Route.useParams();
  const navigate = useNavigate();
  const { data: team, isLoading, error, refetch } = useTeam(org, teamParam);

  const goBack = () => navigate({ to: "/orgs/$org/organization/teams", params: { org } });

  if (error) {
    return <QueryErrorView error={error} org={org} onRetry={() => refetch()} />;
  }

  if (isLoading || !team) {
    return (
      <div className="max-w-2xl space-y-4">
        <Skeleton className="h-10 w-64" />
        <Skeleton className="h-48 rounded-xl" />
      </div>
    );
  }

  return (
    <div className="max-w-2xl space-y-6">
      <div className="flex items-center gap-4">
        <Button
          type="button"
          variant="ghost"
          size="icon"
          onClick={goBack}
          aria-label={t("teams.back")}
          data-testid="team-back"
        >
          <ArrowLeft className="h-4 w-4" />
        </Button>
        <h2 className="flex items-center gap-2 text-lg font-semibold tracking-tight">
          <Users className="h-5 w-5 text-muted-foreground" />
          {team.name}
        </h2>
      </div>
      {/* Keyed on updatedAt: a save remounts it with the stored values. */}
      <TeamDetailsCard key={team.updatedAt} org={org} team={team} />
      <TeamMembersCard org={org} team={team} />
      <TeamRightsCard org={org} team={team} />
    </div>
  );
}

function TeamDetailsCard({ org, team }: { org: string; team: Team }) {
  const { t } = useTranslation(["org", "common"]);
  const updateTeam = useUpdateTeam(org, team.uid);
  const [name, setName] = useState(team.name);
  const [description, setDescription] = useState(team.description ?? "");

  const dirty = name.trim() !== team.name || description.trim() !== (team.description ?? "");

  const handleSubmit = async (event: React.FormEvent) => {
    event.preventDefault();
    try {
      await updateTeam.mutateAsync({ name: name.trim(), description: description.trim() });
      toast.success(t("teams.form.saved"));
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t("teams.form.saveFailed"));
    }
  };

  return (
    <Card>
      <form onSubmit={handleSubmit} data-testid="team-details-form">
        <CardHeader>
          <CardTitle>{t("teams.form.detailsTitle")}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="team-name">{t("teams.form.name")}</Label>
            <Input
              id="team-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
              data-testid="team-name-input"
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="team-description">{t("teams.form.description")}</Label>
            <Textarea
              id="team-description"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              rows={2}
              data-testid="team-description-input"
            />
          </div>
          <div className="flex justify-end">
            <Button
              type="submit"
              disabled={!dirty || name.trim() === "" || updateTeam.isPending}
              data-testid="team-save"
            >
              {updateTeam.isPending && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
              {t("common:save")}
            </Button>
          </div>
        </CardContent>
      </form>
    </Card>
  );
}

function TeamMembersCard({ org, team }: { org: string; team: Team }) {
  const { t } = useTranslation(["org", "common"]);
  const { data: members } = useMembers(org);
  const addMember = useAddTeamMember(org, team.uid);
  const removeMember = useRemoveTeamMember(org, team.uid);
  const [picked, setPicked] = useState("");

  const candidates = useMemo(() => {
    const inTeam = new Set(team.members.map((member) => member.userUid));
    return (members?.data ?? []).filter((member) => !inTeam.has(member.userUid));
  }, [members, team.members]);

  const add = async () => {
    if (!picked) return;
    try {
      await addMember.mutateAsync(picked);
      setPicked("");
      toast.success(t("teams.members.added"));
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t("teams.form.saveFailed"));
    }
  };

  const remove = async (userUid: string) => {
    try {
      await removeMember.mutateAsync(userUid);
      toast.success(t("teams.members.removed"));
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t("teams.form.saveFailed"));
    }
  };

  return (
    <Card data-testid="team-members-card">
      <CardHeader>
        <CardTitle>{t("teams.members.title")}</CardTitle>
        <CardDescription>{t("teams.members.hint")}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {team.members.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t("teams.members.empty")}</p>
        ) : (
          <ul className="divide-y rounded-lg border">
            {team.members.map((member) => (
              <li
                key={member.userUid}
                className="flex items-center gap-2 px-3 py-2"
                data-testid="team-member-row"
              >
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium">{member.name || member.email}</p>
                  {member.name && (
                    <p className="truncate text-xs text-muted-foreground">{member.email}</p>
                  )}
                </div>
                <Button
                  variant="ghost"
                  size="icon"
                  className="text-destructive hover:text-destructive"
                  aria-label={t("teams.members.remove")}
                  data-testid="team-member-remove"
                  onClick={() => remove(member.userUid)}
                  disabled={removeMember.isPending}
                >
                  <Trash2 className="h-4 w-4" />
                </Button>
              </li>
            ))}
          </ul>
        )}
        <div className="flex flex-col gap-2 sm:flex-row">
          <Select value={picked} onValueChange={setPicked}>
            <SelectTrigger className="sm:flex-1" data-testid="team-member-picker">
              <SelectValue placeholder={t("teams.members.pick")} />
            </SelectTrigger>
            <SelectContent>
              {candidates.map((member) => (
                <SelectItem key={member.userUid} value={member.userUid}>
                  {member.name ? `${member.name} (${member.email})` : member.email}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button
            type="button"
            onClick={add}
            disabled={!picked || addMember.isPending}
            data-testid="team-member-add"
          >
            <Plus className="mr-1 h-4 w-4" />
            {t("teams.members.add")}
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}

function TeamRightsCard({ org, team }: { org: string; team: Team }) {
  const { t } = useTranslation(["org", "common"]);
  const setLink = useSetTeamLink(org, team.uid);
  const removeLink = useRemoveTeamLink(org, team.uid);
  const [groupUid, setGroupUid] = useState<string | undefined>();
  const [access, setAccess] = useState<TeamAccess>("edit");

  const linked = useMemo(() => new Set(team.links.map((link) => link.entityUid)), [team.links]);

  const add = async () => {
    if (!groupUid) return;
    try {
      await setLink.mutateAsync({ entityUid: groupUid, access });
      setGroupUid(undefined);
      toast.success(t("teams.rights.saved"));
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t("teams.form.saveFailed"));
    }
  };

  const change = async (entityUid: string, next: TeamAccess) => {
    try {
      await setLink.mutateAsync({ entityUid, access: next });
      toast.success(t("teams.rights.saved"));
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t("teams.form.saveFailed"));
    }
  };

  const remove = async (entityUid: string) => {
    try {
      await removeLink.mutateAsync(entityUid);
      toast.success(t("teams.rights.removed"));
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t("teams.form.saveFailed"));
    }
  };

  return (
    <Card data-testid="team-rights-card">
      <CardHeader>
        <CardTitle>{t("teams.rights.title")}</CardTitle>
        <CardDescription>{t("teams.rights.hint")}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {team.links.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t("teams.rights.empty")}</p>
        ) : (
          <ul className="divide-y rounded-lg border">
            {team.links.map((link) => (
              <li
                key={link.uid}
                className="flex flex-wrap items-center gap-2 px-3 py-2"
                data-testid="team-right-row"
              >
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium">
                    {link.entityName ?? link.entityUid}
                  </p>
                  <Badge variant="outline" className="font-normal">
                    {t("teams.rights.checkGroup")}
                  </Badge>
                </div>
                <Select value={link.access} onValueChange={(v) => change(link.entityUid, v as TeamAccess)}>
                  <SelectTrigger className="w-28" data-testid="team-right-row-access">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="edit">{t("teams.access.edit")}</SelectItem>
                    <SelectItem value="view">{t("teams.access.view")}</SelectItem>
                  </SelectContent>
                </Select>
                <Button
                  variant="ghost"
                  size="icon"
                  className="text-destructive hover:text-destructive"
                  aria-label={t("teams.rights.remove")}
                  data-testid="team-right-remove"
                  onClick={() => remove(link.entityUid)}
                  disabled={removeLink.isPending}
                >
                  <Trash2 className="h-4 w-4" />
                </Button>
              </li>
            ))}
          </ul>
        )}
        <div className="flex flex-col gap-2 sm:flex-row">
          <div className="sm:flex-1">
            <CheckGroupPicker
              org={org}
              value={groupUid}
              excludeUids={linked}
              onChange={(uid) => setGroupUid(uid)}
              placeholder={t("teams.rights.pickGroup")}
              triggerTestId="team-right-group-picker"
            />
          </div>
          <Select value={access} onValueChange={(v) => setAccess(v as TeamAccess)}>
            <SelectTrigger className="sm:w-28" data-testid="team-right-access">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="edit">{t("teams.access.edit")}</SelectItem>
              <SelectItem value="view">{t("teams.access.view")}</SelectItem>
            </SelectContent>
          </Select>
          <Button
            type="button"
            onClick={add}
            disabled={!groupUid || setLink.isPending}
            data-testid="team-right-add"
          >
            <Plus className="mr-1 h-4 w-4" />
            {t("teams.rights.add")}
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}
