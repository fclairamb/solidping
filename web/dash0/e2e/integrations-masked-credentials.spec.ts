import { test, expect, API_BASE, uniqueStamp, type Page } from "./fixtures";

// Spec 2026-12-18-13: a webhook URL (and a header value, a signing secret) is
// a credential. Every member reads the integration, but only an admin gets
// the stored values: everybody else gets the scheme and host, shown as
// read-only text with a note.
const HOOK_URL = "https://acme.example/hook/credential-path?token=credential-query";

test.describe("Integration credentials are masked below admin", () => {
  const password = "Strong-Pass-123!";

  interface Session {
    accessToken: string;
    refreshToken?: string;
    expiresIn?: number;
  }

  async function seedUser(page: Page, email: string): Promise<void> {
    const resp = await page.request.post(`${API_BASE}/api/v1/test/users`, {
      data: { email, password, name: email },
    });
    if (resp.status() !== 201) {
      test.skip(
        true,
        `test user-seed endpoint unavailable (server not in SP_RUNMODE=test?): ${resp.status()}`,
      );
    }
  }

  async function login(page: Page, email: string, org?: string): Promise<Session> {
    const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: org ? { org, email, password } : { email, password },
    });
    expect(resp.status()).toBe(200);
    return (await resp.json()) as Session;
  }

  // seedOrg creates an owner, their org, one webhook integration in it and a
  // `viewer` member, and returns what the tests need.
  async function seedOrg(page: Page) {
    const stamp = uniqueStamp();
    const ownerEmail = `integ-mask-owner-${stamp}@unknown.example`;
    const memberEmail = `integ-mask-viewer-${stamp}@unknown.example`;
    await seedUser(page, ownerEmail);
    await seedUser(page, memberEmail);

    const ownerLogin = await login(page, ownerEmail);
    const orgSlug = `imask-${stamp}`;
    const orgResp = await page.request.post(`${API_BASE}/api/v1/orgs`, {
      headers: { Authorization: `Bearer ${ownerLogin.accessToken}` },
      data: { name: `Integ Mask ${stamp}`, slug: orgSlug },
    });
    expect(orgResp.status()).toBe(201);
    const ownerAuth = {
      Authorization: `Bearer ${((await orgResp.json()) as { accessToken: string }).accessToken}`,
    };

    const integrationResp = await page.request.post(
      `${API_BASE}/api/v1/orgs/${orgSlug}/integrations`,
      {
        headers: ownerAuth,
        data: {
          type: "webhook",
          name: `Mask Hook ${stamp}`,
          settings: {
            url: HOOK_URL,
            headers: { Authorization: "Bearer header-credential" },
          },
        },
      },
    );
    expect(integrationResp.status()).toBe(201);
    const integrationUid = ((await integrationResp.json()) as { uid: string }).uid;

    const addResp = await page.request.post(`${API_BASE}/api/v1/orgs/${orgSlug}/members`, {
      headers: ownerAuth,
      data: { email: memberEmail, role: "viewer" },
    });
    expect(addResp.status()).toBe(201);

    return { orgSlug, integrationUid, ownerEmail, memberEmail };
  }

  async function useSession(page: Page, session: Session, slug: string) {
    await page.addInitScript(
      ({ accessToken, refreshToken, expiresIn, slug }) => {
        localStorage.setItem("solidping_session_token", accessToken as string);
        if (refreshToken) {
          localStorage.setItem("solidping_refresh_token", refreshToken as string);
        }
        if (expiresIn) {
          localStorage.setItem(
            "solidping_expires_at",
            String(Date.now() + Number(expiresIn) * 1000),
          );
          localStorage.setItem("solidping_expires_in", String(expiresIn));
        }
        localStorage.setItem("solidping_org", slug as string);
      },
      {
        accessToken: session.accessToken,
        refreshToken: session.refreshToken ?? "",
        expiresIn: session.expiresIn ?? 0,
        slug,
      },
    );
  }

  test("a viewer sees the webhook URL masked and read-only", async ({ page }) => {
    const { orgSlug, integrationUid, memberEmail } = await seedOrg(page);
    const session = await login(page, memberEmail, orgSlug);

    const auth = { Authorization: `Bearer ${session.accessToken}` };
    const read = await page.request.get(
      `${API_BASE}/api/v1/orgs/${orgSlug}/integrations/${integrationUid}`,
      { headers: auth },
    );
    expect(read.status()).toBe(200);
    const body = (await read.json()) as {
      masked?: boolean;
      settings: Record<string, unknown>;
    };
    expect(body.masked).toBe(true);
    expect(body.settings.url).toBe("https://acme.example/…");
    expect(body.settings.headers).toEqual({ Authorization: "…" });
    expect(JSON.stringify(body)).not.toContain("credential");

    await useSession(page, session, orgSlug);
    await page.goto(`orgs/${orgSlug}/integrations/${integrationUid}`);
    await expect(page.getByTestId("integration-masked-note")).toBeVisible({ timeout: 10000 });
    const url = page.getByTestId("ch-url");
    await expect(url).toHaveValue("https://acme.example/…");
    await expect(url).toBeDisabled();
  });

  test("an admin sees the stored webhook URL", async ({ page }) => {
    const { orgSlug, integrationUid, ownerEmail } = await seedOrg(page);
    const session = await login(page, ownerEmail, orgSlug);

    const read = await page.request.get(
      `${API_BASE}/api/v1/orgs/${orgSlug}/integrations/${integrationUid}`,
      { headers: { Authorization: `Bearer ${session.accessToken}` } },
    );
    expect(read.status()).toBe(200);
    const body = (await read.json()) as {
      masked?: boolean;
      settings: Record<string, unknown>;
    };
    expect(body.masked).toBeUndefined();
    expect(body.settings.url).toBe(HOOK_URL);

    await useSession(page, session, orgSlug);
    await page.goto(`orgs/${orgSlug}/integrations/${integrationUid}`);
    const url = page.getByTestId("ch-url");
    await expect(url).toHaveValue(HOOK_URL, { timeout: 10000 });
    await expect(url).toBeEnabled();
    await expect(page.getByTestId("integration-masked-note")).toHaveCount(0);
  });
});
