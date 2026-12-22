import { beforeEach, describe, expect, it, vi } from "vitest";

const apiFetchMock = vi.fn();
vi.mock("@/api/client", () => ({
  apiFetch: (...args: unknown[]) => apiFetchMock(...args),
}));

import { decideAppSignIn, fetchAppSignIn } from "./app-sign-in";

describe("app sign-in", () => {
  beforeEach(() => apiFetchMock.mockReset());

  it("reads the pending sign-in without the session", async () => {
    apiFetchMock.mockResolvedValue({ email: "alice@acme.com" });

    await expect(fetchAppSignIn("a b")).resolves.toEqual({ email: "alice@acme.com" });
    expect(apiFetchMock).toHaveBeenCalledWith("/api/v1/auth/app-sign-in?requestId=a%20b", {
      skipAuth: true,
    });
  });

  it.each(["confirm", "cancel"] as const)("posts %s and returns the app address", async (decision) => {
    apiFetchMock.mockResolvedValue({ redirectUrl: "io.solidping.app://auth?x=1" });

    await expect(decideAppSignIn("req", decision)).resolves.toBe("io.solidping.app://auth?x=1");
    expect(apiFetchMock).toHaveBeenCalledWith(`/api/v1/auth/app-sign-in/${decision}`, {
      method: "POST",
      body: JSON.stringify({ requestId: "req" }),
      skipAuth: true,
    });
  });
});
