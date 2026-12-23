/**
 * @vitest-environment jsdom
 *
 * Saving a status page with a slug the server rejects (400 VALIDATION_ERROR
 * with a `slug` field) used to let the ApiError escape the form's submit
 * handler as an unhandled rejection: no toast, no inline error. The form must
 * now catch it and show the server's message under the slug field.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import "@/i18n";
import { ApiError } from "@/api/client";
import type { StatusPage } from "@/api/hooks";
import { StatusPageForm } from "./status-page-form";

const toastError = vi.hoisted(() => vi.fn());
vi.mock("sonner", () => ({ toast: { error: toastError, success: vi.fn() } }));

// jsdom has no ResizeObserver; the Radix Select inside the form measures itself.
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const page = {
  uid: "00000000-0000-0000-0000-000000000001",
  name: "Acme status",
  slug: "acme-status",
  visibility: "public",
  isDefault: false,
  enabled: true,
} as unknown as StatusPage;

function renderEdit(onSubmit: () => Promise<void>) {
  render(
    <StatusPageForm mode="edit" initialData={page} isPending={false} onSubmit={onSubmit} onCancel={() => {}} />
  );
  fireEvent.submit(screen.getByTestId("status-page-slug-input").closest("form")!);
}

describe("StatusPageForm toggles", () => {
  it("resolves every switch by its visible label", () => {
    // Each toggle's Label htmlFor-links its Switch, so the accessible name
    // matches the visible label exactly (e2e does the same by role + name).
    render(
      <StatusPageForm mode="edit" initialData={page} isPending={false} onSubmit={vi.fn()} onCancel={() => {}} />
    );
    expect(screen.getByRole("switch", { name: "Default Status Page" })).toBeTruthy();
    expect(screen.getByRole("switch", { name: "Enabled" })).toBeTruthy();
    expect(screen.getByRole("switch", { name: "Show Availability" })).toBeTruthy();
    expect(screen.getByRole("switch", { name: "Show Response Time" })).toBeTruthy();
  });
});

describe("StatusPageForm submit errors", () => {
  it("shows the server's slug message inline and toasts, without rethrowing", async () => {
    const msg = "Slug must start with a lowercase letter";
    const onSubmit = vi.fn().mockRejectedValue(
      new ApiError("Invalid slug format", "VALIDATION_ERROR", undefined, 400, undefined, [
        { name: "slug", message: msg },
      ])
    );
    renderEdit(onSubmit);

    expect(await screen.findByTestId("status-page-slug-error")).toHaveProperty("textContent", msg);
    expect(toastError).toHaveBeenCalledWith("Invalid slug format");

    // Editing the slug clears the stale server message.
    fireEvent.change(screen.getByTestId("status-page-slug-input"), { target: { value: "acme-two" } });
    expect(screen.queryByTestId("status-page-slug-error")).toBeNull();
  });

  it("toasts a generic message for a non-API failure", async () => {
    renderEdit(vi.fn().mockRejectedValue(new Error("network down")));
    await waitFor(() => expect(toastError).toHaveBeenCalledTimes(1));
    expect(screen.queryByTestId("status-page-slug-error")).toBeNull();
  });

  it("stays silent on a refused demo write (client.ts already toasted)", async () => {
    renderEdit(vi.fn().mockRejectedValue(new ApiError("Read only", "DEMO_READ_ONLY", undefined, 403)));
    await new Promise((r) => setTimeout(r, 0));
    expect(toastError).not.toHaveBeenCalled();
  });
});

describe("StatusPageForm visibility switches (issue #1593)", () => {
  type Submitted = {
    settings?: {
      subscriptions?: { hidden?: boolean };
      recentUpdates?: { hidden?: boolean };
      pastIncidents?: { hidden?: boolean };
    };
  };

  it("defaults both switches to shown and sends nothing on create", async () => {
    const onSubmit = vi.fn().mockResolvedValue(undefined);
    render(
      <StatusPageForm
        mode="create"
        isPending={false}
        onSubmit={onSubmit}
        onCancel={() => {}}
      />,
    );

    expect(screen.getByTestId("show-recent-updates-switch").getAttribute("data-state")).toBe("checked");
    expect(screen.getByTestId("show-past-incidents-switch").getAttribute("data-state")).toBe("checked");

    fireEvent.submit(screen.getByTestId("status-page-slug-input").closest("form")!);
    await waitFor(() => expect(onSubmit).toHaveBeenCalled());
    expect((onSubmit.mock.calls[0]?.[0] as Submitted).settings).toBeUndefined();
  });

  it("sends only the hidden sections on create", async () => {
    const onSubmit = vi.fn().mockResolvedValue(undefined);
    render(
      <StatusPageForm
        mode="create"
        isPending={false}
        onSubmit={onSubmit}
        onCancel={() => {}}
      />,
    );

    fireEvent.click(screen.getByTestId("show-past-incidents-switch"));
    fireEvent.submit(screen.getByTestId("status-page-slug-input").closest("form")!);

    await waitFor(() => expect(onSubmit).toHaveBeenCalled());
    const settings = (onSubmit.mock.calls[0]?.[0] as Submitted).settings;
    expect(settings).toEqual({ pastIncidents: { hidden: true } });
  });

  it("initializes hidden sections from the page and round-trips them on edit", async () => {
    const hiddenPage = {
      ...page,
      settings: {
        recentUpdates: { hidden: true },
        pastIncidents: { hidden: true },
      },
    } as unknown as StatusPage;
    const onSubmit = vi.fn().mockResolvedValue(undefined);
    render(
      <StatusPageForm
        mode="edit"
        initialData={hiddenPage}
        isPending={false}
        onSubmit={onSubmit}
        onCancel={() => {}}
      />,
    );

    const recent = screen.getByTestId("show-recent-updates-switch");
    const past = screen.getByTestId("show-past-incidents-switch");
    expect(recent.getAttribute("data-state")).toBe("unchecked");
    expect(past.getAttribute("data-state")).toBe("unchecked");

    // Show recent updates again; keep past incidents hidden.
    fireEvent.click(recent);
    fireEvent.submit(screen.getByTestId("status-page-slug-input").closest("form")!);

    await waitFor(() => expect(onSubmit).toHaveBeenCalled());
    const settings = (onSubmit.mock.calls[0]?.[0] as Submitted).settings;
    expect(settings?.recentUpdates).toEqual({ hidden: false });
    expect(settings?.pastIncidents).toEqual({ hidden: true });
    expect(settings?.subscriptions).toEqual({ hidden: false });
  });
});
