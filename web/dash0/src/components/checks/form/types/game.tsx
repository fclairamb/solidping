import { useTranslation } from "react-i18next";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { CheckTypeModule } from "./index";
import type { CheckConfig, CheckTypeFieldsProps, FieldErrors } from "./common";
import { getConfigField, validationMessage } from "./common";
import { useCheckFormFields } from "./context";

const hostRequired = (host: string): FieldErrors =>
  host ? [] : [{ name: "host", message: validationMessage("hostRequired") }];

// ── A2S game server ──
export interface A2sState {
  host: string;
  port: string;
  minPlayers: string;
  maxPlayers: string;
}

export const a2sModule: CheckTypeModule<A2sState> = {
  types: ["a2s"],
  ownedKeys: ["host", "port", "minPlayers", "maxPlayers"],
  fromConfig: (config) => ({
    host: getConfigField(config, "host"),
    port: getConfigField(config, "port"),
    minPlayers: getConfigField(config, "minPlayers"),
    maxPlayers: getConfigField(config, "maxPlayers"),
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    if (state.host) cfg.host = state.host;
    if (state.port) cfg.port = parseInt(state.port, 10);
    if (state.minPlayers) cfg.minPlayers = parseInt(state.minPlayers, 10);
    if (state.maxPlayers) cfg.maxPlayers = parseInt(state.maxPlayers, 10);
    return { config: cfg, errors: hostRequired(state.host) };
  },
  Fields: A2sFields,
};

function A2sFields({ state, onChange }: CheckTypeFieldsProps<A2sState>) {
  const { t } = useTranslation("checks");
  return (
    <>
      <div className="space-y-2">
        <Label>{t("form.host")}</Label>
        <div className="flex gap-2">
          <Input
            id="host"
            type="text"
            placeholder="game.example.com"
            value={state.host}
            onChange={(e) => onChange({ ...state, host: e.target.value })}
            className="flex-1"
          />
          <Input
            id="port"
            type="number"
            placeholder="27015"
            value={state.port}
            onChange={(e) => onChange({ ...state, port: e.target.value })}
            className="w-24"
          />
        </div>
      </div>
      <div className="flex gap-4">
        <div className="space-y-2 flex-1">
          <Label htmlFor="minPlayers">{t("game.minPlayersOptional")}</Label>
          <Input
            id="minPlayers"
            type="number"
            min={0}
            placeholder="0"
            value={state.minPlayers}
            onChange={(e) => onChange({ ...state, minPlayers: e.target.value })}
          />
          <p className="text-xs text-muted-foreground">{t("game.alertIfFewerPlayers")}</p>
        </div>
        <div className="space-y-2 flex-1">
          <Label htmlFor="maxPlayers">{t("game.maxPlayersOptional")}</Label>
          <Input
            id="maxPlayers"
            type="number"
            min={0}
            placeholder="0"
            value={state.maxPlayers}
            onChange={(e) => onChange({ ...state, maxPlayers: e.target.value })}
          />
          <p className="text-xs text-muted-foreground">{t("game.alertIfMorePlayers")}</p>
        </div>
      </div>
    </>
  );
}

// ── Minecraft ──
export interface MinecraftState {
  host: string;
  port: string;
  edition: string;
  minPlayers: string;
  maxPlayers: string;
}

export const minecraftModule: CheckTypeModule<MinecraftState> = {
  types: ["minecraft"],
  ownedKeys: ["host", "port", "edition", "minPlayers", "maxPlayers"],
  fromConfig: (config) => ({
    host: getConfigField(config, "host"),
    port: getConfigField(config, "port"),
    edition: getConfigField(config, "edition") || "java",
    minPlayers: getConfigField(config, "minPlayers"),
    maxPlayers: getConfigField(config, "maxPlayers"),
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    if (state.host) cfg.host = state.host;
    if (state.port) cfg.port = parseInt(state.port, 10);
    if (state.edition && state.edition !== "java") cfg.edition = state.edition;
    if (state.minPlayers) cfg.minPlayers = parseInt(state.minPlayers, 10);
    if (state.maxPlayers) cfg.maxPlayers = parseInt(state.maxPlayers, 10);
    return { config: cfg, errors: hostRequired(state.host) };
  },
  Fields: MinecraftFields,
};

function MinecraftFields({
  state,
  onChange,
}: CheckTypeFieldsProps<MinecraftState>) {
  const { t } = useTranslation("checks");
  return (
    <>
      <div className="space-y-2">
        <Label>{t("form.host")}</Label>
        <div className="flex gap-2">
          <Input
            id="host"
            type="text"
            placeholder="play.example.com"
            value={state.host}
            onChange={(e) => onChange({ ...state, host: e.target.value })}
            className="flex-1"
          />
          <Input
            id="port"
            type="number"
            placeholder={state.edition === "bedrock" ? "19132" : "25565"}
            value={state.port}
            onChange={(e) => onChange({ ...state, port: e.target.value })}
            className="w-24"
          />
        </div>
      </div>
      <div className="space-y-2">
        <Label htmlFor="edition">{t("game.edition")}</Label>
        <Select
          value={state.edition}
          onValueChange={(edition) => onChange({ ...state, edition })}
        >
          <SelectTrigger id="edition">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="java">Java</SelectItem>
            <SelectItem value="bedrock">Bedrock</SelectItem>
          </SelectContent>
        </Select>
      </div>
      <div className="flex gap-4">
        <div className="space-y-2 flex-1">
          <Label htmlFor="minPlayers">{t("game.minPlayersOptional")}</Label>
          <Input
            id="minPlayers"
            type="number"
            min={0}
            placeholder="0"
            value={state.minPlayers}
            onChange={(e) => onChange({ ...state, minPlayers: e.target.value })}
          />
          <p className="text-xs text-muted-foreground">{t("game.alertIfFewerPlayers")}</p>
        </div>
        <div className="space-y-2 flex-1">
          <Label htmlFor="maxPlayers">{t("game.maxPlayersOptional")}</Label>
          <Input
            id="maxPlayers"
            type="number"
            min={0}
            placeholder="0"
            value={state.maxPlayers}
            onChange={(e) => onChange({ ...state, maxPlayers: e.target.value })}
          />
          <p className="text-xs text-muted-foreground">{t("game.alertIfMorePlayers")}</p>
        </div>
      </div>
    </>
  );
}

// ── Pterodactyl ──
export interface PterodactylState {
  url: string;
  apiKey: string;
  server: string;
  maxCpuPercent: string;
  maxMemoryPercent: string;
  maxDiskPercent: string;
}

const PTERODACTYL_THRESHOLDS = [
  { key: "maxCpuPercent", label: "game.maxCpuPercent" },
  { key: "maxMemoryPercent", label: "game.maxMemoryPercent" },
  { key: "maxDiskPercent", label: "game.maxDiskPercent" },
] as const;

export const pterodactylModule: CheckTypeModule<PterodactylState> = {
  types: ["pterodactyl"],
  ownedKeys: ["url", "apiKey", "server", "maxCpuPercent", "maxMemoryPercent", "maxDiskPercent"],
  fromConfig: (config) => ({
    url: getConfigField(config, "url"),
    apiKey: getConfigField(config, "apiKey"),
    server: getConfigField(config, "server"),
    maxCpuPercent: getConfigField(config, "maxCpuPercent"),
    maxMemoryPercent: getConfigField(config, "maxMemoryPercent"),
    maxDiskPercent: getConfigField(config, "maxDiskPercent"),
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    const errors: FieldErrors = [];
    if (state.url) cfg.url = state.url.trim();
    else errors.push({ name: "url", message: validationMessage("urlRequired") });
    // An empty key on an existing check keeps the stored one (configPrivateKeys).
    if (state.apiKey) cfg.apiKey = state.apiKey.trim();
    else
      errors.push({
        name: "apiKey",
        message: validationMessage("apiKeyRequired"),
      });
    if (state.server.trim()) cfg.server = state.server.trim();
    for (const { key } of PTERODACTYL_THRESHOLDS) {
      if (state[key]) cfg[key] = parseInt(state[key], 10);
    }
    return { config: cfg, errors };
  },
  Fields: PterodactylFields,
};

function PterodactylFields({ state, onChange }: CheckTypeFieldsProps<PterodactylState>) {
  const { t } = useTranslation("checks");
  const { configPrivateKeys } = useCheckFormFields();
  const hasStoredKey = configPrivateKeys?.includes("apiKey") ?? false;
  return (
    <>
      <div className="space-y-2">
        <Label htmlFor="url">{t("game.panelUrl")}</Label>
        <Input
          id="url"
          type="url"
          placeholder="https://panel.example.com"
          value={state.url}
          onChange={(e) => onChange({ ...state, url: e.target.value })}
          data-testid="pterodactyl-url-input"
        />
      </div>
      <div className="space-y-2">
        <Label htmlFor="apiKey">{t("game.apiKey")}</Label>
        <Input
          id="apiKey"
          type="password"
          autoComplete="off"
          placeholder={hasStoredKey ? "••••••••" : "ptlc_…"}
          value={state.apiKey}
          onChange={(e) => onChange({ ...state, apiKey: e.target.value })}
          data-testid="pterodactyl-api-key-input"
        />
        <p className="text-xs text-muted-foreground">{t("game.apiKeyHelp")}</p>
      </div>
      <div className="space-y-2">
        <Label htmlFor="server">{t("game.serverOptional")}</Label>
        <Input
          id="server"
          type="text"
          placeholder="1a2b3c4d"
          value={state.server}
          onChange={(e) => onChange({ ...state, server: e.target.value })}
          data-testid="pterodactyl-server-input"
        />
        <p className="text-xs text-muted-foreground">{t("game.serverHelp")}</p>
      </div>
      {state.server.trim() && (
        <div className="space-y-2">
          <Label>{t("game.usageThresholds")}</Label>
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
            {PTERODACTYL_THRESHOLDS.map(({ key, label }) => (
              <div key={key} className="space-y-1">
                <Label htmlFor={key} className="text-xs font-normal text-muted-foreground">
                  {t(label)}
                </Label>
                <Input
                  id={key}
                  type="number"
                  min={0}
                  max={100}
                  placeholder="90"
                  value={state[key]}
                  onChange={(e) => onChange({ ...state, [key]: e.target.value })}
                  data-testid={`pterodactyl-${key.replace(/[A-Z]/g, (c) => `-${c.toLowerCase()}`)}-input`}
                />
              </div>
            ))}
          </div>
          <p className="text-xs text-muted-foreground">{t("game.usageThresholdsHelp")}</p>
        </div>
      )}
    </>
  );
}
