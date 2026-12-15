import { test, expect, type Page } from "@playwright/test";
import { authHeaders, createIsolatedCATJob, lockTranslationViaAPI, login, openFindStrip, seedDrafts, waitForAppFont, deleteProjectForGood } from "./helpers";

// The CAT editor's More filters popover (repetitions, lock, last human edit),
// the sorts on the Source, Translation and Match column headers, and the Find
// field's Search in toggles. Each step checks the rows the grid shows and their order.

// "apple" repeats; by length: Banana split pie 16, Zebra crossing 14,
// Cherry 6, apple 5.
const LINES = ["Zebra crossing", "apple", "Banana split pie", "apple", "Cherry"];

/** The index positions of the rows the grid shows, top to bottom. */
const shownRows = (page: Page) =>
  page.locator("[data-segment-idx]").evaluateAll(els => els.map(e => Number(e.getAttribute("data-segment-idx"))));

const count = (page: Page, shown: number) => expect(page.getByText(`${shown} / ${LINES.length}`, { exact: true })).toBeVisible();

test.describe("CAT editor More filters and sort", () => {
  let projectIds: number[] = [];
  let headers: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    await login(page);
    headers = await authHeaders(page);
  });

  test.afterEach(async ({ request }) => {
    for (const id of projectIds) await deleteProjectForGood(request, id, headers);
    projectIds = [];
  });

  test("filters by repetition, lock and editor, and sorts by source and length", async ({ page }) => {
    test.setTimeout(30_000);
    const job = await createIsolatedCATJob(page, {
      fileName: `more-filters-${Date.now()}.txt`,
      content: LINES.join("\n") + "\n",
      qaProfile: null,
      onCreated: id => projectIds.push(id),
    });
    // Drafts by this user on rows 0 and 2; row 4 is locked.
    const trs = await seedDrafts(page, job, ["Zebrastreifen", "", "Bananensplit", "", "Kirsche"]);
    await lockTranslationViaAPI(page, job, trs[4].id);
    await job.navigateToEditor(/Zebra crossing/);
    expect(await shownRows(page)).toEqual([0, 1, 2, 3, 4]);

    const edits = page.waitForResponse(r => r.url().endsWith(`/jobs/${job.jobId}/editor/edits`));
    await page.getByTestId("segment-filter-toggle").click();
    expect((await edits).ok()).toBe(true);
    await expect(page.getByTestId("segment-filter-panel")).toBeVisible();

    const repetitions = page.getByTestId("segment-filter-repetitions");
    // All six choices fit inside the popover.
    await waitForAppFont(page);
    const panelBox = (await page.getByTestId("segment-filter-panel").boundingBox())!;
    const toggleBox = (await repetitions.boundingBox())!;
    expect(toggleBox.x + toggleBox.width).toBeLessThanOrEqual(panelBox.x + panelBox.width);
    await repetitions.getByRole("radio", { name: "Repeated", exact: true }).click();
    await count(page, 2);
    expect(await shownRows(page)).toEqual([1, 3]);
    await repetitions.getByRole("radio", { name: "First occurrences", exact: true }).click();
    await count(page, 1);
    expect(await shownRows(page)).toEqual([1]);
    await repetitions.getByRole("radio", { name: "Unique only", exact: true }).click();
    await count(page, 3);
    expect(await shownRows(page)).toEqual([0, 2, 4]);
    await repetitions.getByRole("radio", { name: "Repetitions only", exact: true }).click();
    await count(page, 1);
    expect(await shownRows(page)).toEqual([3]);
    await repetitions.getByRole("radio", { name: "All except repeats", exact: true }).click();
    await count(page, 4);
    expect(await shownRows(page)).toEqual([0, 1, 2, 4]);
    await repetitions.getByRole("radio", { name: "All", exact: true }).click();

    await page.getByTestId("segment-filter-locked").getByRole("radio", { name: "Locked", exact: true }).click();
    await count(page, 1);
    expect(await shownRows(page)).toEqual([4]);
    await page.getByTestId("segment-filter-locked").getByRole("radio", { name: "All" }).click();

    // This user is the one editor; the locked row is approved, not a draft.
    await page.getByTestId("segment-filter-edited-by").click();
    const options = page.locator('[data-testid^="segment-filter-edited-by-option-"]');
    await expect(options).toHaveCount(1);
    await options.first().click();
    await page.keyboard.press("Escape");
    await count(page, 2);
    expect(await shownRows(page)).toEqual([0, 2]);

    await page.getByTestId("segment-filter-clear").click();
    await expect.poll(() => shownRows(page)).toEqual([0, 1, 2, 3, 4]);

    // The sort is a menu on the grid's Source column header.
    const sortBy = async (value: string) => {
      await page.getByTestId("segment-sort").click();
      await page.getByTestId(`segment-sort-option-${value}`).click();
      await expect(page.getByTestId(`segment-sort-option-${value}`)).toBeHidden();
    };
    await sortBy("source_asc");
    await expect.poll(() => shownRows(page)).toEqual([1, 3, 2, 4, 0]);
    // The rows carry their text, not placeholders: a sorted grid loads them
    // in the order it shows them.
    await expect(page.locator("[data-segment-idx] .segment-source-box")).toHaveText(["apple", "apple", "Banana split pie", "Cherry", "Zebra crossing"]);

    await sortBy("length_desc");
    await expect.poll(() => shownRows(page)).toEqual([2, 0, 4, 1, 3]);

    await sortBy("document");
    await expect.poll(() => shownRows(page)).toEqual([0, 1, 2, 3, 4]);
  });

  test("sorts by match and by translation", async ({ page }) => {
    test.setTimeout(30_000);
    // Row 0: 83% fuzzy, 1: MT, 2: 101%, 3: no translation, 4: 99% fuzzy.
    const unit = (id: number, source: string, target: string | null, match = "", qualifier = "") =>
      `<trans-unit id="u${id}"${match && ` openloc:match-percent="${match}"`}><source>${source}</source>` +
      (target === null ? "" : `<target state="translated"${qualifier && ` state-qualifier="${qualifier}"`}>${target}</target>`) +
      "</trans-unit>";
    const xliff = `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2" xmlns:openloc="urn:openloc:xliff">
  <file original="sort.txt" source-language="en" target-language="de" datatype="plaintext"><body>
    ${unit(0, "Save the files now.", "Speichern Sie jetzt", "83")}
    ${unit(1, "Close the window.", "Fenster schließen", "", "leveraged-mt")}
    ${unit(2, "Open the menu.", "Öffnen Sie das Menü", "101")}
    ${unit(3, "Print the page.", null)}
    ${unit(4, "Save the file.", "Datei speichern", "99")}
  </body></file>
</xliff>`;
    const job = await createIsolatedCATJob(page, {
      fileName: `match-sort-${Date.now()}.xlf`,
      content: xliff,
      targetLanguages: ["de"],
      qaProfile: null,
      onCreated: id => projectIds.push(id),
    });
    await job.navigateToEditor(/Save the files now/);
    expect(await shownRows(page)).toEqual([0, 1, 2, 3, 4]);

    const sortBy = async (column: string, value: string) => {
      await page.getByTestId(`segment-sort-${column}`).click();
      await page.getByTestId(`segment-sort-option-${value}`).click();
      await expect(page.getByTestId(`segment-sort-option-${value}`)).toBeHidden();
    };
    // TM rows by percentage, then MT, then the row with no translation.
    await sortBy("match", "match_desc");
    await expect.poll(() => shownRows(page)).toEqual([2, 4, 0, 1, 3]);
    await sortBy("match", "match_asc");
    await expect.poll(() => shownRows(page)).toEqual([0, 4, 2, 1, 3]);

    // German order puts Ö with O; the row with no translation stays last.
    await sortBy("target", "target_asc");
    await expect.poll(() => shownRows(page)).toEqual([4, 1, 2, 0, 3]);
    await sortBy("target", "target_desc");
    await expect.poll(() => shownRows(page)).toEqual([0, 2, 1, 4, 3]);
  });

  test("the language codes in the Find field choose the side the search looks in", async ({ page }) => {
    test.setTimeout(30_000);
    // "Hello" is in the source of row 0 and the translation of row 1.
    const sources = ["Hello world", "Goodbye", "Thanks"];
    const job = await createIsolatedCATJob(page, {
      fileName: `search-scope-${Date.now()}.txt`,
      content: sources.join("\n") + "\n",
      qaProfile: null,
      targetLanguages: ["de"],
      onCreated: id => projectIds.push(id),
    });
    await seedDrafts(page, job, ["Hallo Welt", "Hello again", "Danke"]);
    await job.navigateToEditor(/Hello world/);
    expect(await shownRows(page)).toEqual([0, 1, 2]);

    const searched = () => page.waitForResponse(r => r.url().includes(`/api/jobs/${job.jobId}/editor/search?`) && r.ok());
    const rowsFor = async (toggle: () => Promise<void>, expected: number[]) => {
      const answered = searched();
      await toggle();
      await answered;
      await expect.poll(() => shownRows(page)).toEqual(expected);
      await expect(page.getByText(`${expected.length} / ${sources.length}`, { exact: true })).toBeVisible();
    };

    const find = await openFindStrip(page);
    const source = page.getByTestId("segment-search-source");
    const target = page.getByTestId("segment-search-target");
    // Both sides are on by default, and show the job's own language codes
    // (upper case on screen through CSS).
    await expect(source).toHaveAttribute("aria-pressed", "true");
    await expect(target).toHaveAttribute("aria-pressed", "true");
    await expect(source).toHaveText(/^en$/i);
    await expect(target).toHaveText(/^de$/i);

    await find.fill("hello");
    await rowsFor(() => find.press("Enter"), [0, 1]);

    // Translation off: the source alone.
    await rowsFor(() => target.click(), [0]);
    await expect(target).toHaveAttribute("aria-pressed", "false");

    // The last side on stays on: a search never looks nowhere.
    await source.click();
    await expect(source).toHaveAttribute("aria-pressed", "true");
    expect(await shownRows(page)).toEqual([0]);

    // Translation on, then source off: the translation alone.
    await rowsFor(() => target.click(), [0, 1]);
    await rowsFor(() => source.click(), [1]);
    await expect(source).toHaveAttribute("aria-pressed", "false");
    await expect(target).toHaveAttribute("aria-pressed", "true");
  });
});
