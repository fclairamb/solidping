import { useTranslation } from "react-i18next";
import { cn } from "@/lib/utils";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { getFieldError } from "@/hooks/use-check-validation";
import type { CheckTypeModule } from "./index";
import type { CheckConfig, CheckTypeFieldsProps, FieldErrors } from "./common";
import { validationMessage } from "./common";
import { fieldErrorId, fieldErrorProps } from "./field-error";

// ── LAN scan (spec 2026-12-19-05) ──
//
// The range and the ports of a lan-scan check. The check lists the hosts of
// the range from an agent of its private location; the server keeps the
// limits (checklanscan/config): IPv4 only, at most 64 ranges, 32 ports.

export interface LanScanState {
  /** One CIDR per line (commas and spaces are accepted too). */
  cidrs: string;
  /** Comma-separated ports; empty = the default ports. */
  ports: string;
}

const MAX_PORTS = 32;
const IPV4_CIDR = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\/(\d{1,2})$/;

/** splitList cuts a list typed with newlines, commas or spaces. */
export function splitList(value: string): string[] {
  return value
    .split(/[\s,]+/)
    .map((v) => v.trim())
    .filter((v) => v !== "");
}

/** isIPv4CIDR mirrors the server: an IPv4 range with its prefix length. */
export function isIPv4CIDR(value: string): boolean {
  const match = IPV4_CIDR.exec(value);
  if (!match) return false;
  const octets = match.slice(1, 5).map(Number);
  const bits = Number(match[5]);
  return octets.every((o) => o <= 255) && bits <= 32;
}

function toList(value: unknown): string[] {
  return Array.isArray(value) ? value.map(String) : [];
}

export const lanScanModule: CheckTypeModule<LanScanState> = {
  types: ["lan-scan"],
  ownedKeys: ["cidrs", "ports"],
  fromConfig: (config) => ({
    cidrs: toList(config.cidrs).join("\n"),
    ports: toList(config.ports).join(", "),
  }),
  toConfig: (state) => {
    const cfg: CheckConfig = {};
    const errors: FieldErrors = [];
    const cidrs = splitList(state.cidrs);
    if (cidrs.length === 0) {
      errors.push({ name: "cidrs", message: validationMessage("lanScanCidrsRequired") });
    } else if (!cidrs.every(isIPv4CIDR)) {
      errors.push({ name: "cidrs", message: validationMessage("lanScanCidrInvalid") });
    }
    if (cidrs.length > 0) cfg.cidrs = cidrs;

    const ports = splitList(state.ports);
    if (ports.length > 0) {
      const numbers = ports.map((p) => (/^\d+$/.test(p) ? Number(p) : NaN));
      if (numbers.some((n) => !Number.isInteger(n) || n < 1 || n > 65535) || numbers.length > MAX_PORTS) {
        errors.push({ name: "ports", message: validationMessage("lanScanPortsInvalid") });
      } else {
        cfg.ports = numbers;
      }
    }
    return { config: cfg, errors };
  },
  Fields: LanScanFields,
};

function LanScanFields({ state, onChange, errors }: CheckTypeFieldsProps<LanScanState>) {
  const { t } = useTranslation("checks");
  return (
    <>
      <div className="space-y-2">
        <Label htmlFor="lan-scan-cidrs">{t("lanScan.cidrs")}</Label>
        <Textarea {...fieldErrorProps(errors, "cidrs")}
          id="lan-scan-cidrs"
          rows={3}
          placeholder="192.168.1.0/24"
          value={state.cidrs}
          onChange={(e) => onChange({ ...state, cidrs: e.target.value })}
          className={cn(getFieldError(errors, "cidrs") && "border-destructive")}
          data-testid="check-lan-scan-cidrs-input"
        />
        <p className="text-xs text-muted-foreground">{t("lanScan.cidrsHelp")}</p>
        {getFieldError(errors, "cidrs") && (
          <p id={fieldErrorId("cidrs")} data-testid="check-lan-scan-cidrs-error" className="text-xs text-destructive">
            {getFieldError(errors, "cidrs")}
          </p>
        )}
      </div>
      <div className="space-y-2">
        <Label htmlFor="lan-scan-ports">{t("lanScan.ports")}</Label>
        <Input {...fieldErrorProps(errors, "ports")}
          id="lan-scan-ports"
          type="text"
          placeholder="22, 80, 443"
          value={state.ports}
          onChange={(e) => onChange({ ...state, ports: e.target.value })}
          className={cn(getFieldError(errors, "ports") && "border-destructive")}
          data-testid="check-lan-scan-ports-input"
        />
        <p className="text-xs text-muted-foreground">{t("lanScan.portsHelp")}</p>
        {getFieldError(errors, "ports") && (
          <p id={fieldErrorId("ports")} data-testid="check-lan-scan-ports-error" className="text-xs text-destructive">
            {getFieldError(errors, "ports")}
          </p>
        )}
      </div>
    </>
  );
}
