import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { useCheck, useChecks } from "@/api/hooks";
import type { Check } from "@/api/hooks";
import { checkLabel } from "@/components/checks/tunnel";
import {
  brokerCheckUidOf,
  sharesConnection,
} from "@/components/checks/mqtt-listen";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
} from "@/components/ui/card";
import { TimeAgo } from "@/components/ui/time-ago";

function asString(value: unknown): string | undefined {
  return typeof value === "string" && value ? value : undefined;
}

function CheckLink({ org, check }: { org: string; check: Check }) {
  return (
    <Link
      to="/orgs/$org/checks/$checkUid"
      params={{ org, checkUid: check.slug || check.uid }}
      className="font-medium underline-offset-4 hover:underline"
      data-testid={`mqtt-listening-link-${check.slug || check.uid}`}
    >
      {checkLabel(check)}
    </Link>
  );
}

/**
 * MqttSharedConnectionCard is shown on an `mqtt` check that keeps its
 * connection for listening checks (spec 2026-12-13-07): since when the
 * connection is open, and the checks that listen through it. They are also
 * why the check cannot be deleted, so the list is where to start.
 */
export function MqttSharedConnectionCard({
  org,
  check,
}: {
  org: string;
  check: Check;
}) {
  const { t } = useTranslation("checks");
  const { data: listenChecks } = useChecks(org, {
    type: "mqtt-listen",
    limit: 100,
  });
  if (!sharesConnection(check)) return null;

  const listeners = (listenChecks ?? []).filter(
    (candidate) => brokerCheckUidOf(candidate) === check.uid,
  );
  const output = check.lastResult?.output as
    | Record<string, unknown>
    | undefined;
  const connectedSince = asString(output?.connectedSince);

  return (
    <Card data-testid="mqtt-shared-connection-card">
      <CardHeader>
        <h2 className="font-semibold leading-none tracking-tight">{t("mqttListen.sharedTitle")}</h2>
        <CardDescription>{t("mqttListen.sharedDescription")}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <dl className="grid grid-cols-2 gap-4">
          <div>
            <dt className="text-sm text-muted-foreground">
              {t("mqttListen.connectedSince")}
            </dt>
            <dd className="font-medium" data-testid="mqtt-connected-since">
              {connectedSince ? (
                <TimeAgo date={connectedSince} />
              ) : (
                t("mqttListen.notConnected")
              )}
            </dd>
          </div>
          <div>
            <dt className="text-sm text-muted-foreground">
              {t("mqttListen.usedBy")}
            </dt>
            <dd className="font-medium" data-testid="mqtt-listener-count">
              {t("mqttListen.usedByCount", { count: listeners.length })}
            </dd>
          </div>
        </dl>
        {listeners.length > 0 && (
          <ul className="space-y-1 text-sm" data-testid="mqtt-listener-list">
            {listeners.map((listener) => (
              <li
                key={listener.uid}
                className="flex flex-wrap items-baseline gap-x-2"
              >
                <CheckLink org={org} check={listener} />
                <code className="break-all font-mono text-xs text-muted-foreground">
                  {asString(listener.config?.topic)}
                </code>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}

/**
 * MqttListenSourceCard is shown on an `mqtt-listen` check: the topic it
 * listens on and the broker check whose connection carries it.
 */
export function MqttListenSourceCard({
  org,
  check,
}: {
  org: string;
  check: Check;
}) {
  const { t } = useTranslation("checks");
  const brokerCheckUid = brokerCheckUidOf(check) ?? "";
  const { data: broker } = useCheck(org, brokerCheckUid);
  if (!brokerCheckUid) return null;

  return (
    <Card data-testid="mqtt-listen-source-card">
      <CardHeader>
        <h2 className="font-semibold leading-none tracking-tight">{t("mqttListen.sourceTitle")}</h2>
        <CardDescription>{t("mqttListen.sourceDescription")}</CardDescription>
      </CardHeader>
      <CardContent>
        <dl className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <dt className="text-sm text-muted-foreground">
              {t("mqttListen.brokerCheck")}
            </dt>
            <dd className="font-medium">
              {broker ? (
                <CheckLink org={org} check={broker} />
              ) : (
                <code className="font-mono text-xs">{brokerCheckUid}</code>
              )}
            </dd>
          </div>
          <div>
            <dt className="text-sm text-muted-foreground">
              {t("mqttListen.topic")}
            </dt>
            <dd>
              <code className="break-all font-mono text-sm">
                {asString(check.config?.topic)}
              </code>
            </dd>
          </div>
        </dl>
      </CardContent>
    </Card>
  );
}
