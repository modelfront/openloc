import { test, expect, type Page } from "@playwright/test";
import { authHeaders, createIsolatedCATJob, fillEditorExactly, login, segmentEditor, deleteProjectForGood } from "./helpers";

/**
 * The spell check language note: what the linguist sees when the target
 * language is checked with a more general dictionary, or not at all.
 *
 * LanguageTool is stubbed at the app's two spell check endpoints, as in
 * spellcheck.spec.ts: the CI stack runs no LanguageTool. Which language the
 * server picks (the list, the fallback, a refused locale, "not supported") is
 * pinned by the Go tests in internal/spellcheck against a stub server; here
 * the stubs answer in that response shape, `language: { requested, used,
 * status }`, and the test asserts the editor.
 */

/** Words the stubs flag, as LanguageTool's Spanish rules do. */
const TYPOS = ["mundoo", "díass"];

type Language = { requested: string; used: string; status: "exact" | "fallback" | "unsupported" };

function matchesIn(text: string) {
  return TYPOS.flatMap(word => {
    const offset = text.indexOf(word);
    if (offset < 0) return [];
    return [{
      message: "Possible spelling mistake found.",
      offset,
      length: word.length,
      replacements: [{ value: word.slice(0, -1) }],
      rule: { id: "MORFOLOGIK_RULE_ES", description: "Typo", category: { id: "TYPOS", name: "Possible Typo" } },
    }];
  });
}

/**
 * Stub POST /api/spellcheck (the live check) and POST /api/jobs/:id/spellcheck
 * (the review dialog). The live check answers for the language the editor
 * sent, as the server does, so a check in the wrong language loses the note.
 * The job check reads the translations it is asked for from the app, so its
 * results carry the text the editor saved.
 */
async function stubSpellcheck(page: Page, language: Language, headers: Record<string, string>) {
  await page.route("**/api/spellcheck", async route => {
    const body = route.request().postDataJSON() ?? {};
    const requested = String(body.language ?? "").toLowerCase().replaceAll("_", "-");
    const matches = language.status === "unsupported" ? [] : matchesIn(body.text ?? "");
    await route.fulfill({ json: { matches, language: { ...language, requested } } });
  });
  await page.route(/\/api\/jobs\/(\d+)\/spellcheck$/, async route => {
    const jobId = /\/api\/jobs\/(\d+)\/spellcheck$/.exec(route.request().url())?.[1];
    const ids: number[] = route.request().postDataJSON()?.translation_ids ?? [];
    const res = await page.request.get(`/api/jobs/${jobId}/translations`, { headers });
    const rows: { id: number; active_text: string | null; source_text?: string }[] = (await res.json()).data ?? [];
    const results = rows
      .filter(r => ids.includes(r.id) && language.status !== "unsupported")
      .map(r => ({ translation_id: r.id, text: r.active_text ?? "", source_text: r.source_text ?? "", matches: matchesIn(r.active_text ?? "") }))
      .filter(r => r.matches.length > 0);
    await route.fulfill({ json: { data: { results, failed: 0, language } } });
  });
}

const liveCheckOf = (page: Page, text: string) => page.waitForResponse(r =>
  r.url().endsWith("/api/spellcheck") && r.request().method() === "POST"
  && r.request().postDataJSON()?.text === text);

/** The draft save of a segment's text, by autosave or on leaving it. */
const draftSaveOf = (page: Page, text: string) => page.waitForResponse(r =>
  /\/translations\/\d+\/draft$/.test(r.url()) && r.request().method() === "PUT"
  && r.request().postDataJSON()?.human_text === text);

test.describe("Spell check language note", () => {
  let projectIds: number[] = [];
  // Read once at sign-in, so the cleanup needs nothing from the page.
  let headers: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    await login(page);
    headers = await authHeaders(page);
  });

  test.afterEach(async ({ request }) => {
    for (const id of projectIds) await deleteProjectForGood(request, id, headers);
    projectIds = [];
  });

  test("a locale without its own dictionary is checked with the general language, and the editor says so once", async ({ page }) => {
    await stubSpellcheck(page, { requested: "es-us", used: "es", status: "fallback" }, headers);
    const job = await createIsolatedCATJob(page, {
      fileName: `spell-es-us-${Date.now()}.txt`,
      content: "Hello world.\nGood morning.\n",
      targetLanguages: ["es-us"],
      onCreated: id => projectIds.push(id),
    });
    await job.navigateToEditor(/Hello world/);

    const note = "No Spanish (US) dictionary. Spelling is checked with general Spanish.";
    const toolbarNote = page.getByTestId("spellcheck-language-note");
    await expect(toolbarNote).toHaveCount(0);
    const editor = segmentEditor(page);
    const underline = page.locator('[data-testid="segment-editor"] .spellcheck-error');

    const first = liveCheckOf(page, "Hola mundoo");
    const saved = draftSaveOf(page, "Hola mundoo");
    await page.getByText("Hello world.").first().click();
    await expect(editor).toBeVisible();
    await fillEditorExactly(editor, "Hola mundoo");
    await first;

    // The typo is underlined, and the note says which dictionary checked it.
    await expect(underline).toHaveText("mundoo");
    await expect(toolbarNote).toHaveText(note);

    // A check of another segment adds no second note.
    await page.getByText("Good morning.").first().click();
    await saved;
    await expect(editor).toHaveText("");
    const second = liveCheckOf(page, "Buenos díass");
    await fillEditorExactly(editor, "Buenos díass");
    await second;
    await expect(underline).toHaveText("díass");
    await expect(toolbarNote).toHaveCount(1);

    // The review dialog says it too, and walks both typos.
    await page.getByTestId("open-spellcheck").click();
    const dialog = page.getByTestId("spellcheck-dialog");
    await expect(dialog.getByTestId("spellcheck-language-note")).toHaveText(note);
    await page.getByTestId("spellcheck-start").click();
    await expect(dialog).toContainText(/Error 1 of 2/);
    await expect(dialog.getByTestId("spellfix-context")).toContainText("mundoo");
  });

  test("a language with no spell check says so, and every Spell check button is off", async ({ page }) => {
    await stubSpellcheck(page, { requested: "tr", used: "", status: "unsupported" }, headers);
    const job = await createIsolatedCATJob(page, {
      fileName: `spell-tr-${Date.now()}.txt`,
      content: "Hello world.\nGood morning.\n",
      targetLanguages: ["tr"],
      onCreated: id => projectIds.push(id),
    });
    await job.navigateToEditor(/Hello world/);

    const reason = "Spell check is not available for Turkish.";
    const editor = segmentEditor(page);
    const check = liveCheckOf(page, "Merhaba dünyaa");
    await page.getByText("Hello world.").first().click();
    await expect(editor).toBeVisible();
    await fillEditorExactly(editor, "Merhaba dünyaa");
    await check;

    await expect(page.getByTestId("spellcheck-language-note")).toHaveText(reason);
    await expect(page.getByTestId("open-spellcheck")).toHaveAttribute("aria-disabled", "true");

    // The selection bar's Spell check is off too.
    await page.getByTestId("segment-select-1").click();
    await expect(page.getByTestId("segment-bulk-spellcheck")).toHaveAttribute("aria-disabled", "true");
  });
});
