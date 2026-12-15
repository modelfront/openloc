import { test, expect } from "@playwright/test";
import { createIsolatedCATJob, login } from "./helpers";
import {
  addTermBaseTermViaAPI,
  createTermBaseViaAPI,
  deleteProjectViaAPI,
  deleteTermBaseViaAPI,
  setProjectTermsViaAPI,
} from "../journeys/helpers";

// Term suggestions: typing the start of an approved target term of the
// segment opens a suggestion; Tab or Enter accepts it, Escape closes it, and
// the toolbar switch turns it off for this user.

const RUN = Date.now();

test.describe("Term suggestions in the CAT editor", () => {
  // Run in registration order: the project first, as its term base
  // assignment blocks deleting the term base.
  let cleanups: (() => Promise<void>)[] = [];

  test.afterEach(async () => {
    for (const fn of cleanups) await fn().catch(() => {});
    cleanups = [];
  });

  test("completes an approved term from typed letters; the toolbar switch turns it off", async ({ page }) => {
    test.slow();
    await login(page);
    const job = await createIsolatedCATJob(page, {
      fileName: `term-suggest-${RUN}.txt`,
      content: "Open your customer account and reset your password.\nSecond line here.\n",
      targetLanguages: ["de"],
      qaProfile: null,
    });
    cleanups.push(() => deleteProjectViaAPI(page, job.projectId));
    const termBaseId = await createTermBaseViaAPI(page, `term-suggest ${RUN}`, "en", "de");
    cleanups.push(() => deleteTermBaseViaAPI(page, termBaseId));
    await addTermBaseTermViaAPI(page, termBaseId, "en", "de", "customer account", "Kundenkonto");
    await addTermBaseTermViaAPI(page, termBaseId, "en", "de", "customer account", "Kundenaccount", "forbidden");
    await addTermBaseTermViaAPI(page, termBaseId, "en", "de", "password", "Passwort");
    await setProjectTermsViaAPI(page, job.projectId, [
      { term_base_id: termBaseId, source_language: "en", target_language: "de", mode: "read", priority: 0 },
    ]);

    await job.navigateToEditor(/Open your customer account/);
    const lookup = page.waitForResponse(r => r.url().includes("/api/terminology/lookup") && r.status() === 200);
    await page.locator('[data-segment-idx="0"] [data-translation-cell]').click();
    await lookup;
    await expect(page.getByTestId("terminology-section")).toContainText("Kundenkonto");

    const firstRow = page.locator('[data-segment-idx="0"]');
    const editor = firstRow.locator('[data-testid="segment-editor"] .ProseMirror');
    const popup = page.getByTestId("term-suggest-popup");
    const options = popup.getByTestId("term-suggest-option");
    await editor.click();

    // Two typed letters offer the approved term, never the forbidden one.
    await page.keyboard.type("Öffnen Sie Ihr Ku");
    await expect(options).toHaveCount(1);
    await expect(options.first()).toContainText("Kundenkonto");
    await expect(options.first()).toContainText("customer account");

    // Tab accepts it and stays in the segment.
    await page.keyboard.press("Tab");
    await expect(editor).toHaveText("Öffnen Sie Ihr Kundenkonto");
    await expect(popup).toBeHidden();
    await expect(editor).toBeFocused();

    // Escape closes the suggestion and inserts nothing; the segment stays open.
    await page.keyboard.type(" und Ihr pa");
    await expect(options).toHaveText([/Passwort/]);
    await page.keyboard.press("Escape");
    await expect(popup).toBeHidden();
    await expect(editor).toHaveText("Öffnen Sie Ihr Kundenkonto und Ihr pa");
    await expect(editor).toBeFocused();

    // Typing on offers it again; a click picks it, in the term base's casing.
    await page.keyboard.type("s");
    await options.first().click();
    await expect(editor).toHaveText("Öffnen Sie Ihr Kundenkonto und Ihr Passwort");
    await expect(editor).toBeFocused();

    // Switched off, typing offers nothing, and Tab goes to the next segment.
    const toggle = page.getByRole("button", { name: "Term suggestions" });
    await expect(toggle).toHaveAttribute("aria-pressed", "true");
    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-pressed", "false");
    // A click inside the open editor can lose its caret to ProseMirror's
    // focus write-back for ~20 ms: let two frames pass, then press End until
    // the caret is at the end.
    await editor.click();
    await expect(editor).toBeFocused();
    await page.evaluate(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))));
    const text = (await editor.textContent()) ?? "";
    await expect.poll(async () => {
      await page.keyboard.press("End");
      return editor.evaluate(el => {
        const sel = document.getSelection()!;
        const r = document.createRange();
        r.selectNodeContents(el);
        r.setEnd(sel.focusNode!, sel.focusOffset);
        return r.toString().length;
      });
    }).toBe(text.length);
    await page.keyboard.type(" Ku");
    await page.keyboard.press("Tab");
    await expect(page.locator('[data-segment-idx="1"] [data-testid="segment-editor"]')).toBeVisible();
    await expect(popup).toBeHidden();
    await expect(firstRow).toContainText("Ihr Passwort Ku");

    // The choice is kept for this user.
    await page.reload();
    await expect(page.getByRole("button", { name: "Term suggestions" })).toHaveAttribute("aria-pressed", "false");
  });

  test("Japanese typed through an input method gets the suggestion once the composition ends", async ({ page, browserName }) => {
    // Composition comes from Chromium's DevTools IME commands.
    test.skip(browserName !== "chromium", "IME composition is driven through the Chromium DevTools protocol");
    test.slow();
    await login(page);
    const job = await createIsolatedCATJob(page, {
      fileName: `term-suggest-ime-${RUN}.txt`,
      content: "Enter your password.\n",
      targetLanguages: ["ja"],
      qaProfile: null,
    });
    cleanups.push(() => deleteProjectViaAPI(page, job.projectId));
    const termBaseId = await createTermBaseViaAPI(page, `term-suggest-ime ${RUN}`, "en", "ja");
    cleanups.push(() => deleteTermBaseViaAPI(page, termBaseId));
    await addTermBaseTermViaAPI(page, termBaseId, "en", "ja", "password", "パスワード");
    await setProjectTermsViaAPI(page, job.projectId, [
      { term_base_id: termBaseId, source_language: "en", target_language: "ja", mode: "read", priority: 0 },
    ]);

    await job.navigateToEditor(/Enter your password/);
    const lookup = page.waitForResponse(r => r.url().includes("/api/terminology/lookup") && r.status() === 200);
    await page.locator('[data-segment-idx="0"] [data-translation-cell]').click();
    await lookup;
    await expect(page.getByTestId("terminology-section")).toContainText("パスワード");

    const editor = page.locator('[data-segment-idx="0"] [data-testid="segment-editor"] .ProseMirror');
    const popup = page.getByTestId("term-suggest-popup");
    await editor.click();
    await page.keyboard.type("あなたの");
    const cdp = await page.context().newCDPSession(page);
    await cdp.send("Input.imeSetComposition", { text: "ぱ", selectionStart: 1, selectionEnd: 1 });
    await cdp.send("Input.imeSetComposition", { text: "パス", selectionStart: 2, selectionEnd: 2 });
    await cdp.send("Input.insertText", { text: "パス" });

    await expect(popup.getByTestId("term-suggest-option")).toHaveText([/パスワード/]);
    await page.keyboard.press("Tab");
    await expect(editor).toHaveText("あなたのパスワード");
    await expect(popup).toBeHidden();
  });
});
