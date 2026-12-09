import { useTranslation } from "react-i18next";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip";

/** The host an agent reports it runs on (spec 2026-12-09-01). */
export interface AgentSystemInfo {
  os?: string;
  arch?: string;
  kernel?: string;
  osName?: string;
  cpus?: number;
  /** The app that launched the binary (spec 2026-12-09-02), e.g. the Android app. */
  wrapper?: AgentWrapperInfo | null;
}

/** An app wrapping the agent binary, and its own version. */
export interface AgentWrapperInfo {
  name: string;
  version?: string;
}

/** `linux/arm64`, or whichever half is known; "" when neither is. */
export function agentSystemLabel(system?: AgentSystemInfo | null): string {
  return [system?.os, system?.arch].filter(Boolean).join("/");
}

/** Wrapper names with a translated label; any other name shows as reported. */
const KNOWN_WRAPPERS = new Set(["android"]);

/**
 * `Android app 0.2.1`: the wrapper's label and version; "" when the binary runs
 * on its own. `translate` resolves the label of a known wrapper name.
 */
export function agentWrapperLabel(
  wrapper: AgentWrapperInfo | null | undefined,
  translate: (key: string) => string
): string {
  if (!wrapper?.name) return "";
  const name = KNOWN_WRAPPERS.has(wrapper.name)
    ? translate(`agentSystem.wrappers.${wrapper.name}`)
    : wrapper.name;
  return [name, wrapper.version].filter(Boolean).join(" ");
}

/**
 * Compact `os/arch` cell with the details (OS name, kernel, CPUs)
 * in a tooltip. `null` (never reported) reads "unknown".
 */
export function AgentSystemCell({
  system,
  "data-testid": testId,
}: {
  system?: AgentSystemInfo | null;
  "data-testid"?: string;
}) {
  const { t } = useTranslation("common");
  const label = agentSystemLabel(system);
  const wrapper = agentWrapperLabel(system?.wrapper, (key) => t(key));

  if (!system || !label) {
    return (
      <span className="text-xs text-muted-foreground" data-testid={testId}>
        {t("agentSystem.unknown")}
      </span>
    );
  }

  const details: string[] = [];
  if (system.osName) details.push(t("agentSystem.os", { value: system.osName }));
  if (system.kernel) details.push(t("agentSystem.kernel", { value: system.kernel }));
  if (system.cpus) details.push(t("agentSystem.cpus", { count: system.cpus }));
  if (wrapper) details.push(t("agentSystem.app", { value: wrapper }));

  return (
    <TooltipProvider>
      <Tooltip>
        <TooltipTrigger asChild>
          <span className="text-xs" data-testid={testId}>
            <code>{label}</code>
            {wrapper && (
              <span
                className="text-muted-foreground"
                data-testid={testId ? `${testId}-wrapper` : undefined}
              >
                {" · "}
                {wrapper}
              </span>
            )}
          </span>
        </TooltipTrigger>
        {details.length > 0 && (
          <TooltipContent data-testid={testId ? `${testId}-details` : undefined}>
            {details.map((line) => (
              <div key={line}>{line}</div>
            ))}
          </TooltipContent>
        )}
      </Tooltip>
    </TooltipProvider>
  );
}
