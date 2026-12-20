import http from "node:http";
import zlib from "node:zlib";
import type { AddressInfo } from "node:net";

import { test, expect, API_BASE, uniqueStamp, type Page } from "./fixtures";

// Spec 2026-12-16-05: an admin creates an "OpenTelemetry (OTLP logs)"
// integration from the "Audit log destinations" group; its stream is on from
// creation and the receiver gets OTLP/HTTP protobuf requests on the configured
// path. The type is never offered as an incident channel.
//
// The receiver listens on loopback (the test-mode server allows private
// targets) and records each request under its path. The side-car sets
// SP_JOBS_AUDIT_STREAM_SWEEP_INTERVAL=2s, so a delivery takes a few seconds:
// the waits are bounded polls.

interface Export {
  contentType: string;
  contentEncoding: string;
  authorization: string;
  body: Buffer;
}

const exportsByPath = new Map<string, Export[]>();
let receiver: http.Server;
let receiverBase = "";

test.beforeAll(async () => {
  receiver = http.createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on("data", (c: Buffer) => chunks.push(c));
    req.on("end", () => {
      const raw = Buffer.concat(chunks);
      const encoding = String(req.headers["content-encoding"] ?? "");
      const list = exportsByPath.get(req.url ?? "/") ?? [];
      list.push({
        contentType: String(req.headers["content-type"] ?? ""),
        contentEncoding: encoding,
        authorization: String(req.headers.authorization ?? ""),
        body: encoding === "gzip" ? zlib.gunzipSync(raw) : raw,
      });
      exportsByPath.set(req.url ?? "/", list);
      // An empty 200 is a valid OTLP answer.
      res.writeHead(200).end();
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

async function seedOrg(page: Page) {
  const stamp = uniqueStamp();
  const email = `otlp-owner-${stamp}@unknown.example`;
  const seeded = await page.request.post(`${API_BASE}/api/v1/test/users`, {
    data: { email, password, name: email },
  });
  if (seeded.status() !== 201) {
    test.skip(true, `test user-seed endpoint unavailable: ${seeded.status()}`);
  }
  const loginResp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { email, password },
  });
  expect(loginResp.status()).toBe(200);
  const first = (await loginResp.json()) as Session;
  const orgSlug = `otlp-${stamp}`;
  const orgResp = await page.request.post(`${API_BASE}/api/v1/orgs`, {
    headers: { Authorization: `Bearer ${first.accessToken}` },
    data: { name: `OTLP ${stamp}`, slug: orgSlug },
  });
  expect(orgResp.status()).toBe(201);
  const session = (await orgResp.json()) as Session;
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
      slug: orgSlug,
    },
  );
  return { stamp, orgSlug, auth: { Authorization: `Bearer ${session.accessToken}` } };
}

const DELIVERY_TIMEOUT = 30_000;

test.describe("OpenTelemetry (OTLP logs) audit destination", () => {
  test.describe.configure({ timeout: 120_000 });

  test("an admin creates it from the audit group and the receiver gets protobuf exports", async ({
    page,
  }) => {
    const { stamp, orgSlug, auth } = await seedOrg(page);
    const path = `/otlp/v1/logs-${stamp}`;

    await page.goto(`orgs/${orgSlug}/integrations/new`);
    const group = page.getByTestId("group-audit");
    await expect(group).toBeVisible();
    await expect(page.getByTestId("group-audit-help")).toBeVisible();
    // An audit destination is not a notification channel.
    await expect(page.getByTestId("group-notify").getByTestId("pick-otlp-logs")).toHaveCount(0);
    await group.getByTestId("pick-otlp-logs").click();

    await page.getByTestId("ch-name").fill(`Collector ${stamp}`);
    await page.getByTestId("ch-url").fill(`${receiverBase}${path}`);
    await expect(page.getByTestId("otlp-url-hint")).toContainText("/v1/logs");
    await page.getByTestId("webhook-header-add").click();
    await page.getByTestId("webhook-header-name-0").fill("Authorization");
    await page.getByTestId("webhook-header-value-0").fill(`Api-Token tk_${stamp}`);
    // The stream is on from creation; no "Default for new checks" switch.
    await expect(page.getByTestId("audit-stream-enabled")).toHaveAttribute("data-state", "checked");
    await expect(page.locator("#ch-default")).toHaveCount(0);

    await page.getByRole("button", { name: /create integration/i }).click();
    await page.waitForURL((url) => /\/integrations\/[0-9a-f-]{36}$/.test(url.pathname));
    const uid = new URL(page.url()).pathname.split("/").pop() as string;

    // An invitation is audited and exported.
    const invited = await page.request.post(`${API_BASE}/api/v1/orgs/${orgSlug}/invitations`, {
      headers: auth,
      data: { email: `otlp-invitee-${stamp}@unknown.example`, role: "user", expiresIn: "24h", app: "dash0" },
    });
    expect(invited.status()).toBe(201);

    await expect
      .poll(
        () =>
          (exportsByPath.get(path) ?? []).some((e) =>
            e.body.includes("solidping.audit.member.invited"),
          ),
        { timeout: DELIVERY_TIMEOUT, intervals: [2000] },
      )
      .toBe(true);

    for (const e of exportsByPath.get(path) ?? []) {
      expect(e.contentType).toBe("application/x-protobuf");
      expect(e.contentEncoding).toBe("gzip");
      expect(e.authorization).toBe(`Api-Token tk_${stamp}`);
    }

    // The status card shows Delivering, and the secret header never comes back.
    await page.reload();
    await expect(page.getByTestId("audit-stream-state")).toHaveAttribute("data-state", "active");
    await expect(page.getByTestId("webhook-header-stored-0")).toBeVisible();
    const detail = await page.request.get(`${API_BASE}/api/v1/orgs/${orgSlug}/integrations/${uid}`, {
      headers: auth,
    });
    expect(await detail.text()).not.toContain(`tk_${stamp}`);
  });

  test("it is never offered as a check's notification channel", async ({ page }) => {
    const { stamp, orgSlug, auth } = await seedOrg(page);

    const create = async (data: Record<string, unknown>) => {
      const resp = await page.request.post(`${API_BASE}/api/v1/orgs/${orgSlug}/integrations`, {
        headers: auth,
        data,
      });
      expect(resp.status()).toBe(201);
      return ((await resp.json()) as { uid: string }).uid;
    };
    const otlpUid = await create({
      type: "otlp-logs",
      name: `Collector ${stamp}`,
      settings: { url: `${receiverBase}/otlp/v1/logs-picker-${stamp}` },
    });
    const webhookUid = await create({
      type: "webhook",
      name: `Hook ${stamp}`,
      isDefault: false,
      settings: { url: `${receiverBase}/hook-${stamp}` },
    });

    const checkResp = await page.request.post(`${API_BASE}/api/v1/orgs/${orgSlug}/checks`, {
      headers: auth,
      data: {
        type: "http",
        name: `OTLP picker ${stamp}`,
        config: { url: `https://example.com/${stamp}` },
        period: "00:05:00",
      },
    });
    expect(checkResp.status()).toBe(201);
    const check = (await checkResp.json()) as { uid: string };

    await page.goto(`orgs/${orgSlug}/checks/${check.uid}/edit`);
    // Positive control: the webhook is offered.
    await expect(page.getByTestId(`notify-via-${webhookUid}`)).toBeVisible();
    await expect(page.getByTestId(`notify-via-${otlpUid}`)).toHaveCount(0);

    // The API refuses to bind it either.
    const bind = await page.request.post(
      `${API_BASE}/api/v1/orgs/${orgSlug}/checks/${check.uid}/channels/${otlpUid}`,
      { headers: auth },
    );
    expect(bind.status()).toBe(400);
  });
});
