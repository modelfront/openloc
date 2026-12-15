import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect, type Page } from "@playwright/test";
import { authHeaders, login, pickComboboxValue } from "./helpers";

/**
 * The fixture is a customer glossary: one row per concept, columns English,
 * Part of speech, Definition, Example, Spanish (Mexico) and "Brazil" (a
 * heading the import cannot read), and one cell with two terms.
 */
const glossary = () => ({
  name: "glossary-multilingual.xlsx",
  mimeType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
  buffer: readFileSync(join(__dirname, "../fixtures/glossary-multilingual.xlsx")),
});

interface Concept {
  definition: string;
  terms: { language: string; text: string; status: string; part_of_speech: string; notes: string }[];
}

test.describe("Term base import with a column mapping", () => {
  // Term bases the running test created, deleted in afterEach with headers
  // read right after login, so a test that times out still cleans up.
  const baseIds: number[] = [];
  let headers: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    await login(page);
    headers = await authHeaders(page);
  });

  test.afterEach(async ({ request }) => {
    for (const id of baseIds.splice(0)) await request.delete(`/api/terminology/${id}`, { headers }).catch(() => {});
  });

  async function openNewBase(page: Page, name: string): Promise<number> {
    const res = await page.request.post("/api/terminology", { headers, data: { name, source_language: "en" } });
    expect(res.status(), await res.text()).toBe(201);
    const id = (await res.json()).data.id as number;
    baseIds.push(id);
    await page.goto(`/terminology/${id}`);
    await expect(page.getByTestId("term-import-input")).toBeAttached();
    return id;
  }

  async function concepts(page: Page, baseId: number): Promise<Concept[]> {
    const res = await page.request.get(`/api/terminology/${baseId}/concepts?limit=100`, { headers });
    expect(res.ok(), await res.text()).toBe(true);
    return (await res.json()).data as Concept[];
  }

  test("an Excel glossary is imported through the mapping dialog", async ({ page }) => {
    const baseId = await openNewBase(page, `Mapped import ${Date.now()}`);
    await page.getByTestId("term-import-input").setInputFiles(glossary());

    // The dialog opens on the import's reading of the header row.
    const dialog = page.getByTestId("term-import-mapping");
    await expect(dialog.getByRole("heading", { name: "Map the columns" })).toBeVisible();
    await expect(dialog.getByTestId("term-import-field-A")).toContainText("Source term");
    await expect(dialog.getByTestId("term-import-field-C")).toContainText("Definition");
    await expect(dialog.getByTestId("term-import-field-E")).toContainText("Target term");
    await expect(dialog.getByTestId("term-import-language-E")).toContainText("Spanish (Mexico)");
    await expect(dialog.getByTestId("term-import-header-row")).toBeChecked();
    // The first rows of the file, under the header.
    await expect(dialog.getByRole("table")).toContainText("campainha");

    // "Brazil" is a column the import could not read: the user says what it is.
    await expect(dialog.getByTestId("term-import-field-F")).toContainText("Ignore");
    await pickComboboxValue(page, "term-import-field-F", "target_term");
    await expect(dialog.getByTestId("term-import-problem")).toHaveText("Choose the language of column F.");
    await pickComboboxValue(page, "term-import-language-F", "pt-br");
    await expect(dialog.getByTestId("term-import-problem")).toHaveCount(0);
    await dialog.getByTestId("term-import-separator").fill(";");

    const imported = page.waitForResponse(
      (r) => r.url().includes(`/api/terminology/${baseId}/import/sheet`) && r.request().method() === "POST",
    );
    await dialog.getByTestId("term-import-submit").click();
    expect((await imported).status()).toBe(200);
    await expect(page.getByText("Imported 3 terms")).toBeVisible();
    await expect(dialog).toHaveCount(0);
    // The list shows the new concepts without a reload.
    await expect(page.getByText("doorbell").first()).toBeVisible();

    const stored = await concepts(page, baseId);
    expect(stored).toHaveLength(3);
    const doorbell = stored.find((c) => c.terms.some((t) => t.text === "doorbell"));
    expect(doorbell?.definition).toBe("A button at the door");
    expect(doorbell?.terms.map((t) => `${t.language}:${t.text}:${t.part_of_speech}`).sort()).toEqual([
      "en:doorbell:noun",
      "es-mx:timbre:noun",
      "pt-br:campainha:noun",
    ]);
    expect(doorbell?.terms.find((t) => t.language === "pt-br")?.notes).toBe("Example: Ring the doorbell.");
    // The separator made two terms of one cell.
    const camera = stored.find((c) => c.terms.some((t) => t.text === "camera"));
    expect(camera?.terms.filter((t) => t.language === "en").map((t) => t.text).sort()).toEqual(["cam", "camera"]);
  });

  test("a CSV with the plain columns still imports without the mapping dialog", async ({ page }) => {
    const baseId = await openNewBase(page, `Plain CSV import ${Date.now()}`);
    const imported = page.waitForResponse(
      (r) => new URL(r.url()).pathname === `/api/terminology/${baseId}/import` && r.request().method() === "POST",
    );
    await page.getByTestId("term-import-input").setInputFiles({
      name: "terms.csv",
      mimeType: "text/csv",
      buffer: Buffer.from("source_term,target_term,target_language\nhello,hola,es-mx\n"),
    });
    expect((await imported).status()).toBe(200);
    await expect(page.getByText("Imported 1 terms")).toBeVisible();
    await expect(page.getByTestId("term-import-mapping")).toHaveCount(0);

    const stored = await concepts(page, baseId);
    expect(stored.flatMap((c) => c.terms.map((t) => `${t.language}:${t.text}`)).sort()).toEqual(["en:hello", "es-mx:hola"]);
  });

  test("a CSV with other columns opens the mapping dialog; a refused import keeps it open with the choices made", async ({ page }) => {
    const baseId = await openNewBase(page, `Mapped CSV import ${Date.now()}`);
    // A header and nothing under it: the server has no row to import.
    await page.getByTestId("term-import-input").setInputFiles({
      name: "header-only.csv",
      mimeType: "text/csv",
      buffer: Buffer.from("Term,Definition,Portuguese (Brazil)\n"),
    });
    const dialog = page.getByTestId("term-import-mapping");
    await expect(dialog.getByTestId("term-import-language-C")).toContainText("Portuguese (Brazil)");
    // A CSV has no sheets to pick.
    await expect(dialog.getByTestId("term-import-sheet")).toHaveCount(0);
    await dialog.getByTestId("term-import-separator").fill(";");

    const refused = page.waitForResponse(
      (r) => r.url().includes(`/api/terminology/${baseId}/import/sheet`) && r.request().method() === "POST",
    );
    await dialog.getByTestId("term-import-submit").click();
    expect((await refused).status()).toBe(400);
    await expect(page.getByText("Import failed: The file has no rows to import.")).toBeVisible();

    // Nothing was written, and the dialog still holds what the user set.
    await expect(dialog).toBeVisible();
    await expect(dialog.getByTestId("term-import-separator")).toHaveValue(";");
    await expect(dialog.getByTestId("term-import-field-A")).toContainText("Source term");
    await expect(dialog.getByTestId("term-import-language-C")).toContainText("Portuguese (Brazil)");
    await expect(dialog.getByTestId("term-import-submit")).toBeEnabled();
    expect(await concepts(page, baseId)).toHaveLength(0);

    // The same header with a row under it imports through the dialog.
    await dialog.getByRole("button", { name: "Cancel", exact: true }).click();
    await expect(dialog).toHaveCount(0);
    await page.getByTestId("term-import-input").setInputFiles({
      name: "customer.csv",
      mimeType: "text/csv",
      buffer: Buffer.from("Term,Definition,Portuguese (Brazil)\nrouter,A network device,roteador\n"),
    });
    await expect(dialog.getByTestId("term-import-language-C")).toContainText("Portuguese (Brazil)");
    const imported = page.waitForResponse(
      (r) => r.url().includes(`/api/terminology/${baseId}/import/sheet`) && r.request().method() === "POST",
    );
    await dialog.getByTestId("term-import-submit").click();
    expect((await imported).status()).toBe(200);
    const stored = await concepts(page, baseId);
    expect(stored).toHaveLength(1);
    expect(stored[0].definition).toBe("A network device");
    expect(stored[0].terms.map((t) => `${t.language}:${t.text}`).sort()).toEqual(["en:router", "pt-br:roteador"]);
  });
});
