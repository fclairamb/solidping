/**
 * @vitest-environment jsdom
 *
 * Issue 1750: the selection bar's "Disable" and "Enable". The hooks are the
 * real ones over a stubbed apiFetch, so the requests are asserted as sent.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

const mocks = vi.hoisted(() => ({
  apiFetch: vi.fn(),
  toast: { success: vi.fn(), error: vi.fn() },
}));

vi.mock("@/api/client", async () => ({
  ...(await vi.importActual<typeof import("@/api/client")>("@/api/client")),
  apiFetch: mocks.apiFetch,
}));
vi.mock("sonner", () => ({ toast: mocks.toast }));

import "@/i18n";
import { SetEnabledBulkDialog } from "./set-enabled-bulk";

interface PatchBody {
  checkUids: string[];
  changes: Record<string, unknown>;
  dryRun?: boolean;
}

type Skip = { uid: string; slug?: string; reason: string; message?: string };

const patches = () =>
  mocks.apiFetch.mock.calls
    .filter(([, init]) => init?.method === "PATCH")
    .map(([, init]) => JSON.parse(init.body as string) as PatchBody);
const applied = () => patches().filter((body) => !body.dryRun);
const incidentRequests = () =>
  mocks.apiFetch.mock.calls.map(([path]) => path as string).filter((path) => path.includes("/incidents?"));

/** Stubs the bulk PATCH and the incidents list. `applySkipped` only shows up on the real run. */
function stubApi({
  skipped = [],
  applySkipped = [],
  incidents = [],
}: {
  skipped?: Skip[];
  applySkipped?: Skip[];
  incidents?: { uid: string; checkUid: string; source?: string }[];
} = {}) {
  mocks.apiFetch.mockImplementation(async (path: string, init?: { method?: string; body?: string }) => {
    if (init?.method === "PATCH") {
      const body = JSON.parse(init.body ?? "") as PatchBody;
      const out = [...skipped, ...(body.dryRun ? [] : applySkipped)].filter((s) => body.checkUids.includes(s.uid));
      return {
        dryRun: !!body.dryRun,
        data: body.checkUids.filter((uid) => !out.some((s) => s.uid === uid)).map((uid) => ({ uid })),
        skipped: out,
      };
    }
    const asked = new URLSearchParams(path.split("?")[1]).get("checkUid")?.split(",") ?? [];
    return { data: incidents.filter((incident) => asked.includes(incident.checkUid)) };
  });
}

function renderDialog({
  enabled = false,
  checkUids = ["c1", "c2"],
  alreadyCount = 0,
}: { enabled?: boolean; checkUids?: string[]; alreadyCount?: number } = {}) {
  const onApplied = vi.fn();
  const onOpenChange = vi.fn();
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <SetEnabledBulkDialog
        org="acme"
        enabled={enabled}
        checkUids={checkUids}
        alreadyCount={alreadyCount}
        open
        onOpenChange={onOpenChange}
        onApplied={onApplied}
      />
    </QueryClientProvider>,
  );
  return { onApplied, onOpenChange };
}

beforeEach(() => {
  vi.clearAllMocks();
});
afterEach(cleanup);

describe("SetEnabledBulkDialog", () => {
  it("disables the checks, without asking about incidents when none is open", async () => {
    stubApi();
    const { onApplied, onOpenChange } = renderDialog({ alreadyCount: 1 });

    const summary = await screen.findByTestId("checks-bulk-disable-summary");
    expect(summary.textContent).toBe("2 checks will be disabled. 1 is already disabled.");
    expect(screen.queryByTestId("checks-bulk-disable-incidents")).toBeNull();
    expect(applied()).toEqual([]);

    fireEvent.click(screen.getByTestId("checks-bulk-disable-confirm"));
    await waitFor(() => expect(onApplied).toHaveBeenCalled());
    expect(applied()).toEqual([{ checkUids: ["c1", "c2"], changes: { enabled: false } }]);
    expect(onOpenChange).toHaveBeenCalledWith(false);
    expect(mocks.toast.success).toHaveBeenCalledWith("2 checks disabled");
    expect(mocks.toast.error).not.toHaveBeenCalled();
  });

  it("resolves the open incidents by default, and not when unticked", async () => {
    stubApi({ incidents: [{ uid: "i1", checkUid: "c1" }] });
    renderDialog();

    expect((await screen.findByTestId("checks-bulk-disable-incidents")).textContent).toContain("1 incident is open");
    fireEvent.click(screen.getByTestId("checks-bulk-disable-confirm"));
    await waitFor(() => expect(applied()).toHaveLength(1));
    expect(applied()[0].changes).toEqual({ enabled: false, resolveOpenIncidents: true });

    cleanup();
    vi.clearAllMocks();
    renderDialog();
    fireEvent.click(await screen.findByTestId("checks-bulk-disable-resolve-checkbox"));
    fireEvent.click(screen.getByTestId("checks-bulk-disable-confirm"));
    await waitFor(() => expect(applied()).toHaveLength(1));
    expect(applied()[0].changes).toEqual({ enabled: false });
  });

  it("ignores the incidents the change would not resolve: declared ones, and those of skipped checks", async () => {
    stubApi({
      skipped: [{ uid: "c2", slug: "acme-api", reason: "read_only" }],
      incidents: [
        { uid: "i1", checkUid: "c1", source: "declared" },
        { uid: "i2", checkUid: "c2" },
      ],
    });
    renderDialog();
    await screen.findByTestId("checks-bulk-disable-summary");
    expect(incidentRequests()).toHaveLength(1);
    expect(screen.queryByTestId("checks-bulk-disable-incidents")).toBeNull();
  });

  it("lists the skipped checks with the reason, and sends only the others", async () => {
    stubApi({
      skipped: [
        { uid: "c2", slug: "acme-api", reason: "read_only" },
        { uid: "c3", slug: "acme-tpl", reason: "rejected", message: "a check template never runs" },
      ],
    });
    renderDialog({ enabled: true, checkUids: ["c1", "c2", "c3"] });

    await screen.findByTestId("checks-bulk-enable-skipped");
    expect(screen.getAllByTestId("checks-bulk-enable-skipped-item").map((item) => item.textContent)).toEqual([
      "acme-api: read-only in the demo",
      "acme-tpl: a check template never runs",
    ]);
    fireEvent.click(screen.getByTestId("checks-bulk-enable-confirm"));
    await waitFor(() => expect(applied()).toEqual([{ checkUids: ["c1"], changes: { enabled: true } }]));
    // Enabling resolves nothing, so it never asks for the incidents.
    expect(incidentRequests()).toEqual([]);
  });

  it("reports a check only skipped on the real run", async () => {
    stubApi({ applySkipped: [{ uid: "c2", slug: "acme-api", reason: "not_found" }] });
    renderDialog({ enabled: true });
    await screen.findByTestId("checks-bulk-enable-summary");
    fireEvent.click(screen.getByTestId("checks-bulk-enable-confirm"));
    await waitFor(() => expect(mocks.toast.success).toHaveBeenCalledWith("1 check enabled"));
    expect(mocks.toast.error).toHaveBeenCalledWith("1 check was left untouched", {
      description: "acme-api: not found",
    });
  });

  it("asks for the incidents by 100 checks, the most the filter accepts", async () => {
    stubApi({ incidents: [{ uid: "i1", checkUid: "c0" }, { uid: "i2", checkUid: "c149" }] });
    renderDialog({ checkUids: Array.from({ length: 150 }, (_, i) => `c${i}`) });
    expect((await screen.findByTestId("checks-bulk-disable-incidents")).textContent).toContain("2 incidents are open");
    expect(incidentRequests()).toHaveLength(2);
  });

  it("cannot confirm when the dry run fails", async () => {
    mocks.apiFetch.mockRejectedValue(new Error("boom"));
    renderDialog({ enabled: true });
    await screen.findByTestId("checks-bulk-enable-error");
    expect(screen.getByTestId("checks-bulk-enable-confirm").hasAttribute("disabled")).toBe(true);
  });
});
