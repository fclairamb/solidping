/**
 * @vitest-environment jsdom
 *
 * GitHub issue #1614: a dashboard filter that matches no check (e.g.
 * Status: "No data" → `stale`) used to replace the whole page with the
 * "No check matches these filters" card, unmounting every widget. The
 * widgets must stay mounted on their own zero state, with the no-match
 * card (and its Reset) standing where the banner would.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, within } from "@testing-library/react";

const filterState = vi.hoisted(() => ({
  // Org-wide counters (always served) and the filtered ones (while a filter
  // is active). `stale` is the "No data" token of the status filter.
  orgStats: { total: 3, enabled: 3, disabled: 0, byStatus: {}, down: 0, hardDown: 0, oldestEnabledCheckCreatedAt: null, samples: 0 },
  scopedStats: { total: 0, enabled: 0, disabled: 0, byStatus: {}, down: 0, hardDown: 0, oldestEnabledCheckCreatedAt: null, samples: 0 },
  checksPages: [] as { data?: unknown[] }[],
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
  // The real i18n singleton (pulled in via @/lib/localized-text) initializes
  // with this plugin: a no-op one keeps the import working in tests.
  initReactI18next: { type: "3rdParty", init: () => {} },
}));

vi.mock("@tanstack/react-router", () => ({
  Link: ({
    children,
    className,
    "data-testid": testId,
  }: {
    children?: React.ReactNode;
    className?: string;
    "data-testid"?: string;
  }) => (
    <a data-testid={testId} className={className}>
      {children}
    </a>
  ),
  useNavigate: () => () => {},
}));

vi.mock("@/contexts/AuthContext", () => ({
  useAuth: () => ({
    organizations: [],
    user: { preferences: {} },
    updatePreferences: () => Promise.resolve(),
  }),
}));

vi.mock("@/contexts/LiveEventsContext", () => ({
  CHECKS_LIST_POLL_MS: 30_000,
  stretchWhileLive: (ms: number) => ms,
  useLiveSubscription: () => undefined,
  useScopeLive: () => false,
}));

// One query-result shape per hook the page reads; `data === undefined` reads
// as pending, everything else as landed. The hooks that the page can disable
// (`enabled: false` — what an unresolved ?group= slug does to the scoped
// queries) honor it here: a disabled query stays pending forever.
function query(data: unknown, extra: Record<string, unknown> = {}) {
  return {
    data,
    isPending: data === undefined,
    isPlaceholderData: false,
    isRefetching: false,
    dataUpdatedAt: 1_000,
    refetch: () => Promise.resolve(),
    fetchNextPage: () => Promise.resolve(),
    ...extra,
  };
}

vi.mock("@/api/hooks", () => ({
  useCheckGroups: () => ({ data: [], isLoading: false }),
  useCheckStatsCounts: (_org: string, opts?: { filter?: unknown; enabled?: boolean }) =>
    query(
      opts?.enabled === false ? undefined : opts?.filter ? filterState.scopedStats : filterState.orgStats,
    ),
  useCheckStatsAvailability: (_org: string, opts?: { enabled?: boolean }) =>
    query(opts?.enabled === false ? undefined : {}),
  useRecentFailures: () =>
    query({ data: [], total: 0, window: { periodStartAfter: "", hours: 24 } }),
  useOpenPublications: () => [],
  useIncidents: () =>
    query({ data: [], total: 0 }, { error: null }),
  useInfiniteChecks: (_org: string, opts?: { enabled?: boolean }) =>
    query(
      opts?.enabled === false ? undefined : { pages: filterState.checksPages },
      { isSuccess: opts?.enabled !== false, isError: false, hasNextPage: false, isFetchingNextPage: false, isFetchNextPageError: false },
    ),
  useOrgAvailabilityBucketsPages: () => query(undefined),
}));

// The page's one-time prompts and the filter bar are components of their own
// with their own queries: stubs keep this test about the page's structure.
vi.mock("@/components/checks/checks-filter-bar", () => ({
  ChecksFilterBar: () => <div data-testid="dashboard-filter-bar" />,
}));
vi.mock("@/components/dashboard/empty-state-onboarding", () => ({
  EmptyStateOnboarding: () => <div data-testid="empty-state-onboarding" />,
}));
vi.mock("@/components/dashboard/onboarding-checklist", () => ({
  OnboardingChecklist: () => <div data-testid="onboarding-checklist-stub" />,
}));
vi.mock("@/components/dashboard/github-star-prompt", () => ({
  GitHubStarPrompt: () => <div data-testid="github-star-stub" />,
}));
vi.mock("@/components/dashboard/samples-line", () => ({
  DashboardSamplesLine: () => <div data-testid="samples-line-stub" />,
}));
vi.mock("@/components/dashboard/acquisition-prompt", () => ({
  AcquisitionPrompt: () => <div data-testid="acquisition-stub" />,
}));
vi.mock("@/components/dashboard/my-on-call", () => ({
  MyOnCallWidget: () => <div data-testid="my-on-call-stub" />,
}));

import { OrgDashboardPage } from "./dashboard-page";

// The glance list's infinite-scroll sentinel needs an observer; jsdom has none.
class FakeIntersectionObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
beforeEach(() => {
  window.IntersectionObserver =
    FakeIntersectionObserver as unknown as typeof IntersectionObserver;
  filterState.orgStats = { total: 3, enabled: 3, disabled: 0, byStatus: {}, down: 0, hardDown: 0, oldestEnabledCheckCreatedAt: null, samples: 0 };
  filterState.scopedStats = { total: 0, enabled: 0, disabled: 0, byStatus: {}, down: 0, hardDown: 0, oldestEnabledCheckCreatedAt: null, samples: 0 };
  filterState.checksPages = [];
});

afterEach(cleanup);

function makeCheck(uid: string, name: string) {
  return {
    uid,
    name,
    slug: name.toLowerCase(),
    type: "http",
    enabled: true,
    status: "up",
  };
}

describe("OrgDashboardPage under a filter", () => {
  it("keeps every widget mounted when the filter matches no check (#1614)", () => {
    render(<OrgDashboardPage org="acme" filtersSearch={{ status: "stale" }} />);

    // The no-match card stands where the banner would, Reset affordance with it.
    expect(screen.getByTestId("dashboard-no-match")).toBeTruthy();
    expect(screen.getByTestId("dashboard-no-match-reset")).toBeTruthy();
    expect(screen.queryByTestId("overall-status-banner")).toBeNull();
    expect(screen.getByTestId("dashboard-filtered-badge")).toBeTruthy();

    // It never becomes the empty-org onboarding.
    expect(screen.queryByTestId("empty-state-onboarding")).toBeNull();

    // The tiles stay, reading the empty filtered set.
    expect(screen.getByTestId("kpi-tile-monitored")).toBeTruthy();
    expect(screen.getByTestId("kpi-tile-availability")).toBeTruthy();
    expect(screen.getByTestId("kpi-tile-down")).toBeTruthy();
    expect(screen.getByTestId("kpi-tile-incidents")).toBeTruthy();
    expect(within(screen.getByTestId("kpi-tile-monitored")).getByText("0")).toBeTruthy();

    // The org-wide widgets below stay mounted too.
    expect(screen.getByTestId("samples-line-stub")).toBeTruthy();
    expect(screen.getByTestId("acquisition-stub")).toBeTruthy();
    expect(screen.getByTestId("onboarding-checklist-stub")).toBeTruthy();
    expect(screen.getByTestId("github-star-stub")).toBeTruthy();
    expect(screen.getByTestId("my-on-call-stub")).toBeTruthy();

    // The checks card stays and says it is empty instead of vanishing.
    expect(screen.getByTestId("checks-glance")).toBeTruthy();
    expect(screen.getByTestId("checks-glance-empty")).toBeTruthy();
    expect(screen.queryByTestId("glance-row")).toBeNull();
    // And with an empty list there is no "All 0 checks shown" footer.
    expect(screen.queryByTestId("checks-glance-end")).toBeNull();
  });

  it("shows zero states, not endless skeletons, when an unknown ?group= disables the queries", () => {
    render(<OrgDashboardPage org="acme" filtersSearch={{ group: "ghost" }} />);

    // The slug resolves against the (empty) groups list: the no-match card
    // stands where the banner would.
    expect(screen.getByTestId("dashboard-no-match")).toBeTruthy();

    // The scoped queries the page holds back while the slug is unresolved
    // stay pending forever, so the widgets must show their zero states —
    // a bare isPending skeleton would never resolve (Tech Lead review,
    // PR #1618, med finding).
    expect(screen.queryByTestId("kpi-tile-availability-skeleton")).toBeNull();
    expect(screen.getByTestId("kpi-tile-availability")).toBeTruthy();
    expect(within(screen.getByTestId("kpi-tile-availability")).getByText("—")).toBeTruthy();

    expect(screen.queryByTestId("dashboard-glance-skeleton")).toBeNull();
    expect(screen.getByTestId("checks-glance-empty")).toBeTruthy();
  });

  it("keeps the widgets and the banner when the filter matches checks", () => {
    filterState.scopedStats = { total: 2, enabled: 2, disabled: 0, byStatus: {}, down: 0, hardDown: 0, oldestEnabledCheckCreatedAt: null, samples: 0 };
    filterState.checksPages = [{ data: [makeCheck("c1", "Alpha"), makeCheck("c2", "Beta")] }];

    render(<OrgDashboardPage org="acme" filtersSearch={{ status: "up" }} />);

    expect(screen.queryByTestId("dashboard-no-match")).toBeNull();
    expect(screen.getByTestId("overall-status-banner")).toBeTruthy();
    expect(screen.getByTestId("dashboard-filtered-badge")).toBeTruthy();
    expect(within(screen.getByTestId("kpi-tile-monitored")).getByText("2")).toBeTruthy();
    expect(screen.getAllByTestId("glance-row")).toHaveLength(2);
    expect(screen.queryByTestId("checks-glance-empty")).toBeNull();
  });

  it("renders the dashboard unchanged without a filter", () => {
    filterState.checksPages = [
      { data: [makeCheck("c1", "Alpha"), makeCheck("c2", "Beta"), makeCheck("c3", "Gamma")] },
    ];
    render(<OrgDashboardPage org="acme" />);

    expect(screen.queryByTestId("dashboard-no-match")).toBeNull();
    expect(screen.queryByTestId("dashboard-filtered-badge")).toBeNull();
    expect(screen.getByTestId("overall-status-banner")).toBeTruthy();
    expect(within(screen.getByTestId("kpi-tile-monitored")).getByText("3")).toBeTruthy();
    expect(screen.getAllByTestId("glance-row")).toHaveLength(3);
  });
});
