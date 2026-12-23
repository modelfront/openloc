import { readFile } from "node:fs/promises";
import { test, expect } from "@playwright/test";
import { login, authHeaders, getSeedProjectId, createIsolatedCATJob, withResizeStripsHidden } from "./helpers";

test.describe("Project Analyses", () => {
  // In order, never side by side: one test changes the organization's
  // analysis bands, which the others read.
  test.describe.configure({ mode: "default" });

  // Analyses a test created, deleted in afterEach rather than in the test's
  // finally: the hook has its own time budget, so a slow step reports its own
  // error instead of the cleanup's timeout. Headers are read right after
  // login and the delete goes through the `request` fixture, so it works
  // whatever state the page is in. Best-effort: a failed cleanup never
  // changes a test's result.
  let analysisIds: number[] = [];
  let headers: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    await login(page);
    headers = await authHeaders(page);
  });

  // The organization's bands a test changed, put back after it.
  let orgBands: unknown;
  // The project a test made, deleted after it.
  let projectCleanup: (() => Promise<void>) | undefined;

  test.afterEach(async ({ request }) => {
    for (const id of analysisIds) await request.delete(`/api/analyses/${id}`, { headers }).catch(() => {});
    analysisIds = [];
    if (orgBands) await request.put("/api/org/settings", { headers, data: { analysis_bands: orgBands } }).catch(() => {});
    orgBands = undefined;
    if (projectCleanup) await projectCleanup().catch(() => {});
    projectCleanup = undefined;
  });

  test("create a leverage snapshot, wait for it to compute, and read the band breakdown", async ({
    page,
  }) => {
    test.setTimeout(60_000);

    const projectId = await getSeedProjectId(page, "Demo Project");

    await page.goto(`/projects/${projectId}/files`);
    await page.getByRole("link", { name: /analyses/i }).click();
    await expect(page.getByRole("heading", { name: /saved analyses/i })).toBeVisible();

    const createResp = page.waitForResponse(
      (r) =>
        new RegExp(`/api/projects/${projectId}/analyses$`).test(r.url()) &&
        r.request().method() === "POST",
    );
    await page.getByRole("button", { name: /new analysis/i }).click();
    await expect(page.getByRole("dialog")).toBeVisible();
    await page.getByRole("button", { name: /run analysis/i }).click();
    const created = await createResp;
    expect(created.ok(), "POST /analyses should succeed").toBe(true);
    const analysisId: number = (await created.json()).data.id;
    analysisIds.push(analysisId);

    // A row shows completion only through data-status and by becoming
    // clickable (no status badge). Wait for data-status to flip to
    // completed, then open it.
    const row = page.locator(`[data-testid="analysis-row-${analysisId}"]`);
    await expect(
      row,
      "worker should finish and the row status should flip to completed",
    ).toHaveAttribute("data-status", "completed", { timeout: 45_000 });

    await row.click();

    await expect(
      page.getByRole("heading", { name: /→ (es|fr|de)/ }).first(),
      "a completed analysis must render a per-language breakdown (real computed rows, not an empty table)",
    ).toBeVisible({ timeout: 10_000 });
    await expect(page.getByText("100%").first()).toBeVisible();
    await expect(page.getByText("85–99%").first()).toBeVisible();

    // The opened details stay inside the list's frame, and the breakdown
    // fits its own box until the file column is widened.
    const detail = page.locator(`[data-testid="analysis-detail-${analysisId}"]`);
    const overflow = () => detail.evaluate(d => {
      const outer = d.closest("table")!.parentElement!;
      const inner = d.querySelector("table")!.parentElement!;
      return {
        outer: outer.scrollWidth > outer.clientWidth,
        inner: inner.scrollWidth > inner.clientWidth,
      };
    });
    expect(await overflow(), "nothing scrolls sideways by default").toEqual({ outer: false, inner: false });

    const fileHandle = detail.getByRole("separator", { name: "Resize file column" }).first();
    await fileHandle.focus();
    for (let i = 0; i < 25; i++) await fileHandle.press("ArrowRight");
    expect(await overflow(), "a widened file column scrolls the breakdown, not the list").toEqual({ outer: false, inner: true });
    await fileHandle.dblclick();

    const metric = detail.getByRole("radiogroup", { name: "Metric" });
    await metric.getByRole("radio", { name: "Segments" }).click();
    await expect(metric.getByRole("radio", { name: "Segments" })).toHaveAttribute(
      "aria-checked",
      "true",
    );
    await metric.getByRole("radio", { name: "Characters" }).click();
    await expect(metric.getByRole("radio", { name: "Characters" })).toHaveAttribute(
      "aria-checked",
      "true",
    );

    // Expand shows every count at once, as the download does: Segments,
    // Words and Characters under each band and the Total, and a totals row
    // per language.
    await detail.getByRole("button", { name: "Expand" }).click();
    const full = page.getByTestId(`analysis-full-${analysisId}`);
    await expect(full.getByRole("heading", { level: 2 })).toBeVisible();
    for (const name of ["Segments", "Words", "Characters"]) {
      await expect(full.getByRole("columnheader", { name, exact: true })).toHaveCount(7);
    }
    const totalCell = full.getByRole("cell", { name: "Total", exact: true }).first();
    await expect(totalCell).toBeVisible();
    await expect(full.getByRole("cell", { name: "Total, all languages" }), "three languages get a total of all of them").toBeVisible();

    // The search narrows the rows, and Clear filters brings them back.
    const search = full.getByRole("textbox", { name: "Search files" });
    await search.fill("no-file-is-called-this");
    await expect(full.getByText("No files match the filters.")).toBeVisible();
    await full.getByTestId("analysis-filter-clear").click();
    await expect(search).toHaveValue("");
    await expect(totalCell).toBeVisible();

    // The table is wider than the window: the counts scroll sideways under
    // the file column, which stays in place. Measured once the dialog's
    // zoom-in has ended, or the first position is mid-animation.
    await full.evaluate(d => Promise.all(d.getAnimations().map(a => a.finished)));
    const band = full.getByRole("columnheader", { name: "New", exact: true });
    const fileX = (await totalCell.boundingBox())!.x;
    const bandX = (await band.boundingBox())!.x;
    const scrolled = await full.getByTestId("analysis-full-table").evaluate(t => {
      const scroller = [...t.querySelectorAll<HTMLElement>("div")].find(d => d.scrollWidth > d.clientWidth);
      if (!scroller) return false;
      scroller.scrollLeft = 400;
      return true;
    });
    expect(scrolled, "the full table scrolls sideways").toBe(true);
    await expect.poll(async () => (await band.boundingBox())!.x, "the band columns move").toBeLessThan(bandX - 300);
    expect((await totalCell.boundingBox())!.x, "the file column stays").toBe(fileX);

    // Scrolled down, the column headers stay at the top of the table. A
    // short window makes the rows overflow.
    await page.setViewportSize({ width: 1280, height: 400 });
    const table = full.getByTestId("analysis-full-table");
    await expect.poll(() => table.evaluate(t => {
      const s = t.querySelector<HTMLElement>(".overflow-y-auto")!;
      return s.scrollHeight - s.clientHeight;
    }), "the rows overflow the short window").toBeGreaterThan(40);
    const after = await table.evaluate(async t => {
      const s = t.querySelector<HTMLElement>(".overflow-y-auto")!;
      s.scrollTop = s.scrollHeight;
      await new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
      const header = [...t.querySelectorAll("th")].find(h => h.textContent === "Segments")!;
      return { scrolled: s.scrollTop, scrollerTop: s.getBoundingClientRect().top, headerTop: header.getBoundingClientRect().top };
    });
    expect(after.scrolled, "the rows scrolled").toBeGreaterThan(40);
    expect(after.headerTop, "the header stays in view").toBeGreaterThanOrEqual(after.scrollerTop);

    await page.keyboard.press("Escape");
    await expect(full).toBeHidden();
    await expect(detail, "closing Expand leaves the row open").toBeVisible();
  });

  // The default analysis name carries the file name, so one long unbreakable
  // name reaches the list's Name column and the breakdown's File column.
  test("an unbreakably long file name keeps the analyses list and its details in shape", async ({ page }) => {
    test.setTimeout(60_000);
    const longName = "quarterlyfinancialstatementsconsolidatedreportfinalversion".repeat(3) + ".txt";
    const { projectId, cleanup } = await createIsolatedCATJob(page, { fileName: longName, content: "Hello overflow test." });

    try {
      await page.goto(`/projects/${projectId}/analyses`);
      const created = page.waitForResponse(r => new RegExp(`/api/projects/${projectId}/analyses$`).test(r.url()) && r.request().method() === "POST");
      await page.getByRole("button", { name: /new analysis/i }).click();
      await page.getByRole("button", { name: /run analysis/i }).click();
      const analysisId: number = (await (await created).json()).data.id;

      const row = page.locator(`[data-testid="analysis-row-${analysisId}"]`);
      await expect(row).toHaveAttribute("data-status", "completed", { timeout: 45_000 });

      const list = page.locator('[data-guide="project_analyses.list"]');
      expect(await collectOverflows(list), "the closed list stays inside its box").toEqual([]);

      // The Jobs column keeps its place instead of being pushed by the name.
      const jobsHeader = (await list.getByRole("columnheader", { name: "Jobs" }).boundingBox())!;
      const jobsCell = (await row.locator("td").nth(1).boundingBox())!;
      expect(Math.abs(jobsCell.x - jobsHeader.x), "Jobs cell under its header").toBeLessThan(2);

      await row.click();
      await expect(page.locator(`[data-testid="analysis-detail-${analysisId}"]`).getByRole("table").first()).toBeVisible();
      expect(await collectOverflows(list), "the opened details stay inside the list's box").toEqual([]);
    } finally {
      await cleanup();
    }
  });

  // The dialog is a CSS grid. Grid items have min-width:auto, so an
  // unbreakable string whose min-content exceeds the dialog width (a long
  // file name with no spaces) inflates the implicit column track and every
  // child renders wider than the dialog box itself — content spills over the
  // backdrop. Only triggers when the name is long enough that its min-content
  // beats the dialog's max-width, which is why short names look fine.
  test("dialog content stays inside the dialog for an unbreakably long file name", async ({
    page,
  }) => {
    // Own project, not the shared seed one: this file never runs pretranslate,
    // and an incomplete job in Demo Project breaks the leverage-snapshot
    // test's "select all jobs" gate when the two run in parallel.
    const longName =
      "ksdhfkjshdfkjshdkjfhskdjfhksjdhfksjhdfkjshkfjdhskjdfhkjsdhfdemo".repeat(3) + ".txt";
    const { projectId, cleanup } = await createIsolatedCATJob(page, {
      fileName: longName,
      content: "Hello overflow test.",
    });

    try {
      await page.goto(`/projects/${projectId}/files`);
      await page.getByRole("link", { name: /analyses/i }).click();
      await page.getByRole("button", { name: /new analysis/i }).click();

      const dialog = page.getByRole("dialog");
      await expect(dialog).toBeVisible();
      // Don't measure until the job list actually shows the long-named job.
      await expect(dialog.getByText(longName.slice(0, 40)).first()).toBeVisible();

      expect(
        await collectOverflows(dialog),
        "no element inside the dialog may render wider than the dialog box",
      ).toEqual([]);

      // Same file name through the OTHER dialog family: the delete-file
      // ConfirmDialog interpolates the name into AlertDialogTitle, which has
      // no word-breaking of its own — the long name must wrap, not spill.
      await page.keyboard.press("Escape");
      await page.getByRole("link", { name: /^files$/i }).click();
      const fileRow = page.getByText(longName.slice(0, 40)).first();
      await fileRow.hover();
      await page.getByRole("button", { name: /delete file/i }).click();
      const confirm = page.getByRole("alertdialog");
      await expect(confirm).toBeVisible();
      expect(
        await collectOverflows(confirm),
        "no element inside the confirm dialog may render or scroll wider than its box",
      ).toEqual([]);
      await confirm.getByRole("button", { name: /cancel/i }).click();
    } finally {
      await cleanup();
    }
  });

  test("downloads a completed analysis as CSV and XLSX from its row", async ({ page }) => {
    test.setTimeout(60_000);
    const { projectId, cleanup } = await createIsolatedCATJob(page, { fileName: "export-check.txt", content: "Hello export test." });

    try {
      await page.goto(`/projects/${projectId}/analyses`);
      const created = page.waitForResponse(r => new RegExp(`/api/projects/${projectId}/analyses$`).test(r.url()) && r.request().method() === "POST");
      await page.getByRole("button", { name: /new analysis/i }).click();
      await page.getByRole("button", { name: /run analysis/i }).click();
      const analysisId: number = (await (await created).json()).data.id;

      const row = page.locator(`[data-testid="analysis-row-${analysisId}"]`);
      await expect(row).toHaveAttribute("data-status", "completed", { timeout: 45_000 });
      const detail = page.locator(`[data-testid="analysis-detail-${analysisId}"]`);

      await page.getByTestId(`analysis-export-${analysisId}`).click();
      const csvDownload = page.waitForEvent("download");
      await page.getByTestId(`analysis-export-${analysisId}-csv`).click();
      const csv = await csvDownload;
      expect(csv.suggestedFilename()).toMatch(/ \d{4}-\d{2}-\d{2}\.csv$/);
      const lines = (await readFile(await csv.path(), "utf8")).replace(/^\uFEFF/, "").trim().split(/\r?\n/);
      expect(lines[0]).toMatch(/^File,Target language,Repetitions segments,/);
      expect(lines.length, "one line per file and target language, no totals").toBe(2);
      expect(lines[1]).toContain("export-check");

      // Picking a format downloads; it does not open the row underneath.
      await expect(detail).toHaveCount(0);

      await page.getByTestId(`analysis-export-${analysisId}`).click();
      const xlsxDownload = page.waitForEvent("download");
      await page.getByTestId(`analysis-export-${analysisId}-xlsx`).click();
      const xlsx = await xlsxDownload;
      expect(xlsx.suggestedFilename()).toMatch(/\.xlsx$/);
      const bytes = await readFile(await xlsx.path());
      expect(bytes.subarray(0, 2).toString(), "an XLSX is a zip").toBe("PK");
      await expect(detail).toHaveCount(0);
    } finally {
      await cleanup();
    }
  });
  test("an owner sets the analysis bands and weights, and a new analysis shows weighted words", async ({ page }) => {
    test.setTimeout(60_000);
    type Setup = { repetitions: number; tm_101: number; tm_100: number; fuzzy: { min: number; weight_pct: number }[]; new: number; qe: number };
    const before = await page.request.get("/api/org/settings", { headers });
    expect(before.ok(), `read org settings: ${before.status()}`).toBe(true);
    const initial = ((await before.json()) as { analysis_bands: Setup }).analysis_bands;
    orgBands = initial;

    await page.goto("/org/settings");
    const first = page.getByTestId("org-analysis-bands-start-0");
    await expect(first).toHaveValue(String(initial.fuzzy[0].min));
    const save = page.getByTestId("org-analysis-bands-save");
    await expect(save).toHaveAttribute("aria-disabled", "true");

    await first.fill("95");
    await page.getByTestId("org-analysis-bands-weight-0").fill("15");
    await page.getByTestId("org-analysis-bands-add").click();
    await page.getByTestId("org-analysis-bands-weight-new").fill("40");
    const lowest = Math.min(...initial.fuzzy.map(f => f.min));
    const want: Setup = {
      ...initial,
      new: 40,
      fuzzy: [{ min: 95, weight_pct: 15 }, ...initial.fuzzy.slice(1), { min: lowest - 10, weight_pct: initial.new }]
        .sort((x, y) => y.min - x.min),
    };
    const [res] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith("/api/org/settings") && r.request().method() === "PUT"),
      save.click(),
    ]);
    expect(res.ok(), `save analysis bands: ${res.status()}`).toBe(true);
    expect(res.request().postDataJSON(), "only the bands are sent").toEqual({ analysis_bands: want });
    await expect(save).toHaveAttribute("aria-disabled", "true");

    // A reload shows what the server stored.
    await page.reload();
    await expect(page.getByTestId("org-analysis-bands-row")).toHaveCount(want.fuzzy.length);
    await expect(page.getByTestId("org-analysis-bands-start-0")).toHaveValue("95");
    await expect(page.getByTestId("org-analysis-bands-weight-new")).toHaveValue("40");

    // A new analysis runs with them: the file has no TM match, so its words
    // are New, at 40%.
    const { projectId, cleanup } = await createIsolatedCATJob(page, {
      fileName: "weighted-words.txt", content: "Every word here is new to the memory.",
    });
    projectCleanup = cleanup;
    await page.goto(`/projects/${projectId}/analyses`);
    const created = page.waitForResponse(r => new RegExp(`/api/projects/${projectId}/analyses$`).test(r.url()) && r.request().method() === "POST");
    await page.getByRole("button", { name: /new analysis/i }).click();
    await page.getByRole("button", { name: /run analysis/i }).click();
    const createdRes = await created;
    expect(createdRes.ok(), `create analysis: ${createdRes.status()} ${await createdRes.text()}`).toBe(true);
    const analysisId: number = (await createdRes.json()).data.id;
    analysisIds.push(analysisId);
    const row = page.locator(`[data-testid="analysis-row-${analysisId}"]`);
    await expect(row).toHaveAttribute("data-status", "completed", { timeout: 45_000 });

    const stored = await page.request.get(`/api/analyses/${analysisId}`, { headers });
    const { analysis, breakdowns } = (await stored.json()).data as {
      analysis: { analysis_bands: Setup }; breakdowns: { new_words: number; new_weighted_words: number }[];
    };
    expect(analysis.analysis_bands.new).toBe(40);
    const weighted = Math.round(breakdowns[0].new_words * 0.4);
    expect(breakdowns[0].new_weighted_words).toBe(weighted);

    await row.click();
    const detail = page.locator(`[data-testid="analysis-detail-${analysisId}"]`);
    await detail.getByRole("radio", { name: "Weighted words" }).click();
    await expect(detail.getByRole("table").first().getByText(String(weighted), { exact: true }).first()).toBeVisible();
  });

  test("a project with its own analysis bands and weights analyses with them", async ({ page }) => {
    test.setTimeout(60_000);
    // No pre-translation on upload: it runs in the background, and an analysis
    // started before it ends is refused ("pretranslate has not completed").
    const { projectId, cleanup } = await createIsolatedCATJob(page, {
      fileName: "own-bands.txt", content: "Every word here is new to the memory.",
    });
    projectCleanup = cleanup;
    await page.goto(`/projects/${projectId}/settings`);
    const follow = page.getByTestId("analysis-mode-default");
    await expect(follow).toBeChecked();
    const settingsSaved = () => page.waitForResponse(r =>
      new RegExp(`/api/projects/${projectId}/settings$`).test(r.url()) && r.request().method() === "PATCH");
    // Leaving the organization's bands starts from them.
    let [res] = await Promise.all([settingsSaved(), page.getByTestId("analysis-mode-custom").click()]);
    expect(res.ok(), `own bands: ${res.status()}`).toBe(true);
    const start = page.getByTestId("analysis-bands-start-0");
    await start.fill("92");
    [res] = await Promise.all([settingsSaved(), start.press("Enter")]);
    expect(res.ok(), `set a band start: ${res.status()}`).toBe(true);
    expect((await res.json()).data.analysis_bands.fuzzy[0].min).toBe(92);
    // The project's own New weight.
    const newWeight = page.getByTestId("analysis-bands-weight-new");
    await newWeight.fill("30");
    [res] = await Promise.all([settingsSaved(), newWeight.press("Enter")]);
    expect(res.ok(), `set the New weight: ${res.status()}`).toBe(true);
    expect((await res.json()).data.analysis_bands.new).toBe(30);

    await page.goto(`/projects/${projectId}/analyses`);
    const created = page.waitForResponse(r => new RegExp(`/api/projects/${projectId}/analyses$`).test(r.url()) && r.request().method() === "POST");
    await page.getByRole("button", { name: /new analysis/i }).click();
    await page.getByRole("button", { name: /run analysis/i }).click();
    const createdRes = await created;
    expect(createdRes.ok(), `create analysis: ${createdRes.status()} ${await createdRes.text()}`).toBe(true);
    const analysisId: number = (await createdRes.json()).data.id;
    analysisIds.push(analysisId);
    const row = page.locator(`[data-testid="analysis-row-${analysisId}"]`);
    await expect(row).toHaveAttribute("data-status", "completed", { timeout: 45_000 });
    await row.click();
    const detail = page.locator(`[data-testid="analysis-detail-${analysisId}"]`);
    await expect(detail.getByRole("columnheader", { name: "92–99%" })).toBeVisible();
    await expect(detail.getByRole("columnheader", { name: "85–99%" })).toHaveCount(0);

    // The project's weights, not the organization's.
    const stored = await page.request.get(`/api/analyses/${analysisId}`, { headers });
    const { breakdowns } = (await stored.json()).data as { breakdowns: { new_words: number; new_weighted_words: number }[] };
    expect(breakdowns[0].new_weighted_words).toBe(Math.round(breakdowns[0].new_words * 0.3));
  });
});

// Width complaints inside a dialog come in two shapes: a box that outgrows the
// dialog (grid track blowout), and text ink that paints past its own box
// (missing word-breaking — box widths look fine, scrollWidth doesn't). Column
// resize strips stick out of their header cell by design and are left out.
function collectOverflows(dialog: import("@playwright/test").Locator) {
  return withResizeStripsHidden(dialog.page(), () => dialog.evaluate((dlg) => {
    const dialogWidth = dlg.getBoundingClientRect().width;
    return [...dlg.querySelectorAll("*")]
      .filter((el) => {
        const cls = `${el.className ?? ""}`;
        if (cls.includes("truncate") || cls.includes("sr-only")) return false; // clip by design
        return (
          el.getBoundingClientRect().width > dialogWidth + 1 ||
          el.scrollWidth > el.clientWidth + 1
        );
      })
      .map((el) =>
        `${el.tagName} box=${Math.round(el.getBoundingClientRect().width)} scroll=${el.scrollWidth} ${el.className}`.slice(0, 100),
      );
  }));
}
