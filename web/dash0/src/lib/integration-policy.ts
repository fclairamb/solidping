/**
 * Drops the connection types the operator forbids (integrations.* policy, spec
 * 2026-12-12-06) from a picker list. The API refuses them anyway; this only
 * keeps the dashboard from offering what cannot be created.
 */
export function allowedIntegrationTypes<T extends string>(
  types: readonly T[],
  disabledTypes: readonly string[],
): T[] {
  return types.filter((type) => !disabledTypes.includes(type));
}
