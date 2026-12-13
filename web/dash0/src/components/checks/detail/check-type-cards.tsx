import type { Check } from "@/api/hooks";
import { checkTypeCanCapture } from "@/lib/check-screenshots";
import { CheckScreenshotsCard } from "@/components/checks/check-screenshots-card";
import { SslChainCard } from "@/components/checks/ssl-chain-card";
import { DockerRestartLoopCard } from "@/components/checks/docker-restart-loop-card";
import { DnsblCard } from "@/components/checks/dnsbl-card";
import { DnsChangesCard } from "@/components/checks/dns-changes-card";
import { CrawlCard } from "@/components/checks/crawl-card";
import { HealthCard } from "@/components/checks/health-card";
import { VendorStatusCard } from "@/components/checks/vendor-status-card";
import {
  MqttListenSourceCard,
  MqttSharedConnectionCard,
} from "@/components/checks/mqtt-listening-card";
import {
  JsonAssertionResultCard,
  BodyAssertionResultCard,
  HeaderAssertionResultCard,
} from "@/components/checks/json-assertion-result-card";

/**
 * The cards that only some check types have (screenshots, SSL chain, DNS
 * changes, crawl, assertions...), in the order the detail page shows them.
 */
export function CheckTypeCards({
  org,
  checkUid,
  check,
  canEdit,
}: {
  org: string;
  checkUid: string;
  check: Check;
  /** In a demo session, only the visitor's own checks are editable. */
  canEdit: boolean;
}) {
  return (
    <>
      {checkTypeCanCapture(check.type) && (
        <CheckScreenshotsCard
          org={org}
          checkUid={checkUid}
          checkType={check.type ?? ""}
          screenshotEnabled={
            check.config?.screenshot === true ||
            check.config?.screenshot === "true"
          }
        />
      )}

      {check.type === "mqtt" && (
        <MqttSharedConnectionCard org={org} check={check} />
      )}

      {check.type === "mqtt-listen" && (
        <MqttListenSourceCard org={org} check={check} />
      )}

      {check.type === "ssl" && (
        <SslChainCard
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      {check.type === "docker" && (
        <DockerRestartLoopCard
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      {check.type === "dns" && (
        <DnsChangesCard
          org={org}
          checkUid={checkUid}
          config={check.config}
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
          canEdit={canEdit}
        />
      )}

      {check.type === "dnsbl" && (
        <DnsblCard
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      {check.type === "health" && (
        <HealthCard
          org={org}
          checkUid={checkUid}
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      {check.type === "vendor-status" && (
        <VendorStatusCard
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      {check.type === "crawl" && (
        <CrawlCard
          org={org}
          checkUid={checkUid}
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
          canCancel={canEdit}
        />
      )}

      {check.type === "http" && (
        <JsonAssertionResultCard
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      {check.type === "http" && (
        <HeaderAssertionResultCard
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}

      {check.type === "http" && (
        <BodyAssertionResultCard
          output={
            check.lastResult?.output as Record<string, unknown> | undefined
          }
        />
      )}
    </>
  );
}
