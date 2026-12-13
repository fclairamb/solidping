import { describe, expect, it } from "vitest";

import { isLoopbackRedirect, redirectHost } from "@/lib/oauth-redirect";

describe("redirectHost", () => {
  it("returns the host the code is sent to", () => {
    expect(redirectHost("https://evil.acme.com/cb")).toBe("evil.acme.com");
    expect(redirectHost("http://127.0.0.1:33418/callback")).toBe("127.0.0.1:33418");
    expect(redirectHost("https://user@acme.com:8443/cb?x=1")).toBe("acme.com:8443");
  });

  it("returns null for an unparsable or hostless URI", () => {
    expect(redirectHost("not a url")).toBeNull();
    expect(redirectHost("")).toBeNull();
    expect(redirectHost("mailto:a@acme.com")).toBeNull();
  });
});

describe("isLoopbackRedirect", () => {
  it.each([
    "http://127.0.0.1:33418/callback",
    "http://127.1.2.3/cb",
    "http://localhost:8080/cb",
    "http://[::1]:9000/cb",
  ])("treats %s as loopback", (uri) => {
    expect(isLoopbackRedirect(uri)).toBe(true);
  });

  it.each([
    "https://evil.acme.com/cb",
    "https://127.0.0.1/cb",
    "http://127.0.0.1.acme.com/cb",
    "http://localhost.acme.com/cb",
    "not a url",
  ])("treats %s as remote", (uri) => {
    expect(isLoopbackRedirect(uri)).toBe(false);
  });
});
