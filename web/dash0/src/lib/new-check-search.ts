// The search of /orgs/$org/checks/new with every prefill field unset: the
// route's validateSearch makes them all present, so a <Link> that sets only
// one has to spell out the others.
export const NEW_CHECK_SEARCH_DEFAULTS = {
  checkType: undefined,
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
};

/** The new-check search that opens the form from a template (spec
 * 2026-12-17-30). */
export function newCheckFromTemplateSearch(template: string) {
  return { ...NEW_CHECK_SEARCH_DEFAULTS, template };
}
