import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  PENDING_LOGIN_RETURN_TTL_MS,
  clearPendingLoginReturn,
  loginLinkFor,
  readPendingLoginReturn,
  sanitizeLoginReturn,
  savePendingLoginReturn,
} from "./pending-login-return";

const BASE = "/d";
const DEEP = `${BASE}/orgs/acmetech/incidents/1a2b3c4d`;

beforeEach(() => {
  const store = new Map<string, string>();
  vi.stubGlobal("localStorage", {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => void store.set(k, v),
    removeItem: (k: string) => void store.delete(k),
  });
});

describe("sanitizeLoginReturn", () => {
  it("keeps a safe in-app deep link and a slug-shaped org", () => {
    expect(sanitizeLoginReturn({ returnTo: DEEP, org: "acmetech" }, BASE)).toEqual({
      returnTo: DEEP,
      org: "acmetech",
    });
  });

  it("drops open redirects and odd org values", () => {
    expect(
      sanitizeLoginReturn({ returnTo: "//evil.com/d/orgs/x", org: "../x" }, BASE),
    ).toEqual({});
    expect(
      sanitizeLoginReturn({ returnTo: "https://evil.com/d/orgs/x", org: 42 }, BASE),
    ).toEqual({});
    expect(sanitizeLoginReturn({ returnTo: "javascript:alert(1)" }, BASE)).toEqual({});
  });
});

describe("pending login return", () => {
  it("survives until read, and is cleared on demand", () => {
    savePendingLoginReturn({ returnTo: DEEP, org: "acmetech" }, BASE);
    expect(readPendingLoginReturn(BASE)).toEqual({ returnTo: DEEP, org: "acmetech" });
    // Reading does not consume: the reset pages may build several links.
    expect(readPendingLoginReturn(BASE)).toEqual({ returnTo: DEEP, org: "acmetech" });
    clearPendingLoginReturn();
    expect(readPendingLoginReturn(BASE)).toEqual({});
  });

  it("expires with the reset link", () => {
    const now = 1_000_000;
    savePendingLoginReturn({ returnTo: DEEP }, BASE, now);
    expect(readPendingLoginReturn(BASE, now + PENDING_LOGIN_RETURN_TTL_MS - 1)).toEqual({
      returnTo: DEEP,
    });
    expect(readPendingLoginReturn(BASE, now + PENDING_LOGIN_RETURN_TTL_MS)).toEqual({});
  });

  it("stores nothing unusable", () => {
    savePendingLoginReturn({ returnTo: "//evil.com" }, BASE);
    expect(localStorage.getItem("solidping_pending_login_return")).toBeNull();
  });

  it("re-validates a tampered value on read", () => {
    localStorage.setItem(
      "solidping_pending_login_return",
      JSON.stringify({ returnTo: "//evil.com", org: "acmetech", expiresAt: Date.now() + 1000 }),
    );
    expect(readPendingLoginReturn(BASE)).toEqual({ org: "acmetech" });
  });

  it("ignores garbage", () => {
    localStorage.setItem("solidping_pending_login_return", "{not json");
    expect(readPendingLoginReturn(BASE)).toEqual({});
  });
});

describe("loginLinkFor", () => {
  it("targets the org's own login page when the org is known", () => {
    expect(loginLinkFor({ returnTo: DEEP, org: "acmetech" })).toEqual({
      to: "/orgs/$org/login",
      params: { org: "acmetech" },
      search: { session_expired: false, returnTo: DEEP },
    });
  });

  it("falls back to the generic login page, keeping the deep link", () => {
    expect(loginLinkFor({ returnTo: DEEP })).toEqual({
      to: "/login",
      search: { returnTo: DEEP },
    });
    expect(loginLinkFor({})).toEqual({ to: "/login", search: { returnTo: undefined } });
  });
});
