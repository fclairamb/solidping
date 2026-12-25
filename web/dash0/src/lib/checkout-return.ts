/**
 * The payment provider appends a billing portal session token to the checkout
 * return URL (`/orgs/<slug>/organization/usage?upgraded=1&customer_session_token=…`).
 * It authenticates its holder as that customer and the dashboard has no use for
 * it, so it must not stay in the address bar, the history or a copied link.
 */
export const CHECKOUT_SESSION_PARAM = "customer_session_token";

/** The URL without the checkout session token, or null when it carried none. */
export function withoutCheckoutSessionToken(href: string): string | null {
  const url = new URL(href);
  if (!url.searchParams.has(CHECKOUT_SESSION_PARAM)) return null;
  url.searchParams.delete(CHECKOUT_SESSION_PARAM);
  return `${url.pathname}${url.search}${url.hash}`;
}

/** Drops the token from the current URL. Call it before the router is created. */
export function dropCheckoutSessionToken(): void {
  const cleanedUrl = withoutCheckoutSessionToken(window.location.href);
  if (cleanedUrl !== null) {
    window.history.replaceState(window.history.state, "", cleanedUrl);
  }
}
