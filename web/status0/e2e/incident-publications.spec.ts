/**
 * Playwright E2E: incident publications on the public status page
 * (spec 2026-08-19-08).
 *
 * Prerequisites (handled by the test runner / CI):
 *   - Server running at API_BASE with SP_RUNMODE=test
 *   - 014_v0_17_0 migration applied (incident-publications section)
 *
 * Coverage:
 *   - a hand-written publication renders as a severity-coloured card carrying
 *     its narrative, and nothing internal leaks into it;
 *   - resolving one removes it from the active section but keeps it in the
 *     history panel — asserted against the SERVER payload and then against the
 *     DOM with the HTTP cache defeated, because the public endpoint is served
 *     `Cache-Control: public, max-age=60` and a plain reload replays it;
 *   - an AUTO-published incident badges the affected component and leaves an
 *     unaffected sibling alone (positive and negative in one test), and its
 *     severity colours the top banner.
 */
import { test, expect, type Page } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE } from "./fixtures";

async function getToken(): Promise<string> {
  const res = await fetch(`${BASE}/api/v1/auth/login`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      org: "test",
      email: "test@test.com",
      password: "test",
    }),
  });
  if (!res.ok) throw new Error(`login failed: ${res.status}`);
  const data = (await res.json()) as { accessToken: string };
  return data.accessToken;
}

/** Authenticated JSON call that fails loudly on any non-2xx. */
async function api<T>(
  token: string,
  method: string,
  path: string,
  body?: unknown,
): Promise<T> {
  const res = await fetch(`${BASE}${path}`, {
    method,
    headers: {
      Authorization: `Bearer ${token}`,
      "Content-Type": "application/json",
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });

  if (!res.ok) {
    // Loud on purpose. A 404/405 here means the route regressed, which is
    // exactly the failure this suite exists to catch — skipping past it would
    // turn a broken feature into a green run.
    throw new Error(
      `${method} ${path} failed: ${res.status} ${await res.text()}`,
    );
  }

  if (res.status === 204) return undefined as T;

  return (await res.json()) as T;
}

async function getDefaultStatusPage(
  token: string,
): Promise<{ uid: string; slug: string }> {
  return api<{ uid: string; slug: string }>(
    token,
    "GET",
    `/api/v1/status-pages/test`,
  );
}

interface PublicStatusPage {
  activeIncidents?: { uid: string; state: string }[];
}

/**
 * The PUBLIC status-page payload, as an anonymous visitor gets it.
 *
 * Issued from Node with `cache: "no-store"`, so no HTTP cache sits between the
 * assertion and the server. That matters: the endpoint is deliberately served
 * `Cache-Control: public, max-age=60` (spec 2026-08-22-06), so anything that
 * goes through the browser is entitled to answer from cache instead of asking
 * the server.
 */
async function getPublicStatusPage(): Promise<PublicStatusPage> {
  const res = await fetch(`${BASE}/api/v1/status-pages/test`, {
    cache: "no-store",
  });
  if (!res.ok) throw new Error(`public status page failed: ${res.status}`);

  return (await res.json()) as PublicStatusPage;
}

interface Publication {
  uid: string;
  title: string;
  state: string;
}

async function createPublication(
  token: string,
  pageUID: string,
  title: string,
): Promise<Publication> {
  return api<Publication>(
    token,
    "POST",
    `/api/v1/orgs/test/status-pages/${pageUID}/incidents`,
    {
      title,
      severity: "major",
      bodyMarkdown: "We are investigating elevated error rates.",
    },
  );
}

test.describe("Incident publications on the public status page", () => {
  test("an open publication renders as a severity-coloured card with its narrative", async ({
    page,
  }) => {
    const token = await getToken();
    const statusPage = await getDefaultStatusPage(token);
    const title = `Payments API is degraded ${Date.now()}`;

    const publication = await createPublication(token, statusPage.uid, title);

    try {
      await page.goto(`${BASE}${STATUS_BASE}/test`);
      await page.waitForLoadState("networkidle");

      const section = page.getByTestId("active-incidents");
      await expect(section).toBeVisible({ timeout: 10_000 });

      const card = page.locator(
        `[data-testid="active-incident"]#incident-${publication.uid}`,
      );
      await expect(card).toBeVisible();
      await expect(card.getByTestId("active-incident-title")).toHaveText(title);
      await expect(card.getByTestId("active-incident-severity")).toHaveText(
        "Major",
      );
      await expect(card.getByTestId("active-incident-state")).toHaveText(
        "Investigating",
      );
      await expect(card).toHaveAttribute("data-incident-severity", "major");

      // The narrative entry posted alongside the publication is rendered — and
      // it goes through the SHARED status-update card, so the kind badge that
      // component owns is present too.
      await expect(
        card.getByText("We are investigating elevated error rates."),
      ).toBeVisible();
      await expect(card.getByTestId("status-update-kind").first()).toBeVisible();

      // The nested update must NOT double-box: it renders through the "plain"
      // variant (spec 2026-08-20-13), so it carries none of its own
      // rounded/border/bg chrome — that chrome belongs to the incident card
      // it already sits inside.
      const nestedUpdate = card.locator('[id^="update-"]').first();
      await expect(nestedUpdate).toBeVisible();
      await expect(nestedUpdate).not.toHaveClass(/rounded-lg/);
      await expect(nestedUpdate).not.toHaveClass(/\bborder\b/);
      await expect(nestedUpdate).not.toHaveClass(/\bbg-card\b/);

      // Negative: nothing internal leaks into the public card. A check slug or
      // a probe error string appearing here would be the security failure this
      // feature is built to avoid.
      await expect(card).not.toContainText("is down");
    } finally {
      // Resolve it on the way out. This publication lands on the SHARED default
      // page of the `test` org, and CI runs with `retries: 2`, so leaving it
      // open piles up to three permanently-active incidents per CI run — the
      // accumulation that eventually breaks a future unscoped assertion (and
      // colours the banner for every other spec that visits `/s/test`).
      // Resolving rather than deleting because publications created page-side
      // have no DELETE route; `resolved` is what takes it out of the active
      // feed. Best-effort: a failure here must not mask the real verdict.
      await api(
        token,
        "PATCH",
        `/api/v1/orgs/test/status-pages/${statusPage.uid}/incidents/${publication.uid}`,
        { state: "resolved" },
      ).catch(() => {});
    }
  });

  test("resolving a publication removes it from the active section", async ({
    page,
  }) => {
    const token = await getToken();
    const statusPage = await getDefaultStatusPage(token);
    const title = `Search is slow ${Date.now()}`;

    const publication = await createPublication(token, statusPage.uid, title);

    await page.goto(`${BASE}${STATUS_BASE}/test`);
    await page.waitForLoadState("networkidle");
    await expect(page.locator(`#incident-${publication.uid}`)).toBeVisible({
      timeout: 10_000,
    });

    await api(
      token,
      "PATCH",
      `/api/v1/orgs/test/status-pages/${statusPage.uid}/incidents/${publication.uid}`,
      { state: "resolved" },
    );

    // Server truth first. The active feed is `ListPublicIncidents(…,
    // activeOnly=true)`, which excludes `public_state = 'resolved'`; if that
    // exclusion ever breaks, this is the assertion that says so, with no
    // browser in the way to blur the verdict.
    const payload = await getPublicStatusPage();
    expect((payload.activeIncidents ?? []).map((i) => i.uid)).not.toContain(
      publication.uid,
    );

    // Then the DOM — but only against a genuinely fresh fetch. A plain
    // `page.reload()` is a NORMAL reload, so Chromium is entitled to replay
    // the still-fresh `Cache-Control: public, max-age=60` payload (spec
    // 2026-08-22-06) without ever asking the server, and it does: the reload
    // produced no server-side access-log line at all. Routing the endpoint
    // disables the HTTP cache for this context, so what renders below is
    // server truth rather than a 60-second-old snapshot.
    await page.route("**/api/v1/status-pages/**", (route) => route.continue());
    await page.reload();
    await page.waitForLoadState("networkidle");

    await expect(page.locator(`#incident-${publication.uid}`)).toHaveCount(0);

    // Scoped as well as global, because an active card and a history card for
    // the same publication both render `id="incident-<uid>"`. The global count
    // above is the real guard; this one pins WHERE the card must not be, so a
    // future history-panel change cannot quietly satisfy the first assertion
    // while the active section regresses.
    await expect(
      page.locator(
        `[data-testid="active-incidents"] #incident-${publication.uid}`,
      ),
    ).toHaveCount(0);

    // …but it IS reachable from the history panel, which is collapsed by
    // default and fetches only when opened.
    await page.getByTestId("incident-history-toggle").click();
    await expect(page.locator(`#incident-${publication.uid}`)).toBeVisible({
      timeout: 10_000,
    });
  });

  test("a published incident badges its affected component and only that one", async ({
    page,
  }) => {
    const token = await getToken();
    const stamp = Date.now();

    // A dedicated page, so the assertions cannot be disturbed by whatever
    // other specs left on the default one.
    //
    // Auto-publish MUST be off here, and that is the whole point of this test.
    // Both heartbeat checks below go down within milliseconds, so a page with
    // autoPublish + a zero delay publishes BOTH incidents on its own — which
    // makes the sibling wear a badge legitimately and contradicts the negative
    // assertion this test exists to make. It also races the manual POST below,
    // which then fails with 409 "already published on this status page". The
    // publication under test is created explicitly, so the page needs no
    // auto-publish at all.
    const statusPage = await api<{ uid: string; slug: string }>(
      token,
      "POST",
      `/api/v1/orgs/test/status-pages`,
      {
        name: `Affected badge ${stamp}`,
        slug: `affected-badge-${stamp}`,
        autoPublish: false,
      },
    );

    const section = await api<{ uid: string }>(
      token,
      "POST",
      `/api/v1/orgs/test/status-pages/${statusPage.uid}/sections`,
      { name: "Services", slug: `services-${stamp}` },
    );

    // Heartbeat checks: their status is driven by an inbound ping, so the test
    // decides exactly which one fails instead of waiting on a real probe.
    const affectedCheck = await api<HeartbeatCheck>(
      token,
      "POST",
      `/api/v1/orgs/test/checks`,
      {
        name: `affected-${stamp}`,
        slug: `affected-${stamp}`,
        type: "heartbeat",
        confirmationPeriodSeconds: 0,
        config: { periodSeconds: 60 },
      },
    );

    const siblingCheck = await api<HeartbeatCheck>(
      token,
      "POST",
      `/api/v1/orgs/test/checks`,
      {
        name: `sibling-${stamp}`,
        slug: `sibling-${stamp}`,
        type: "heartbeat",
        confirmationPeriodSeconds: 0,
        config: { periodSeconds: 60 },
      },
    );

    const affectedName = `Affected component ${stamp}`;
    const unpublishedName = `Unpublished component ${stamp}`;

    await api(
      token,
      "POST",
      `/api/v1/orgs/test/status-pages/${statusPage.uid}/sections/${section.uid}/resources`,
      { checkUid: affectedCheck.uid, publicName: affectedName },
    );
    await api(
      token,
      "POST",
      `/api/v1/orgs/test/status-pages/${statusPage.uid}/sections/${section.uid}/resources`,
      { checkUid: siblingCheck.uid, publicName: unpublishedName },
    );

    // Put BOTH checks down with an explicit `status=down` beat. A heartbeat
    // that has never been pinged no longer goes down on its own: since spec
    // 2026-09-25-04 it stays `created` for its first two periods (the
    // first-signal grace), so waiting on "never pinged = overdue" would take
    // minutes. A down beat opens the incident synchronously in the ingest.
    //
    // Both being down is the point: it means the negative below cannot pass
    // just because the sibling is healthy. Both components are down; only one
    // is PUBLISHED, and only that one may wear the badge.
    await reportDown(affectedCheck);
    await reportDown(siblingCheck);

    const affectedIncident = await pollForIncident(token, affectedCheck.uid);
    await pollForIncident(token, siblingCheck.uid);

    const publication = await api<{ uid: string }>(
      token,
      "POST",
      `/api/v1/orgs/test/incidents/${affectedIncident.uid}/publications`,
      { statusPageUid: statusPage.uid, severity: "critical" },
    );

    // The publication must have resolved the affected component's PUBLIC name
    // by walking the page's own resources — that name is what the badge keys
    // on, so an empty list here would make the assertions below meaningless.
    const publicIncident = await pollForPublicIncident(
      statusPage.slug,
      affectedName,
    );
    expect(publicIncident.uid).toBe(publication.uid);

    await page.goto(`${BASE}${STATUS_BASE}/test/${statusPage.slug}`);
    await page.waitForLoadState("networkidle");

    // POSITIVE: the affected component wears the badge…
    const affectedRow = rowFor(page, affectedName);
    await expect(
      affectedRow.getByTestId("resource-incident-badge"),
    ).toBeVisible({ timeout: 10_000 });
    await expect(
      affectedRow.getByTestId("resource-incident-badge"),
    ).toHaveAttribute("data-incident-severity", "critical");

    // NEGATIVE: …and its sibling does not, even though that component is ALSO
    // down with its own open incident. That is what makes this half worth
    // having: the badge has to track the PUBLICATION, not the check status, and
    // a badge rendered on every failing row would pass the positive assertion
    // above while being wrong.
    const siblingRow = rowFor(page, unpublishedName);
    await expect(siblingRow).toBeVisible();
    await expect(siblingRow.getByTestId("resource-incident-badge")).toHaveCount(
      0,
    );

    // The top banner reflects the publication severity, not just the rollup.
    await expect(page.getByTestId("overall-status-banner")).toHaveAttribute(
      "data-incident-severity",
      "critical",
    );
  });

  // Spec 2026-12-03-03: a hand-written incident names its components with an
  // impact each; an update changes one; the public page lists both components,
  // the timeline shows every change, and the component list shows the declared
  // impact instead of the live status.
  test("a hand-written incident lists its components and the timeline shows each impact change", async ({
    page,
  }) => {
    const token = await getToken();
    const stamp = Date.now();

    const statusPage = await api<{ uid: string; slug: string }>(
      token,
      "POST",
      `/api/v1/orgs/test/status-pages`,
      {
        name: `Impacts ${stamp}`,
        slug: `impacts-${stamp}`,
        autoPublish: false,
      },
    );

    const section = await api<{ uid: string }>(
      token,
      "POST",
      `/api/v1/orgs/test/status-pages/${statusPage.uid}/sections`,
      { name: "Services", slug: `services-${stamp}` },
    );

    const apiName = `API ${stamp}`;
    const webName = `Website ${stamp}`;
    const resources: Record<string, string> = {};

    for (const [slug, name] of [
      [`impact-api-${stamp}`, apiName],
      [`impact-web-${stamp}`, webName],
    ]) {
      const check = await api<HeartbeatCheck>(
        token,
        "POST",
        `/api/v1/orgs/test/checks`,
        {
          name: slug,
          slug,
          type: "heartbeat",
          confirmationPeriodSeconds: 0,
          config: { periodSeconds: 60 },
        },
      );
      const resource = await api<{ uid: string }>(
        token,
        "POST",
        `/api/v1/orgs/test/status-pages/${statusPage.uid}/sections/${section.uid}/resources`,
        { checkUid: check.uid, publicName: name },
      );
      resources[name] = resource.uid;
    }

    const publication = await api<{ uid: string }>(
      token,
      "POST",
      `/api/v1/orgs/test/status-pages/${statusPage.uid}/incidents`,
      {
        title: `Elevated errors ${stamp}`,
        bodyMarkdown: "We are investigating.",
        components: [
          { resourceUid: resources[apiName], impact: "major_outage" },
          { resourceUid: resources[webName], impact: "degraded_performance" },
        ],
      },
    );

    // An update that only changes one impact: no text needed.
    await api(
      token,
      "POST",
      `/api/v1/orgs/test/status-pages/${statusPage.uid}/incidents/${publication.uid}/updates`,
      {
        kind: "identified",
        bodyMarkdown: "",
        components: [
          { resourceUid: resources[apiName], impact: "partial_outage" },
        ],
      },
    );

    await page.goto(`${BASE}${STATUS_BASE}/test/${statusPage.slug}`);
    await page.waitForLoadState("networkidle");

    const card = page.locator(`#incident-${publication.uid}`);
    await expect(card).toBeVisible({ timeout: 10_000 });

    const components = card.getByTestId("active-incident-component");
    await expect(components).toHaveCount(2);
    await expect(
      components.filter({ hasText: apiName }),
    ).toHaveAttribute("data-impact", "partial_outage");
    await expect(
      components.filter({ hasText: webName }),
    ).toHaveAttribute("data-impact", "degraded_performance");

    // The first update opened both components, the second moved the API.
    const changes = card.getByTestId("status-update-component-change");
    await expect(changes).toHaveCount(3);
    await expect(
      changes.filter({ hasText: apiName }).and(
        page.locator('[data-impact-from="major_outage"]'),
      ),
    ).toHaveAttribute("data-impact-to", "partial_outage");

    // The component list shows the declared impact, not the live status.
    await expect(rowFor(page, apiName)).toHaveAttribute(
      "data-resource-impact",
      "partial_outage",
    );
    await expect(
      rowFor(page, apiName).getByTestId("resource-status-badge"),
    ).toHaveAttribute("data-status", "partial");
    await expect(rowFor(page, webName)).toHaveAttribute(
      "data-resource-impact",
      "degraded_performance",
    );
    await expect(page.getByTestId("impact-legend")).toBeVisible();
    await expect(page.getByTestId("impact-legend-item")).toHaveCount(4);
  });
});

/** The resource row for a given public component name. */
function rowFor(page: Page, name: string) {
  return page.getByTestId("resource-row").filter({ hasText: name });
}

interface HeartbeatCheck {
  uid: string;
  slug: string;
  config: { token: string };
}

interface PublicIncident {
  uid: string;
  affectedResources?: string[];
}

/** Sends a `status=down` beat, which fails the heartbeat check immediately. */
async function reportDown(check: HeartbeatCheck): Promise<void> {
  const res = await fetch(
    `${BASE}/api/v1/heartbeat/test/${check.uid}?token=${check.config.token}&status=down`,
  );
  if (!res.ok) {
    throw new Error(
      `down beat for ${check.slug} failed: ${res.status} ${await res.text()}`,
    );
  }
}

/** Polls until an active incident exists for the given check. */
async function pollForIncident(
  token: string,
  checkUid: string,
): Promise<{ uid: string }> {
  const deadline = Date.now() + 20_000;

  while (Date.now() < deadline) {
    const body = await api<{ data?: { uid: string; checkUid?: string }[] }>(
      token,
      "GET",
      `/api/v1/orgs/test/incidents?state=active&limit=100`,
    );
    const match = (body.data ?? []).find(
      (incident) => incident.checkUid === checkUid,
    );
    if (match) return match;

    await new Promise((resolve) => setTimeout(resolve, 500));
  }

  throw new Error(
    `no active incident for check ${checkUid} appeared within 20s`,
  );
}

/** Polls the PUBLIC incident feed until the named component is covered. */
async function pollForPublicIncident(
  slug: string,
  resourceName: string,
): Promise<PublicIncident> {
  const deadline = Date.now() + 20_000;

  while (Date.now() < deadline) {
    const res = await fetch(
      `${BASE}/api/v1/status-pages/test/${slug}/incidents?active=true`,
    );

    if (res.ok) {
      const body = (await res.json()) as { data?: PublicIncident[] };
      const match = (body.data ?? []).find((incident) =>
        (incident.affectedResources ?? []).includes(resourceName),
      );
      if (match) return match;
    }

    await new Promise((resolve) => setTimeout(resolve, 500));
  }

  throw new Error(
    `no public incident covering ${resourceName} appeared within 20s`,
  );
}
