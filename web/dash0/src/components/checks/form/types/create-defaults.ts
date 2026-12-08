// Defaults written into a NEW check's form only. A stored check is never seeded
// through here, so opening and saving it changes nothing.

import { withDefaultPort } from "./ports";

/**
 * From this date (local midnight, 1 February 2027), a new SSL check starts with
 * "Require post-quantum key exchange" ticked. Before it, the box starts
 * unticked. The API default and existing checks are unaffected either way.
 */
export const SSL_POST_QUANTUM_DEFAULT_FROM = new Date(2027, 1, 1);

/** Whether a new SSL check created at `now` requires post-quantum by default. */
export function sslPostQuantumDefault(now: Date = new Date()): boolean {
  return now.getTime() >= SSL_POST_QUANTUM_DEFAULT_FROM.getTime();
}

/**
 * Applies the create-only defaults of `type` to a freshly seeded form state:
 * the type's default port, and for ssl the dated post-quantum default.
 */
export function withCreateDefaults<S>(type: string, state: S, now: Date = new Date()): S {
  const seeded = withDefaultPort(type, state);
  if (type !== "ssl" || typeof seeded !== "object" || seeded === null) return seeded;
  return { ...seeded, requirePostQuantum: sslPostQuantumDefault(now) };
}
