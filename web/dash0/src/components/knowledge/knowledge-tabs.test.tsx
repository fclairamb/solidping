/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-11-11 (decision Q2): Knowledge is a tab of the check and group
 * pages, and the tab of the page being shown is the selected one.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import "@/i18n";

vi.mock("@tanstack/react-router", () => ({
  Link: ({ children, to, ...props }: Record<string, unknown>) => {
    delete props.params;
    return (
      <a href={String(to)} {...props}>
        {children as React.ReactNode}
      </a>
    );
  },
}));

const { CheckTabs, GroupTabs } = await import("./knowledge-tabs");

afterEach(cleanup);

describe("knowledge tabs", () => {
  it("selects the check overview and links to the knowledge tab", () => {
    render(<CheckTabs org="acme" checkUid="c1" active="main" />);
    expect(screen.getByTestId("check-tab-overview").getAttribute("aria-selected")).toBe("true");
    const knowledge = screen.getByTestId("check-tab-knowledge");
    expect(knowledge.getAttribute("aria-selected")).toBe("false");
    expect(knowledge.getAttribute("href")).toBe("/orgs/$org/checks/$checkUid/knowledge");
    expect(knowledge.textContent).toBe("Knowledge");
  });

  it("selects the group knowledge tab on its page", () => {
    render(<GroupTabs org="acme" uid="g1" active="knowledge" />);
    expect(screen.getByTestId("group-tab-knowledge").getAttribute("aria-selected")).toBe("true");
    expect(screen.getByTestId("group-tab-details").getAttribute("aria-selected")).toBe("false");
    expect(screen.getByTestId("group-tab-details").getAttribute("href")).toBe(
      "/orgs/$org/check-groups/$uid/edit",
    );
  });

  it("shows the count of agent notes to validate, none when zero", () => {
    render(<CheckTabs org="acme" checkUid="c1" active="main" toValidate={3} />);
    expect(screen.getByTestId("check-tab-knowledge-badge").textContent).toBe("3");
    cleanup();
    render(<GroupTabs org="acme" uid="g1" active="main" toValidate={0} />);
    expect(screen.queryByTestId("group-tab-knowledge-badge")).toBeNull();
    cleanup();
    render(<GroupTabs org="acme" uid="g1" active="main" toValidate={2} />);
    expect(screen.getByTestId("group-tab-knowledge-badge").textContent).toBe("2");
  });
});
