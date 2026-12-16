// Ambient form context for per-type `Fields` components.
//
// The `CheckTypeModule.Fields` signature is intentionally minimal
// (`state`/`onChange`/`errors`). A handful of protocol fields also need
// form-level context that is not part of the serialized config — the active
// type (so a module shared by several types can pick type-aware placeholders),
// the org, the loaded integrations (Freebox discovery / data-source pickers),
// the check's `configPrivateKeys` (encrypted-secret placeholders), and the name
// (the ICMP discovery picker back-fills an empty name). Exposing these through a
// context keeps the `Fields` prop contract exactly as the spec defines it.
import * as React from "react";
import type { CheckTypeInfo, Integration } from "@/api/hooks";
import type { CheckType } from "./common";

export interface CheckFormFieldsContextValue {
  type: CheckType;
  org: string;
  /** The saved check being edited; undefined on create. */
  checkUid?: string;
  connections: Integration[] | undefined;
  configPrivateKeys: string[] | undefined;
  /** True when the edited check's stored secrets are browser-sealed. */
  browserSealed?: boolean;
  name: string;
  setName: (name: string) => void;
  // Whether the check routes through an SSH tunnel (`tunnelCheckUid` set), so
  // a field can disable an option a tunnel cannot carry (HTTP/3 over UDP).
  tunneled: boolean;
  // Output of the edited check's last result, when there is one. The health
  // form suggests the component names found in it.
  lastResultOutput?: Record<string, unknown>;
  // The active type's check-types metadata, and whether the check is pinned to
  // private locations only: what decides if a Unix socket target is offered
  // (spec 2026-11-24-01, see local-socket.ts).
  checkTypeInfo?: CheckTypeInfo;
  privateRegionsOnly?: boolean;
}

const CheckFormFieldsContext =
  React.createContext<CheckFormFieldsContextValue | null>(null);

export function CheckFormFieldsProvider({
  value,
  children,
}: {
  value: CheckFormFieldsContextValue;
  children: React.ReactNode;
}) {
  return (
    <CheckFormFieldsContext.Provider value={value}>
      {children}
    </CheckFormFieldsContext.Provider>
  );
}

export function useCheckFormFields(): CheckFormFieldsContextValue {
  const ctx = React.useContext(CheckFormFieldsContext);
  if (!ctx) {
    throw new Error(
      "useCheckFormFields must be used within a CheckFormFieldsProvider",
    );
  }
  return ctx;
}
