import { test, expect, type Page } from "@playwright/test";
import { authHeaders, login, pickComboboxOption, pickFilterChipOption, selectLanguage, selectTargetLanguages } from "./helpers";
import { buildMockCMSZip } from "./extension-zip";
import { expectIntegrationPage } from "./integration-page";

// Content connectors on the Integrations page: the address sets the filters;
// an owner uploads the mock connector as a custom integration (built from
// internal/extension/testdata/mockcms — no binary is checked in), adds a source
// on its page through the form, presses Sync now and finds the new project in
// the source's history. With no endpoint set the mock is its own content
// system, so nothing leaves the stack.
// Serial: the steps share one added connector in the shared seed tenant.
test.describe.configure({ mode: "serial" });

const EXT_ID = "mockcms";
const NAME = "E2E website";

let zip: Buffer;
// The project the sync creates, removed again after the spec.
let projectId: number | null = null;

// Soft-deletes this spec's project and sources, then removes the
// connector.
async function cleanUp(page: Page) {
  const headers = await authHeaders(page);
  if (projectId !== null) {
    const res = await page.request.delete(`/api/projects/${projectId}`, { headers });
    expect([204, 404]).toContain(res.status());
    projectId = null;
  }
  const list = await page.request.get("/api/integrations/connections", { headers });
  if (list.ok()) {
    for (const c of (await list.json()).data as Array<{ id: number; name: string }>) {
      if (c.name === NAME) {
        const res = await page.request.delete(`/api/integrations/connections/${c.id}`, { headers });
        expect([204, 404]).toContain(res.status());
      }
    }
  }
  const res = await page.request.delete(`/api/ai/extensions/${EXT_ID}`, { headers });
  expect([204, 404]).toContain(res.status());
}

test.describe("Content connectors", () => {
  test.beforeAll(async ({ browser }) => {
    // The first wasm build can take a while; Go caches it after that.
    test.setTimeout(180_000);
    zip = buildMockCMSZip();
    // A run that died half-way leaves its connector behind.
    const page = await browser.newPage();
    await login(page);
    await cleanUp(page);
    await page.close();
  });

  test.afterAll(async ({ browser }) => {
    const page = await browser.newPage();
    await login(page);
    await cleanUp(page);
    await page.close();
  });

  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  const listRow = (page: Page, id: string) =>
    page.locator(`[data-testid="integration-row"][data-integration="${id}"]`);

  // The filter logic itself is unit-tested (integrations.test.ts,
  // IntegrationsPage.filters.test.tsx); here the real page reads the address
  // on load and keeps the search across a reload.
  test("the address sets the filters and they survive a reload", async ({ page }) => {
    // A language model translates, scores and post-edits, so MT keeps it
    // beside the MT provider.
    await page.goto("/integrations?type=mt");
    const deepl = listRow(page, "deepl");
    const claude = listRow(page, "claude");
    const assistant = listRow(page, "claude-assistant");
    const bar = page.getByTestId("integration-filter-bar");
    await expect(bar.getByTestId("filter-type")).toContainText("MT");
    await expect(deepl).toBeVisible();
    await expect(deepl.getByTestId("integration-type")).toHaveText(["MT"]);
    await expect(claude.getByTestId("integration-type")).toHaveText(["MT", "QE", "APE"]);
    await expect(assistant).toHaveCount(0);

    await bar.getByTestId("integration-filters-clear").click();
    await expect(page).toHaveURL(/\/integrations$/);

    const search = bar.getByTestId("integration-search");
    await search.fill("deepl");
    await expect(page).toHaveURL(/\/integrations\?q=deepl$/);
    await page.reload();
    await expect(search).toHaveValue("deepl");
    await expect(deepl).toBeVisible();
    await expect(claude).toHaveCount(0);
    // Under the list, the way to the Store, where the integrations not built yet are too.
    await expect(page.getByTestId("integrations-store-link")).toHaveAttribute("href", /^https?:\/\//);
  });

  test("upload the connector, add a source and sync it", async ({ page }) => {
    // The upload, the key check and the sync each run the WASM module; a
    // fresh server compiles it once.
    test.setTimeout(60_000);
    // The list holds nothing of this spec's yet; the upload starts from its header.
    await page.goto("/integrations");
    const row = listRow(page, EXT_ID);
    await expect(listRow(page, "deepl")).toBeVisible();
    await expect(row).toHaveCount(0);
    await page.getByTestId("integration-new").click();
    const dialog = page.getByTestId("new-integration-dialog");
    await expect(dialog.getByTestId("new-integration-upload")).toBeVisible();
    await dialog.getByTestId("new-integration-file").setInputFiles({ name: "mockcms.zip", mimeType: "application/zip", buffer: zip });
    // The server checked it: the details come filled from the manifest.
    await expect(dialog.getByTestId("new-integration-details-name")).toHaveValue("Mock CMS");
    const [upload] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith("/api/ai/extensions") && r.request().method() === "POST"),
      dialog.getByTestId("new-integration-details-submit").click(),
    ]);
    expect(upload.status()).toBe(201);

    // The upload lands on the integration's own page.
    await expectIntegrationPage(page, EXT_ID);
    const summary = page.getByTestId("integration-summary");
    await expect(page.getByTestId("integration-added")).toBeVisible();
    await expect(page.getByTestId("integration-add")).toHaveCount(0);
    await expect(summary.getByTestId("extension-tier-sideloaded")).toBeVisible();
    await expect(summary.getByTestId("integration-status")).toHaveText("No sources");
    await expect(summary.getByTestId("integration-version")).toHaveText("Version 1.0.0");

    // A search by name finds it, with its trust level on the row; the Show
    // filter keeps it under Added only.
    await page.goto("/integrations");
    await page.getByTestId("integration-search").fill("Mock CMS");
    await expect(page).toHaveURL(/\/integrations\?q=Mock(\+|%20)CMS$/);
    await expect(row.getByTestId("integration-added")).toBeVisible();
    await expect(row.getByTestId("integration-type")).toHaveText("Content");
    await expect(row.getByTestId("extension-tier-sideloaded")).toHaveText("Custom");
    await expect(listRow(page, "deepl")).toHaveCount(0);
    await pickFilterChipOption(page, "filter-show", "filter-show-not_added");
    await expect(page).toHaveURL(/[?&]show=not_added(&|$)/);
    await expect(row).toHaveCount(0);
    await pickFilterChipOption(page, "filter-show", "filter-show-added");
    await expect(page).toHaveURL(/[?&]show=added(&|$)/);
    await expect(row.getByTestId("integration-added")).toBeVisible();
    await row.getByTestId("integration-row-link").click();
    await expectIntegrationPage(page, EXT_ID);

    const instances = page.getByTestId("instances-section");
    await expect(instances).toContainText("No sources yet.");
    await expect(instances.getByTestId("instance-add")).toHaveText("Add source");
    await instances.getByTestId("instance-add").click();
    await expect(page).toHaveURL(new RegExp(`/integrations/connections/new\\?ext=${EXT_ID}`));

    // The manifest's config fields are the form's fields.
    await page.getByTestId("connection-name").fill(NAME);
    await page.getByTestId("connection-token").fill("e2e-connector-token");
    await page.getByTestId("connection-config-space").fill("website");
    await pickComboboxOption(page, page.getByTestId("connection-template"), /.+/);
    await selectLanguage(page, page.locator('[data-field="source_language"]').getByTestId("lang"), "en");
    await selectTargetLanguages(page, page.locator('[data-field="target_languages"]').getByTestId("lang"), ["fr"]);
    await expect(page.getByTestId("connection-submit")).toHaveText("Add source");
    const [created] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith("/api/integrations/connections") && r.request().method() === "POST"),
      page.getByTestId("connection-submit").click(),
    ]);
    expect(created.status()).toBe(201);
    const conn = (await created.json()).data as { id: number; has_token: boolean; key_last4: string };
    expect(conn.has_token).toBe(true);
    expect(conn.key_last4).toBe("oken");
    await expect(page).toHaveURL(new RegExp(`/integrations/connections/${conn.id}$`));

    // Sync now takes in the connector's two files as one project.
    const [synced] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith(`/api/integrations/connections/${conn.id}/sync`) && r.request().method() === "POST"),
      page.getByTestId("connection-sync").click(),
    ]);
    expect(synced.status()).toBe(202);
    type Run = { status: string; items_changed: number; project_id: number | null };
    let run: Run | undefined;
    await expect.poll(async () => {
      const res = await page.request.get(`/api/integrations/connections/${conn.id}/runs`, { headers: await authHeaders(page) });
      run = ((await res.json()).data as Run[])[0];
      return run?.status;
    }, { timeout: 30_000 }).toBe("succeeded");
    expect(run?.items_changed).toBe(2);
    expect(run?.project_id).not.toBeNull();
    projectId = run!.project_id;
    const files = await page.request.get(`/api/projects/${projectId}/files`, { headers: await authHeaders(page) });
    expect(((await files.json()).data as Array<{ name: string }>).map((f) => f.name).sort()).toEqual(["app.json", "home.json"]);

    await page.goto(`/integrations/connections/${conn.id}/history`);
    await expect(page.getByTestId("connection-run-status").first()).toHaveText("Succeeded");
    await expect(page.getByRole("link", { name: "Open project" })).toBeVisible();

    // The source is listed on its integration's page, and the list counts it.
    await page.goto(`/integrations/${EXT_ID}`);
    const connRow = instances.getByTestId(`connection-row-${conn.id}`);
    await expect(connRow.getByTestId("connection-link")).toHaveText(NAME);
    await expect(connRow.getByTestId("connection-status")).toHaveText("Active");
    await page.goto("/integrations");
    await expect(row.getByTestId("integration-status")).toHaveText("1 source");

    // Remove from its page: the integration is no longer added, and the
    // source stays, kept but unable to sync.
    await row.getByTestId("integration-row-link").click();
    await expectIntegrationPage(page, EXT_ID);
    await page.getByTestId("integration-remove").click();
    await expect(page.getByRole("alertdialog")).toContainText("Remove Mock CMS?");
    await expect(page.getByRole("alertdialog")).toContainText("Its source stops syncing");
    const [removed] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith(`/api/ai/extensions/${EXT_ID}`) && r.request().method() === "DELETE"),
      page.getByTestId("integration-remove-confirm").click(),
    ]);
    expect(removed.status()).toBe(204);
    await expect(page).toHaveURL(/\/integrations$/);
    // Its leftover row stays in the list, not added and so with no status.
    await expect(row.getByTestId("integration-row-link")).toBeVisible();
    await expect(row.getByTestId("integration-status")).toHaveCount(0);
    await expect(row.getByTestId("integration-added")).toHaveCount(0);
    // Added no longer holds it; a provider OpenLoc ships with shows the list is loaded.
    await page.goto("/integrations?show=added");
    await expect(listRow(page, "deepl")).toBeVisible();
    await expect(row).toHaveCount(0);
    // Its page still holds the source, which says why it stopped.
    await page.goto(`/integrations/${EXT_ID}`);
    await expect(connRow.getByTestId("connection-status")).toHaveText("Integration removed");
    await expect(instances.getByTestId("instance-add")).toHaveCount(0);
    await connRow.getByTestId("connection-link").click();
    await expect(page).toHaveURL(new RegExp(`/integrations/connections/${conn.id}$`));
    await expect(page.getByTestId("connection-sync")).toBeDisabled();
  });
});
