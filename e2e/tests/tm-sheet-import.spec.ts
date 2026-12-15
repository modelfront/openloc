import { test, expect, type Page } from "@playwright/test";
import { authHeaders, createTMViaAPI, login, pickComboboxValue } from "./helpers";

/**
 * A customer's translation table: English, a notes column, German and French.
 * The bus has no French, and the last row has no English.
 */
const table = () => ({
  name: "devices.csv",
  mimeType: "text/csv",
  buffer: Buffer.from("English,Notes,German,French\ncar,a vehicle,Auto,voiture\nbus,,Bus,\n,,Zug,train\n"),
});

interface Entry {
  source_text: string;
  target_text: string;
  target_language: string;
  status: string;
}

test.describe("TM import from a spreadsheet", () => {
  // TMs the running test created, deleted in afterEach with headers read
  // right after login, so a test that times out still cleans up.
  const tmIds: number[] = [];
  let headers: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    await login(page);
    headers = await authHeaders(page);
  });

  test.afterEach(async ({ request }) => {
    for (const id of tmIds.splice(0)) await request.delete(`/api/tms/${id}`, { headers }).catch(() => {});
  });

  async function openNewTM(page: Page, name: string): Promise<number> {
    const id = await createTMViaAPI(page, name, { source: "en", targets: ["de", "fr"], onCreated: (tm) => tmIds.push(tm) });
    await page.goto(`/memories/${id}`);
    await expect(page.getByTestId("tm-import-input")).toBeAttached();
    return id;
  }

  async function entries(page: Page, tmId: number): Promise<Entry[]> {
    const res = await page.request.get(`/api/tms/${tmId}/entries?limit=100`, { headers });
    expect(res.ok(), await res.text()).toBe(true);
    return (await res.json()).data as Entry[];
  }

  test("a CSV goes in through the mapping dialog, one entry per filled target cell", async ({ page }) => {
    const tmId = await openNewTM(page, `Sheet import ${Date.now()}`);

    // The Import menu offers every format, and the picker takes the table.
    await page.getByTestId("tm-import-btn").click();
    await expect(page.getByTestId("tm-import-file")).toContainText("Import a file…");
    const chooser = page.waitForEvent("filechooser");
    await page.getByTestId("tm-import-file").click();
    await (await chooser).setFiles(table());

    // The dialog opens on the import's reading of the header row.
    const dialog = page.getByTestId("tm-sheet-import-mapping");
    await expect(dialog.getByRole("heading", { name: "Map the columns" })).toBeVisible();
    await expect(dialog.getByTestId("tm-sheet-import-field-A")).toContainText("Source");
    await expect(dialog.getByTestId("tm-sheet-import-field-B")).toContainText("Ignore");
    await expect(dialog.getByTestId("tm-sheet-import-language-C")).toContainText("German");
    await expect(dialog.getByTestId("tm-sheet-import-header-row")).toBeChecked();
    await expect(dialog.getByRole("table")).toContainText("voiture");

    // Without a target there is nothing to import, and the dialog says so.
    await pickComboboxValue(page, "tm-sheet-import-field-C", "ignore");
    await pickComboboxValue(page, "tm-sheet-import-field-D", "ignore");
    await expect(dialog.getByTestId("tm-sheet-import-problem")).toHaveText("Choose at least one column that holds a translation.");
    await pickComboboxValue(page, "tm-sheet-import-field-C", "target");
    await pickComboboxValue(page, "tm-sheet-import-language-C", "de");
    await pickComboboxValue(page, "tm-sheet-import-field-D", "target");
    await pickComboboxValue(page, "tm-sheet-import-language-D", "fr");
    await expect(dialog.getByTestId("tm-sheet-import-problem")).toHaveCount(0);

    const started = page.waitForResponse(
      (r) => new URL(r.url()).pathname === `/api/tms/${tmId}/import` && r.request().method() === "POST",
    );
    await dialog.getByTestId("tm-sheet-import-submit").click();
    expect((await started).status()).toBe(202);
    await expect(dialog).toHaveCount(0);

    // 3 rows × 2 targets: three cells go in; the bus's empty French cell and
    // both cells of the row without English are skipped.
    const history = page.getByTestId("tm-import-history");
    await expect(history).toBeVisible({ timeout: 15_000 });
    const row = history.getByTestId("tm-import-row").filter({ has: page.getByTestId("tm-import-breakdown") });
    await expect(row.getByTestId("tm-import-status")).toHaveText("Completed");
    await expect(row.getByTestId("tm-import-total")).toHaveText("6");
    await expect(row.getByTestId("tm-import-imported")).toHaveText("3");
    await expect(row.getByTestId("tm-import-reason-no_source")).toContainText("2 No source");
    await expect(row.getByTestId("tm-import-reason-no_translation")).toContainText("1 No translation");
    await history.getByRole("button", { name: "Close" }).click();

    // The list shows the new entries without a reload.
    await expect(page.getByText("voiture").first()).toBeVisible();
    const stored = await entries(page, tmId);
    expect(stored.map((e) => `${e.source_text}>${e.target_language}:${e.target_text}:${e.status}`).sort()).toEqual([
      "bus>de:Bus:confirmed",
      "car>de:Auto:confirmed",
      "car>fr:voiture:confirmed",
    ]);
  });

  test("a refused file keeps the mapping dialog open with the choices made", async ({ page }) => {
    const tmId = await openNewTM(page, `Refused sheet import ${Date.now()}`);
    // A header and nothing under it: the server has no row to import.
    await page.getByTestId("tm-import-input").setInputFiles({
      name: "header-only.csv",
      mimeType: "text/csv",
      buffer: Buffer.from("English,German\n"),
    });
    const dialog = page.getByTestId("tm-sheet-import-mapping");
    await expect(dialog.getByTestId("tm-sheet-import-language-B")).toContainText("German");

    const refused = page.waitForResponse(
      (r) => new URL(r.url()).pathname === `/api/tms/${tmId}/import` && r.request().method() === "POST",
    );
    await dialog.getByTestId("tm-sheet-import-submit").click();
    expect((await refused).status()).toBe(400);
    await expect(page.getByText("Import failed: The file has no rows to import.")).toBeVisible();
    await expect(dialog).toBeVisible();
    await expect(dialog.getByTestId("tm-sheet-import-field-A")).toContainText("Source");
    expect(await entries(page, tmId)).toHaveLength(0);
  });
});
