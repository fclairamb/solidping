import { describe, expect, it } from "vitest";

import {
  buildOAuthLoginUrl,
  agentApprovalReturnTo,
  deviceVerificationReturnTo,
  isAgentApprovalReturnTo,
  inviteReturnTo,
  isDeviceVerificationReturnTo,
  isInviteReturnTo,
  isOAuthAuthorizeReturnTo,
  isSafeReturnTo,
  oauthErrorCodeFromReturnTo,
  oauthErrorFromReturnTo,
  orgCreationReturnTo,
  resolveDestination,
  returnToOrg,
  stripOAuthErrorParams,
} from "./login-destination";
import { DASH_BASE } from "@/lib/base-path";

const BASE = DASH_BASE;

describe("orgCreationReturnTo", () => {
  const authorize = "/api/v1/oauth/authorize?client_id=acme-client&state=s1";

  it("keeps a pending MCP authorization or device approval", () => {
    expect(orgCreationReturnTo(authorize, BASE)).toBe(authorize);
    const device = `${BASE}/device?user_code=ABCD-EFGH`;
    expect(orgCreationReturnTo(device, BASE)).toBe(device);
  });

  it("unwraps the login page a federated sign-in hands back", () => {
    const wrapped = `${BASE}/orgs/acme/login?returnTo=${encodeURIComponent(authorize)}`;
    expect(orgCreationReturnTo(wrapped, BASE)).toBe(authorize);
  });

  it("drops everything else", () => {
    for (const returnTo of [
      undefined,
      "",
      42,
      `${BASE}/orgs/acme/checks`,
      `${BASE}/orgs/acme/login?returnTo=${encodeURIComponent(`${BASE}/orgs/acme`)}`,
      `${BASE}/orgs/acme/login?returnTo=${encodeURIComponent("https://evil.example/api/v1/oauth/authorize")}`,
      `${BASE}/orgs/acme/settings?returnTo=${encodeURIComponent(authorize)}`,
      "https://evil.example/api/v1/oauth/authorize",
      "//evil.example/api/v1/oauth/authorize",
      "/api/v1/oauth/authorize/extra",
    ]) {
      expect(orgCreationReturnTo(returnTo, BASE)).toBeUndefined();
    }
  });
});

describe("isOAuthAuthorizeReturnTo", () => {
  it("accepts the bare authorize path and the path with a query string", () => {
    expect(isOAuthAuthorizeReturnTo("/api/v1/oauth/authorize")).toBe(true);
    expect(
      isOAuthAuthorizeReturnTo(
        "/api/v1/oauth/authorize?client_id=abc&code_challenge=xyz",
      ),
    ).toBe(true);
  });

  it("rejects absolute and protocol-relative forms (open-redirect guard)", () => {
    expect(
      isOAuthAuthorizeReturnTo("https://evil.com/api/v1/oauth/authorize"),
    ).toBe(false);
    expect(
      isOAuthAuthorizeReturnTo("//evil.com/api/v1/oauth/authorize"),
    ).toBe(false);
  });

  it("rejects lookalike paths and subpaths", () => {
    expect(isOAuthAuthorizeReturnTo("/api/v1/oauth/authorizeX")).toBe(false);
    expect(isOAuthAuthorizeReturnTo("/api/v1/oauth/authorize/extra")).toBe(
      false,
    );
    expect(isOAuthAuthorizeReturnTo("/api/v1/oauth/token")).toBe(false);
  });

  it("rejects empty / missing values", () => {
    expect(isOAuthAuthorizeReturnTo(undefined)).toBe(false);
    expect(isOAuthAuthorizeReturnTo(null)).toBe(false);
    expect(isOAuthAuthorizeReturnTo("")).toBe(false);
  });
});

describe("agent approval link", () => {
  const returnTo = agentApprovalReturnTo(BASE, "S7Y2-Y5FJ-4G0P");

  it("keeps the code across a login and an org creation", () => {
    expect(returnTo).toBe(`${BASE}/agent?code=S7Y2-Y5FJ-4G0P`);
    expect(orgCreationReturnTo(returnTo, BASE)).toBe(returnTo);
    expect(agentApprovalReturnTo(BASE, undefined)).toBe(`${BASE}/agent`);
  });

  it("accepts nothing else", () => {
    expect(isAgentApprovalReturnTo(returnTo, BASE)).toBe(true);
    for (const other of [`https://evil.com${returnTo}`, `//evil.com${returnTo}`, `${BASE}/agents`, `${BASE}/agent/x`, "", null]) {
      expect(isAgentApprovalReturnTo(other, BASE)).toBe(false);
    }
  });
});

describe("isDeviceVerificationReturnTo", () => {
  it("accepts the bare device path and the path with a user_code", () => {
    expect(isDeviceVerificationReturnTo(`${BASE}/device`, BASE)).toBe(true);
    expect(
      isDeviceVerificationReturnTo(`${BASE}/device?user_code=WDJP-4KXR`, BASE),
    ).toBe(true);
  });

  it("respects the app base path", () => {
    expect(isDeviceVerificationReturnTo("/device", "")).toBe(true);
    expect(isDeviceVerificationReturnTo("/device", BASE)).toBe(false);
  });

  it("rejects absolute and protocol-relative forms (open-redirect guard)", () => {
    expect(isDeviceVerificationReturnTo(`https://evil.com${BASE}/device`, BASE)).toBe(
      false,
    );
    expect(isDeviceVerificationReturnTo(`//evil.com${BASE}/device`, BASE)).toBe(
      false,
    );
  });

  it("rejects lookalike paths and subpaths", () => {
    expect(isDeviceVerificationReturnTo(`${BASE}/deviceX`, BASE)).toBe(false);
    expect(isDeviceVerificationReturnTo(`${BASE}/device/extra`, BASE)).toBe(false);
  });

  it("rejects empty / missing values", () => {
    expect(isDeviceVerificationReturnTo(undefined, BASE)).toBe(false);
    expect(isDeviceVerificationReturnTo(null, BASE)).toBe(false);
    expect(isDeviceVerificationReturnTo("", BASE)).toBe(false);
  });
});

describe("deviceVerificationReturnTo", () => {
  it("carries the one-time code, url-encoded", () => {
    expect(deviceVerificationReturnTo(BASE, "WDJP-4KXR")).toBe(
      `${BASE}/device?user_code=WDJP-4KXR`,
    );
    expect(deviceVerificationReturnTo(BASE, "A B")).toBe(
      `${BASE}/device?user_code=A%20B`,
    );
  });

  it("omits the query string when there is no code", () => {
    expect(deviceVerificationReturnTo(BASE, undefined)).toBe(`${BASE}/device`);
    expect(deviceVerificationReturnTo(BASE, "")).toBe(`${BASE}/device`);
  });

  it("round-trips through the guard it is built for", () => {
    const returnTo = deviceVerificationReturnTo(BASE, "WDJP-4KXR");
    expect(isDeviceVerificationReturnTo(returnTo, BASE)).toBe(true);
  });
});

describe("resolveDestination: monitor deep link", () => {
  it("honors the org-less /monitor returnTo whatever the resolved org", () => {
    expect(
      resolveDestination("acme", `${BASE}/monitor?checkType=http`, BASE),
    ).toEqual({ href: `${BASE}/monitor?checkType=http` });
  });
});

describe("isInviteReturnTo", () => {
  it("accepts exactly one invitation page under the base path", () => {
    expect(isInviteReturnTo("/d/invite/abc", "/d")).toBe(true);
    expect(isInviteReturnTo(`${BASE}/invite/0123abcdef`, BASE)).toBe(true);
  });

  it.each([
    ["/d/invite/abc/x"],
    ["/d/invite/"],
    ["/d/invite/abc?x=1"],
    ["/d/invite/abc#x"],
    ["//evil.example/d/invite/abc"],
    ["https://acme.com/d/invite/abc"],
    ["/invite/abc"],
    ["/d/inviteabc"],
  ])("rejects %s", (returnTo) => {
    expect(isInviteReturnTo(returnTo, "/d")).toBe(false);
  });

  it("rejects an empty value", () => {
    expect(isInviteReturnTo(undefined, "/d")).toBe(false);
    expect(isInviteReturnTo(null, "/d")).toBe(false);
    expect(isInviteReturnTo("", "/d")).toBe(false);
  });

  it("round-trips through its builder", () => {
    expect(inviteReturnTo("/d", "abc123")).toBe("/d/invite/abc123");
    expect(isInviteReturnTo(inviteReturnTo(BASE, "abc123"), BASE)).toBe(true);
  });
});

describe("resolveDestination", () => {
  it("honors an invitation returnTo whatever the resolved org", () => {
    const invite = `${BASE}/invite/abc123`;
    expect(resolveDestination("test", invite, BASE)).toEqual({ href: invite });
    expect(resolveDestination("other-org", invite, BASE)).toEqual({ href: invite });
  });

  it("drops an invitation lookalike with extra path", () => {
    expect(
      resolveDestination("test", `${BASE}/invite/abc/x`, BASE),
    ).toEqual({ to: "/orgs/$org", params: { org: "test" } });
  });

  it("honors a returnTo whose org matches the resolved org", () => {
    expect(
      resolveDestination("test", `${BASE}/orgs/test/checks?q=1`, BASE),
    ).toEqual({ href: `${BASE}/orgs/test/checks?q=1` });
  });

  it("honors an MCP OAuth authorize returnTo regardless of org (the consent bounce)", () => {
    // The embedded authorization server derives the org from the session
    // claims, so the org-match rule does not apply to this shape — any
    // logged-in org may resume the consent flow.
    const authorize =
      "/api/v1/oauth/authorize?client_id=abc&redirect_uri=x&code_challenge=y";
    expect(resolveDestination("test", authorize, BASE)).toEqual({
      href: authorize,
    });
    expect(resolveDestination("other-org", authorize, BASE)).toEqual({
      href: authorize,
    });
  });

  it("honors the device verification returnTo for ANY org (the code must survive login)", () => {
    // The org-less /device route resolves the org from the session after
    // login, so the org-match rule must not apply — otherwise every user whose
    // org is not the slug the logged-out visitor was bounced through loses the
    // pre-filled one-time code (spec 2026-08-08-02).
    const device = `${BASE}/device?user_code=WDJP-4KXR`;
    expect(resolveDestination("test", device, BASE)).toEqual({ href: device });
    expect(resolveDestination("some-other-org", device, BASE)).toEqual({
      href: device,
    });
  });

  it("preserves the query string of the deep link", () => {
    expect(
      resolveDestination(
        "test",
        `${BASE}/orgs/test/incidents?state=open&sort=desc`,
        BASE,
      ),
    ).toEqual({
      href: `${BASE}/orgs/test/incidents?state=open&sort=desc`,
    });
  });

  it("falls back to the org root when the returnTo org differs", () => {
    expect(
      resolveDestination("test", `${BASE}/orgs/other/checks`, BASE),
    ).toEqual({ to: "/orgs/$org", params: { org: "test" } });
  });

  it("falls back to the org root when returnTo is missing", () => {
    expect(resolveDestination("test", undefined, BASE)).toEqual({
      to: "/orgs/$org",
      params: { org: "test" },
    });
    expect(resolveDestination("test", null, BASE)).toEqual({
      to: "/orgs/$org",
      params: { org: "test" },
    });
    expect(resolveDestination("test", "", BASE)).toEqual({
      to: "/orgs/$org",
      params: { org: "test" },
    });
  });

  it("rejects an absolute http(s) URL even if it targets the right org", () => {
    expect(
      resolveDestination("test", `https://evil.com${BASE}/orgs/test/checks`, BASE),
    ).toEqual({ to: "/orgs/$org", params: { org: "test" } });
    expect(
      resolveDestination("test", `http://evil.com${BASE}/orgs/test`, BASE),
    ).toEqual({ to: "/orgs/$org", params: { org: "test" } });
  });

  it("rejects a protocol-relative //host URL", () => {
    expect(
      resolveDestination("test", `//evil.com${BASE}/orgs/test/checks`, BASE),
    ).toEqual({ to: "/orgs/$org", params: { org: "test" } });
  });

  it("rejects a backslash-obfuscated URL", () => {
    expect(
      resolveDestination("test", `/\\evil.com${BASE}/orgs/test`, BASE),
    ).toEqual({ to: "/orgs/$org", params: { org: "test" } });
  });

  it("rejects a path outside the /orgs/ subtree", () => {
    expect(
      resolveDestination("test", `${BASE}/settings`, BASE),
    ).toEqual({ to: "/orgs/$org", params: { org: "test" } });
  });

  it("works with an empty base path", () => {
    expect(resolveDestination("test", "/orgs/test/checks", "")).toEqual({
      href: "/orgs/test/checks",
    });
    expect(resolveDestination("test", "//evil.com/orgs/test", "")).toEqual({
      to: "/orgs/$org",
      params: { org: "test" },
    });
  });
});

describe("isSafeReturnTo", () => {
  it("accepts an in-app org path under the base path", () => {
    expect(isSafeReturnTo(`${BASE}/orgs/test/checks`, BASE)).toBe(true);
  });

  it("rejects absolute, protocol-relative and scheme'd values", () => {
    expect(isSafeReturnTo(`https://evil.com${BASE}/orgs/x`, BASE)).toBe(false);
    expect(isSafeReturnTo(`//evil.com${BASE}/orgs/x`, BASE)).toBe(false);
    expect(isSafeReturnTo("javascript:alert(1)", BASE)).toBe(false);
    expect(isSafeReturnTo("/\\evil.com", BASE)).toBe(false);
  });

  // The browser strips tabs and newlines before parsing, so "/<tab>/host"
  // would leave for "//host" (spec 2026-12-17-01).
  it.each([
    ["a tab", `/\t/evil.com${BASE}/orgs/x`],
    ["a newline", `/\n/evil.com${BASE}/orgs/x`],
    ["a carriage return", `${BASE}/orgs/x\r`],
    ["DEL", `${BASE}/orgs/x\u007f`],
    ["a control character inside an org path", `${BASE}/orgs/te\tst/checks`],
  ])("rejects a value carrying %s", (_label, value) => {
    expect(isSafeReturnTo(value, BASE)).toBe(false);
  });

  it("rejects an in-app path outside /orgs/", () => {
    expect(isSafeReturnTo(`${BASE}/no-org`, BASE)).toBe(false);
  });
});

describe("returnToOrg", () => {
  it("reads the slug after /orgs/, stripping base path and query", () => {
    expect(returnToOrg(`${BASE}/orgs/test/checks?q=1`, BASE)).toBe("test");
    expect(returnToOrg(`${BASE}/orgs/acme`, BASE)).toBe("acme");
    expect(returnToOrg("/orgs/test/checks", "")).toBe("test");
  });

  it("returns null when there is no org segment", () => {
    expect(returnToOrg(`${BASE}/settings`, BASE)).toBeNull();
  });
});

describe("stripOAuthErrorParams", () => {
  it("removes the params a failed OAuth callback appended", () => {
    expect(
      stripOAuthErrorParams(
        `${BASE}/orgs/default?error=OAUTH_FAILED&error_description=OAuth+failed`,
      ),
    ).toBe(`${BASE}/orgs/default`);
  });

  it("drops the '?' when nothing is left, and leaves a param-less path alone", () => {
    expect(stripOAuthErrorParams(`${BASE}/orgs/default?error=X`)).toBe(
      `${BASE}/orgs/default`,
    );
    expect(stripOAuthErrorParams(`${BASE}/orgs/default`)).toBe(
      `${BASE}/orgs/default`,
    );
  });

  it("keeps every other query param and the hash", () => {
    expect(
      stripOAuthErrorParams(
        `${BASE}/orgs/acme/checks?error=OAUTH_FAILED&tab=down&error_description=nope&q=api#top`,
      ),
    ).toBe(`${BASE}/orgs/acme/checks?tab=down&q=api#top`);
  });

  it("is idempotent, so retries cannot compound", () => {
    const once = stripOAuthErrorParams(
      `${BASE}/orgs/default?error=OAUTH_FAILED&error_description=sql%3A+no+rows+in+result+set`,
    );
    expect(once).toBe(`${BASE}/orgs/default`);
    expect(stripOAuthErrorParams(once)).toBe(once);
  });

  it("does not turn a relative path into an absolute URL", () => {
    // Regression guard: implementing this with `new URL(path)` would need an
    // origin, and would hand redirect_uri an absolute URL.
    expect(stripOAuthErrorParams(`${BASE}/orgs/default?error=X&a=1`)).toBe(
      `${BASE}/orgs/default?a=1`,
    );
    expect(
      stripOAuthErrorParams(`${BASE}/orgs/default?error=X`).startsWith("/"),
    ).toBe(true);
  });

  it("leaves a nested error inside an unrelated param's value untouched", () => {
    expect(
      stripOAuthErrorParams(
        `${BASE}/orgs/default?returnTo=${encodeURIComponent(BASE)}%2Forgs%2Fdefault%3Ferror%3DOAUTH_FAILED&error=OAUTH_FAILED`,
      ),
    ).toBe(
      `${BASE}/orgs/default?returnTo=${encodeURIComponent(BASE)}%2Forgs%2Fdefault%3Ferror%3DOAUTH_FAILED`,
    );
  });
});

describe("buildOAuthLoginUrl", () => {
  const decodeRedirectURI = (url: string) =>
    new URLSearchParams(url.slice(url.indexOf("?") + 1)).get("redirect_uri");

  it("sends a plain sign-in back to the org root", () => {
    const url = buildOAuthLoginUrl({ org: "acme", providerType: "github" });

    expect(url.startsWith("/api/v1/auth/github/login?")).toBe(true);
    const params = new URLSearchParams(url.slice(url.indexOf("?") + 1));
    expect(params.get("org")).toBe("acme");
    expect(params.get("redirect_uri")).toBe(`${BASE}/orgs/acme`);
  });

  it("escapes an org slug that would otherwise break out of the query string", () => {
    const url = buildOAuthLoginUrl({ org: "a&b=c", providerType: "google" });

    const params = new URLSearchParams(url.slice(url.indexOf("?") + 1));
    expect(params.get("org")).toBe("a&b=c");
  });

  it("strips a stale ?error= out of the returnTo before it becomes redirect_uri", () => {
    // The retry case: a failed attempt left error/error_description on the
    // URL and the 401 bounce captured them into returnTo. Without the strip
    // each retry nests the last failure one URL-encoding deeper
    // (spec 2026-08-25-01).
    const url = buildOAuthLoginUrl({
      org: "acme",
      providerType: "google",
      returnTo: `${BASE}/orgs/acme/checks?error=OAUTH_FAILED&status=down`,
    });

    expect(decodeRedirectURI(url)).toBe(`${BASE}/orgs/acme/checks?status=down`);
  });

  it("wraps an MCP authorize returnTo in a login bounce instead of redirecting to it", () => {
    // The provider callback appends the session tokens to redirect_uri, and
    // only the SPA handoff knows how to persist them — pointing the callback
    // straight at /api/v1/oauth/authorize would drop them.
    const returnTo = "/api/v1/oauth/authorize?client_id=abc&state=xyz";
    const url = buildOAuthLoginUrl({
      org: "acme",
      providerType: "github",
      returnTo,
    });

    const redirectURI = decodeRedirectURI(url);
    expect(redirectURI).toBe(
      `${BASE}/orgs/acme/login?returnTo=${encodeURIComponent(returnTo)}`,
    );
    // Prove the negative: the authorize endpoint is never the redirect target
    // itself, only a returnTo carried through the login page.
    expect(redirectURI?.startsWith("/api/v1/oauth/authorize")).toBe(false);
  });
});

describe("oauthErrorFromReturnTo", () => {
  it("reads the error a refused provider sign-in nested in returnTo", () => {
    const returnTo = `${BASE}/orgs/acme?error=EMAIL_NOT_VERIFIED&error_description=${encodeURIComponent(
      "No verified email found in GitHub profile",
    )}`;
    expect(oauthErrorFromReturnTo(returnTo)).toBe("No verified email found in GitHub profile");
    // The retry destination keeps the page, without the error.
    expect(stripOAuthErrorParams(returnTo)).toBe(`${BASE}/orgs/acme`);
  });

  it("falls back to the error code", () => {
    expect(oauthErrorFromReturnTo(`${BASE}/orgs/acme?error=OAUTH_FAILED`)).toBe("OAUTH_FAILED");
  });

  it("gives the code apart, so the page can translate it", () => {
    expect(
      oauthErrorCodeFromReturnTo(`${BASE}/orgs/acme?error=access_denied&error_description=Canceled`),
    ).toBe("access_denied");
    expect(oauthErrorCodeFromReturnTo(`${BASE}/orgs/acme`)).toBeUndefined();
    expect(oauthErrorCodeFromReturnTo(undefined)).toBeUndefined();
  });

  it("is undefined without an error", () => {
    for (const returnTo of [undefined, "", `${BASE}/orgs/acme`, `${BASE}/orgs/acme/checks?q=x#error=y`]) {
      expect(oauthErrorFromReturnTo(returnTo)).toBeUndefined();
    }
  });
});
