/**
 * @vitest-environment jsdom
 *
 * The bug report lists the console errors of the page. The screenshot capture
 * fetches every image of the page, and a fetch that fails there (a
 * cross-origin avatar, a browser extension wrapping window.fetch) logs an
 * error of its own: it must not end up in the report as if the page had
 * thrown it.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, renderHook } from "@testing-library/react";

const mocks = vi.hoisted(() => ({ toBlob: vi.fn() }));

vi.mock("html-to-image", () => ({ toBlob: mocks.toBlob }));
vi.mock("@/api/client", () => ({ getToken: () => "test-token" }));

const { installErrorCollector } = await import("./errorCollector");
const { useFeedback } = await import("./useFeedback");

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  mocks.toBlob.mockReset();
});

describe("useFeedback", () => {
  it("reports the console errors seen before the capture, not those of the capture", async () => {
    installErrorCollector();
    const silence = vi
      .spyOn(console, "warn")
      .mockImplementation(() => undefined);
    console.error("page error before the report");

    mocks.toBlob.mockImplementation(async () => {
      console.error("Fetch error: TypeError: Failed to fetch");
      return new Blob(["png"], { type: "image/png" });
    });
    const fetchMock = vi.fn(async () => new Response(null, { status: 201 }));
    vi.stubGlobal("fetch", fetchMock);

    const { result } = renderHook(() =>
      useFeedback({ enabled: true, org: "acme" }),
    );
    await act(async () => {
      await result.current.open();
    });
    expect(mocks.toBlob).toHaveBeenCalledOnce();

    await act(async () => {
      await result.current.submit({
        comment: "",
        screenshot: result.current.screenshot,
      });
    });

    expect(fetchMock).toHaveBeenCalledOnce();
    const [, init] = fetchMock.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ];
    const context = JSON.parse(
      (init.body as FormData).get("context") as string,
    );
    expect(context.recentErrors).toContain("page error before the report");
    expect(context.recentErrors).not.toContain(
      "Fetch error: TypeError: Failed to fetch",
    );
    silence.mockRestore();
  });
});
