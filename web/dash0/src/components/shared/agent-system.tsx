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
  goVersion?: string;
}

/** `linux/arm64`, or whichever half is known; "" when neither is. */
export function agentSystemLabel(system?: AgentSystemInfo | null): string {
  return [system?.os, system?.arch].filter(Boolean).join("/");
}

/**
 * Compact `os/arch` cell with the details (OS name, kernel, CPUs, Go version)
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
  if (system.goVersion) details.push(t("agentSystem.go", { value: system.goVersion }));

  return (
    <TooltipProvider>
      <Tooltip>
        <TooltipTrigger asChild>
          <code className="text-xs" data-testid={testId}>
            {label}
          </code>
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
