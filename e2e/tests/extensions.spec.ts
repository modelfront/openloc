import { test, expect, type Page } from "@playwright/test";
import { authHeaders, login, pickFilterChipOption } from "./helpers";
import { buildMockQEZip, buildMockQEZipAs, zipStored } from "./extension-zip";
import { expectIntegrationPage } from "./integration-page";

// Custom providers on Integrations: an owner uploads the mock QE extension
// (built from internal/extension/testdata/mockqe — no binary is checked in)
// as a custom integration, lands on its page with its details and keys, adds
// a key there, renames it, and removes it again from the same page.
// Serial: the steps share one added extension in the shared seed tenant.
test.describe.configure({ mode: "serial" });

const EXT_ID = "mockqe";
const PROVIDER = `ext:${EXT_ID}`;

let zip: Buffer;
// The same extension under a built-in provider's id.
let reservedZip: Buffer;

// Removes the extension; its keys and endpoints go with it.
async function removeMockQE(page: Page) {
  const res = await page.request.delete(`/api/ai/extensions/${EXT_ID}`, { headers: await authHeaders(page) });
  expect([204, 404]).toContain(res.status());
}

test.describe("AI custom providers", () => {
  test.beforeAll(async ({ browser }) => {
    // The first wasm build can take a while; Go caches it after that.
    test.setTimeout(180_000);
    zip = buildMockQEZip();
    reservedZip = buildMockQEZipAs("deepl", "Not DeepL", "1.0.0");
    // A run that died half-way leaves its extension behind.
    const page = await browser.newPage();
    await login(page);
    await removeMockQE(page);
    await page.close();
  });

  test.afterAll(async ({ browser }) => {
    const page = await browser.newPage();
    await login(page);
    await removeMockQE(page);
    await page.close();
  });

  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  const row = (page: Page) =>
    page.getByTestId("integration-row").and(page.locator(`[data-integration="${EXT_ID}"]`));

  // Opens the New integration dialog; the returned upload sends a zip through it.
  async function openUploadDialog(page: Page) {
    await page.goto("/integrations");
    await page.getByTestId("integration-new").click();
    const dialog = page.getByTestId("new-integration-dialog");
    await expect(dialog.getByTestId("new-integration-upload")).toBeVisible();
    // The server checks the zip first; a refusal is that answer, else the
    // details step's Add sends it.
    return async (name: string, buffer: Buffer) => {
      const [checked] = await Promise.all([
        page.waitForResponse((r) => r.url().endsWith("/api/ai/extensions/inspect") && r.request().method() === "POST"),
        dialog.getByTestId("new-integration-file").setInputFiles({ name, mimeType: "application/zip", buffer }),
      ]);
      if (!checked.ok()) return checked;
      const [res] = await Promise.all([
        page.waitForResponse((r) => r.url().endsWith("/api/ai/extensions") && r.request().method() === "POST"),
        dialog.getByTestId("new-integration-details-submit").click(),
      ]);
      return res;
    };
  }

  test("a package without a manifest is refused with the server's reason", async ({ page }) => {
    const upload = await openUploadDialog(page);
    const res = await upload("broken.zip", zipStored({ "README.txt": Buffer.from("not an extension") }));
    expect(res.status()).toBe(400);
    const body = await res.json();
    expect(body.error.field).toBe("file");
    // The dialog stays open on the list and says why.
    await expect(page.getByTestId("new-integration-dialog").getByTestId("new-integration-error")).toHaveText(body.error.message);
    await expect(page).toHaveURL(/\/integrations$/);
    await expect(page.getByTestId("integrations-list")).toBeVisible();
    await expect(row(page)).toHaveCount(0);
  });

  test("a package that takes a built-in provider's address is refused", async ({ page }) => {
    const upload = await openUploadDialog(page);
    const res = await upload("deepl.zip", reservedZip);
    expect(res.status()).toBe(400);
    const body = await res.json();
    await expect(page.getByTestId("new-integration-error")).toHaveText(body.error.message);
    // The built-in provider is untouched: no extension stands behind its id.
    const list = await page.request.get("/api/ai/extensions", { headers: await authHeaders(page) });
    expect(list.status()).toBe(200);
    expect(((await list.json()).data as Array<{ id: string }>).map((e) => e.id)).not.toContain("deepl");
  });

  test("upload the custom provider, then add a key on its page", async ({ page }) => {
    // The upload and the key check each compile the WASM module once on a
    // fresh server, which alone can take several seconds.
    test.setTimeout(30_000);
    const upload = await openUploadDialog(page);
    expect((await upload("mockqe.zip", zip)).status()).toBe(201);

    // The upload lands on the integration's own page, keys open.
    await expectIntegrationPage(page, EXT_ID);
    await expect(page.getByRole("main")).toContainText("Mock QE");
    const summary = page.getByTestId("integration-summary");
    await expect(page.getByTestId("integration-added")).toBeVisible();
    await expect(summary.getByTestId("integration-status")).toHaveText("No keys");
    const panel = page.getByTestId("integration-keys").getByTestId("ai-connection-panel");
    const details = panel.getByTestId("ai-custom-provider-details");
    await expect(details).toContainText("Version 1.0.0");
    await expect(details).toContainText("Sends data to: the endpoint set on its key");
    // The manifest has a base_url setting, so the endpoint form is there,
    // under its own heading.
    const endpoint = panel.getByTestId("ai-connection-endpoint");
    await expect(endpoint).toContainText("Endpoint");
    await expect(endpoint.getByTestId("ai-connection-form").getByTestId("ai-connection-base-url")).toBeVisible();

    await panel.getByTestId("ai-token-add").click();
    const form = panel.getByTestId("ai-token-form");
    await expect(form).toContainText("API token");
    await form.getByTestId("ai-token-api-key").fill("e2e-extension-key");
    const [created] = await Promise.all([
      page.waitForResponse((r) => r.url().includes(`/api/ai/vendors/${PROVIDER}/tokens`) && r.request().method() === "POST"),
      form.getByRole("button", { name: "Add" }).click(),
    ]);
    // With no endpoint set, mockqe's check_key accepts any key.
    expect(created.status()).toBe(201);
    const token = (await created.json()).data as { id: number; purpose: string };
    expect(token.purpose).toBe("engine");
    await expect(panel.getByTestId(`ai-token-row-${token.id}`)).toBeVisible();
    await expect(summary.getByTestId("integration-status")).toHaveText("1 key");

    // The Show filter (Added) keeps it, with its key counted and its trust
    // level on the row.
    await page.goto("/integrations");
    await pickFilterChipOption(page, "filter-show", "filter-show-added");
    await expect(page).toHaveURL(/\/integrations\?show=added$/);
    await expect(row(page).getByTestId("extension-tier-sideloaded")).toHaveText("Custom");
    await expect(row(page).getByTestId("integration-row-link")).toHaveText("Mock QE");
    await expect(row(page).getByTestId("integration-status")).toHaveText("1 key");
    await expect(row(page).getByTestId("integration-added")).toBeVisible();
  });

  test("edit its name and description on its page, with no new zip", async ({ page }) => {
    // Sets the details through the dialog and checks the page shows them.
    async function save(name: string, description: string) {
      await page.goto(`/integrations/${EXT_ID}`);
      await page.getByTestId("integration-edit-details").click();
      const dialog = page.getByTestId("integration-details-dialog");
      await dialog.getByTestId("integration-details-name").fill(name);
      await dialog.getByTestId("integration-details-description").fill(description);
      const [res] = await Promise.all([
        page.waitForResponse((r) => r.url().endsWith(`/api/ai/extensions/${EXT_ID}`) && r.request().method() === "PATCH"),
        dialog.getByTestId("integration-details-submit").click(),
      ]);
      expect(res.status()).toBe(200);
      await expect(dialog).toHaveCount(0);
      await expect(page.getByRole("navigation", { name: "Breadcrumb" })).toContainText(name);
    }
    await save("Mock Review", "Scores our own translations.");
    await expect(page.getByTestId("integration-about")).toContainText("Scores our own translations.");
    // Back to the manifest's name, which the next step reads.
    await save("Mock QE", "");
  });

  test("remove the custom provider after confirming", async ({ page }) => {
    await page.goto(`/integrations/${EXT_ID}`);
    await page.getByTestId("integration-remove").click();
    const dialog = page.getByRole("alertdialog");
    await expect(dialog).toContainText("Remove Mock QE?");
    const [res] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith(`/api/ai/extensions/${EXT_ID}`) && r.request().method() === "DELETE"),
      dialog.getByTestId("integration-remove-confirm").click(),
    ]);
    expect(res.status()).toBe(204);
    await expect(page).toHaveURL(/\/integrations$/);
    await expect(page.getByTestId("integrations-list")).toBeVisible();
    await expect(row(page)).toHaveCount(0);
  });
});
