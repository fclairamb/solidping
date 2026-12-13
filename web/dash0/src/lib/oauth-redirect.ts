// Helpers for the MCP OAuth consent screen (spec 2026-12-13-05): what the user
// sees about where the authorization code will be sent.

/** Host (with port) the authorization code is sent to, or null when unparsable. */
export function redirectHost(redirectUri: string): string | null {
  try {
    const host = new URL(redirectUri).host;
    return host === "" ? null : host;
  } catch {
    return null;
  }
}

/**
 * Mirrors the server's IsLoopbackRedirectURI: an http URL on localhost, an
 * IPv4 loopback address (127.0.0.0/8) or the IPv6 loopback ([::1]). Native MCP
 * clients listen there; anything else is a remote host and gets a warning.
 */
export function isLoopbackRedirect(redirectUri: string): boolean {
  let url: URL;
  try {
    url = new URL(redirectUri);
  } catch {
    return false;
  }
  if (url.protocol !== "http:") return false;
  const host = url.hostname;
  return (
    host === "localhost" ||
    host === "[::1]" ||
    /^127(\.\d{1,3}){3}$/.test(host)
  );
}
