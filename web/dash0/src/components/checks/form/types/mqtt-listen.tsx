// MQTT listening (spec 2026-12-13-07): a passive check that alerts when a
// topic stays silent. It has no broker settings of its own: it listens on the
// connection of an `mqtt` check that has `shareConnection` on, its broker
// check.
import { fieldErrorId, fieldErrorProps } from "./field-error";
import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { cn } from "@/lib/utils";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  JsonAssertionEditor,
  type AssertionNode,
} from "@/components/checks/json-assertion-editor";
import { useChecks } from "@/api/hooks";
import { checkLabel } from "@/components/checks/tunnel";
import {
  BROKER_CHECK_UID_KEY,
  sharesConnection,
} from "@/components/checks/mqtt-listen";
import { getFieldError } from "@/hooks/use-check-validation";
import type { CheckTypeModule } from "./index";
import type { CheckConfig, CheckTypeFieldsProps } from "./common";
import { getConfigField, validationMessage } from "./common";
import { useCheckFormFields } from "./context";

export interface MqttListenState {
  brokerCheckUid: string;
  topic: string;
  waitForPath: string;
  jsonPathAssertions: AssertionNode | null;
  // One JSONPath per line; when set, signals keep only these values.
  outputPaths: string;
  countRetained: boolean;
}

function seedAssertions(config: CheckConfig): AssertionNode | null {
  const raw = config.jsonPathAssertions;
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
  return raw as AssertionNode;
}

export const mqttListenModule: CheckTypeModule<MqttListenState> = {
  types: ["mqtt-listen"],
  ownedKeys: [
    BROKER_CHECK_UID_KEY,
    "topic",
    "waitForPath",
    "jsonPathAssertions",
    "outputPaths",
    "countRetained",
  ],
  fromConfig: (config) => ({
    brokerCheckUid: getConfigField(config, BROKER_CHECK_UID_KEY),
    topic: getConfigField(config, "topic"),
    waitForPath: getConfigField(config, "waitForPath"),
    jsonPathAssertions: seedAssertions(config),
    outputPaths: Array.isArray(config.outputPaths)
      ? config.outputPaths.join("\n")
      : "",
    countRetained: config.countRetained === true,
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    const errors = [];
    if (state.brokerCheckUid) {
      cfg[BROKER_CHECK_UID_KEY] = state.brokerCheckUid;
    } else {
      errors.push({
        name: BROKER_CHECK_UID_KEY,
        message: validationMessage("brokerCheckRequired"),
      });
    }
    if (state.topic) {
      cfg.topic = state.topic;
    } else {
      errors.push({
        name: "topic",
        message: validationMessage("topicRequired"),
      });
    }
    if (state.waitForPath) cfg.waitForPath = state.waitForPath;
    if (state.jsonPathAssertions) {
      cfg.jsonPathAssertions = state.jsonPathAssertions;
    }
    const outputPaths = state.outputPaths
      .split("\n")
      .map((p) => p.trim())
      .filter(Boolean);
    if (outputPaths.length) cfg.outputPaths = outputPaths;
    if (state.countRetained) cfg.countRetained = true;
    return { config: cfg, errors };
  },
  Fields: MqttListenFields,
};

function MqttListenFields({
  state,
  onChange,
  errors,
}: CheckTypeFieldsProps<MqttListenState>) {
  const { t } = useTranslation("checks");
  const { org } = useCheckFormFields();
  const { data: mqttChecks, isLoading } = useChecks(org, {
    type: "mqtt",
    limit: 100,
  });
  const brokers = (mqttChecks ?? []).filter(sharesConnection);
  // The stored broker check stays selectable while the list loads, and when
  // it no longer shares its connection: the server then says why.
  const selectedMissing =
    state.brokerCheckUid !== "" &&
    !brokers.some((check) => check.uid === state.brokerCheckUid);
  const selectedCheck = (mqttChecks ?? []).find(
    (check) => check.uid === state.brokerCheckUid,
  );
  const brokerError = getFieldError(errors, BROKER_CHECK_UID_KEY);
  const topicError = getFieldError(errors, "topic");

  return (
    <>
      <div className="space-y-2">
        <Label htmlFor="mqtt-listen-broker">{t("mqttListen.brokerCheck")}</Label>
        {!isLoading && brokers.length === 0 && !selectedMissing ? (
          <Alert data-testid="mqtt-listen-no-broker">
            <AlertDescription>
              {t("mqttListen.noBrokerCheck")}{" "}
              <Link
                to="/orgs/$org/checks"
                params={{ org }}
                className="underline"
                data-testid="mqtt-listen-no-broker-link"
              >
                {t("mqttListen.openChecks")}
              </Link>
            </AlertDescription>
          </Alert>
        ) : (
          <Select
            value={state.brokerCheckUid}
            onValueChange={(brokerCheckUid) =>
              onChange({ ...state, brokerCheckUid })
            }
          >
            <SelectTrigger
              id="mqtt-listen-broker"
              className={cn(brokerError && "border-destructive")}
              aria-invalid={brokerError ? true : undefined}
              aria-describedby={
                brokerError ? fieldErrorId(BROKER_CHECK_UID_KEY) : undefined
              }
              data-testid="check-mqtt-listen-broker-select"
            >
              <SelectValue placeholder={t("mqttListen.brokerCheckPlaceholder")} />
            </SelectTrigger>
            <SelectContent>
              {selectedMissing && (
                <SelectItem value={state.brokerCheckUid}>
                  {selectedCheck
                    ? checkLabel(selectedCheck)
                    : state.brokerCheckUid}
                </SelectItem>
              )}
              {brokers.map((check) => (
                <SelectItem
                  key={check.uid}
                  value={check.uid}
                  data-testid={`check-mqtt-listen-broker-option-${check.slug || check.uid}`}
                >
                  {checkLabel(check)}
                  {typeof check.config?.host === "string" &&
                    ` (${check.config.host})`}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
        {brokerError && (
          <p id={fieldErrorId(BROKER_CHECK_UID_KEY)} className="text-xs text-destructive">{brokerError}</p>
        )}
        <p className="text-xs text-muted-foreground">
          {t("mqttListen.brokerCheckHelp")}
        </p>
      </div>
      <div className="space-y-2">
        <Label htmlFor="topic">{t("mqttListen.topic")}</Label>
        <Input
          {...fieldErrorProps(errors, "topic")}
          id="topic"
          type="text"
          placeholder="sensors/+/temperature"
          value={state.topic}
          onChange={(e) => onChange({ ...state, topic: e.target.value })}
          className={cn(topicError && "border-destructive")}
          data-testid="check-topic-input"
        />
        {topicError && <p id={fieldErrorId("topic")} className="text-xs text-destructive">{topicError}</p>}
        <p className="text-xs text-muted-foreground">
          {t("mqttListen.topicHelp")}
        </p>
      </div>
      <div className="space-y-2">
        <Label htmlFor="mqtt-listen-wait-for-path">
          {t("messaging.mqttWaitForPath")}
        </Label>
        <Input
          id="mqtt-listen-wait-for-path"
          type="text"
          placeholder="$.temperature"
          value={state.waitForPath}
          onChange={(e) => onChange({ ...state, waitForPath: e.target.value })}
          data-testid="check-mqtt-listen-wait-for-path-input"
        />
        <p className="text-xs text-muted-foreground">
          {t("mqttListen.waitForPathHelp")}
        </p>
      </div>
      <div className="space-y-2">
        <Label>{t("jsonAssertions")}</Label>
        <JsonAssertionEditor
          value={state.jsonPathAssertions}
          onChange={(jsonPathAssertions) =>
            onChange({ ...state, jsonPathAssertions })
          }
        />
      </div>
      <div className="space-y-2">
        <Label htmlFor="mqtt-listen-output-paths">
          {t("messaging.mqttOutputPaths")}
        </Label>
        <Textarea
          id="mqtt-listen-output-paths"
          rows={3}
          className="font-mono text-xs"
          placeholder={"$.temperature\n$.battery"}
          value={state.outputPaths}
          onChange={(e) => onChange({ ...state, outputPaths: e.target.value })}
          data-testid="check-mqtt-listen-output-paths-input"
        />
        <p className="text-xs text-muted-foreground">
          {t("messaging.mqttOutputPathsHelp")}
        </p>
      </div>
      <div className="space-y-1">
        <div className="flex items-center gap-2">
          <Switch
            id="mqtt-listen-count-retained"
            checked={state.countRetained}
            onCheckedChange={(countRetained) =>
              onChange({ ...state, countRetained })
            }
            data-testid="check-mqtt-listen-count-retained-switch"
          />
          <Label htmlFor="mqtt-listen-count-retained">
            {t("mqttListen.countRetained")}
          </Label>
        </div>
        <p className="text-xs text-muted-foreground">
          {t("mqttListen.countRetainedHelp")}
        </p>
      </div>
    </>
  );
}
