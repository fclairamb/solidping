/**
 * @vitest-environment jsdom
 *
 * The plaintext-secrets banner: a super admin sees it when the server has no
 * master key, nobody else ever does (and nobody else even asks the server).
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import "@/i18n";
import { CredentialsEncryptionBanner } from "./credentials-encryption-banner";

const mockUser = vi.hoisted(() => ({
  current: null as { isSuperAdmin: boolean; impersonation?: object | null } | null,
}));
const mockQuery = vi.hoisted(() => ({ disabled: false, enabledArg: undefined as boolean | undefined }));

vi.mock("@/contexts/AuthContext", () => ({
  useAuth: () => ({ user: mockUser.current }),
}));

vi.mock("@/api/hooks", () => ({
  useCredentialsEncryptionDisabled: (enabled: boolean) => {
    mockQuery.enabledArg = enabled;
    return { data: enabled ? mockQuery.disabled : undefined };
  },
}));

afterEach(() => {
  cleanup();
  mockUser.current = null;
  mockQuery.disabled = false;
  mockQuery.enabledArg = undefined;
});

describe("CredentialsEncryptionBanner", () => {
  it("shows a super admin that secrets are in plaintext", () => {
    mockUser.current = { isSuperAdmin: true };
    mockQuery.disabled = true;
    render(<CredentialsEncryptionBanner />);
    expect(screen.getByTestId("credentials-encryption-banner").textContent).toContain(
      "SP_ENCRYPTION_MASTER_KEY",
    );
    expect(screen.getByTestId("credentials-encryption-banner-docs").getAttribute("href")).toBe(
      "https://docs.solidping.io/configuration/security",
    );
  });

  it("renders nothing once a master key is set", () => {
    mockUser.current = { isSuperAdmin: true };
    render(<CredentialsEncryptionBanner />);
    expect(screen.queryByTestId("credentials-encryption-banner")).toBeNull();
  });

  it("does not even ask the server for anyone but a super admin", () => {
    mockUser.current = { isSuperAdmin: false };
    mockQuery.disabled = true;
    render(<CredentialsEncryptionBanner />);
    expect(mockQuery.enabledArg).toBe(false);
    expect(screen.queryByTestId("credentials-encryption-banner")).toBeNull();
  });

  it("stays hidden while a super admin views the dashboard as someone else", () => {
    mockUser.current = { isSuperAdmin: true, impersonation: { impersonatorUid: "x" } };
    mockQuery.disabled = true;
    render(<CredentialsEncryptionBanner />);
    expect(mockQuery.enabledArg).toBe(false);
    expect(screen.queryByTestId("credentials-encryption-banner")).toBeNull();
  });
});
