/**
 * @vitest-environment jsdom
 *
 * The username card of Account > Profile (issue #1751): what each refusal of
 * the server says, and who only reads the value.
 */
import type { ComponentType } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import "@/i18n";

vi.mock("@tanstack/react-router", () => ({
  createFileRoute: () => (options: Record<string, unknown>) => ({
    options,
    useParams: () => ({ org: "acme" }),
  }),
}));

vi.mock("@tanstack/react-query", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@tanstack/react-query")>()),
  useQuery: () => ({ data: { hasPassword: true } }),
  useQueryClient: () => ({ invalidateQueries: vi.fn(), setQueryData: vi.fn() }),
}));

const mockUser = vi.hoisted(() => ({
  current: {} as { email: string; username?: string; isDemo?: boolean; impersonation?: object },
}));

vi.mock("@/contexts/AuthContext", () => ({
  useAuth: () => ({
    user: mockUser.current,
    refreshUser: vi.fn(),
    changeLanguage: vi.fn(),
    logout: vi.fn(),
  }),
}));

vi.mock("@/api/public-config", () => ({ usePublicConfig: () => ({ data: undefined }) }));

const changeUsername = vi.hoisted(() => vi.fn());

vi.mock("@/api/hooks", () => {
  const idle = () => ({ mutateAsync: vi.fn(), mutate: vi.fn(), isPending: false });
  return {
    onboardingUiStateKey: () => "onboarding",
    useChangeEmail: idle,
    useDeleteUiState: idle,
    useUpdateProfile: idle,
    useChangeUsername: () => ({ mutateAsync: changeUsername, isPending: false }),
  };
});

import { ApiError } from "@/api/client";
import { Route } from "./account.profile";

const Page = (Route as unknown as { options: { component: ComponentType } }).options.component;

const field = () => screen.getByTestId<HTMLInputElement>("profile-username");

function save(value: string) {
  fireEvent.change(field(), { target: { value } });
  fireEvent.click(screen.getByTestId("profile-username-save"));
}

beforeEach(() => {
  changeUsername.mockReset();
  mockUser.current = { email: "alice@acme.com", username: "alice" };
});

afterEach(() => cleanup());

describe("username card", () => {
  it("prefills the current value and saves the trimmed one", async () => {
    changeUsername.mockResolvedValue({ user: { uid: "1", username: "alice" } });
    render(<Page />);
    expect(field().value).toBe("alice");

    save("  ALICE ");
    await waitFor(() => screen.getByTestId("profile-username-saved"));
    expect(changeUsername).toHaveBeenCalledWith({ username: "ALICE" });
    // Unchanged on the server: the field still goes back to what is stored.
    expect(field().value).toBe("alice");
  });

  it("removes the username with an empty field", async () => {
    changeUsername.mockResolvedValue({ user: { uid: "1" } });
    render(<Page />);

    save("");
    await waitFor(() =>
      expect(screen.getByTestId("profile-username-saved").textContent).toContain("removed"),
    );
    expect(changeUsername).toHaveBeenCalledWith({ username: "" });
  });

  it.each(["al", "a".repeat(33), "alice@acme.com", "-alice", "élodie"])(
    "refuses %s without calling the server",
    (value) => {
      render(<Page />);
      save(value);
      expect(screen.getByTestId("profile-username-error").textContent).toContain("Enter 3 to 32");
      expect(changeUsername).not.toHaveBeenCalled();
    },
  );

  it.each([
    [409, "This username is already taken."],
    [400, "This username is reserved. Choose another one."],
    [429, "Too many attempts. Try again in an hour."],
    [403, "server says no"],
  ])("explains a %i", async (status, message) => {
    changeUsername.mockRejectedValue(
      Object.assign(Object.create(ApiError.prototype), { status, message: "server says no" }),
    );
    render(<Page />);

    save("bob-smith");
    await waitFor(() =>
      expect(screen.getByTestId("profile-username-error").textContent).toBe(message),
    );
    expect(field().value).toBe("bob-smith");
  });

  it("falls back to a generic message", async () => {
    changeUsername.mockRejectedValue(new Error("boom"));
    render(<Page />);

    save("bob-smith");
    await waitFor(() => screen.getByTestId("profile-username-error"));
    expect(screen.getByTestId("profile-username-error").textContent).not.toContain("boom");
  });

  it.each([{ isDemo: true }, { impersonation: {} }])("is read-only for %o", (session) => {
    mockUser.current = { ...mockUser.current, ...session };
    render(<Page />);
    expect(field().readOnly).toBe(true);
    expect(screen.queryByTestId("profile-username-save")).toBeNull();
  });
});
