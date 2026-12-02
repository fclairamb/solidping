import { deflateSync } from "node:zlib";
import {
  test,
  expect,
  API_BASE,
  disableHttpCache,
  type Page,
  STATUS_BASE,
} from "./fixtures";

// End-to-end proof that spec 2026-08-22-03 is a refactor and not a regression.
//
// Branding moved out of three `status_pages` columns into the page's `settings`
// JSON, and the unsigned public route stopped asking "is this the current asset
// of a live, enabled page?" in favour of the file's own attachment topic. None
// of that is visible from here — which is the point. What this test asserts is
// the operator-visible loop that has to keep working across the move:
//
//   upload a logo → it renders on the public status page → clear it → it is gone.
//
// It deliberately drives the real upload endpoint and the real public route,
// because the two halves of the change meet exactly there: an upload that
// forgot to set the topic would store the blob fine, return a URL fine, and
// 404 on the page.

// A 1x1 transparent PNG. Self-contained, so nothing here needs network access.
const PNG_BYTES = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
  "base64",
);

async function createStatusPage(page: Page, suffix: string): Promise<string> {
  await page.goto(`orgs/test/status-pages/new`);

  const slug = `e2e-brand-${suffix}`.slice(0, 40);
  const nameInput = page.locator("#name");
  await expect(nameInput).toBeVisible({ timeout: 30000 });
  await nameInput.fill(`e2e-branding-${suffix}`);
  await page.locator("#slug").fill(slug);

  const create = page.getByRole("button", { name: "Create Status Page" });
  await expect(create).toBeEnabled();
  await create.click();

  // NOT just /status-pages/[^/]+$ — that also matches the /new form we are
  // standing on, so the wait would return before the page even exists.
  await page.waitForURL(
    (url) =>
      /\/status-pages\/[^/]+$/.test(url.pathname) &&
      !url.pathname.endsWith("/new"),
    { timeout: 45000 },
  );

  return slug;
}

test.describe("Status page branding", () => {
  // Creating a page, uploading a blob and round-tripping it through the public
  // renderer is well past the 30 s default.
  test.describe.configure({ timeout: 120_000 });

  test("uploads a logo, serves it on the public page, and un-publishes it on clear", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const suffix = Date.now().toString().slice(-9);
    const slug = await createStatusPage(page, suffix);

    const pageUid = new URL(page.url()).pathname.split("/").pop() ?? "";
    expect(pageUid).not.toBe("");

    await page.goto(`orgs/test/status-pages/${pageUid}/edit`);
    await expect(page.getByTestId("status-page-branding-card")).toBeVisible({
      timeout: 30000,
    });

    // --- Control: no logo yet, so the public page wears the SolidPing mark. --
    const publicPage = await page.context().newPage();
    // This tab re-reads the public page after each dashboard save; the
    // endpoint's public, max-age=60 directive would otherwise pin it to the
    // pre-upload body for the whole test. See disableHttpCache.
    await disableHttpCache(publicPage);
    await publicPage.goto(`${API_BASE}${STATUS_BASE}/test/${slug}`);
    await expect(publicPage.locator(".sp-logo").first()).toBeVisible({
      timeout: 30000,
    });
    await expect(publicPage.getByTestId("status-page-logo")).toHaveCount(0);

    // --- Upload. ---------------------------------------------------------
    await page.getByTestId("status-page-asset-input-logo").setInputFiles({
      name: "logo.png",
      mimeType: "image/png",
      buffer: PNG_BYTES,
    });

    const preview = page.getByTestId("status-page-asset-preview-logo");
    await expect(preview).toBeVisible({ timeout: 30000 });

    // The URL shape is part of the contract this refactor promised not to
    // change, so it is asserted rather than merely followed.
    await expect(preview).toHaveAttribute(
      "src",
      /\/pub\/status-page-assets\//,
      { timeout: 30000 },
    );

    const assetUrl = await preview.getAttribute("src");
    expect(assetUrl).toBeTruthy();

    // --- It renders on the public page. ----------------------------------
    await publicPage.reload();

    const uploadedLogo = publicPage.getByTestId("status-page-logo");
    await expect(uploadedLogo).toBeVisible({ timeout: 30000 });
    await expect(uploadedLogo).toHaveAttribute("src", assetUrl!, {
      timeout: 30000,
    });

    // ...and the bytes are really served, unsigned, by the public route. A
    // logo that renders as a broken <img> would still satisfy the attribute
    // assertion above.
    const served = await publicPage.request.get(`${API_BASE}${assetUrl}`);
    expect(served.status()).toBe(200);
    expect(served.headers()["content-type"]).toContain("image/png");
    expect(served.headers()["x-content-type-options"]).toBe("nosniff");

    // --- Clear: the blob must stop being publicly reachable. --------------
    await page.getByTestId("status-page-asset-remove-logo").click();
    await expect(preview).toHaveCount(0, { timeout: 30000 });

    const afterClear = await publicPage.request.get(`${API_BASE}${assetUrl}`);
    expect(afterClear.status()).toBe(404);

    await publicPage.reload();
    await expect(publicPage.locator(".sp-logo").first()).toBeVisible({
      timeout: 30000,
    });
    await expect(publicPage.getByTestId("status-page-logo")).toHaveCount(0);

    await publicPage.close();
  });
});

// A valid RGB PNG of roughly 3 MB: low-entropy noise (4 random bits per
// channel) keeps it decodable by the browser but incompressible enough to
// exceed the 1 MB logo cap.
function bigPng(side: number): Buffer {
  const crcTable = Array.from({ length: 256 }, (_, n) => {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    return c >>> 0;
  });
  const crc = (buf: Buffer) => {
    let c = 0xffffffff;
    for (const b of buf) c = crcTable[(c ^ b) & 0xff] ^ (c >>> 8);
    return (c ^ 0xffffffff) >>> 0;
  };
  const chunk = (type: string, data: Buffer) => {
    const body = Buffer.concat([Buffer.from(type), data]);
    const out = Buffer.alloc(body.length + 8);
    out.writeUInt32BE(data.length, 0);
    body.copy(out, 4);
    out.writeUInt32BE(crc(body), body.length + 4);
    return out;
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(side, 0);
  ihdr.writeUInt32BE(side, 4);
  ihdr[8] = 8;
  ihdr[9] = 2;
  const row = side * 3 + 1;
  const raw = Buffer.alloc(row * side);
  for (let y = 0; y < side; y++) {
    for (let i = 1; i < row; i++) {
      raw[y * row + i] = Math.floor(Math.random() * 16) * 17;
    }
  }
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", ihdr),
    chunk("IDAT", deflateSync(raw, { level: 1 })),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}

test.describe("Status page branding pre-check", () => {
  test.describe.configure({ timeout: 120_000 });

  test("downscales an oversized PNG in the browser and uploads it", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await createStatusPage(page, Date.now().toString().slice(-9));
    const pageUid = new URL(page.url()).pathname.split("/").pop() ?? "";
    await page.goto(`orgs/test/status-pages/${pageUid}/edit`);
    await expect(page.getByTestId("status-page-branding-card")).toBeVisible({
      timeout: 30000,
    });

    const png = bigPng(1600);
    expect(png.length).toBeGreaterThan(1 << 20);

    await page.getByTestId("status-page-asset-input-logo").setInputFiles({
      name: "big-logo.png",
      mimeType: "image/png",
      buffer: png,
    });

    await expect(
      page.getByTestId("status-page-asset-preview-logo"),
    ).toBeVisible({ timeout: 60000 });
    await expect(page.getByTestId("status-page-asset-error-logo")).toHaveCount(
      0,
    );
  });
});
