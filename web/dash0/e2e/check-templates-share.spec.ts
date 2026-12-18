import { test, expect, API_BASE, uniqueStamp, type Page } from "./fixtures";

// Sharing check templates (spec 2026-12-17-32): a template set to "link" is
// added from its address alone, signed out, through login; another instance
// is reached by sending the browser there with the document URL; a pasted
// document opens the review step. No CSP violation anywhere.

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  const body = await resp.json();
  return body.accessToken;
}

/** Records every CSP violation of the tab, to assert none at the end. */
async function recordCSPViolations(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const store: string[] = [];
    (window as unknown as { __cspViolations: string[] }).__cspViolations = store;
    document.addEventListener("securitypolicyviolation", (event) => {
      store.push(`${event.effectiveDirective} ${event.blockedURI}`);
    });
  });
}

async function cspViolations(page: Page): Promise<string[]> {
  return page.evaluate(() => (window as unknown as { __cspViolations?: string[] }).__cspViolations ?? []);
}

/** A template of the test org, made from an http check, through the API. */
async function makeTemplate(
  page: Page,
  headers: Record<string, string>,
  stamp: string,
  cleanup: string[],
): Promise<{ uid: string; slug: string }> {
  const source = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
    headers,
    data: {
      type: "http",
      name: `Share source ${stamp}`,
      slug: `share-src-${stamp}`,
      config: { url: `https://example.com/share-${stamp}` },
      period: "00:05:00",
    },
  });
  expect(source.status()).toBe(201);
  const sourceBody: { uid: string } = await source.json();
  cleanup.push(sourceBody.uid);

  const slug = `share-tmpl-${stamp}`;
  const tmpl = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks/${sourceBody.uid}/template`, {
    headers,
    data: { slug, name: `Shared template ${stamp}`, description: `Monitor it like this ${stamp}` },
  });
  expect(tmpl.status()).toBe(201);
  const tmplBody: { uid: string } = await tmpl.json();
  cleanup.push(tmplBody.uid);

  return { uid: tmplBody.uid, slug };
}

async function deleteAll(page: Page, headers: Record<string, string>, uids: string[]): Promise<void> {
  for (const uid of uids.reverse()) {
    await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, { headers });
  }
}

test.describe("Share check templates", () => {
  test("share by link, add it signed out, see where the check comes from", async ({
    authenticatedPage,
    browser,
  }) => {
    const page = authenticatedPage;
    await recordCSPViolations(page);
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}` };
    const stamp = uniqueStamp();
    const cleanup: string[] = [];

    try {
      const tmpl = await makeTemplate(page, headers, stamp, cleanup);
      const ref = `test/${tmpl.slug}`;

      // Private: the public read is a 404 (positive control below).
      const before = await page.request.get(`${API_BASE}/api/v1/orgs/test/check-templates/${tmpl.slug}`);
      expect(before.status()).toBe(404);

      // Share it from the template page: the preview first, then the link.
      await page.goto(`orgs/test/checks/${tmpl.uid}`);
      await expect(page.getByTestId("check-template-share")).toBeVisible({ timeout: 10000 });
      await page.getByTestId("check-template-visibility-link").check();
      await expect(page.getByTestId("check-template-share-preview")).toContainText(`"ref": "${ref}"`, {
        timeout: 10000,
      });
      await page.getByTestId("check-template-visibility-save").click();
      await expect(page.getByTestId("check-template-share-link")).toContainText(`/d/add?template=${ref}`, {
        timeout: 10000,
      });
      await expect(page.getByTestId("check-template-share-markdown")).toContainText("[Add to SolidPing](");

      const after = await page.request.get(`${API_BASE}/api/v1/orgs/test/check-templates/${tmpl.slug}`);
      expect(after.status()).toBe(200);
      expect(await cspViolations(page)).toEqual([]);

      // A signed-out visitor opens the link.
      const visitorContext = await browser.newContext();
      const visitor = await visitorContext.newPage();
      await recordCSPViolations(visitor);
      try {
        await visitor.goto(`add?template=${ref}`);
        await expect(visitor.getByTestId("add-template-name")).toContainText(`Shared template ${stamp}`, {
          timeout: 15000,
        });
        await expect(visitor.getByTestId("add-template-type")).toHaveText("http");
        await expect(visitor.getByTestId("add-template-own-instance")).toBeVisible();
        await visitor.getByTestId("add-template-here-link").click();

        await expect(visitor.getByTestId("login-title")).toBeVisible({ timeout: 15000 });
        await visitor.getByTestId("login-email").fill("test@test.com");
        await visitor.getByTestId("login-password").fill("test");
        await visitor.getByTestId("login-submit").click();
        await visitor.getByTestId("org-picker-test").click();

        // The prefilled form, type locked.
        await expect(visitor.getByTestId("check-from-template-inputs")).toBeVisible({ timeout: 15000 });
        expect(visitor.url()).toContain("/orgs/test/checks/new");
        await expect(visitor.getByTestId("check-type-select")).toBeDisabled();
        await visitor.getByTestId("check-name-input").fill(`From shared ${stamp}`);
        await visitor.getByTestId("check-submit-button").click();

        await visitor.waitForURL(/\/checks\/[0-9a-f-]{36}(\?.*)?$/, { timeout: 15000 });
        const createdUid = visitor.url().match(/\/checks\/([0-9a-f-]{36})/)?.[1];
        expect(createdUid).toBeTruthy();
        cleanup.push(createdUid!);
        await expect(visitor.getByTestId("check-template-source")).toContainText(ref);
        expect(await cspViolations(visitor)).toEqual([]);
      } finally {
        await visitorContext.close();
      }

      // An invalid template value forwards nothing.
      await page.goto("add?template=javascript:alert(1)");
      await expect(page.getByTestId("add-template-invalid")).toBeVisible({ timeout: 10000 });
    } finally {
      await deleteAll(page, headers, cleanup);
    }
  });

  test("add to my own SolidPing sends the browser to the typed instance", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await recordCSPViolations(page);
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}` };
    const stamp = uniqueStamp();
    const cleanup: string[] = [];

    try {
      const tmpl = await makeTemplate(page, headers, stamp, cleanup);
      const put = await page.request.put(
        `${API_BASE}/api/v1/orgs/test/checks/${tmpl.uid}/template/visibility`,
        { headers, data: { visibility: "link" } },
      );
      expect(put.status()).toBe(200);

      // The reader's own instance, stood in for by a route that answers.
      const ownInstance = "http://localhost:4999";
      await page.route(`${ownInstance}/**`, (route) =>
        route.fulfill({ status: 200, contentType: "text/html", body: "<html><body>own instance</body></html>" }),
      );

      await page.goto(`add?template=test/${tmpl.slug}`);
      await expect(page.getByTestId("add-template-card")).toBeVisible({ timeout: 15000 });

      // A public plain-http address is refused (positive control below).
      await page.getByTestId("add-template-instance-input").fill("http://example.com");
      await expect(page.getByTestId("add-template-instance-error")).toBeVisible();
      await expect(page.getByTestId("add-template-continue")).toBeDisabled();
      expect(await cspViolations(page)).toEqual([]);

      await page.getByTestId("add-template-instance-input").fill(`${ownInstance}/d/`);
      await expect(page.getByTestId("add-template-instance-host")).toContainText("localhost:4999");
      await page.getByTestId("add-template-continue").click();

      await page.waitForURL(`${ownInstance}/**`, { timeout: 10000 });
      const target = new URL(page.url());
      expect(target.origin).toBe(ownInstance);
      expect(target.pathname).toBe("/d/add");
      expect(target.searchParams.get("template")).toBe(
        `${API_BASE}/api/v1/orgs/test/check-templates/${tmpl.slug}`,
      );
    } finally {
      await deleteAll(page, headers, cleanup);
    }
  });

  test("a pasted document opens the review step", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await recordCSPViolations(page);
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}` };
    const stamp = uniqueStamp();
    const cleanup: string[] = [];

    try {
      const tmpl = await makeTemplate(page, headers, stamp, cleanup);
      const download = await page.request.get(
        `${API_BASE}/api/v1/orgs/test/checks/${tmpl.uid}/template/document`,
        { headers },
      );
      expect(download.status()).toBe(200);
      expect(download.headers()["content-disposition"]).toContain(`${tmpl.slug}.template.json`);
      const document = await download.text();

      await page.goto("orgs/test/checks/new");
      // The URL panel is folded under its toggle until asked for (#1616).
      await expect(page.getByTestId("check-template-from-url")).toHaveCount(0);
      await page.getByTestId("check-new-from-url-toggle").click({ timeout: 15000 });
      await expect(page.getByTestId("check-template-from-url")).toBeVisible();
      await page.getByTestId("check-template-paste").fill(document);
      await page.getByTestId("check-template-paste-submit").click();

      await expect(page.getByTestId("check-from-template-review")).toBeVisible({ timeout: 15000 });
      await expect(page.getByTestId("check-from-template-copied-once")).toBeVisible();
      await expect(page.getByTestId("check-type-select")).toBeDisabled();
      await page.getByTestId("check-name-input").fill(`From pasted ${stamp}`);
      await page.getByTestId("check-submit-button").click();

      await page.waitForURL(/\/checks\/[0-9a-f-]{36}(\?.*)?$/, { timeout: 15000 });
      const createdUid = page.url().match(/\/checks\/([0-9a-f-]{36})/)?.[1];
      expect(createdUid).toBeTruthy();
      cleanup.push(createdUid!);
      await expect(page.getByTestId("check-template-source")).toContainText("document");
      expect(await cspViolations(page)).toEqual([]);
    } finally {
      await deleteAll(page, headers, cleanup);
    }
  });
});
