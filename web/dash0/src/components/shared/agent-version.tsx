import { useTranslation } from "react-i18next";
import { Badge } from "@/components/ui/badge";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip";

/**
 * Compares an agent's self-reported build version against this server's own
 * (spec 2026-08-19-07).
 *
 * UNLIKE the IPv6 capability tri-state (ipv6-capability.tsx), this is not a
 * value stored on the wire — it is a comparison computed here, at read time,
 * from two two-state inputs: the agent's `version` (`null` = never
 * reported) and the server's own version (from `useVersion()`, possibly
 * still loading).
 *
 * "unknown" is a REAL state — no live agent has ever reported, or the
 * server's own version has not loaded yet — and must never be rendered as
 * "drifted". An old agent that predates this feature must not look broken.
 */
export type AgentVersionState = "match" | "drifted" | "unknown";

export function agentVersionState(
  agentVersion?: string | null,
  serverVersion?: string | null
): AgentVersionState {
  if (!agentVersion || !serverVersion) {
    return "unknown";
  }

  return agentVersion === serverVersion ? "match" : "drifted";
}

/**
 * Whether an agent's version is a SolidPing version, to compare with the
 * server's: not the case of another program, such as the ESP32 firmware.
 */
export function followsServerVersion(agent: { description?: { software: string } | null }): boolean {
  return !agent.description || agent.description.software === "solidping";
}

/**
 * Whether an agent needs a hand-made upgrade notice (spec 2026-11-26-03): live
 * (active), reporting a version that differs from the server's, and not
 * pinned on purpose. Unknown is never outdated, and neither is an agent
 * with its own versions (an ESP32 board).
 */
export function isAgentOutdated(
  agent: { status: string; version?: string | null; versionPinned?: boolean; description?: { software: string } | null },
  serverVersion?: string | null
): boolean {
  return (
    agent.status === "active" &&
    !agent.versionPinned &&
    followsServerVersion(agent) &&
    agentVersionState(agent.version, serverVersion) === "drifted"
  );
}

/**
 * Whether an active agent runs a version below the server's supported window
 * (spec 2026-11-26-04): the API says so through `versionSupported: false`.
 */
export function isAgentUnsupported(agent: { status: string; versionSupported?: boolean }): boolean {
  return agent.status === "active" && agent.versionSupported === false;
}

/**
 * The i18n key of the fix shown when an agent asked to upgrade came back on
 * its old version (spec 2026-12-01-05): pull the image on Docker/Podman (or
 * enable self-update), `imagePullPolicy: Always` on Kubernetes, a hand
 * upgrade for a binary or an unknown runtime.
 */
export function upgradeIgnoredHintKey(runtime?: string | null): string {
  switch (runtime) {
    case "kubernetes":
      return "agentVersion.upgradeIgnoredKubernetes";
    case "docker":
    case "podman":
      return "agentVersion.upgradeIgnoredContainer";
    default:
      return "agentVersion.upgradeIgnoredBinary";
  }
}

/** "self-updated, image vX" next to the version of a self-updated agent. */
function SelfUpdatedNote({
  imageVersion,
  testId,
}: {
  imageVersion?: string | null;
  testId?: string;
}) {
  const { t } = useTranslation("common");

  return (
    <span
      className="text-xs text-muted-foreground"
      data-testid={testId ? `${testId}-self-updated` : undefined}
      data-agent-self-updated="true"
    >
      {imageVersion
        ? t("agentVersion.selfUpdatedImage", { version: imageVersion })
        : t("agentVersion.selfUpdated")}
    </span>
  );
}

/**
 * Renders an agent's version against this server's own. Matching and
 * unknown render as plain text (no badge — a match is not noteworthy, and
 * "we don't know" is not a warning); only "drifted" gets an amber badge,
 * exactly the same visual weight `Ipv6CapabilityBadge` gives "no" — a real,
 * actionable signal, not a decoration.
 */
export function AgentVersionCell({
  agentVersion,
  serverVersion,
  pinned,
  supported = true,
  outdated,
  minVersion,
  selfUpdated,
  imageVersion,
  runtime,
  upgradeIgnored,
  className,
  "data-testid": testId,
}: {
  agentVersion?: string | null;
  serverVersion?: string | null;
  /** The agent runs with SP_AGENT_IGNORE_VERSION_DRIFT=true (spec
   * 2026-11-22-04): its drift is deliberate, labelled "Pinned". */
  pinned?: boolean;
  /** `false` when the server says the version is below its minimum supported
   * agent version (spec 2026-11-26-04): red "Unsupported" instead of "Drifted".
   * Ignored when the version is unknown. */
  supported?: boolean;
  /** The server says the version is below its minimum agent version, or was
   * never reported (issue #1177): amber-red "Outdated", with `minVersion` in
   * the tooltip. Unsupported wins over it, it wins over Pinned and Drifted. */
  outdated?: boolean;
  minVersion?: string | null;
  /** The agent runs a binary it downloaded on an upgrade request
   * (SP_AGENT_SELF_UPDATE, spec 2026-12-01-05); `imageVersion` is the one
   * of its image, still the old one. */
  selfUpdated?: boolean;
  imageVersion?: string | null;
  /** Where the agent runs, for the fix shown when `upgradeIgnored`. */
  runtime?: string | null;
  /** The server asked the agent to upgrade and it came back on its old
   * version: the runtime-specific fix is shown. */
  upgradeIgnored?: boolean;
  className?: string;
  "data-testid"?: string;
}) {
  const { t } = useTranslation("common");
  const state = agentVersionState(agentVersion, serverVersion);

  if (outdated && !(supported === false) && (state === "unknown" || state === "match")) {
    return (
      <TooltipProvider>
        <Tooltip>
          <TooltipTrigger asChild>
            <span
              className={`inline-flex flex-wrap items-center gap-1.5 ${className ?? ""}`}
              data-testid={testId}
              data-agent-version="outdated"
            >
              <span className="text-sm">{agentVersion || t("agentVersion.unknown")}</span>
              <Badge
                variant="destructive"
                data-testid={testId ? `${testId}-outdated` : undefined}
              >
                {t("agentVersion.outdated")}
              </Badge>
            </span>
          </TooltipTrigger>
          <TooltipContent className="max-w-xs">
            {t("agentVersion.outdatedTooltip", { min: minVersion })}
          </TooltipContent>
        </Tooltip>
      </TooltipProvider>
    );
  }

  if (state === "unknown") {
    return (
      <span
        className={`text-sm text-muted-foreground ${className ?? ""}`}
        data-testid={testId}
        data-agent-version="unknown"
      >
        {t("agentVersion.unknown")}
      </span>
    );
  }

  if (state === "match") {
    return (
      <span
        className={`inline-flex items-center gap-1.5 text-sm ${className ?? ""}`}
        data-testid={testId}
        data-agent-version="match"
      >
        {agentVersion}
        {selfUpdated && <SelfUpdatedNote imageVersion={imageVersion} testId={testId} />}
      </span>
    );
  }

  const unsupported = !supported;
  const showOutdated = Boolean(outdated) && !unsupported;
  const ignored = Boolean(upgradeIgnored) && !pinned;

  return (
    <TooltipProvider>
      <Tooltip>
        <TooltipTrigger asChild>
          <span
            className={`inline-flex flex-wrap items-center gap-1.5 ${className ?? ""}`}
            data-testid={testId}
            data-agent-version={unsupported ? "unsupported" : showOutdated ? "outdated" : "drifted"}
          >
            <span className="text-sm">{agentVersion}</span>
            {unsupported ? (
              <Badge
                variant="destructive"
                data-testid={testId ? `${testId}-unsupported` : undefined}
              >
                {t("agentVersion.unsupported")}
              </Badge>
            ) : showOutdated ? (
              <Badge
                variant="destructive"
                data-testid={testId ? `${testId}-outdated` : undefined}
              >
                {t("agentVersion.outdated")}
              </Badge>
            ) : (
              <Badge variant="warning">{t("agentVersion.drifted")}</Badge>
            )}
            {pinned && (
              <Badge
                variant="secondary"
                data-testid={testId ? `${testId}-pinned` : undefined}
                data-agent-version-pinned="true"
              >
                {t("agentVersion.pinned")}
              </Badge>
            )}
            {selfUpdated && <SelfUpdatedNote imageVersion={imageVersion} testId={testId} />}
            {ignored && (
              <span
                className="basis-full text-xs text-muted-foreground"
                data-testid={testId ? `${testId}-upgrade-ignored` : undefined}
                data-agent-runtime={runtime ?? "unknown"}
              >
                {t(upgradeIgnoredHintKey(runtime))}
              </span>
            )}
          </span>
        </TooltipTrigger>
        <TooltipContent className="max-w-xs">
          {unsupported && <>{t("agentVersion.unsupportedHint")} </>}
          {showOutdated && <>{t("agentVersion.outdatedTooltip", { min: minVersion })} </>}
          {t("agentVersion.serverRuns", { version: serverVersion })}
          {pinned && <> {t("agentVersion.pinnedHint")}</>}
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  );
}
