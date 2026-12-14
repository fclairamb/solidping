import {
  test,
  expect,
  apiLogin,
  ensureCleanShowcaseOrg,
  applyShowcaseIdentity,
  restoreShowcaseIdentity,
  deleteAllChecks,
  still,
  beat,
  uiLogin,
  API_BASE,
  SHOWCASE_ORG,
  type Locator,
  type Page,
} from "../fixtures";
import { mqttPublish, type MqttBroker, type MqttMessage } from "../mqtt-publish";

/**
 * Showcase capture: MQTT listening checks (spec 2026-12-13-07), end to end.
 *
 * NOT a test. It produces the stills of the docs guide "Alert when an MQTT
 * topic goes silent". Run it with `make showcase-mqtt-listening` (see
 * ../README.md).
 *
 * ## What it needs
 *
 * A SolidPing server, as every capture does, and an **MQTT broker that both
 * the server and this script reach under the same name**, with anonymous
 * access: `SHOWCASE_MQTT_HOST` (default `localhost`) and `SHOWCASE_MQTT_PORT`
 * (default `1883`). The port right above it must be closed: the "Warehouse
 * broker" check points there to film a broker that is down.
 *
 * ## Everything on the stills happened
 *
 * The devices are the only thing staged: `mqtt-publish.ts` publishes for them,
 * on a timer, to the real broker. The broker check, its kept connection, the
 * signals, the verdicts and the incident are the server's own. That is why the
 * capture waits several minutes rather than writing rows: a check is silent
 * here because its device really stopped publishing, and it is down because
 * the server waited its period, then the two minutes every check waits before
 * an incident.
 *
 * Periods are as short as the forms allow (broker check every 30 seconds,
 * listening checks every minute or two) so that the wait stays around four
 * minutes. The checks staged over the API use 30 second periods, which the
 * form does not offer for a passive check: none of those is filmed in a form.
 *
 * No synthetic cursor: these are product screenshots, not a recording.
 */

const BROKER: MqttBroker = {
  host: process.env.SHOWCASE_MQTT_HOST ?? "localhost",
  port: Number(process.env.SHOWCASE_MQTT_PORT ?? 1883),
};

const STILL_PREFIX = "mqtt-listening";

const TOPICS = {
  greenhouse: "greenhouse/+/temperature",
  door: "coldroom/door/state",
  boiler: "boiler/temperature",
  humidity: "warehouse/+/humidity",
};

interface Staged {
  uid: string;
  name: string;
}

type Api = ReturnType<typeof apiFor>;

function apiFor(page: Page, token: string) {
  const headers = { Authorization: `Bearer ${token}` };
  const base = `${API_BASE}/api/v1/orgs/${SHOWCASE_ORG}`;

  return {
    async createCheck(data: Record<string, unknown>): Promise<Staged> {
      const resp = await page.request.post(`${base}/checks`, { headers, data });
      if (resp.status() !== 201) {
        throw new Error(
          `Could not stage the check "${String(data.name)}" ` +
            `(${resp.status()}): ${await resp.text()}`,
        );
      }
      const created = await resp.json();
      return { uid: created.uid, name: created.name };
    },
    async check(uid: string): Promise<Record<string, unknown>> {
      const resp = await page.request.get(`${base}/checks/${uid}`, { headers });
      return await resp.json();
    },
    /** Newest results first, with their output. */
    async results(uid: string): Promise<Record<string, unknown>[]> {
      const resp = await page.request.get(
        `${base}/results?checkUid=${uid}&size=10&with=output`,
        { headers },
      );
      return ((await resp.json()).data ?? []) as Record<string, unknown>[];
    },
  };
}

/** Polls until `ready` holds, and fails with `what` when it never does. */
async function waitUntil(
  what: string,
  ready: () => Promise<boolean>,
  timeoutMs = 420_000,
): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (await ready()) return;
    await new Promise((resolve) => setTimeout(resolve, 3000));
  }
  throw new Error(`MQTT listening capture: timed out waiting until ${what}.`);
}

/** The message of a check's newest verdict, or of its newest result. */
async function newestMessage(api: Api, uid: string): Promise<string> {
  const results = await api.results(uid);
  const output = (results[0]?.output ?? {}) as Record<string, unknown>;
  return typeof output.message === "string" ? output.message : "";
}

/**
 * Waits until the newest row of a check is of the wanted kind. A listening
 * check gets a row for a message at each run of its broker check, and a
 * verdict once per period: which of the two is the "last result" on its page
 * depends on the second the still is taken.
 */
async function waitUntilNewestIs(
  api: Api,
  check: Staged,
  kind: "message" | "verdict",
): Promise<void> {
  await waitUntil(`the last result of ${check.name} is a ${kind}`, async () => {
    const results = await api.results(check.uid);
    const output = (results[0]?.output ?? {}) as Record<string, unknown>;
    return (output.evaluation === true) === (kind === "verdict");
  });
}

/** Waits until the broker check's kept connection serves `count` checks. */
async function waitUntilAttached(
  api: Api,
  broker: Staged,
  count: number,
): Promise<void> {
  await waitUntil(
    `${broker.name} listens for ${count} checks (is an MQTT broker reachable ` +
      `at ${BROKER.host}:${BROKER.port}, from the server too?)`,
    async () => {
      const results = await api.results(broker.uid);
      const output = (results[0]?.output ?? {}) as Record<string, unknown>;
      return Number(output.attachedChecks ?? 0) >= count;
    },
    120_000,
  );
}

async function open(page: Page, route: string): Promise<void> {
  await page.goto(`orgs/${SHOWCASE_ORG}/${route}`);
  await page.waitForLoadState("networkidle");
}

/** Scrolls `target` to the middle of the frame and writes a named still. */
async function stillOf(
  page: Page,
  target: Locator,
  name: string,
  block: "start" | "center" | "end" = "center",
): Promise<void> {
  await expect(target).toBeVisible();
  await target.evaluate(
    (element, position) =>
      element.scrollIntoView({ block: position as ScrollLogicalPosition }),
    block,
  );
  await beat(page, 500);
  await still(page, `${STILL_PREFIX}-${name}`);
}

test("MQTT listening checks", async ({ page }) => {
  // About four minutes of real waiting (see the header), plus the filming.
  test.setTimeout(900_000);

  const bootstrapToken = await apiLogin(page);
  const token = await ensureCleanShowcaseOrg(page, bootstrapToken);
  const previousUserName = await applyShowcaseIdentity(page, token);
  const api = apiFor(page, token);

  let devices: ReturnType<typeof setInterval> | undefined;

  try {
    // A broker that answers, filmed below while "Usable by other checks" is
    // turned on, and one that does not, to film "Not listening".
    const broker = await api.createCheck({
      name: "Site broker",
      slug: "site-broker",
      type: "mqtt",
      period: "00:00:30",
      config: { host: BROKER.host, port: BROKER.port },
    });
    const downBroker = await api.createCheck({
      name: "Warehouse broker",
      slug: "warehouse-broker",
      type: "mqtt",
      period: "00:00:30",
      config: { host: BROKER.host, port: BROKER.port + 1, shareConnection: true },
    });
    const humidity = await api.createCheck({
      name: "Warehouse humidity",
      slug: "warehouse-humidity",
      type: "mqtt-listen",
      period: "00:00:30",
      config: { brokerCheckUid: downBroker.uid, topic: TOPICS.humidity },
    });

    await uiLogin(page);

    // 1. The option on the broker check.
    await open(page, `checks/${broker.uid}/edit`);
    const share = page.getByTestId("check-mqtt-share-connection-switch");
    await expect(share).toHaveAttribute("aria-checked", "false");
    await share.click();
    await expect(share).toHaveAttribute("aria-checked", "true");
    await stillOf(page, share, "01-usable-by-other-checks");
    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(/\/checks\/[0-9a-f-]{36}(\?|$)/, { timeout: 15000 });

    // Two sensors staged over the API: one that will go silent, one whose
    // readings break its assertion.
    const door = await api.createCheck({
      name: "Cold room door sensor",
      slug: "cold-room-door-sensor",
      type: "mqtt-listen",
      period: "00:00:30",
      config: { brokerCheckUid: broker.uid, topic: TOPICS.door },
    });
    const boiler = await api.createCheck({
      name: "Boiler temperature",
      slug: "boiler-temperature",
      type: "mqtt-listen",
      period: "00:01:00",
      config: {
        brokerCheckUid: broker.uid,
        topic: TOPICS.boiler,
        jsonPathAssertions: {
          type: "assertion",
          path: "$.celsius",
          operator: "lt",
          value: "90",
        },
      },
    });

    // A subscription is added when the broker check next runs: publishing
    // before that would be publishing to nobody.
    await waitUntilAttached(api, broker, 2);

    // The door sensor reports once and then stays silent. The two others keep
    // reporting, the boiler above its limit.
    await mqttPublish(BROKER, [{ topic: TOPICS.door, payload: "closed" }]);
    let reading = 0;
    const report = () => {
      reading += 1;
      const messages: MqttMessage[] = [
        {
          topic: "greenhouse/north/temperature",
          payload: JSON.stringify({
            celsius: 21 + (reading % 5) * 0.3,
            humidity: 61,
          }),
        },
        {
          topic: TOPICS.boiler,
          payload: JSON.stringify({ celsius: 94 + (reading % 3) * 0.8 }),
        },
      ];
      mqttPublish(BROKER, messages).catch((err: unknown) => {
        console.log(`showcase: ${String(err)}`);
      });
    };
    report();
    devices = setInterval(report, 5000);

    // 2. A new check: the type.
    await open(page, "checks/new");
    await page.getByTestId("check-type-select").click();
    await page.keyboard.type("mqtt");
    const listenType = page.getByRole("option", { name: /MQTT listening/ });
    await expect(listenType).toBeVisible();
    await beat(page, 500);
    await still(page, `${STILL_PREFIX}-02-check-type`);
    await listenType.click();

    // 3. The broker check it listens through. Only checks that are usable by
    //    other checks are offered.
    await page.getByTestId("check-name-input").fill("Greenhouse temperature");
    await page.getByTestId("check-mqtt-listen-broker-select").click();
    const brokerOption = page.getByTestId(
      "check-mqtt-listen-broker-option-site-broker",
    );
    await expect(brokerOption).toBeVisible();
    await beat(page, 500);
    await still(page, `${STILL_PREFIX}-03-broker-check`);
    await brokerOption.click();

    // 4. The topic, and what a message must hold to count.
    await page.getByTestId("check-topic-input").fill(TOPICS.greenhouse);
    await page
      .getByTestId("check-mqtt-listen-wait-for-path-input")
      .fill("$.celsius");
    await page.getByTestId("json-assertion-add").click();
    await page.getByTestId("json-assertion-path").fill("$.celsius");
    await page.getByTestId("json-assertion-operator").click();
    await page.getByRole("option", { name: "less than", exact: true }).click();
    await page.getByTestId("json-assertion-value").fill("35");
    await page
      .getByTestId("check-mqtt-listen-output-paths-input")
      .fill("$.celsius");
    await stillOf(
      page,
      page.getByTestId("check-mqtt-listen-wait-for-path-input"),
      "04-listening-form",
    );

    // 5. One minute of silence is tighter than three runs of a broker check
    //    that runs every 30 seconds: the form says so. Two minutes is fine.
    const period = page.getByTestId("check-period-input");
    await period.fill("1");
    const warning = page.getByTestId("check-listen-period-warning");
    await stillOf(page, warning, "05-period-warning");
    await period.fill("2");
    await expect(warning).toHaveCount(0, { timeout: 10000 });

    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(/\/checks\/[0-9a-f-]{36}(\?|$)/, { timeout: 15000 });
    const created = /\/checks\/([0-9a-f-]{36})/.exec(page.url());
    if (!created) throw new Error(`Not a check page: ${page.url()}`);
    const greenhouse: Staged = {
      uid: created[1],
      name: "Greenhouse temperature",
    };

    // The wait. Each line is something the server has to conclude by itself.
    await waitUntilAttached(api, broker, 3);
    await waitUntil("the greenhouse check has a verdict", async () =>
      (await newestMessage(api, greenhouse.uid)).startsWith("Message on time"),
    );
    await waitUntil(
      "the boiler check is down",
      async () => (await api.check(boiler.uid)).status === "down",
    );
    await waitUntil(
      "the door sensor is down",
      async () => (await api.check(door.uid)).status === "down",
    );
    await waitUntil("the warehouse check is not listening", async () =>
      (await newestMessage(api, humidity.uid)).startsWith("Not listening"),
    );

    // 6. The checks, each in its state.
    await open(page, "checks");
    await beat(page, 800);
    await still(page, `${STILL_PREFIX}-06-checks-list`);

    // 7. A topic that reports on time.
    await waitUntilNewestIs(api, greenhouse, "message");
    await open(page, `checks/${greenhouse.uid}`);
    await beat(page, 800);
    await still(page, `${STILL_PREFIX}-07-message-on-time`);
    await stillOf(
      page,
      page.getByTestId("mqtt-listen-source-card"),
      "08-listening-card",
      "end",
    );
    await stillOf(
      page,
      page.getByTestId("results-failures-filter"),
      "09-signals-and-verdicts",
      "start",
    );

    // 8. The broker check: its kept connection and who listens through it.
    await open(page, `checks/${broker.uid}`);
    await stillOf(
      page,
      page.getByTestId("mqtt-shared-connection-card"),
      "10-shared-connection",
      "end",
    );

    // 9. The silent topic, and its incident.
    await open(page, `checks/${door.uid}`);
    await beat(page, 800);
    await still(page, `${STILL_PREFIX}-11-silent-topic`);
    await stillOf(
      page,
      page.getByTestId("mqtt-listen-source-card"),
      "12-silent-topic-verdict",
      "end",
    );

    // 10. Messages arrive, but they fail the assertion.
    await waitUntilNewestIs(api, boiler, "verdict");
    await open(page, `checks/${boiler.uid}`);
    await stillOf(
      page,
      page.getByTestId("mqtt-listen-source-card"),
      "13-failed-assertions",
      "end",
    );

    // 11. A broker that is down is not a silent device.
    await open(page, `checks/${humidity.uid}`);
    await beat(page, 800);
    await still(page, `${STILL_PREFIX}-14-not-listening`);
    await stillOf(
      page,
      page.getByTestId("mqtt-listen-source-card"),
      "15-not-listening-verdict",
      "end",
    );

    await open(page, "incidents");
    await beat(page, 800);
    await still(page, `${STILL_PREFIX}-16-incidents`);

    // 12. A broker check that others use cannot be deleted.
    await open(page, `checks/${broker.uid}`);
    await page.getByTestId("check-more-actions").click();
    await page.getByTestId("check-delete-item").click();
    await expect(page.getByTestId("delete-check-dialog")).toBeVisible();
    await page.getByTestId("delete-check-confirm").click();
    await expect(page.locator("[data-sonner-toaster]")).toContainText(
      "cold-room-door-sensor",
    );
    // The pointer is left where the dialog was, over the chart: move it off,
    // or the still has a chart tooltip in it.
    await page.mouse.move(640, 24);
    await beat(page, 600);
    await still(page, `${STILL_PREFIX}-17-delete-refused`);

    // 13. On a phone.
    await page.setViewportSize({ width: 390, height: 844 });
    await open(page, `checks/${greenhouse.uid}`);
    await beat(page, 800);
    await still(page, `${STILL_PREFIX}-18-mobile-check`);
    await stillOf(
      page,
      page.getByTestId("mqtt-listen-source-card"),
      "19-mobile-listening-card",
    );
    await open(page, `checks/${greenhouse.uid}/edit`);
    await stillOf(
      page,
      page.getByTestId("check-mqtt-listen-broker-select"),
      "20-mobile-form",
      "start",
    );
  } finally {
    if (devices) clearInterval(devices);
    await deleteAllChecks(page, token);
    await restoreShowcaseIdentity(page, token, previousUserName);
  }
});
