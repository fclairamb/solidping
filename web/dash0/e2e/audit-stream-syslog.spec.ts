import net from "node:net";

import { test, expect, API_BASE, uniqueStamp, type Page } from "./fixtures";

// Spec 2026-12-16-06: an admin creates a "Syslog (TCP / TLS)" integration
// from the "Audit log destinations" group against a local TCP receiver; an
// invitation reaches it as an RFC 5424 line whose JSON is the event. When the
// receiver stops, the status card shows Failing; when it is back, Retry now
// delivers the waiting events.
//
// The receiver listens on loopback (the test-mode server allows private
// targets) and parses octet-counted frames. The side-car sets
// SP_JOBS_AUDIT_STREAM_SWEEP_INTERVAL=2s: the waits are bounded polls.

const messages: string[] = [];
let server: net.Server | null = null;
const sockets = new Set<net.Socket>();
let port = 0;

function parseFrames(socket: net.Socket) {
  let buf = Buffer.alloc(0);
  socket.on("data", (chunk: Buffer) => {
    buf = Buffer.concat([buf, chunk]);
    for (;;) {
      const space = buf.indexOf(0x20);
      if (space < 0) return;
      const length = Number(buf.subarray(0, space).toString());
      if (buf.length < space + 1 + length) return;
      messages.push(buf.subarray(space + 1, space + 1 + length).toString("utf8"));
      buf = buf.subarray(space + 1 + length);
    }
  });
}

async function startReceiver(onPort = 0) {
  server = net.createServer((socket) => {
    sockets.add(socket);
    socket.on("close", () => sockets.delete(socket));
    socket.on("error", () => {});
    parseFrames(socket);
  });
  await new Promise<void>((resolve) => server!.listen(onPort, "127.0.0.1", resolve));
  port = (server.address() as net.AddressInfo).port;
}

async function stopReceiver() {
  for (const socket of sockets) socket.destroy();
  await new Promise<void>((resolve) => (server ? server.close(() => resolve()) : resolve()));
  server = null;
}

test.beforeAll(async () => {
  await startReceiver();
});

test.afterAll(async () => {
  await stopReceiver();
});

const password = "Strong-Pass-123!";

interface Session {
  accessToken: string;
  refreshToken?: string;
  expiresIn?: number;
}

async function seedOrg(page: Page) {
  const stamp = uniqueStamp();
  const email = `syslog-owner-${stamp}@unknown.example`;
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
  const orgSlug = `syslog-${stamp}`;
  const orgResp = await page.request.post(`${API_BASE}/api/v1/orgs`, {
    headers: { Authorization: `Bearer ${first.accessToken}` },
    data: { name: `Syslog ${stamp}`, slug: orgSlug },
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

interface WireEvent {
  eventType: string;
  organization: { slug: string };
  payload?: { email?: string };
}

function eventsOf(orgSlug: string): WireEvent[] {
  return messages
    .map((m) => JSON.parse(m.slice(m.indexOf("{"))) as WireEvent)
    .filter((e) => e.organization?.slug === orgSlug);
}

function invitedEmails(orgSlug: string): string[] {
  return eventsOf(orgSlug)
    .filter((e) => e.eventType === "member.invited")
    .map((e) => e.payload?.email ?? "");
}

const DELIVERY_TIMEOUT = 30_000;

test.describe("Syslog (TCP / TLS) audit destination", () => {
  test.describe.configure({ timeout: 180_000 });

  test("an admin creates it, the receiver gets the events, and Retry delivers the backlog", async ({
    page,
  }) => {
    const { stamp, orgSlug, auth } = await seedOrg(page);

    await page.goto(`orgs/${orgSlug}/integrations/new`);
    const group = page.getByTestId("group-audit");
    await expect(group).toBeVisible();
    await expect(page.getByTestId("group-notify").getByTestId("pick-syslog")).toHaveCount(0);
    await group.getByTestId("pick-syslog").click();

    await page.getByTestId("ch-name").fill(`SIEM ${stamp}`);
    await page.getByTestId("ch-syslog-host").fill("127.0.0.1");
    await page.getByTestId("ch-syslog-port").fill(String(port));
    await expect(page.getByTestId("syslog-cleartext-warning")).toHaveCount(0);
    await page.getByTestId("ch-syslog-transport").click();
    await page.getByTestId("ch-syslog-transport-tcp").click();
    await expect(page.getByTestId("syslog-cleartext-warning")).toBeVisible();
    await expect(page.getByTestId("ch-syslog-client-key")).toHaveCount(0);
    await expect(page.getByTestId("syslog-preview")).toContainText("<109>1 ");
    await expect(page.getByTestId("audit-stream-enabled")).toHaveAttribute("data-state", "checked");
    await expect(page.locator("#ch-default")).toHaveCount(0);

    await page.getByRole("button", { name: /create integration/i }).click();
    await page.waitForURL((url) => /\/integrations\/[0-9a-f-]{36}$/.test(url.pathname));
    const uid = new URL(page.url()).pathname.split("/").pop() as string;

    const invite = async (email: string) => {
      const resp = await page.request.post(`${API_BASE}/api/v1/orgs/${orgSlug}/invitations`, {
        headers: auth,
        data: { email, role: "user", expiresIn: "24h", app: "dash0" },
      });
      expect(resp.status()).toBe(201);
    };

    const first = `syslog-first-${stamp}@unknown.example`;
    await invite(first);
    await expect
      .poll(() => invitedEmails(orgSlug), { timeout: DELIVERY_TIMEOUT, intervals: [2000] })
      .toContain(first);
    const line = messages.find((m) => m.includes(first)) as string;
    expect(line).toMatch(/^<109>1 \S+Z \S+ solidping - member\.invited - \{/);

    await page.reload();
    await expect(page.getByTestId("audit-stream-state")).toHaveAttribute("data-state", "active");

    // The receiver goes away: the stream fails and keeps its place.
    const receiverPort = port;
    await stopReceiver();
    const second = `syslog-second-${stamp}@unknown.example`;
    const third = `syslog-third-${stamp}@unknown.example`;
    await invite(second);
    await invite(third);

    await expect
      .poll(
        async () => {
          const resp = await page.request.get(`${API_BASE}/api/v1/orgs/${orgSlug}/integrations/${uid}`, {
            headers: auth,
          });
          const body = (await resp.json()) as { auditStream?: { status?: { state?: string } } };
          return body.auditStream?.status?.state;
        },
        { timeout: DELIVERY_TIMEOUT, intervals: [2000] },
      )
      .toBe("failing");
    await page.reload();
    await expect(page.getByTestId("audit-stream-state")).toHaveAttribute("data-state", "failing");
    await expect(page.getByTestId("audit-stream-error-message")).toContainText("127.0.0.1");

    // It is back: Retry now delivers the waiting events, in order.
    await startReceiver(receiverPort);
    await page.getByTestId("audit-stream-retry").click();
    await expect
      .poll(() => invitedEmails(orgSlug), { timeout: DELIVERY_TIMEOUT, intervals: [2000] })
      .toEqual(expect.arrayContaining([first, second, third]));
    const emails = invitedEmails(orgSlug);
    expect(emails.indexOf(second)).toBeLessThan(emails.lastIndexOf(third));
    await page.reload();
    await expect(page.getByTestId("audit-stream-state")).toHaveAttribute("data-state", "active");
  });
});
