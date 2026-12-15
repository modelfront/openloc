import { test, expect } from "@playwright/test";
import { createIsolatedCATJob, login } from "./helpers";
import {
  addTermBaseTermViaAPI,
  createTermBaseViaAPI,
  deleteProjectViaAPI,
  deleteTermBaseViaAPI,
  setProjectTermsViaAPI,
} from "../journeys/helpers";

// Terms in text written without spaces between words: the word segmenter
// decides where a Japanese word starts and ends, so a term in running text
// counts as used, and a Japanese source finds its glossary terms.

const RUN = Date.now();

test.describe("Terms in Japanese text without spaces", () => {
  // Run in registration order: the project first, as its term base
  // assignment blocks deleting the term base.
  let cleanups: (() => Promise<void>)[] = [];

  test.afterEach(async () => {
    for (const fn of cleanups) await fn().catch(() => {});
    cleanups = [];
  });

  test("an English to Japanese term in running text gets its check mark, a green underline, and F8 skips it", async ({ page }) => {
    test.slow();
    await login(page);
    const job = await createIsolatedCATJob(page, {
      fileName: `term-no-space-en-ja-${RUN}.txt`,
      content: "Click here to open a new window.\n",
      targetLanguages: ["ja"],
      qaProfile: null,
    });
    cleanups.push(() => deleteProjectViaAPI(page, job.projectId));
    const termBaseId = await createTermBaseViaAPI(page, `term-no-space en-ja ${RUN}`, "en", "ja");
    cleanups.push(() => deleteTermBaseViaAPI(page, termBaseId));
    await addTermBaseTermViaAPI(page, termBaseId, "en", "ja", "window", "ウィンドウ");
    await setProjectTermsViaAPI(page, job.projectId, [
      { term_base_id: termBaseId, source_language: "en", target_language: "ja", mode: "read", priority: 0 },
    ]);

    await job.navigateToEditor(/Click here to open a new window/);
    const lookup = page.waitForResponse(r => r.url().includes("/api/terminology/lookup") && r.status() === 200);
    await page.locator('[data-segment-idx="0"] [data-translation-cell]').click();
    await lookup;

    const row = page.locator('[data-segment-idx="0"]');
    const termRow = page.getByTestId("terminology-section").getByTestId("term-row");
    await expect(termRow).toHaveCount(1);
    await expect(termRow).toContainText("ウィンドウ");
    await expect(termRow).toHaveAttribute("data-term-state", "missing");

    const editor = row.locator('[data-testid="segment-editor"] .ProseMirror');
    await editor.click();
    await page.keyboard.type("ここをクリックして新しいウィンドウを開く");
    await expect(editor).toHaveText("ここをクリックして新しいウィンドウを開く");
    await expect(page.getByTestId("term-suggest-popup")).toBeHidden();

    // No spaces around the term, and still a whole word.
    await expect(termRow).toHaveAttribute("data-term-state", "satisfied");
    const underline = row.locator('[data-term-state]').filter({ hasText: /^window$/ });
    await expect(underline).toHaveAttribute("data-term-state", "satisfied");

    // F8 inserts only missing terms, so the text stays as it is.
    await page.keyboard.press("F8");
    await expect(editor).toHaveText("ここをクリックして新しいウィンドウを開く");
  });

  test("a Japanese to English job finds the glossary term in a source sentence without spaces", async ({ page }) => {
    test.slow();
    await login(page);
    const job = await createIsolatedCATJob(page, {
      fileName: `term-no-space-ja-en-${RUN}.txt`,
      content: "ここをクリックして新しいウィンドウを開く。\n",
      sourceLanguage: "ja",
      targetLanguages: ["en"],
      qaProfile: null,
    });
    cleanups.push(() => deleteProjectViaAPI(page, job.projectId));
    const termBaseId = await createTermBaseViaAPI(page, `term-no-space ja-en ${RUN}`, "ja", "en");
    cleanups.push(() => deleteTermBaseViaAPI(page, termBaseId));
    await addTermBaseTermViaAPI(page, termBaseId, "ja", "en", "ウィンドウ", "window");
    await addTermBaseTermViaAPI(page, termBaseId, "ja", "en", "窓", "pane");
    await setProjectTermsViaAPI(page, job.projectId, [
      { term_base_id: termBaseId, source_language: "ja", target_language: "en", mode: "read", priority: 0 },
    ]);

    await job.navigateToEditor(/ここをクリックして新しいウィンドウを開く/);
    const lookup = page.waitForResponse(r => r.url().includes("/api/terminology/lookup") && r.status() === 200);
    await page.locator('[data-segment-idx="0"] [data-translation-cell]').click();
    await lookup;

    // Only the term the sentence uses: 窓 is in the term base, not in the text.
    const termRow = page.getByTestId("terminology-section").getByTestId("term-row");
    await expect(termRow).toHaveCount(1);
    await expect(termRow).toContainText("window");
    await expect(termRow).toHaveAttribute("data-term-state", "missing");

    const editor = page.locator('[data-segment-idx="0"] [data-testid="segment-editor"] .ProseMirror');
    await editor.click();
    await page.keyboard.type("Click here to open a new window.");
    await expect(termRow).toHaveAttribute("data-term-state", "satisfied");
  });
});
