/**
 * @vitest-environment jsdom
 *
 * Leaving an edit form with Cancel or Save must replace its history entry:
 * with a push, the browser's Back (or a phone's back swipe) reopened the form
 * the user had just left. Every `*.edit.tsx` route is covered, and a new one
 * is picked up by the glob.
 */
import type { ComponentType, ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import "@/i18n";

interface FormProps {
  onCancel: () => void;
  onSubmit: (values: unknown) => Promise<void> | void;
}

const { navigate, form, formMock } = vi.hoisted(() => {
  const captured: { props?: unknown } = {};
  return {
    navigate: vi.fn(),
    form: captured,
    // Stands in for the resource's form: the test calls its callbacks.
    formMock: (props: unknown) => {
      captured.props = props;
      return null;
    },
  };
});

vi.mock("@tanstack/react-router", () => ({
  createFileRoute: () => (options: Record<string, unknown>) => ({
    options,
    useParams: () => ({
      org: "acme",
      uid: "u1",
      checkUid: "u1",
      statusPageUid: "u1",
      updateUid: "u1",
      maintenanceWindowUid: "u1",
    }),
    useSearch: () => ({}),
  }),
  useNavigate: () => navigate,
  Link: ({
    children,
    to,
    replace,
    "data-testid": testId,
  }: {
    children?: ReactNode;
    to: string;
    replace?: boolean;
    "data-testid"?: string;
  }) => (
    <a href={to} data-replace={String(!!replace)} data-testid={testId ?? "link"}>
      {children}
    </a>
  ),
}));

vi.mock("@/api/hooks", async (importOriginal) => {
  const original = await importOriginal<Record<string, unknown>>();
  const entity = {
    uid: "u1",
    name: "Acme",
    slug: "acme",
    checkCount: 0,
    regions: [{ slug: "eu-west", emoji: "", name: "EU West" }],
    defaultRegions: ["eu-west"],
  };
  const lists = ["useMaintenanceWindowChecks", "useCheckConnections", "useCheckGroups"];
  const result = (data: unknown) => ({
    data,
    isLoading: false,
    isFetchedAfterMount: true,
    isPending: false,
    error: null,
    refetch: () => {},
    mutateAsync: async () => entity,
  });
  return Object.fromEntries(
    Object.entries(original).map(([name, value]) => {
      if (!/^use[A-Z]/.test(name)) return [name, value];
      // One object per hook: a fresh one per render would loop effects.
      const stub = result(lists.includes(name) ? [] : entity);
      return [name, () => stub];
    }),
  );
});

vi.mock("@/contexts/AuthContext", () => ({ useAuth: () => ({ user: undefined }) }));
vi.mock("@/hooks/use-is-demo-session", () => ({ useIsDemoSession: () => false }));
vi.mock("@/lib/slow-threshold-suggestion", () => ({
  suggestSlowThresholdMs: () => undefined,
}));
vi.mock("@/components/shared/check-form", () => ({ CheckForm: formMock }));
vi.mock("@/components/slos/slo-form", () => ({ SloForm: formMock }));
vi.mock("@/components/oncall/on-call-schedule-form", () => ({ OnCallScheduleForm: formMock }));
vi.mock("@/components/shared/maintenance-window-form", () => ({ MaintenanceWindowForm: formMock }));
vi.mock("@/components/shared/status-update-form", () => ({ StatusUpdateForm: formMock }));
vi.mock("@/components/shared/status-page-form", () => ({ StatusPageForm: formMock }));
vi.mock("@/components/shared/status-page-branding", () => ({ StatusPageBranding: () => null }));
vi.mock("@/components/shared/status-page-custom-domain", () => ({ StatusPageCustomDomain: () => null }));
vi.mock("@/components/shared/status-page-subscribers", () => ({ StatusPageSubscribers: () => null }));
vi.mock("@/components/knowledge/knowledge-tabs-count", () => ({ GroupTabsWithCount: () => null }));
vi.mock("@/components/checks/form/sections/escalation", () => ({ EscalationSelect: () => null }));
vi.mock("@/components/shared/docs-link", () => ({ DocsLink: () => null }));
vi.mock("@/components/shared/parent-group-field", () => ({ ParentGroupField: () => null }));
vi.mock("@/components/shared/group-teams-card", () => ({ GroupTeamsCard: () => null }));

// jsdom has none, and the Checkbox primitive measures itself.
vi.stubGlobal(
  "ResizeObserver",
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

const routes = import.meta.glob<{
  Route: { options: { component: ComponentType } };
}>("./$org/*.edit.tsx");

// Routes whose form is inline: no component to stand in for, so its own
// buttons are used.
const INLINE_FORMS = ["./$org/check-groups.$uid.edit.tsx", "./$org/server.regions.edit.tsx"];

async function open(path: string) {
  const { Route } = await routes[path]();
  const Page = Route.options.component;
  render(<Page />);
}

function expectReplaced(times: number) {
  expect(navigate).toHaveBeenCalledTimes(times);
  for (const [options] of navigate.mock.calls) {
    expect(options).toMatchObject({ replace: true });
  }
}

afterEach(() => {
  cleanup();
  navigate.mockReset();
  form.props = undefined;
});

describe("edit routes leave the history without their form", () => {
  it("finds the edit routes", () => {
    expect(Object.keys(routes).length).toBeGreaterThanOrEqual(8);
  });

  describe.each(Object.keys(routes))("%s", (path) => {
    it("on Cancel", async () => {
      await open(path);
      if (path.includes("server.regions")) {
        expect(screen.getByTestId("server-regions-cancel").dataset.replace).toBe("true");
        return;
      }
      if (INLINE_FORMS.includes(path)) {
        // The header's arrow and the footer's button share that name.
        const buttons = screen.getAllByRole("button", { name: "Cancel" });
        buttons.forEach((button) => fireEvent.click(button));
        expectReplaced(buttons.length);
      } else {
        (form.props as FormProps).onCancel();
        expectReplaced(1);
      }
    });

    it("on Save", async () => {
      await open(path);
      await act(async () => {
        if (INLINE_FORMS.includes(path)) {
          fireEvent.submit(document.querySelector("form")!);
        } else {
          await (form.props as FormProps).onSubmit({
            publishedAt: "2026-01-01T00:00:00Z",
            translations: {},
            window: {},
          });
        }
      });
      expectReplaced(1);
    });

    it("on the back arrow, when it is a link", async () => {
      await open(path);
      for (const link of screen.queryAllByRole("link")) {
        // The status page form links to a sub-page, which is not an exit.
        if (link.getAttribute("href")?.endsWith("/appearance")) continue;
        expect(link.dataset.replace).toBe("true");
      }
    });
  });
});
