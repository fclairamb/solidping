import crypto from "node:crypto";
import http from "node:http";
import type { AddressInfo } from "node:net";

import { test, expect, API_BASE, uniqueStamp, type Page } from "./fixtures";

// Spec 2026-12-16-03: an admin turns on audit events on a webhook integration
// from the dashboard, and the receiver gets the org's audit trail, signed, in
// order, with a delivery card that shows failures and offers Retry and Skip.
//
// A receiver on loopback (the test-mode server allows private targets)
// records every delivery under its path, one path per test, and answers 500
// for a path put in failing mode. Each test works in its own fresh org so the
// shared `test` org's activity never reaches its stream.
//
// The side-car sets SP_JOBS_AUDIT_STREAM_SWEEP_INTERVAL=2s (CI does the same)
// instead of the 30 s default, and the engine only reads events older than the
// 5 s settle window, so a delivery takes ~7 s: the waits below are bounded
// polls, not sleeps.

interface Delivery {
  id: string;
  timestamp: string;
  signature: string;
  rawBody: string;
  body: { type: string; timestamp: string; data: Record<string, unknown> };
}

const deliveries = new Map<string, Delivery[]>();
const failing = new Set<string>();
let receiver: http.Server;
let receiverBase = "";

test.beforeAll(async () => {
  receiver = http.createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on("data", (c: Buffer) => chunks.push(c));
    req.on("end", () => {
      const path = req.url ?? "/";
      if (failing.has(path)) {
        res.writeHead(500, { "Content-Type": "text/plain" }).end("receiver down");
        return;
      }
      const rawBody = Buffer.concat(chunks).toString("utf8");
      const list = deliveries.get(path) ?? [];
      list.push({
        id: String(req.headers["webhook-id"] ?? ""),
        timestamp: String(req.headers["webhook-timestamp"] ?? ""),
        signature: String(req.headers["webhook-signature"] ?? ""),
        rawBody,
        body: JSON.parse(rawBody),
      });
      deliveries.set(path, list);
      res.writeHead(204).end();
    });
  });
  await new Promise<void>((resolve) => receiver.listen(0, "127.0.0.1", resolve));
  receiverBase = `http://127.0.0.1:${(receiver.address() as AddressInfo).port}`;
});

test.afterAll(async () => {
  await new Promise<void>((resolve) => receiver.close(() => resolve()));
});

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
    test.skip(true, `test user-seed endpoint unavailable: ${resp.status()}`);
  }
}

async function login(page: Page, email: string, org?: string): Promise<Session> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: org ? { org, email, password } : { email, password },
  });
  expect(resp.status()).toBe(200);
  return (await resp.json()) as Session;
}

/** A fresh org with its owner; returns the owner's org session. */
async function seedOrg(page: Page) {
  const stamp = uniqueStamp();
  const ownerEmail = `audit-stream-owner-${stamp}@unknown.example`;
  await seedUser(page, ownerEmail);
  const first = await login(page, ownerEmail);
  const orgSlug = `astream-${stamp}`;
  const orgResp = await page.request.post(`${API_BASE}/api/v1/orgs`, {
    headers: { Authorization: `Bearer ${first.accessToken}` },
    data: { name: `Audit Stream ${stamp}`, slug: orgSlug },
  });
  expect(orgResp.status()).toBe(201);
  const session = (await orgResp.json()) as Session;
  return { stamp, orgSlug, ownerEmail, session, auth: { Authorization: `Bearer ${session.accessToken}` } };
}

async function useSession(page: Page, session: Session, slug: string) {
  await page.addInitScript(
    ({ accessToken, refreshToken, expiresIn, slug }) => {
      localStorage.setItem("solidping_session_token", accessToken as string);
      if (refreshToken) localStorage.setItem("solidping_refresh_token", refreshToken as string);
      if (expiresIn) {
        localStorage.setItem("solidping_expires_at", String(Date.now() + Number(expiresIn) * 1000));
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

async function createStream(
  page: Page,
  orgSlug: string,
  auth: Record<string, string>,
  path: string,
  categories?: string[],
): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/orgs/${orgSlug}/integrations`, {
    headers: auth,
    data: {
      type: "webhook",
      name: `SIEM ${path}`,
      isDefault: false,
      settings: { url: `${receiverBase}${path}` },
      auditStream: { enabled: true, ...(categories ? { categories } : {}) },
    },
  });
  expect(resp.status()).toBe(201);
  return ((await resp.json()) as { uid: string }).uid;
}

async function invite(page: Page, orgSlug: string, auth: Record<string, string>, email: string) {
  const resp = await page.request.post(`${API_BASE}/api/v1/orgs/${orgSlug}/invitations`, {
    headers: auth,
    data: { email, role: "user", expiresIn: "24h", app: "dash0" },
  });
  expect(resp.status()).toBe(201);
}

async function getIntegration(page: Page, orgSlug: string, auth: Record<string, string>, uid: string) {
  const resp = await page.request.get(`${API_BASE}/api/v1/orgs/${orgSlug}/integrations/${uid}`, {
    headers: auth,
  });
  expect(resp.status()).toBe(200);
  return (await resp.json()) as {
    settings: { signingSecret?: string };
    auditStream?: { status?: { state: string; pendingCount?: number } };
  };
}

const types = (path: string) => (deliveries.get(path) ?? []).map((d) => d.body.type);

/** Standard Webhooks signature check, as a receiver would do it. */
function validSignature(d: Delivery, secret: string): boolean {
  const key = Buffer.from(secret.replace(/^whsec_/, ""), "base64");
  const expected = crypto
    .createHmac("sha256", key)
    .update(`${d.id}.${d.timestamp}.${d.rawBody}`)
    .digest("base64");
  return d.signature.split(" ").some((entry) => entry === `v1,${expected}`);
}

const DELIVERY_TIMEOUT = 30_000;

test.describe("Audit events on a webhook integration", () => {
  test.describe.configure({ timeout: 120_000 });

  test("an admin enables audit events and the receiver gets the trail, signed and in order", async ({
    page,
  }) => {
    const { stamp, orgSlug, session, auth } = await seedOrg(page);
    const path = `/hook/enable-${stamp}`;
    await useSession(page, session, orgSlug);

    await page.goto(`orgs/${orgSlug}/integrations/new?type=webhook`);
    await page.getByTestId("ch-name").fill(`SIEM ${stamp}`);
    await page.getByTestId("ch-url").fill(`${receiverBase}${path}`);
    await page.getByTestId("audit-stream-enabled").click();
    // The default set is pre-checked, the operational families are not.
    await expect(page.getByTestId("audit-stream-category-member")).toHaveAttribute("data-state", "checked");
    await expect(page.getByTestId("audit-stream-category-check")).toHaveAttribute("data-state", "unchecked");
    await page.getByRole("button", { name: /create integration/i }).click();
    await page.waitForURL((url) => /\/integrations\/[0-9a-f-]{36}$/.test(url.pathname));
    const uid = new URL(page.url()).pathname.split("/").pop() as string;
    await expect(page.getByTestId("audit-stream-status")).toBeVisible();

    await invite(page, orgSlug, auth, `audit-invitee-${stamp}@unknown.example`);

    await expect
      .poll(() => types(path), { timeout: DELIVERY_TIMEOUT, intervals: [2000] })
      .toEqual(
        expect.arrayContaining([
          "audit.integration.audit_stream.enabled",
          "audit.member.invited",
        ]),
      );
    const received = types(path);
    expect(received.indexOf("audit.integration.audit_stream.enabled")).toBeLessThan(
      received.indexOf("audit.member.invited"),
    );

    const secret = (await getIntegration(page, orgSlug, auth, uid)).settings.signingSecret;
    expect(secret).toBeTruthy();
    for (const d of deliveries.get(path) ?? []) {
      expect(validSignature(d, secret as string)).toBe(true);
      expect(d.id).toBe(d.body.data.uid);
    }

    // The list marks the integration as streaming.
    await page.goto(`orgs/${orgSlug}/integrations`);
    await expect(
      page.getByTestId(`integration-row-${uid}`).locator("[data-testid=integration-audit-badge]:visible"),
    ).toBeVisible();
  });

  test("only the checked categories are sent", async ({ page }) => {
    const { stamp, orgSlug, ownerEmail, auth } = await seedOrg(page);
    const path = `/hook/filter-${stamp}`;
    await createStream(page, orgSlug, auth, path, ["auth"]);

    await invite(page, orgSlug, auth, `audit-filtered-${stamp}@unknown.example`);
    await login(page, ownerEmail, orgSlug);

    await expect
      .poll(() => types(path), { timeout: DELIVERY_TIMEOUT, intervals: [2000] })
      .toContain("audit.auth.login_succeeded");
    // Delivery is in order: the invitation, recorded before the sign-in,
    // would have arrived first had its category been selected.
    expect(types(path)).not.toContain("audit.member.invited");
  });

  test("a failing receiver shows on the page, and Retry delivers the backlog in order", async ({
    page,
  }) => {
    const { stamp, orgSlug, session, auth } = await seedOrg(page);
    const path = `/hook/retry-${stamp}`;
    failing.add(path);
    const uid = await createStream(page, orgSlug, auth, path);
    await invite(page, orgSlug, auth, `audit-first-${stamp}@unknown.example`);
    await invite(page, orgSlug, auth, `audit-second-${stamp}@unknown.example`);

    await expect
      .poll(async () => (await getIntegration(page, orgSlug, auth, uid)).auditStream?.status?.state, {
        timeout: DELIVERY_TIMEOUT,
        intervals: [2000],
      })
      .toBe("failing");

    await useSession(page, session, orgSlug);
    await page.goto(`orgs/${orgSlug}/integrations/${uid}`);
    await expect(page.getByTestId("audit-stream-state")).toHaveAttribute("data-state", "failing");
    await expect(page.getByTestId("audit-stream-error-message")).toContainText("500");
    await expect(page.getByTestId("audit-stream-pending-count")).not.toHaveText("0");
    await expect(page.getByTestId("integration-last-error")).toBeVisible();

    await page.goto(`orgs/${orgSlug}/integrations`);
    await expect(
      page.getByTestId(`integration-row-${uid}`).locator("[data-testid=integration-last-error]:visible"),
    ).toBeVisible();

    failing.delete(path);
    await page.goto(`orgs/${orgSlug}/integrations/${uid}`);
    await page.getByTestId("audit-stream-retry").click();

    await expect
      .poll(() => types(path).filter((t) => t === "audit.member.invited").length, {
        timeout: DELIVERY_TIMEOUT,
        intervals: [2000],
      })
      .toBe(2);
    const received = deliveries.get(path) ?? [];
    expect(received[0].body.type).toBe("audit.integration.audit_stream.enabled");
    const invited = received.filter((d) => d.body.type === "audit.member.invited");
    expect(Date.parse(invited[0].body.timestamp)).toBeLessThanOrEqual(
      Date.parse(invited[1].body.timestamp),
    );
  });

  test("Skip waiting events empties the backlog and the receiver is told", async ({ page }) => {
    const { stamp, orgSlug, session, auth } = await seedOrg(page);
    const path = `/hook/skip-${stamp}`;
    failing.add(path);
    const uid = await createStream(page, orgSlug, auth, path);
    await invite(page, orgSlug, auth, `audit-skipped-${stamp}@unknown.example`);

    await expect
      .poll(async () => (await getIntegration(page, orgSlug, auth, uid)).auditStream?.status?.state, {
        timeout: DELIVERY_TIMEOUT,
        intervals: [2000],
      })
      .toBe("failing");

    await useSession(page, session, orgSlug);
    await page.goto(`orgs/${orgSlug}/integrations/${uid}`);
    await page.getByTestId("audit-stream-skip").click();
    await expect(page.getByTestId("audit-stream-skip-dialog")).toBeVisible();
    failing.delete(path);
    await page.getByTestId("audit-stream-skip-confirm").click();

    await expect
      .poll(() => types(path), { timeout: DELIVERY_TIMEOUT, intervals: [2000] })
      .toContain("audit.integration.audit_stream.skipped");
    expect(types(path)).not.toContain("audit.member.invited");
    await expect
      .poll(async () => (await getIntegration(page, orgSlug, auth, uid)).auditStream?.status?.state, {
        timeout: DELIVERY_TIMEOUT,
        intervals: [2000],
      })
      .toBe("active");
  });

  test("a member who is not an admin does not see the panel", async ({ page }) => {
    const { stamp, orgSlug, auth } = await seedOrg(page);
    const uid = await createStream(page, orgSlug, auth, `/hook/member-${stamp}`);
    const memberEmail = `audit-member-${stamp}@unknown.example`;
    await seedUser(page, memberEmail);
    const add = await page.request.post(`${API_BASE}/api/v1/orgs/${orgSlug}/members`, {
      headers: auth,
      data: { email: memberEmail, role: "user" },
    });
    expect(add.status()).toBe(201);
    const member = await login(page, memberEmail, orgSlug);

    await useSession(page, member, orgSlug);
    await page.goto(`orgs/${orgSlug}/integrations/${uid}`);
    await expect(page.getByTestId("integration-admin-only-note")).toBeVisible();
    await expect(page.getByTestId("audit-stream-panel")).toHaveCount(0);
    await expect(page.getByTestId("audit-stream-test")).toHaveCount(0);
    await expect(page.getByTestId("audit-stream-retry")).toHaveCount(0);
  });

  test("on a phone, the panel and the status card fit without horizontal scroll", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 375, height: 812 });
    const { stamp, orgSlug, session, auth } = await seedOrg(page);
    const uid = await createStream(page, orgSlug, auth, `/hook/mobile-${stamp}`);
    await useSession(page, session, orgSlug);

    const overflows = () =>
      page.evaluate(
        () => document.documentElement.scrollWidth > document.documentElement.clientWidth + 1,
      );

    await page.goto(`orgs/${orgSlug}/integrations/new?type=webhook`);
    await page.getByTestId("audit-stream-enabled").click();
    await page.getByTestId("webhook-header-add").click();
    await expect(page.getByTestId("audit-stream-category-auth")).toBeVisible();
    expect(await overflows()).toBe(false);

    await page.goto(`orgs/${orgSlug}/integrations/${uid}`);
    await expect(page.getByTestId("audit-stream-status")).toBeVisible();
    await expect(page.getByTestId("audit-stream-panel")).toBeVisible();
    expect(await overflows()).toBe(false);
  });
});
