/**
 * @vitest-environment jsdom
 *
 * A target picker starts with no target (targetUid "") and gets one once the
 * user picks it. The Radix Select must stay controlled for its whole lifetime:
 * passing `undefined` for the empty value made React warn "Select is changing
 * from uncontrolled to controlled".
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import "@/i18n";

const onCallSchedule = vi.hoisted(() => ({
  current: {
    data: { uid: "sched-1", name: "Acme primary", currentlyOnCall: { uid: "user-1", name: "Ada", email: "ada@acme.com" } },
    isLoading: false,
    isError: false,
  } as { data?: unknown; isLoading: boolean; isError: boolean },
}));

vi.mock("@/api/hooks", () => ({
  useOnCallSchedule: () => onCallSchedule.current,
  useOnCallSchedules: () => ({
    data: [{ uid: "sched-1", name: "Acme primary" }],
    isLoading: false,
  }),
  useMembers: () => ({
    data: { data: [{ userUid: "user-1", name: "Ada", email: "ada@acme.com" }] },
    isLoading: false,
  }),
  useIntegrations: () => ({
    data: [
      { uid: "conn-1", name: "Acme Slack", type: "slack", enabled: true },
      { uid: "conn-otlp", name: "Acme Collector", type: "otlp-logs", enabled: true },
      { uid: "conn-syslog", name: "Acme SIEM", type: "syslog", enabled: true },
    ],
    isLoading: false,
  }),
  canNotify: (type: string) => !["freebox", "kubernetes", "otlp-logs", "syslog"].includes(type),
}));

vi.mock("@/components/notifications/member-coverage", () => ({
  EmailOnlyBadge: () => null,
  useEmailOnlyUserUids: () => new Set<string>(),
}));

const { StepTargetRow } = await import("./step-target-row");

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const cases = [
  { type: "schedule", uid: "sched-1", label: "Acme primary" },
  { type: "user", uid: "user-1", label: "Ada" },
  { type: "connection", uid: "conn-1", label: "Acme Slack" },
] as const;

describe("StepTargetRow target select", () => {
  for (const { type, uid, label } of cases) {
    it(`stays controlled when a ${type} target is picked`, () => {
      const errors = vi.spyOn(console, "error").mockImplementation(() => {});
      const warns = vi.spyOn(console, "warn").mockImplementation(() => {});

      const { rerender } = render(
        <StepTargetRow org="acme" target={{ type, targetUid: "" }} onChange={() => {}} />,
      );
      rerender(
        <StepTargetRow org="acme" target={{ type, targetUid: uid }} onChange={() => {}} />,
      );

      expect(screen.getAllByText(label, { exact: false }).length).toBeGreaterThan(0);
      const logged = [...errors.mock.calls, ...warns.mock.calls].flat().map(String).join("\n");
      expect(logged).not.toMatch(/uncontrolled to controlled/);
    });
  }
});

describe("StepTargetRow connection picker", () => {
  it("never offers an integration that cannot notify", () => {
    render(
      <StepTargetRow
        org="acme"
        target={{ type: "connection", targetUid: "conn-otlp" }}
        onChange={() => {}}
      />,
    );

    expect(screen.queryByText("Acme Collector", { exact: false })).toBeNull();
    expect(screen.queryByText("Acme SIEM", { exact: false })).toBeNull();
  });
});

describe("StepTargetRow schedule target", () => {
  const renderSchedule = (targetUid: string) =>
    render(
      <StepTargetRow org="acme" target={{ type: "schedule", targetUid }} onChange={() => {}} />,
    );

  it("shows who the picked schedule pages right now", () => {
    onCallSchedule.current = {
      data: { uid: "sched-1", currentlyOnCall: { uid: "user-1", name: "Ada", email: "ada@acme.com" } },
      isLoading: false,
      isError: false,
    };
    renderSchedule("sched-1");

    expect(screen.getByTestId("escalation-step-current-on-call-name").textContent).toBe("Ada");
  });

  it("says nobody is on call when the schedule resolves to no one", () => {
    onCallSchedule.current = { data: { uid: "sched-1" }, isLoading: false, isError: false };
    renderSchedule("sched-1");

    expect(screen.getByTestId("escalation-step-current-on-call-name").textContent).toBe(
      "No one on call",
    );
  });

  it("shows a loading state while the schedule is fetched", () => {
    onCallSchedule.current = { data: undefined, isLoading: true, isError: false };
    renderSchedule("sched-1");

    expect(screen.getByTestId("escalation-step-current-on-call-name").textContent).toBe("Loading…");
  });

  it("shows nothing until a schedule is picked", () => {
    renderSchedule("");

    expect(screen.queryByTestId("escalation-step-current-on-call")).toBeNull();
  });
});
