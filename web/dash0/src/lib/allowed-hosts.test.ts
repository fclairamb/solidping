import { describe, expect, it } from "vitest";

import { allowedHostsOf, envOf, envValueHost, resolveAllowedHosts } from "./allowed-hosts";

describe("allowed hosts", () => {
  it("reads the host of an env value", () => {
    expect(envValueHost("https://SSO.acme.com:8443/realms/main")).toBe("sso.acme.com");
    expect(envValueHost("api.acme.com")).toBe("api.acme.com");
    expect(envValueHost("db.acme.com:5432")).toBe("db.acme.com");
    expect(envValueHost("127.0.0.1")).toBe("127.0.0.1");
    expect(envValueHost("http://[::1]:80/")).toBe("::1");
    expect(envValueHost("${param:base}")).toBe("");
    expect(envValueHost("not a host")).toBe("");
    expect(envValueHost("http://%zz")).toBe("");
    expect(envValueHost(undefined)).toBe("");
  });

  it("resolves entries against env, as a run would", () => {
    expect(
      resolveAllowedHosts(["env:BASE_URL", "*.acme.com", "Login.acme.com", "env:MISSING", "env:REF"], {
        BASE_URL: "https://sso.acme.com/x",
        REF: "${env:HOST}",
      }),
    ).toEqual({
      hosts: ["sso.acme.com", "*.acme.com", "login.acme.com"],
      unresolved: ["env:MISSING", "env:REF"],
    });
    expect(resolveAllowedHosts(undefined, undefined)).toEqual({ hosts: [], unresolved: [] });
  });

  it("reads allowedHosts and env off a config", () => {
    expect(allowedHostsOf({ allowedHosts: ["a", 1, "b"] })).toEqual(["a", "b"]);
    expect(allowedHostsOf({ allowedHosts: "a" })).toEqual([]);
    expect(allowedHostsOf(undefined)).toEqual([]);
    expect(envOf({ env: { A: "1", B: 2 } })).toEqual({ A: "1" });
    expect(envOf({ env: [] })).toEqual({});
  });
});
