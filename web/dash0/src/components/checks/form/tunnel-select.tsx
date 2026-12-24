// The shared "Run through a tunnel" selector: the candidates are the org's ssh
// bastions and socks5 proxies, each shown with its type badge.
//
// Unlike the per-type `Fields` modules, this is protocol-agnostic: it edits the
// well-known `tunnelCheckUid` config key, exactly like the shared per-check
// `timeout` input, and is layered onto the config by check-form rather than by a
// type module. Which types may show it is server-declared capability metadata
// (`CheckTypeInfo.supportsTunnel`), never a hard-coded list here — the backend
// enables http + tcp today and more checkers later, with no frontend change.
import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { Check } from "@/api/hooks";
import { checkLabel } from "@/components/checks/tunnel";

// TUNNEL_NONE_VALUE is the sentinel for "no tunnel". Radix's Select cannot hold
// an empty-string item value, so "None" carries this and is mapped back to ""
// (i.e. the key is omitted from the submitted config, detaching the tunnel).
const TUNNEL_NONE_VALUE = "__none__";

export interface TunnelSelectProps {
  org: string;
  /** The org's ssh and socks5 checks — candidates to tunnel through. */
  tunnelChecks: Check[];
  /** The regions the check being edited runs in (its resolved region slugs). */
  selectedRegions: string[];
  value: string;
  onChange: (tunnelCheckUid: string) => void;
}

// hasFingerprint reports whether an SSH check verifies its host key. Only those
// may be used as a tunnel: the tunnel carries the probe's traffic, so an
// unverified bastion is a silent MITM. The server enforces this — the UI just
// explains it up front instead of letting the user hit a 400. A socks5 proxy
// has no host key: the rule does not apply to it.
function hasFingerprint(check: Check): boolean {
  if (check.type !== "ssh") return true;
  const fingerprint = check.config?.["expected_fingerprint"];
  return typeof fingerprint === "string" && fingerprint.length > 0;
}

// privateRegionLabel renders a private region the way the server's own
// validation messages do: `@paris`. Private regions are stored org-relatively
// since spec 2026-08-13-01, so this is usually the identity — the slash case
// only fires on a legacy `@org/paris` row a client is still holding.
function privateRegionLabel(region: string): string {
  const slash = region.lastIndexOf("/");
  return slash >= 0 ? `@${region.slice(slash + 1)}` : region;
}

// regionIncompatibility mirrors the server's decision-1 rule: every PRIVATE
// region the check runs in must be one the SSH check is itself allocated to
// (that is what makes its credentials already sealed to that region's agents).
// Returns the first uncovered private region's label, or null when compatible.
// The sealed-only-for-cloud rule (decision 2) is left to the server — the UI
// cannot see whether an SSH check's secrets are sealed-only — and surfaces as an
// inline error on submit.
function regionIncompatibility(
  check: Check,
  selectedRegions: string[],
): string | null {
  const sshRegions = new Set(check.regions ?? []);
  for (const region of selectedRegions) {
    if (region.startsWith("@") && !sshRegions.has(region)) {
      return privateRegionLabel(region);
    }
  }
  return null;
}

// TUNNEL_TYPE_LABELS is the badge shown next to each candidate.
const TUNNEL_TYPE_LABELS: Record<string, string> = {
  ssh: "SSH",
  socks5: "SOCKS5",
};

export function TunnelSelect({
  org,
  tunnelChecks,
  selectedRegions,
  value,
  onChange,
  error,
  errorId,
}: TunnelSelectProps & { error?: string; errorId?: string }) {
  const { t } = useTranslation("checks");
  return (
    <div className="space-y-2">
      <Label htmlFor="check-tunnel">{t("tunnel.label")}</Label>
      {tunnelChecks.length === 0 ? (
        <Alert>
          <AlertDescription>
            {t("tunnel.noSshChecksYet")}{" "}
            <Link
              to="/orgs/$org/checks/new"
              params={{ org }}
              search={{
                checkType: "ssh",
                checkPeriod: undefined,
                checkName: undefined,
                checkSlug: undefined,
                httpUrl: undefined,
                httpMethod: undefined,
                host: undefined,
                port: undefined,
                url: undefined,
                domain: undefined,
                username: undefined,
                database: undefined,
                expectedStatus: undefined,
                timeout: undefined,
                label: undefined,
                region: undefined,
                group: undefined,
                confirmationPeriod: undefined,
                recoveryPeriod: undefined,
                section: undefined,
              }}
              // A full document reload, not a client-side transition: the
              // new-check form only reads its `?checkType=` search param on
              // mount (so a same-tab type change made via its own type
              // picker doesn't wipe other in-progress fields), so a
              // client-side nav to the same route would leave the type
              // picker showing whatever was already selected instead of SSH.
              reloadDocument
              className="underline"
              data-testid="tunnel-empty-create-link"
            >
              {t("tunnel.createSshCheck")}
            </Link>{" "}
            {t("tunnel.createSshCheckWarning")}
          </AlertDescription>
        </Alert>
      ) : (
        <Select
          value={value === "" ? TUNNEL_NONE_VALUE : value}
          onValueChange={(next) =>
            onChange(next === TUNNEL_NONE_VALUE ? "" : next)
          }
        >
          <SelectTrigger
            id="check-tunnel"
            aria-invalid={error ? true : undefined}
            aria-describedby={error && errorId ? errorId : undefined}
            data-testid="check-tunnel-select"
          >
            <SelectValue placeholder={t("tunnel.noneDirectConnection")} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={TUNNEL_NONE_VALUE}>
              {t("tunnel.noneDirectConnection")}
            </SelectItem>
            {tunnelChecks.map((check) => {
              const verified = hasFingerprint(check);
              const uncoveredRegion = regionIncompatibility(
                check,
                selectedRegions,
              );
              // A fingerprint gap and a region gap are both blocking; report the
              // fingerprint first (it is the harder prerequisite).
              const disabledReason = !verified
                ? t("tunnel.needsHostKeyFingerprint")
                : uncoveredRegion
                  ? t("tunnel.notInRegion", { region: uncoveredRegion })
                  : null;
              return (
                <SelectItem
                  key={check.uid}
                  value={check.uid}
                  disabled={disabledReason !== null}
                  data-testid={`check-tunnel-option-${check.slug || check.uid}`}
                >
                  {/* Decorative: the option's accessible name stays the
                      check's label. */}
                  <span
                    aria-hidden="true"
                    className="mr-1 rounded border px-1 text-[10px] font-medium text-muted-foreground"
                    data-testid="check-tunnel-option-type"
                  >
                    {TUNNEL_TYPE_LABELS[check.type ?? ""] ?? check.type}
                  </span>
                  {checkLabel(check)}
                  {disabledReason && ` — ${disabledReason}`}
                </SelectItem>
              );
            })}
          </SelectContent>
        </Select>
      )}
      <p className="text-xs text-muted-foreground">
        {t("tunnel.help")}
      </p>
    </div>
  );
}
