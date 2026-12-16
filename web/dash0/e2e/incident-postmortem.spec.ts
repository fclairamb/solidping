import { test, expect, DASH_BASE, API_BASE, getAuthToken, uniqueStamp } from "./fixtures";

// The post-mortem tab of an incident (spec 2026-11-29-04): a declared incident
// is created and resolved through the API, its post-mortem drafted from the
// timeline in the dashboard, edited and saved, and the saved copy survives a
// reload.
test.describe("Incident post-mortem", () => {
  test("draft, edit and save the post-mortem of a resolved declared incident", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}`, "Content-Type": "application/json" };
    const title = `E2E payments are slow ${uniqueStamp()}`;

    const declared = await page.request.post(`${API_BASE}/api/v1/orgs/test/incidents`, {
      headers,
      data: { title, severity: "critical", description: "Checkout takes 30 s." },
    });
    expect(declared.status()).toBe(201);
    const incident = (await declared.json()) as { uid: string; source: string };
    expect(incident.source).toBe("declared");

    const resolved = await page.request.post(
      `${API_BASE}/api/v1/orgs/test/incidents/${incident.uid}/resolve`,
      { headers, data: { note: "provider lifted the limit" } },
    );
    expect(resolved.ok()).toBeTruthy();

    await page.goto(`${DASH_BASE}/orgs/test/incidents/${incident.uid}`);
    await expect(page.getByTestId("incident-details-title")).toBeVisible();
    await expect(page.getByTestId("incident-severity-badge")).toBeVisible();

    await page.getByTestId("incident-tab-postmortem").click();
    await expect(page.getByTestId("postmortem-panel")).toBeVisible();

    const editor = page.getByTestId("postmortem-editor");
    const save = page.getByTestId("postmortem-save-button");
    await expect(editor).toHaveValue("");
    await expect(save).toBeDisabled();

    await page.getByTestId("postmortem-draft-button").click();
    await expect(editor).toHaveValue(/## Timeline/, { timeout: 10000 });
    await expect(editor).toHaveValue(new RegExp(title));
    await expect(editor).toHaveValue(/Resolved by .*provider lifted the limit/);

    const draft = await editor.inputValue();
    const edited = draft.replace("## Root cause\n\n_To be written._", "## Root cause\n\nThe payment provider rate limited us.");
    await editor.fill(edited);
    await expect(save).toBeEnabled();
    // The button is also disabled while the save is pending, so wait for the
    // response itself: reloading before it lands would drop the edit.
    const saved = page.waitForResponse(
      (r) => r.url().includes(`/incidents/${incident.uid}/postmortem`) && r.request().method() !== "GET",
    );
    await save.click();
    expect((await saved).ok()).toBeTruthy();
    await expect(save).toBeDisabled({ timeout: 10000 });

    await page.goto(`${DASH_BASE}/orgs/test/incidents/${incident.uid}?tab=postmortem`);
    await expect(page.getByTestId("postmortem-editor")).toHaveValue(/The payment provider rate limited us\./);
    await expect(page.getByTestId("postmortem-status")).not.toHaveText(/No post-mortem/);

    await page.screenshot({
      path: "test-results/screenshots/incident-postmortem.png",
      fullPage: true,
    });
  });
});
