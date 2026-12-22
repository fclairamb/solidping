// Per-check-type module registry (spec §3).
//
// One module per check type behind a common interface. `CheckForm` holds a
// single `configState` object for the active type, re-seeds it via
// `module.fromConfig` on type change, calls `module.toConfig` ONCE for both the
// live preview and the submitted payload, and renders `module.Fields`. Adding a
// check type is now a one-file change plus a registry entry — no more four
// parallel `switch (type)` blocks kept in sync by hand.
import type { FC } from "react";
import type {
  BuiltinCheckType,
  CheckConfig,
  CheckType,
  CheckTypeFieldsProps,
  FieldErrors,
} from "./common";

export interface CheckTypeModule<S = unknown> {
  types: CheckType[];
  // Every config key this module models — i.e. reads in `fromConfig` or writes
  // in `toConfig` — in EVERY spelling the module or the server accepts
  // (`expectedStatus` *and* `expected_status`, …).
  //
  // Required on purpose (spec 2026-09-11-01): it is what lets the shared form
  // tell "a key this module deliberately cleared" from "a key this module has
  // never heard of". Keys absent from this list are carried through untouched
  // from the config the form was seeded from instead of being dropped by the
  // server's replace-semantics PATCH merge — see `assembleSubmittedConfig`.
  //
  // Under-declaring resurrects a key the module meant to clear; over-declaring
  // reverts that key to the pre-spec behaviour (silently deleted on save).
  // `http.test.ts` mechanically checks that every key `toConfig` writes for a
  // fully-populated state is declared here.
  ownedKeys: readonly string[];
  fromConfig(config: CheckConfig): S;
  // Seeds the state from a sample config (the "Load sample" picker) instead of
  // from a stored check. Optional: modules without it use `fromConfig`.
  fromSample?(config: CheckConfig): S;
  toConfig(state: S): { config: CheckConfig; errors: FieldErrors };
  Fields: FC<CheckTypeFieldsProps<S>>;
}

import {
  httpModule,
  HttpAuthFields,
  httpAuthSummary,
  HttpOptionsFields,
  httpOptionsSummary,
} from "./http";
import type { HttpState } from "./http";
import { websocketModule, browserModule } from "./web";
import {
  tcpModule,
  sshModule,
  socks5Module,
  sftpModule,
  ftpModule,
  icmpModule,
} from "./network";
import { smtpModule, mailboxModule } from "./mail";
import {
  dnsModule,
  domainModule,
  dnsblModule,
  DomainAdvancedFields,
  domainAdvancedSummary,
} from "./dns";
import type { DomainState } from "./dns";
import {
  sqlDatabaseModule,
  redisModule,
  mongodbModule,
  rabbitmqModule,
} from "./database";
import { clickhouseModule } from "./clickhouse";
import {
  grpcModule,
  GrpcAdvancedFields,
  grpcAdvancedSummary,
  GrpcAuthFields,
  grpcAuthSummary,
  kafkaModule,
  mqttModule,
} from "./messaging";
import type { GrpcState } from "./messaging";
import { a2sModule, minecraftModule, pterodactylModule } from "./game";
import {
  snmpModule,
  dockerModule,
  freeboxLineModule,
  prometheusModule,
} from "./infra";
import {
  sslModule,
  ntpModule,
  rdpModule,
  vncModule,
  sipModule,
  jsModule,
  sleepModule,
  heartbeatModule,
  emailModule,
  privateLocationModule,
} from "./misc";

import { vendorStatusModule } from "./vendor-status";
import { healthModule, HealthAdvancedFields, healthAdvancedSummary } from "./health";
import type { HealthState } from "./health";
import { crawlModule, CrawlAdvancedFields, crawlAdvancedSummary } from "./crawl";
import type { CrawlState } from "./crawl";
import { pluginModule } from "./plugin";
import { systemdModule } from "./systemd";
import { hostModule } from "./host";
import { mqttListenModule } from "./mqtt-listen";
import { lanScanModule } from "./lan-scan";

// Widen a concrete `CheckTypeModule<S>` to the registry's `unknown` state type.
// The form only ever pairs a module with the `configState` it produced, so the
// erasure is sound.
function entry<S>(m: CheckTypeModule<S>): CheckTypeModule {
  return m as unknown as CheckTypeModule;
}

const modules: CheckTypeModule[] = [
  entry(httpModule),
  entry(websocketModule),
  entry(browserModule),
  entry(tcpModule),
  entry(sshModule),
  entry(socks5Module),
  entry(sftpModule),
  entry(ftpModule),
  entry(icmpModule),
  entry(smtpModule),
  entry(mailboxModule),
  entry(dnsModule),
  entry(domainModule),
  entry(dnsblModule),
  entry(sqlDatabaseModule),
  entry(redisModule),
  entry(mongodbModule),
  entry(rabbitmqModule),
  entry(clickhouseModule),
  entry(grpcModule),
  entry(kafkaModule),
  entry(mqttModule),
  entry(mqttListenModule),
  entry(a2sModule),
  entry(minecraftModule),
  entry(pterodactylModule),
  entry(snmpModule),
  entry(prometheusModule),
  entry(dockerModule),
  entry(systemdModule),
  entry(hostModule),
  entry(freeboxLineModule),
  entry(lanScanModule),
  entry(sslModule),
  entry(ntpModule),
  entry(rdpModule),
  entry(vncModule),
  entry(crawlModule),
  entry(healthModule),
  entry(vendorStatusModule),
  entry(sipModule),
  entry(jsModule),
  entry(sleepModule),
  entry(heartbeatModule),
  entry(emailModule),
  entry(privateLocationModule),
];

export const checkTypeRegistry: Record<BuiltinCheckType, CheckTypeModule> = (() => {
  const reg = {} as Record<BuiltinCheckType, CheckTypeModule>;
  for (const m of modules) {
    for (const t of m.types) {
      reg[t as BuiltinCheckType] = m;
    }
  }
  return reg;
})();

const pluginModules = new Map<string, CheckTypeModule>();

/**
 * The module of a check type: its built-in form, or for a type the dashboard
 * does not know (a server plugin, spec 2026-10-17-05) the JSON editor.
 */
export function moduleFor(type: CheckType): CheckTypeModule {
  const builtin = (checkTypeRegistry as Record<string, CheckTypeModule | undefined>)[type];
  if (builtin) return builtin;
  let fallback = pluginModules.get(type);
  if (!fallback) {
    fallback = entry(pluginModule(type));
    pluginModules.set(type, fallback);
  }
  return fallback;
}

// "Authentication & secrets" (spec §1) is a collapsible section separate from
// the always-visible protocol config. It is kept out of `CheckTypeModule` so
// that interface stays exactly as the spec defines it; only HTTP has one today.
export interface AuthSection {
  Fields: FC<CheckTypeFieldsProps>;
  // `configPrivateKeys` lets a summary account for secrets that are stored
  // encrypted and therefore absent from the form state.
  summary(
    state: unknown,
    configPrivateKeys?: string[],
  ): { text: string; customized: boolean };
}

export const authFieldsRegistry: Partial<Record<CheckType, AuthSection>> = {
  http: {
    Fields: HttpAuthFields as unknown as FC<CheckTypeFieldsProps>,
    summary: (state, configPrivateKeys) =>
      httpAuthSummary(state as HttpState, configPrivateKeys),
  },
  health: {
    Fields: HttpAuthFields as unknown as FC<CheckTypeFieldsProps>,
    summary: (state, configPrivateKeys) =>
      httpAuthSummary(state as HttpState, configPrivateKeys),
  },
  grpc: {
    Fields: GrpcAuthFields as unknown as FC<CheckTypeFieldsProps>,
    summary: (state, configPrivateKeys) =>
      grpcAuthSummary(state as GrpcState, configPrivateKeys),
  },
};

// Per-type fields rendered inside the always-present "Advanced" section,
// alongside timeout/tunnel. Kept out of `CheckTypeModule` for the same
// reason as `AuthSection`; only HTTP has one today (verifySsl/followRedirects).
export interface AdvancedSection {
  Fields: FC<CheckTypeFieldsProps>;
  summary(state: unknown): { text: string; customized: boolean };
}

export const advancedFieldsRegistry: Partial<
  Record<CheckType, AdvancedSection>
> = {
  http: {
    Fields: HttpOptionsFields as unknown as FC<CheckTypeFieldsProps>,
    summary: (state) => httpOptionsSummary(state as HttpState),
  },
  domain: {
    Fields: DomainAdvancedFields as unknown as FC<CheckTypeFieldsProps>,
    summary: (state) => domainAdvancedSummary(state as DomainState),
  },
  grpc: {
    Fields: GrpcAdvancedFields as unknown as FC<CheckTypeFieldsProps>,
    summary: (state) => grpcAdvancedSummary(state as GrpcState),
  },
  health: {
    Fields: HealthAdvancedFields as unknown as FC<CheckTypeFieldsProps>,
    summary: (state) => healthAdvancedSummary(state as HealthState),
  },
  crawl: {
    Fields: CrawlAdvancedFields as unknown as FC<CheckTypeFieldsProps>,
    summary: (state) => crawlAdvancedSummary(state as CrawlState),
  },
};
