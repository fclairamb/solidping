import { useState } from "react";
import { useTranslation } from "react-i18next";
import { createFileRoute, Link } from "@tanstack/react-router";
import { Activity, Bot, Copy, Check as CheckIcon, KeyRound, Pencil, Plus, Trash2 } from "lucide-react";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { AgentRotateKeyAction } from "@/components/shared/agent-rotate-key";
import { AgentSealingState } from "@/components/shared/agent-sealing-state";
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
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  useAgents,
  useCreatePrivateRegion,
  useDeleteEnrollmentToken,
  useDeletePrivateRegion,
  useEnableLivenessMonitor,
  useEnrollmentTokens,
  useMintEnrollmentToken,
  usePrivateRegions,
  useRevokeAgent,
  useVersion,
  type MintedEnrollmentToken,
  type PrivateLocationState,
  type PrivateRegion,
} from "@/api/hooks";
import { DocsLink } from "@/components/shared/docs-link";
import {
  Ipv6CapabilityBadge,
  ipv6Capability,
} from "@/components/shared/ipv6-capability";
import {
  BrowserCapabilityIcon,
  browserCapability,
} from "@/components/shared/browser-capability";
import { AgentSystemCell } from "@/components/shared/agent-system";
import { AgentVersionCell, followsServerVersion, isAgentOutdated, isAgentUnsupported } from "@/components/shared/agent-version";
import { LiveDurationAgo } from "@/components/shared/relative-time";
import { StatusBadge } from "@/components/shared/status-badge";
import { RegionKeyCell } from "@/components/shared/region-key-cell";
import { SecretText } from "@/components/ui/secret-text";
import { agentImage } from "@/lib/agent-image";
import { formatDuration } from "@/lib/period-estimate";
import { copyTextOrToast } from "@/lib/clipboard";
import { isValidPrivateLocationSlug } from "@/lib/private-location-slug";

export const Route = createFileRoute("/orgs/$org/organization/private-locations/")({
  component: PrivateLocationsPage,
});

function PrivateLocationsPage() {
  const { org } = Route.useParams();

  return (
    <div className="space-y-6">
      <OutdatedAgentsBanner org={org} />
      <RegionsCard org={org} />
      <AgentsCard org={org} />
      <TokensCard org={org} />
    </div>
  );
}

// Out-of-date agents (spec 2026-11-26-03): the same text and fix as the email
// the org's admins get.
function OutdatedAgentsBanner({ org }: { org: string }) {
  const { t } = useTranslation(["org", "common"]);
  const { data: agents } = useAgents(org);
  const { data: versionData } = useVersion();

  const outdated = (agents ?? []).filter((agent) => isAgentOutdated(agent, versionData?.version));
  const unsupported = (agents ?? []).filter((agent) => isAgentUnsupported(agent));
  if (outdated.length === 0 && unsupported.length === 0) return null;

  return (
    <Alert variant="warning" data-testid="outdated-agents-banner">
      <AlertTitle>
        {unsupported.length > 0
          ? t("common:agentVersion.unsupportedTitle")
          : t("common:agentVersion.outdatedTitle")}
      </AlertTitle>
      <AlertDescription>
        {unsupported.length > 0 && (
          <p data-testid="unsupported-agents-text">
            {t("common:agentVersion.unsupportedBody", {
              names: unsupported.map((agent) => agent.name).join(", "),
            })}
          </p>
        )}
        {outdated.length > 0 &&
          t("common:agentVersion.outdatedBody", {
            names: outdated.map((agent) => agent.name).join(", "),
            image: `${window.location.host}/solidping:current`,
          })}
      </AlertDescription>
    </Alert>
  );
}

// ---------------------------------------------------------------------------
// Private regions
// ---------------------------------------------------------------------------

// Per-location state badge (spec 2026-09-25-05): the same liveness rule as the
// location's liveness monitor, computed server-side.
const LOCATION_STATE_VARIANT: Record<PrivateLocationState, "success" | "warning" | "destructive" | "secondary"> = {
  online: "success",
  degraded: "warning",
  offline: "destructive",
  empty: "secondary",
};

function LocationStateBadge({ region }: { region: PrivateRegion }) {
  const { t } = useTranslation(["org"]);
  const state: PrivateLocationState = region.state ?? (region.agentCount > 0 ? "online" : "empty");
  const online = region.onlineAgentCount ?? region.agentCount;

  const label = {
    online: t("privateLocations.regions.stateOnline", "Online"),
    degraded: t("privateLocations.regions.stateDegraded", "Degraded"),
    offline: t("privateLocations.regions.stateOffline", "Offline"),
    empty: t("privateLocations.regions.stateEmpty", "No agent"),
  }[state];

  return (
    <div className="flex items-center gap-2">
      <Badge variant={LOCATION_STATE_VARIANT[state]} data-testid={`private-region-state-${region.slug}`} data-state={state}>
        {label}
      </Badge>
      <span className="text-xs text-muted-foreground" data-testid={`private-region-online-${region.slug}`}>
        {t("privateLocations.regions.onlineCount", "{{online}}/{{total}} online", {
          online,
          total: region.agentCount,
        })}
      </span>
    </div>
  );
}

// LivenessMonitorCell links a location to its liveness monitor, or offers the
// one-click re-enable when the org turned it off (spec 2026-09-25-05).
function LivenessMonitorCell({ org, region }: { org: string; region: PrivateRegion }) {
  const { t } = useTranslation(["org"]);
  const enable = useEnableLivenessMonitor(org);
  const monitor = region.livenessMonitor;

  if (region.livenessMonitorOff || !monitor) {
    return (
      <div className="flex flex-wrap items-center gap-2" data-testid={`liveness-monitor-off-${region.slug}`}>
        <span className="text-xs text-muted-foreground">
          {t("privateLocations.regions.monitorOff", "Liveness monitor off")}
        </span>
        <Button
          variant="outline"
          size="sm"
          onClick={() => enable.mutate(region.slug)}
          disabled={enable.isPending}
          data-testid={`enable-liveness-monitor-${region.slug}`}
        >
          {t("privateLocations.regions.monitorEnable", "Turn on")}
        </Button>
      </div>
    );
  }

  return (
    <Link
      to="/orgs/$org/checks/$checkUid"
      params={{ org, checkUid: monitor.uid }}
      search={{ graphPeriod: undefined, graphFull: undefined, region: undefined }}
      className="inline-flex items-center gap-1.5 text-sm text-primary underline-offset-4 hover:underline"
      data-testid={`liveness-monitor-link-${region.slug}`}
    >
      <Activity className="h-3.5 w-3.5" aria-hidden="true" />
      <StatusBadge status={monitor.status} />
    </Link>
  );
}

function RegionsCard({ org }: { org: string }) {
  const { t } = useTranslation(["org"]);
  const { data: regions, isLoading } = usePrivateRegions(org);
  const createRegion = useCreatePrivateRegion(org);
  const deleteRegion = useDeletePrivateRegion(org);
  const mintToken = useMintEnrollmentToken(org);

  const [slug, setSlug] = useState("");
  const [name, setName] = useState("");
  const [formError, setFormError] = useState<string | null>(null);
  const [pendingDelete, setPendingDelete] = useState<PrivateRegion | null>(null);
  const [minted, setMinted] = useState<MintedEnrollmentToken | null>(null);

  const onCreate = async () => {
    setFormError(null);
    if (!isValidPrivateLocationSlug(slug.trim())) {
      setFormError(t("privateLocations.regions.slugInvalid"));
      return;
    }
    try {
      await createRegion.mutateAsync({ slug: slug.trim(), name: name.trim() || undefined });
      setSlug("");
      setName("");
    } catch (err) {
      setFormError(err instanceof Error ? err.message : String(err));
    }
  };

  const onMint = async (regionSlug: string) => {
    setFormError(null);
    try {
      const token = await mintToken.mutateAsync({ regionSlug });
      setMinted(token);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : String(err));
    }
  };

  const confirmDelete = async () => {
    if (!pendingDelete) return;
    setFormError(null);
    try {
      await deleteRegion.mutateAsync(pendingDelete.slug);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : String(err));
    } finally {
      setPendingDelete(null);
    }
  };

  return (
    <Card data-testid="private-regions-card">
      <CardHeader className="flex flex-row flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <CardTitle>{t("privateLocations.regions.title", "Private locations")}</CardTitle>
          <CardDescription>
            {t(
              "privateLocations.regions.description",
              "Org-private regions served by deported agents you run inside your own network. Agents connect outbound only — no inbound ports.",
            )}
          </CardDescription>
        </div>
        <div className="flex items-center gap-2">
          <Button asChild size="sm" data-testid="register-agent-button">
            <Link to="/orgs/$org/organization/private-locations/register" params={{ org }}>
              <Bot className="mr-2 h-4 w-4" />
              {t("privateLocations.regions.registerAgent", "Register an agent")}
            </Link>
          </Button>
          <Button asChild size="sm" variant="outline" data-testid="reseal-page-button">
            <Link to="/orgs/$org/organization/private-locations/reseal" params={{ org }} data-testid="reseal-page-button">
              <KeyRound className="mr-2 h-4 w-4" />
              {t("privateLocations.reseal.link")}
            </Link>
          </Button>
          <DocsLink href="https://docs.solidping.io/features/private-locations" />
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {isLoading ? (
          <Skeleton className="h-16 w-full" />
        ) : (regions?.length ?? 0) === 0 ? (
          <p className="text-sm text-muted-foreground" data-testid="no-private-regions">
            {t(
              "privateLocations.regions.emptyPrefix",
              "No private locations yet. Follow the ",
            )}
            <Link
              to="/orgs/$org/organization/private-locations/register"
              params={{ org }}
              className="text-primary underline-offset-4 hover:underline"
              data-testid="empty-state-register-agent"
            >
              {t("privateLocations.regions.emptyLinkText", "guided setup")}
            </Link>
            {t("privateLocations.regions.emptySuffix", ", or create one manually below.")}
          </p>
        ) : (
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("privateLocations.regions.name", "Name")}</TableHead>
                  <TableHead>{t("privateLocations.regions.region", "Region")}</TableHead>
                  <TableHead>{t("privateLocations.regions.agents", "Agents")}</TableHead>
                  <TableHead>{t("privateLocations.regions.monitor", "Liveness monitor")}</TableHead>
                  <TableHead>{t("privateLocations.regions.ipv6", "IPv6")}</TableHead>
                  <TableHead>{t("privateLocations.regionKey.column")}</TableHead>
                  <TableHead className="w-24 text-right">
                    {t("privateLocations.regions.actions", "Actions")}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {regions?.map((region) => (
                  <TableRow key={region.slug} data-testid={`private-region-${region.slug}`}>
                    <TableCell className="font-medium">
                      <span aria-hidden className="mr-1.5">
                        {region.emoji}
                      </span>
                      {region.name}
                    </TableCell>
                    <TableCell>
                      <code className="rounded bg-muted px-1.5 py-0.5 text-xs">{region.region}</code>
                    </TableCell>
                    <TableCell>
                      <LocationStateBadge region={region} />
                    </TableCell>
                    <TableCell>
                      <LivenessMonitorCell org={org} region={region} />
                    </TableCell>
                    {/* Egress families this location's live agents report
                        (spec 2026-08-15-11). This is the one case the user can
                        actually fix — by enabling IPv6 on a host they own — so
                        it belongs on the location's own page. Three states:
                        "unknown" (no live agent reporting, or an older agent)
                        is never rendered as "no". The browser icon (spec
                        2026-08-26-01) sits right beside it — same three-state
                        contract, icon-only so it doesn't compete with the
                        text badge. */}
                    <TableCell>
                      <div className="flex items-center gap-1.5">
                        <Ipv6CapabilityBadge
                          capability={ipv6Capability(region.capabilities)}
                          data-testid={`private-region-ipv6-${region.slug}`}
                        />
                        <BrowserCapabilityIcon
                          capability={browserCapability(region.capabilities)}
                          data-testid={`private-region-browser-${region.slug}`}
                        />
                        {region.capabilities?.discovery === "yes" && (
                          <Badge
                            variant="success"
                            data-testid={`private-region-discovery-${region.slug}`}
                          >
                            {t(
                              "privateLocations.regions.discoveryBadge",
                              "Discovery",
                            )}
                          </Badge>
                        )}
                      </div>
                    </TableCell>
                    <TableCell>
                      <RegionKeyCell org={org} region={region} />
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="flex justify-end gap-1">
                        <Button
                          variant="ghost"
                          size="icon"
                          title={t("privateLocations.regions.mint", "New enrollment token")}
                          data-testid={`mint-token-${region.slug}`}
                          onClick={() => onMint(region.slug)}
                          disabled={mintToken.isPending}
                        >
                          <KeyRound className="h-4 w-4" />
                        </Button>
                        <Button
                          asChild
                          variant="ghost"
                          size="icon"
                          title={t("privateLocations.regions.edit")}
                          data-testid={`edit-region-button-${region.slug}`}
                        >
                          <Link
                            to="/orgs/$org/organization/private-locations/regions/$slug"
                            params={{ org, slug: region.slug }}
                            data-testid={`edit-region-${region.slug}`}
                          >
                            <Pencil className="h-4 w-4" />
                          </Link>
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon"
                          title={t("privateLocations.regions.delete", "Delete location")}
                          data-testid={`delete-region-${region.slug}`}
                          onClick={() => setPendingDelete(region)}
                        >
                          <Trash2 className="h-4 w-4 text-destructive" />
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}

        <div className="flex flex-wrap items-end gap-2 border-t pt-4">
          <div className="space-y-1.5">
            <Label htmlFor="new-region-slug">{t("privateLocations.regions.slug", "Slug")}</Label>
            <Input
              id="new-region-slug"
              data-testid="new-region-slug"
              placeholder="dc1"
              value={slug}
              onChange={(e) => setSlug(e.target.value.toLowerCase())}
              className="w-40"
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="new-region-name">
              {t("privateLocations.regions.displayName", "Display name")}
            </Label>
            <Input
              id="new-region-name"
              data-testid="new-region-name"
              placeholder="Paris DC"
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="w-48"
            />
          </div>
          <Button
            onClick={onCreate}
            disabled={!slug.trim() || createRegion.isPending}
            data-testid="create-region"
          >
            <Plus className="mr-1 h-4 w-4" />
            {t("privateLocations.regions.create", "Add location")}
          </Button>
        </div>
        {formError && (
          <p className="text-sm text-destructive" data-testid="private-regions-error">
            {formError}
          </p>
        )}
      </CardContent>

      <AlertDialog open={!!pendingDelete} onOpenChange={(open) => !open && setPendingDelete(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t("privateLocations.regions.deleteTitle", "Delete private location?")}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                "privateLocations.regions.deleteDescription",
                "Checks targeting this location will stop being scheduled there. Locations with enrolled agents cannot be deleted — revoke the agents first.",
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("privateLocations.cancel", "Cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={confirmDelete} data-testid="confirm-delete-region">
              {t("privateLocations.regions.deleteConfirm", "Delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <TokenRevealDialog minted={minted} onClose={() => setMinted(null)} />
    </Card>
  );
}

// TokenRevealDialog shows a freshly minted enrollment token EXACTLY ONCE —
// the server stores only its hash and can never display it again.
// The enrollment command shown once a token is minted: a shell command the
// operator copies verbatim, not UI copy.
function dockerRunCommand(serverUrl: string, token: string, image: string): string {
  return `docker run -d --name solidping-agent \\
  --restart unless-stopped \\
  -v agent-data:/data \\
  -e SP_NODE_ROLE=agent \\
  -e SP_AGENT_SERVER_URL=${serverUrl} \\
  -e SP_AGENT_ENROLLMENT_TOKEN=${token} \\
  ${image}`;
}

function TokenRevealDialog({
  minted,
  onClose,
}: {
  minted: MintedEnrollmentToken | null;
  onClose: () => void;
}) {
  const { t } = useTranslation(["org"]);
  const [copied, setCopied] = useState(false);
  const { data: versionData } = useVersion();
  const { image } = agentImage(versionData?.version, window.location.origin);

  const copy = async () => {
    if (!minted) return;
    if (!(await copyTextOrToast(minted.token))) return;
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  };

  return (
    <Dialog open={!!minted} onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("privateLocations.token.title", "Enrollment token")}</DialogTitle>
          <DialogDescription>
            {t(
              "privateLocations.token.description",
              "Copy it now — this token is shown only once and expires in 24 hours. It enrolls exactly one agent.",
            )}
          </DialogDescription>
        </DialogHeader>
        {minted && (
          <div className="min-w-0 space-y-3">
            <div className="flex min-w-0 items-center gap-2">
              <SecretText
                className="min-w-0 flex-1 overflow-x-auto rounded bg-muted px-2 py-1.5 text-xs"
                data-testid="minted-token"
              >
                {minted.token}
              </SecretText>
              <Button
                variant="outline"
                size="icon"
                onClick={copy}
                data-testid="copy-token"
                aria-label={copied ? t("common:copied") : t("common:copyToClipboard")}
              >
                {copied ? <CheckIcon className="h-4 w-4" /> : <Copy className="h-4 w-4" />}
              </Button>
            </div>
            <p className="text-xs text-muted-foreground">
              {t("privateLocations.token.run", "Run the agent with:")}
            </p>
            <SecretText
              as="pre"
              className="max-w-full overflow-x-auto rounded bg-muted p-2 text-xs"
              data-testid="docker-run-command"
            >
              {dockerRunCommand(window.location.origin, minted.token, image)}
            </SecretText>
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}

// ---------------------------------------------------------------------------
// Agents
// ---------------------------------------------------------------------------

function AgentsCard({ org }: { org: string }) {
  const { t } = useTranslation(["org", "common"]);
  const { data: agents, isLoading } = useAgents(org);
  const { data: versionData } = useVersion();
  const revokeAgent = useRevokeAgent(org);
  const [pendingRevoke, setPendingRevoke] = useState<string | null>(null);

  // A revoked agent's row still shows the same Trash2 action, but it means
  // something different: the agent is already gone (revoked), so a second
  // DELETE call purges it from the list immediately instead of waiting for
  // the automatic two-day cleanup. Same mutation, different confirmation copy.
  const pendingAgent = agents?.find((agent) => agent.uid === pendingRevoke) ?? null;
  const pendingIsPurge = pendingAgent?.status !== "active";

  const confirmRevoke = async () => {
    if (!pendingRevoke) return;
    try {
      await revokeAgent.mutateAsync(pendingRevoke);
    } finally {
      setPendingRevoke(null);
    }
  };

  return (
    <Card data-testid="agents-card">
      <CardHeader>
        <CardTitle>{t("privateLocations.agents.title", "Agents")}</CardTitle>
        <CardDescription>
          {t(
            "privateLocations.agents.description",
            "Enrolled agents and their status. Revoking an agent cuts its access immediately; rotate any credentials it could decrypt.",
          )}
        </CardDescription>
      </CardHeader>
      <CardContent>
        {isLoading ? (
          <Skeleton className="h-16 w-full" />
        ) : (agents?.length ?? 0) === 0 ? (
          <p className="text-sm text-muted-foreground" data-testid="no-agents">
            {t(
              "privateLocations.agents.empty",
              "No agents enrolled yet. Mint an enrollment token above and start an agent with it.",
            )}
          </p>
        ) : (
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("privateLocations.agents.name", "Name")}</TableHead>
                  <TableHead>{t("privateLocations.agents.region", "Region")}</TableHead>
                  <TableHead>{t("privateLocations.agents.fingerprint", "Fingerprint")}</TableHead>
                  <TableHead>{t("privateLocations.agents.version", "Version")}</TableHead>
                  <TableHead>{t("common:agentSystem.column")}</TableHead>
                  <TableHead>{t("privateLocations.agents.lastSeen", "Last seen")}</TableHead>
                  <TableHead>{t("privateLocations.agents.status", "Status")}</TableHead>
                  <TableHead className="w-32 text-right">
                    {t("privateLocations.agents.actions", "Actions")}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {agents?.map((agent) => (
                  <TableRow key={agent.uid} data-testid={`agent-row-${agent.uid}`}>
                    <TableCell className="font-medium">{agent.name}</TableCell>
                    <TableCell>
                      <code className="rounded bg-muted px-1.5 py-0.5 text-xs">{agent.region}</code>
                    </TableCell>
                    <TableCell>
                      <div className="space-y-0.5 text-xs text-muted-foreground">
                        <div>
                          {t("privateLocations.agents.identityKey")}{" "}
                          <code>{agent.fingerprint}</code>
                        </div>
                        {agent.recipientFingerprint && (
                          <div data-testid={`agent-recipient-fingerprint-${agent.uid}`}>
                            {t("privateLocations.agents.sealingKey")}{" "}
                            <code>{agent.recipientFingerprint}</code>
                          </div>
                        )}
                        <AgentSealingState agent={agent} testId={`agent-sealing-${agent.uid}`} />
                        {(agent.regionKeyFingerprints?.length ?? 0) > 0 && (
                          <div data-testid={`agent-region-keys-${agent.uid}`}>
                            {t("privateLocations.agents.regionKeys")}{" "}
                            <code>{agent.regionKeyFingerprints?.join(", ")}</code>
                          </div>
                        )}
                      </div>
                    </TableCell>
                    <TableCell>
                      {agent.description && !followsServerVersion(agent) && (
                        <div className="text-xs text-muted-foreground" data-testid={`agent-software-${agent.uid}`}>
                          {agent.description.software}
                        </div>
                      )}
                      <AgentVersionCell
                        agentVersion={agent.version}
                        // An agent with its own versions: nothing to compare.
                        serverVersion={followsServerVersion(agent) ? versionData?.version : agent.version}
                        pinned={agent.versionPinned}
                        selfUpdated={agent.selfUpdated}
                        imageVersion={agent.imageVersion}
                        runtime={agent.runtime}
                        upgradeIgnored={agent.upgradeIgnored}
                        supported={agent.versionSupported !== false}
                          outdated={agent.outdated}
                          minVersion={agent.minVersion}
                        data-testid={`agent-version-${agent.uid}`}
                      />
                    </TableCell>
                    <TableCell>
                      {agent.description?.device && (
                        <div className="text-xs" data-testid={`agent-device-${agent.uid}`}>
                          {agent.description.device}
                        </div>
                      )}
                      {(agent.system || !agent.description?.device) && (
                        <AgentSystemCell
                          system={agent.system}
                          data-testid={`agent-system-${agent.uid}`}
                        />
                      )}
                    </TableCell>
                    <TableCell className="text-sm text-muted-foreground">
                      <div className="flex flex-wrap items-center gap-2">
                        {agent.status === "active" && (
                          <Badge
                            variant={agent.online ? "success" : "destructive"}
                            data-testid={`agent-online-${agent.uid}`}
                            data-online={agent.online ? "true" : "false"}
                          >
                            {agent.online
                              ? t("privateLocations.agents.online", "Online")
                              : t("privateLocations.agents.offline", "Offline")}
                          </Badge>
                        )}
                        <span data-testid={`agent-last-seen-${agent.uid}`}>
                          {agent.lastSeenAt ? (
                            <span title={new Date(agent.lastSeenAt).toLocaleString()}>
                              <LiveDurationAgo since={agent.lastSeenAt} />
                            </span>
                          ) : (
                            t("privateLocations.agents.never", "never")
                          )}
                        </span>
                      </div>
                      {agent.maxIdleSeconds ? (
                        <div
                          className="mt-1 text-xs"
                          data-testid={`agent-idle-window-${agent.uid}`}
                          title={t("privateLocations.agents.idleWindowHint", {
                            window: formatDuration(agent.maxIdleSeconds),
                          })}
                        >
                          {t("privateLocations.agents.idleWindow", {
                            window: formatDuration(agent.maxIdleSeconds),
                            offline: formatDuration(agent.offlineAfterSeconds ?? 5 * agent.maxIdleSeconds),
                          })}
                        </div>
                      ) : null}
                    </TableCell>
                    <TableCell>
                      <Badge variant={agent.status === "active" ? "default" : "destructive"}>
                        {agent.status}
                      </Badge>
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="flex justify-end gap-1">
                        <Button
                          asChild
                          variant="ghost"
                          size="icon"
                          title={t("privateLocations.agents.edit")}
                          data-testid={`edit-agent-button-${agent.uid}`}
                        >
                          <Link
                            to="/orgs/$org/organization/private-locations/agents/$uid"
                            params={{ org, uid: agent.uid }}
                            data-testid={`edit-agent-${agent.uid}`}
                          >
                            <Pencil className="h-4 w-4" />
                          </Link>
                        </Button>
                        {agent.status === "active" && (
                          <AgentRotateKeyAction org={org} agent={agent} />
                        )}
                        <Button
                          variant="ghost"
                          size="icon"
                          title={
                            agent.status === "active"
                              ? t("privateLocations.agents.revoke", "Revoke agent")
                              : t("privateLocations.agents.remove", "Remove agent")
                          }
                          data-testid={`revoke-agent-${agent.uid}`}
                          onClick={() => setPendingRevoke(agent.uid)}
                        >
                          <Trash2 className="h-4 w-4 text-destructive" />
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
      </CardContent>

      <AlertDialog open={!!pendingRevoke} onOpenChange={(open) => !open && setPendingRevoke(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle data-testid="agent-revoke-dialog-title">
              {pendingIsPurge
                ? t("privateLocations.agents.removeTitle", "Remove this agent?")
                : t("privateLocations.agents.revokeTitle", "Revoke this agent?")}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {pendingIsPurge
                ? t(
                    "privateLocations.agents.removeDescription",
                    "This agent is already revoked. Removing it clears it from the list immediately, instead of waiting for the automatic two-day cleanup.",
                  )
                : t(
                    "privateLocations.agents.revokeDescription",
                    "The agent loses access immediately and stops receiving checks. It already saw the credentials sealed to it — rotate them. This cannot be undone; enroll a new agent to replace it.",
                  )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("privateLocations.cancel", "Cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={confirmRevoke} data-testid="confirm-revoke-agent">
              {pendingIsPurge
                ? t("privateLocations.agents.removeConfirm", "Remove")
                : t("privateLocations.agents.revokeConfirm", "Revoke")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  );
}

// ---------------------------------------------------------------------------
// Pending enrollment tokens
// ---------------------------------------------------------------------------

function TokensCard({ org }: { org: string }) {
  const { t } = useTranslation(["org"]);
  const { data: tokens, isLoading } = useEnrollmentTokens(org);
  const deleteToken = useDeleteEnrollmentToken(org);

  // The API also returns recently-used tokens (for the register wizard's
  // benefit); this card only shows the ones still waiting for an agent.
  const pendingTokens = tokens?.filter((token) => token.status !== "used") ?? [];

  if (isLoading || pendingTokens.length === 0) {
    return null; // nothing pending — keep the page quiet
  }

  return (
    <Card data-testid="pending-tokens-card">
      <CardHeader>
        <CardTitle>{t("privateLocations.tokens.title", "Pending enrollment tokens")}</CardTitle>
        <CardDescription>
          {t(
            "privateLocations.tokens.description",
            "Unused tokens waiting for an agent. Each enrolls exactly one agent, then expires.",
          )}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <div className="overflow-x-auto">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("privateLocations.tokens.region", "Region")}</TableHead>
                <TableHead>{t("privateLocations.tokens.expires", "Expires")}</TableHead>
                <TableHead className="w-16 text-right">
                  {t("privateLocations.tokens.actions", "Actions")}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {pendingTokens.map((token) => (
                <TableRow key={token.uid} data-testid={`token-row-${token.uid}`}>
                  <TableCell>
                    <code className="rounded bg-muted px-1.5 py-0.5 text-xs">{token.region}</code>
                  </TableCell>
                  <TableCell className="text-sm text-muted-foreground">
                    {new Date(token.expiresAt).toLocaleString()}
                  </TableCell>
                  <TableCell className="text-right">
                    <Button
                      variant="ghost"
                      size="icon"
                      title={t("privateLocations.tokens.cancel", "Cancel token")}
                      data-testid={`delete-token-${token.uid}`}
                      onClick={() => deleteToken.mutate(token.uid)}
                    >
                      <Trash2 className="h-4 w-4 text-destructive" />
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      </CardContent>
    </Card>
  );
}
