import { test, expect, API_BASE, uniqueStamp, type Page } from "./fixtures";

// E2E coverage for the dependency tree page (spec
// specs/done/2026/12/2026-12-06-01-dependency-tree.md, step 9 / AC 1, 2, 4 and the
// panel/depth/mobile interactions).
//
// Everything is seeded through the API (same recipe as check-bulk-delete
// spec): the check create body nests type/config under `config`, dependencies
// are created against the child check, and a check pointing at
// http://127.0.0.1:9/ fails on its first run (connection refused) while one
// pointing back at the side-car's own /api/mgmt/version goes up. That gives
// the live-overlay test a real down flip AND a real green positive control —
// no mocking, no reload.
//
// The rolled-up incident ring (openIncident && incidentRolledUp) is
// deliberately NOT asserted here: a declared incident sets openIncident but
// never causedByIncidentUid, so faking the dashed ring would mean seeding
// malformed DB rows. The distinction is covered in
// server/internal/handlers/checkdependencies/service_graph_test.go; this spec
// asserts the root-cause ring only.

// Every test gets its own marker and seeds check names containing it. The
// marker doubles as the `?q=` search filter on the dependency-tree page: the
// graph then renders ONLY that test's checks, so node/edge count assertions
// are exact no matter what other specs (which share org `test`) seeded before.
// The marker must be a substring of every check name the test creates.
// Every check this spec creates is named with this prefix, and afterEach
// deletes anything still carrying it. Two reasons: a test that fails midway
// through seeding used to leave its checks behind, and those orphans then ate
// the org's MaxChecks quota so every later run failed with 402
// QUOTA_EXCEEDED — a self-inflicted flake. The sweep also heals a dirty
// database left by an interrupted earlier run.
//
// Side-car note: run it with SP_DEPLOYMENT_MODE=self-hosted. The default
// (SaaS) plan caps MaxChecks, and a spec that seeds ~20 checks across tests
// will hit that cap on a reused database.
const MARKER_PREFIX = "dt-e2e-";
const uniqueMarker = (tag: string) =>
  `${MARKER_PREFIX}${uniqueStamp()} ${tag}`;
const DOWN_URL = "http://127.0.0.1:9/";
// The side-car itself answers 200 here, so a check with this URL goes `up`.
const UP_URL = `${API_BASE}/api/mgmt/version`;

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  expect(resp.ok()).toBeTruthy();
  return (await resp.json() as { accessToken: string }).accessToken;
}

async function createCheck(
  page: Page,
  token: string,
  name: string,
  url: string,
  checkGroupUid?: string,
  period?: string,
): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
    headers: { Authorization: `Bearer ${token}` },
    data: {
      name,
      type: "http",
      config: { url },
      checkGroupUid,
      period,
      regions: ["default"],
      // No confirmation margin: a failing run flips the status immediately,
      // so the live-overlay test's down flip lands within seconds.
      confirmationPeriodSeconds: 0,
    },
  });
  expect(resp.ok()).toBeTruthy();
  return (await resp.json() as { uid: string }).uid;
}

// `child` depends on `parent`: when the parent fails, the child rolls up.
// Returns the dependency uid — the canvas renders each edge path with
// `data-edge-uid`, so tests can assert the exact path for a seeded edge.
async function addDependency(
  page: Page,
  token: string,
  childUid: string,
  parentUid: string,
  kind: "hard" | "soft" = "hard",
): Promise<string> {
  const resp = await page.request.post(
    `${API_BASE}/api/v1/orgs/test/checks/${childUid}/dependencies`,
    {
      headers: { Authorization: `Bearer ${token}` },
      data: { parentCheckUid: parentUid, kind },
    },
  );
  expect(resp.status()).toBe(201);
  return (await resp.json() as { uid: string }).uid;
}

async function createGroup(
  page: Page,
  token: string,
  name: string,
  parentUid?: string,
): Promise<{ uid: string; slug: string }> {
  const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/check-groups`, {
    headers: { Authorization: `Bearer ${token}` },
    data: { name, ...(parentUid ? { parentUid } : {}) },
  });
  expect(resp.ok()).toBeTruthy();
  return (await resp.json()) as { uid: string; slug: string };
}

async function deleteGroups(page: Page, token: string, uids: string[]) {
  // Sub-groups first: deleting a parent would move them up a level.
  for (const uid of [...uids].reverse()) {
    await page.request.delete(`${API_BASE}/api/v1/orgs/test/check-groups/${uid}`, {
      headers: { Authorization: `Bearer ${token}` },
    });
  }
}

async function deleteChecks(page: Page, token: string, uids: string[]) {
  if (uids.length === 0) return;
  await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks`, {
    headers: { Authorization: `Bearer ${token}` },
    data: { checkUids: uids },
  });
}

// sweepStrayChecks deletes every check still carrying this spec's marker
// prefix. Idempotent and silent on failure: cleanup must never turn a green
// test red.
async function sweepStrayChecks(page: Page) {
  const token = await getAuthToken(page);
  const resp = await page.request.get(
    `${API_BASE}/api/v1/orgs/test/checks?limit=100`,
    { headers: { Authorization: `Bearer ${token}` } },
  );
  if (!resp.ok()) return;
  const body = (await resp.json()) as { data?: { uid: string; name?: string }[] };
  const strays = (body.data ?? [])
    .filter((c) => (c.name ?? "").startsWith(MARKER_PREFIX))
    .map((c) => c.uid);
  await deleteChecks(page, token, strays);
}

interface GraphNodeLike {
  uid: string;
  name: string;
  status?: string;
  openIncident?: boolean;
  incidentRolledUp?: boolean;
}

interface GraphLike {
  nodes: GraphNodeLike[];
  edges: { parentCheckUid: string; childCheckUid: string; kind?: string }[];
}

async function fetchGraph(page: Page, token: string): Promise<GraphLike> {
  const resp = await page.request.get(
    `${API_BASE}/api/v1/orgs/test/dependencies?includeIsolated=true`,
    { headers: { Authorization: `Bearer ${token}` } },
  );
  expect(resp.ok()).toBeTruthy();
  // The API wraps payloads in an envelope: {data: {nodes, edges}}.
  const body = (await resp.json()) as { data?: GraphLike } & GraphLike;
  return body.data ?? body;
}

// Waits until the check's node reports `status` on the graph endpoint — the
// scheduler needs a first run before a fresh check settles on up/down.
async function waitForNodeStatus(
  page: Page,
  token: string,
  uid: string,
  status: string,
  timeout = 30000,
) {
  await expect
    .poll(async () => {
      const graph = await fetchGraph(page, token);
      return graph.nodes.find((n) => n.uid === uid)?.status;
    }, { timeout, intervals: [500] })
    .toBe(status);
}

const nodeLocator = (uid: string) =>
  `[data-testid="dt-node"][data-node-uid="${uid}"]`;

// `q` scopes the graph to one test's checks via the page's own free-text
// filter (name/slug substring match, mirrored from `?q=` in the URL).
async function openDependencyTree(page: Page, q?: string) {
  await page.goto(
    "orgs/test/dependency-tree" + (q ? `?q=${encodeURIComponent(q)}` : ""),
  );
  await expect(
    page.getByRole("heading", { name: "Dependency tree" }),
  ).toBeVisible();
  if (q) {
    // The filter input mirrors the URL param; wait until it actually shows
    // the marker so count assertions start from the filtered state.
    const filterInput = page.getByRole("searchbox", { name: "Search" });
    await expect(filterInput).toHaveValue(q, { timeout: 10000 });
  }
}

// Asserts every seeded edge renders its own path in the canvas.
async function expectSeededEdges(page: Page, depUids: string[]) {
  await expect(page.getByTestId("dt-edge")).toHaveCount(depUids.length, {
    timeout: 15000,
  });
  for (const uid of depUids) {
    await expect(
      page.locator(`[data-testid="dt-edge"][data-edge-uid="${uid}"]`),
    ).toBeAttached();
  }
}

test.describe("Dependency tree", () => {
  // Runs even when a test throws while seeding, which is exactly when residue
  // is left behind (see MARKER_PREFIX).
  test.afterEach(async ({ authenticatedPage }) => {
    await sweepStrayChecks(authenticatedPage);
  });
  test("is reachable from the sidebar and the command menu", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    // Sidebar entry: the discoverability claim, proven from the checks list.
    await page.goto("orgs/test/checks");
    await page
      .getByTestId("app-sidebar")
      .getByRole("link", { name: "Dependency tree" })
      .click();
    await page.waitForURL(/\/orgs\/test\/dependency-tree$/);
    await expect(
      page.getByRole("heading", { name: "Dependency tree" }),
    ).toBeVisible();
    await expect(page.getByTestId("page-header-description")).toContainText(
      "How checks depend on each other — see what is up and where a failure started.",
    );

    // CommandMenu entry reaches the same page.
    await page.goto("orgs/test/checks");
    await page.getByTestId("command-menu-trigger").click();
    await page
      .getByTestId("command-menu-page-dependency-tree")
      .click();
    await page.waitForURL(/\/orgs\/test\/dependency-tree$/);
    await expect(
      page.getByRole("heading", { name: "Dependency tree" }),
    ).toBeVisible();
  });

  test("renders the seeded chain and diamond with node and edge counts", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const MARKER = uniqueMarker("chain");

    // Chain A→B→C and diamond D→E, D→F, E→G, F→G. (Names stay under the
    // canvas's 24-char label budget so the full text renders.)
    const a = await createCheck(page, token, `${MARKER} chain A`, UP_URL);
    const b = await createCheck(page, token, `${MARKER} chain B`, UP_URL);
    const c = await createCheck(page, token, `${MARKER} chain C`, UP_URL);
    const d = await createCheck(page, token, `${MARKER} dia D`, UP_URL);
    const e = await createCheck(page, token, `${MARKER} dia E`, UP_URL);
    const f = await createCheck(page, token, `${MARKER} dia F`, UP_URL);
    const g = await createCheck(page, token, `${MARKER} dia G`, UP_URL);
    try {
      const deps = [
        await addDependency(page, token, b, a),
        await addDependency(page, token, c, b),
        await addDependency(page, token, e, d),
        await addDependency(page, token, f, d),
        await addDependency(page, token, g, e),
        await addDependency(page, token, g, f),
      ];

      // Filter to this test's checks so no other spec's seeded graph leaks
      // into the counts (org `test` is shared across dependency specs).
      await openDependencyTree(page, MARKER);

      // 7 nodes, 6 edges, all labels visible (the AC-1 shape ×2).
      await expect(page.getByTestId("dt-node")).toHaveCount(7, {
        timeout: 15000,
      });
      await expectSeededEdges(page, deps);
      const seeded: [string, string][] = [
        [a, `${MARKER} chain A`],
        [b, `${MARKER} chain B`],
        [c, `${MARKER} chain C`],
        [d, `${MARKER} dia D`],
        [e, `${MARKER} dia E`],
        [f, `${MARKER} dia F`],
        [g, `${MARKER} dia G`],
      ];
      for (const [uid, name] of seeded) {
        await expect(page.locator(nodeLocator(uid))).toContainText(
          new RegExp(name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")),
        );
      }
    } finally {
      await deleteChecks(page, token, [a, b, c, d, e, f, g]);
    }
  });

  test("a check flipping to down recolours its node within 10s without a reload; the healthy node stays green", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const MARKER = uniqueMarker("live");

    const parent = await createCheck(page, token, `${MARKER} live parent`, UP_URL);
    // The shortest period (10 s): "Run now" below is limited to 60 per hour
    // for the whole org, and the shared `test` org of a shard burns that
    // budget in the earlier specs. Once it is refused (429), the flip would
    // wait for the next scheduled run, minutes away at the default period.
    const child = await createCheck(
      page,
      token,
      `${MARKER} live child`,
      UP_URL,
      undefined,
      "00:00:10",
    );
    try {
      await addDependency(page, token, child, parent);
      // Both settle green before the page is opened, so the flip afterwards
      // is unambiguous.
      await waitForNodeStatus(page, token, parent, "up");
      await waitForNodeStatus(page, token, child, "up");

      await openDependencyTree(page, MARKER);
      const parentNode = page.locator(nodeLocator(parent));
      const childNode = page.locator(nodeLocator(child));
      await expect(parentNode).toHaveAttribute("data-status", "up");
      await expect(childNode).toHaveAttribute("data-status", "up");

      // Flip the child down WITHOUT reloading the page: repoint it at a
      // dead port through the API, then let a run and the live
      // overlay recolour the node.
      const patch = await page.request.patch(
        `${API_BASE}/api/v1/orgs/test/checks/${child}`,
        {
          headers: { Authorization: `Bearer ${token}` },
          data: { config: { url: DOWN_URL } },
        },
      );
      expect(patch.ok()).toBeTruthy();
      // "Run now" makes the flip immediate while the org budget lasts;
      // otherwise the 10 s period delivers it. Wait for the server to record
      // it, so the 10 s below measures only the live overlay.
      await page.request.post(
        `${API_BASE}/api/v1/orgs/test/checks/${child}/run-now`,
        { headers: { Authorization: `Bearer ${token}` } },
      );
      await waitForNodeStatus(page, token, child, "down", 30000);

      await expect(childNode).toHaveAttribute("data-status", "down", {
        timeout: 10000,
      });
      // Positive control: the healthy parent's node never turns red.
      await expect(parentNode).toHaveAttribute("data-status", "up", {
        timeout: 3000,
      });
    } finally {
      await deleteChecks(page, token, [parent, child]);
    }
  });

  test("a declared incident gives the node the solid root-cause ring", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const MARKER = uniqueMarker("ring");

    const parent = await createCheck(page, token, `${MARKER} ring parent`, UP_URL);
    const check = await createCheck(page, token, `${MARKER} incident`, UP_URL);
    try {
      // The default view only renders edge-linked checks, so the incident
      // node needs one edge to appear.
      await addDependency(page, token, check, parent);
      await waitForNodeStatus(page, token, check, "up");
      const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/incidents`, {
        headers: { Authorization: `Bearer ${token}` },
        data: { title: `${MARKER} incident`, check },
      });
      expect(resp.ok()).toBeTruthy();

      await openDependencyTree(page, MARKER);
      const node = page.locator(nodeLocator(check));
      await expect(node).toBeVisible({ timeout: 15000 });
      // The ring is the only stroke-status-error rect inside the node group;
      // the root-cause ring is solid (no dasharray) and thick.
      const ring = node.locator("rect.stroke-status-error");
      await expect(ring).toHaveCount(1, { timeout: 15000 });
      await expect(ring).not.toHaveAttribute("stroke-dasharray");
    } finally {
      await deleteChecks(page, token, [parent, check]);
    }
  });

  test("clicking a node opens the detail panel; Escape clears the sel param", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const MARKER = uniqueMarker("panel");

    const parent = await createCheck(page, token, `${MARKER} panel parent`, UP_URL);
    const child = await createCheck(page, token, `${MARKER} panel child`, UP_URL);
    try {
      await addDependency(page, token, child, parent);
      await openDependencyTree(page, MARKER);

      await page.locator(nodeLocator(child)).click();
      const panel = page.getByTestId("dependency-tree-panel");
      await expect(panel).toBeVisible();
      await expect(page.getByTestId("dependency-tree-panel-name")).toContainText(
        `${MARKER} panel child`,
      );
      await expect(panel).toContainText("Up");
      // The three actions: open check, edit dependencies (deep-linked to the
      // section), open incidents.
      const editLink = page.getByTestId(
        "dependency-tree-panel-edit-dependencies-link",
      );
      await expect(editLink).toHaveAttribute(
        "href",
        new RegExp(`/orgs/test/checks/${child}/edit.*section=dependencies`),
      );
      await expect(
        page.getByTestId("dependency-tree-panel-open-check-link"),
      ).toBeVisible();
      await expect(
        page.getByTestId("dependency-tree-panel-open-incidents-link"),
      ).toBeVisible();

      await page.keyboard.press("Escape");
      await expect(panel).toBeHidden();
      await expect(page).not.toHaveURL(/sel=/);
    } finally {
      await deleteChecks(page, token, [parent, child]);
    }
  });

  test("hovering a node reveals a focus button that switches focus without opening the panel", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const MARKER = uniqueMarker("nodefocus");

    const parent = await createCheck(page, token, `${MARKER} nf parent`, UP_URL);
    const child = await createCheck(page, token, `${MARKER} nf child`, UP_URL);
    try {
      await addDependency(page, token, child, parent);
      await openDependencyTree(page, MARKER);

      const childNode = page.locator(nodeLocator(child));
      const childButton = childNode.getByTestId("dt-node-focus-button");
      // Hidden until the node is hovered, so the graph stays uncluttered.
      await expect(childButton).toBeHidden();
      await childNode.hover();
      await expect(childButton).toBeVisible();
      await childButton.click();

      await expect(page).toHaveURL(new RegExp(`focus=${child}`));
      // Focusing from the node must not open the detail panel.
      await expect(page).not.toHaveURL(/sel=/);
      await expect(page.getByTestId("dependency-tree-panel")).toBeHidden();
      await expect(page.getByTestId("dependency-tree-clear-focus")).toBeVisible();

      // Switch focus straight to the other node.
      const parentNode = page.locator(nodeLocator(parent));
      await parentNode.hover();
      await parentNode.getByTestId("dt-node-focus-button").click();
      await expect(page).toHaveURL(new RegExp(`focus=${parent}`));

      // The focused node keeps its button visible; clicking it clears focus.
      await page.mouse.move(0, 0);
      const parentButton = parentNode.getByTestId("dt-node-focus-button");
      await expect(parentButton).toBeVisible();
      await expect(parentButton).toHaveAttribute("data-focused", "true");
      await parentButton.click();
      await expect(page).not.toHaveURL(/focus=/);
    } finally {
      await deleteChecks(page, token, [parent, child]);
    }
  });

  test("a deep-linked focus is shown with the focused check's name and can be removed", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const MARKER = uniqueMarker("focus");

    const parent = await createCheck(page, token, `${MARKER} focus parent`, UP_URL);
    const child = await createCheck(page, token, `${MARKER} focus child`, UP_URL);
    try {
      await addDependency(page, token, child, parent);
      await page.goto(
        `orgs/test/dependency-tree?q=${encodeURIComponent(MARKER)}&focus=${child}`,
      );

      // The focus bar names the focused check and carries its own clear
      // button, next to it rather than among the page actions.
      const focusBar = page.getByTestId("dependency-tree-focus");
      await expect(focusBar).toBeVisible({ timeout: 15000 });
      await expect(page.getByTestId("dependency-tree-focus-label")).toContainText(
        `${MARKER} focus child`,
      );
      const clear = focusBar.getByTestId("dependency-tree-clear-focus");
      await expect(clear).toBeVisible();

      await clear.click();
      await expect(focusBar).toBeHidden();
      await expect(page).not.toHaveURL(/focus=/);
      // Positive control: the rest of the view state survives the clear.
      await expect(page).toHaveURL(/q=/);

      // Focusing again from the detail panel brings the bar back.
      await page.locator(nodeLocator(parent)).click();
      await page.getByTestId("dependency-tree-panel-focus").click();
      await expect(focusBar).toBeVisible();
      await expect(page.getByTestId("dependency-tree-focus-label")).toContainText(
        `${MARKER} focus parent`,
      );
    } finally {
      await deleteChecks(page, token, [parent, child]);
    }
  });

  test("the default depth hides deeper nodes behind the +N affordance; Expand all reveals them", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const MARKER = uniqueMarker("deep");

    // Five-node chain: default depth 3 keeps root + 3 levels, hiding the tail.
    const uids: string[] = [];
    for (const suffix of ["A", "B", "C", "D", "E"]) {
      uids.push(await createCheck(page, token, `${MARKER} deep ${suffix}`, UP_URL));
    }
    try {
      const deps: string[] = [];
      for (let i = 1; i < uids.length; i++) {
        deps.push(await addDependency(page, token, uids[i], uids[i - 1]));
      }

      // Filter to this chain: the depth/expand counts below are exact only
      // because no other spec's edges participate in the collapsed subgraph.
      await openDependencyTree(page, MARKER);
      await expect(page.getByTestId("dt-node")).toHaveCount(4, {
        timeout: 15000,
      });
      await expect(page.getByTestId("dt-edge")).toHaveCount(3);
      // The deepest kept node (D) carries the hidden-count affordance for E.
      await expect(page.locator(nodeLocator(uids[3]))).toContainText(
        /\+1 hidden/,
      );

      await page.getByTestId("dependency-tree-expand-all").click();
      await expect(page.getByTestId("dt-node")).toHaveCount(5);
      await expectSeededEdges(page, deps);
      await expect(page.locator(nodeLocator(uids[4]))).toContainText(
        new RegExp(`${MARKER} deep E`),
      );

      // Collapse goes back to the depth limit; a click on the "+1 hidden"
      // of D shows that one child, and Collapse is offered again.
      await page.getByTestId("dependency-tree-collapse").click();
      await expect(page.getByTestId("dt-node")).toHaveCount(4);
      await page.locator(nodeLocator(uids[3])).getByTestId("dt-node-expand").click();
      await expect(page.getByTestId("dt-node")).toHaveCount(5);
      await expect(page.getByTestId("dependency-tree-collapse")).toBeVisible();

      // Expand/collapse also applies while focused: focus mode keeps two
      // levels each way, so focusing A hides D and E until "Expand all".
      await page.getByTestId("dependency-tree-collapse").click();
      await page.goto(
        `orgs/test/dependency-tree?q=${encodeURIComponent(MARKER)}&focus=${uids[0]}`,
      );
      await expect(page.getByTestId("dt-node")).toHaveCount(3, { timeout: 15000 });
      await expect(page.locator(nodeLocator(uids[2]))).toContainText(/\+1 hidden/);
      await page.getByTestId("dependency-tree-expand-all").click();
      await expect(page.getByTestId("dt-node")).toHaveCount(5);
    } finally {
      await deleteChecks(page, token, uids);
    }
  });

  test("the group filter lists every group, like the checks page, and keeps sub-group checks", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const MARKER = uniqueMarker("grp");

    // A parent group with a sub-group holding the dependency's parent check,
    // and a group with no dependency at all: the filter used to offer only
    // the groups the graph referenced.
    const parent = await createGroup(page, token, `${MARKER} parent`);
    const sub = await createGroup(page, token, `${MARKER} sub`, parent.uid);
    const empty = await createGroup(page, token, `${MARKER} empty`);
    const groupUids = [parent.uid, sub.uid, empty.uid];
    const uids: string[] = [];
    try {
      uids.push(await createCheck(page, token, `${MARKER} grp A`, UP_URL, sub.uid));
      uids.push(await createCheck(page, token, `${MARKER} grp B`, UP_URL));
      await addDependency(page, token, uids[1], uids[0]);

      await openDependencyTree(page, MARKER);
      await expect(page.getByTestId("dt-node")).toHaveCount(2, { timeout: 15000 });

      await page.getByTestId("dependency-tree-group-filter").click();
      await expect(
        page.getByTestId(`dependency-tree-group-filter-option-${empty.slug}`),
      ).toBeVisible();
      await page.getByTestId(`dependency-tree-group-filter-option-${parent.slug}`).click();
      await page.keyboard.press("Escape");

      // The parent group selects its sub-group's check; the ungrouped one goes.
      await expect(page).toHaveURL(new RegExp(`group=${parent.slug}`));
      await expect(page.getByTestId("dt-node")).toHaveCount(1);
      await expect(page.locator(nodeLocator(uids[0]))).toBeVisible();

      // "Ungrouped" is offered too, as on the checks page.
      await page.goto(
        `orgs/test/dependency-tree?q=${encodeURIComponent(MARKER)}&group=none`,
      );
      await expect(page.getByTestId("dt-node")).toHaveCount(1, { timeout: 15000 });
      await expect(page.locator(nodeLocator(uids[1]))).toBeVisible();
    } finally {
      await deleteChecks(page, token, uids);
      await deleteGroups(page, token, groupUids);
    }
  });

  test("a search that matches nothing keeps the filter bar, so it can be changed or cleared", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const MARKER = uniqueMarker("nomatch");
    const uids: string[] = [];
    try {
      uids.push(await createCheck(page, token, `${MARKER} nm A`, UP_URL));
      uids.push(await createCheck(page, token, `${MARKER} nm B`, UP_URL));
      await addDependency(page, token, uids[1], uids[0]);

      await openDependencyTree(page, `${MARKER} zzz`);
      await expect(page.getByTestId("dependency-tree-no-matches")).toBeVisible({
        timeout: 15000,
      });
      // The filter bar used to vanish with the empty state.
      const searchInput = page.getByTestId("dependency-tree-search");
      await expect(searchInput).toBeVisible();
      await expect(page.getByTestId("dependency-tree-status-filter")).toBeVisible();
      await expect(page.getByTestId("dependency-tree-clear-filters")).toBeVisible();

      // Editing the search in place brings the nodes back.
      await searchInput.fill(MARKER);
      await expect(page.getByTestId("dt-node")).toHaveCount(2, { timeout: 15000 });
      await expect(page.getByTestId("dependency-tree-no-matches")).toHaveCount(0);
    } finally {
      await deleteChecks(page, token, uids);
    }
  });

  test.describe("mobile 375×667", () => {
    // The viewport shrinks inside the test, not via test.use: the
    // authenticatedPage fixture waits for the (desktop) sidebar before the
    // test body runs, and at 375px the sidebar is a hidden drawer.
    test("replaces the graph with the grouped list, without horizontal scroll, and a row tap opens the panel", async ({
      authenticatedPage,
    }) => {
      const page = authenticatedPage;
      await page.setViewportSize({ width: 375, height: 667 });
      const token = await getAuthToken(page);
      const MARKER = uniqueMarker("mobile");

      const parent = await createCheck(
        page,
        token,
        `${MARKER} mobile parent`,
        UP_URL,
      );
      const child = await createCheck(
        page,
        token,
        `${MARKER} mobile child`,
        UP_URL,
      );
      try {
        await addDependency(page, token, child, parent);
        await openDependencyTree(page, MARKER);

        // No horizontal scroll (AC 4 at 375×667).
        const scroll = await page.evaluate(() => ({
          scrollWidth: document.documentElement.scrollWidth,
          clientWidth: document.documentElement.clientWidth,
        }));
        expect(scroll.scrollWidth).toBeLessThanOrEqual(scroll.clientWidth);

        // SVG canvas hidden, grouped fallback list visible.
        await expect(
          page.locator("svg[role='application']"),
        ).toBeHidden();
        const table = page.getByRole("region", {
          name: "Dependency tree as a list",
        });
        await expect(table).toBeVisible();
        await expect(table).toContainText(`${MARKER} mobile parent`);
        await expect(table).toContainText(`${MARKER} mobile child`);
        // The marker filter scopes the list to this test's two checks.
        await expect(
          table.getByTestId(new RegExp("^dependency-tree-row-")),
        ).toHaveCount(2);

        // Tapping a row opens the (bottom sheet) detail panel.
        await page
          .getByTestId(`dependency-tree-row-${child}`)
          .click();
        await expect(page.getByTestId("dependency-tree-panel")).toBeVisible();
      } finally {
        await deleteChecks(page, token, [parent, child]);
      }
    });
  });
});
