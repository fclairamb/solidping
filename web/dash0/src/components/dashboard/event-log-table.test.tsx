/**
 * @vitest-environment jsdom
 *
 * solidping-business#59: a failed sign-in row says which account was tried,
 * how many attempts it folds, and (for admins) the member it belongs to.
 */
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import i18next from "i18next";
import type { ReactNode } from "react";

import eventsEn from "@/locales/en/events.json";
import type { TranslateFn } from "@/lib/i18n-types";

vi.mock("@tanstack/react-router", () => ({
  Link: ({ children }: { children: ReactNode }) => <a>{children}</a>,
}));

import { EventLogTable } from "@/components/dashboard/event-log-table";

let t: TranslateFn;

beforeAll(async () => {
  const instance = i18next.createInstance();
  await instance.init({
    lng: "en",
    resources: { en: { events: eventsEn } },
    interpolation: { escapeValue: false },
  });
  t = instance.getFixedT("en", "events") as unknown as TranslateFn;
});

afterEach(cleanup);

const failedLogin = (extra: Record<string, unknown>, targetUserName?: string) => ({
  uid: "evt-1",
  eventType: "auth.login_failed",
  actorType: "system" as const,
  createdAt: new Date().toISOString(),
  targetUserName,
  payload: { reason: "invalid_credentials", target_type: "user", ...extra },
});

describe("EventLogTable failed sign-in detail", () => {
  it("renders the tried account and the folded count", () => {
    render(
      <EventLogTable
        org="acme"
        t={t}
        events={[failedLogin({ email: "bob@acme.com", target_name: "bob@acme.com", count: 4 })]}
      />,
    );
    expect(screen.getByTestId("event-detail-auth-account").textContent).toBe("bob@acme.com × 4");
  });

  it("adds the member name when the API resolved one, and no count for a single attempt", () => {
    render(
      <EventLogTable
        org="acme"
        t={t}
        events={[failedLogin({ email: "bob@acme.com", count: 1 }, "Bob Person")]}
      />,
    );
    expect(screen.getByTestId("event-detail-auth-account").textContent).toBe(
      "bob@acme.com (Bob Person)",
    );
  });

  it("falls back to target_name when the payload has no email", () => {
    render(
      <EventLogTable org="acme" t={t} events={[failedLogin({ target_name: "ghost@acme.com" })]} />,
    );
    expect(screen.getByTestId("event-detail-auth-account").textContent).toBe("ghost@acme.com");
  });
});

// solidping-business#119: member rows said "Member Role Changed" and nothing
// about whom, nor which role moved.
const memberEvent = (
  eventType: string,
  payload: Record<string, unknown>,
  targetUserName?: string,
) => ({
  uid: `evt-${eventType}`,
  eventType,
  actorType: "user" as const,
  createdAt: new Date().toISOString(),
  targetUserName,
  payload: { target_type: "member", ...payload },
});

describe("EventLogTable member detail", () => {
  it("names the member and the role change", () => {
    render(
      <EventLogTable
        org="acme"
        t={t}
        events={[
          memberEvent(
            "member.role_changed",
            { email: "bob@acme.com", target_name: "bob@acme.com", previous_role: "viewer", role: "admin" },
            "Bob",
          ),
        ]}
      />,
    );
    expect(screen.getByTestId("event-detail-member").textContent).toBe(
      "Bob (bob@acme.com) · Viewer → Admin",
    );
  });

  it("falls back to the email and shows the single role of a removal", () => {
    render(
      <EventLogTable
        org="acme"
        t={t}
        events={[memberEvent("member.removed", { email: "bob@acme.com", role: "user" })]}
      />,
    );
    expect(screen.getByTestId("event-detail-member").textContent).toBe("bob@acme.com · User");
  });

  it("renders nothing extra for a member row without any detail", () => {
    render(<EventLogTable org="acme" t={t} events={[memberEvent("member.removed", {})]} />);
    expect(screen.queryByTestId("event-detail-member")).toBeNull();
  });
});

// Spec 2026-12-16-22: a paused sample reads its own label, with the error it
// failed with as the detail line.
describe("EventLogTable paused sample", () => {
  it("renders the label and the error", () => {
    render(
      <EventLogTable
        org="acme"
        t={t}
        events={[
          {
            uid: "evt-s",
            eventType: "check.sample_unavailable",
            actorType: "system" as const,
            createdAt: new Date().toISOString(),
            payload: { check_name: "Ping", error: "ping: socket: operation not permitted" },
          },
        ]}
      />,
    );
    expect(document.body.textContent).toContain("Sample paused: could not run here");
    expect(screen.getByTestId("event-detail-sample-error").textContent).toBe(
      "ping: socket: operation not permitted",
    );
  });
});
