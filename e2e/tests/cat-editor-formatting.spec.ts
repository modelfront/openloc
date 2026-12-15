import { test, expect, type Locator } from "@playwright/test";
import { login, authHeaders, createIsolatedCATJob, seedDrafts, segmentEditor, deleteProjectForGood, expectHint } from "./helpers";

// Formatting the translator adds (bold, italic, superscript, subscript) is an
// edit even when the words stay the same: it is saved like typing is.

const XLIFF = `<?xml version="1.0" encoding="utf-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file source-language="en" target-language="es" datatype="plaintext" original="formatting.xliff">
    <body>
      <trans-unit id="1">
        <source>Not compatible with the 4th edition.</source>
      </trans-unit>
      <trans-unit id="2">
        <source>Second line.</source>
      </trans-unit>
    </body>
  </file>
</xliff>`;

// Selects the character `fromEnd` characters before the end of the focused
// editor, which opens with the caret at the end. Arrow keys, as a user would:
// ProseMirror moves its own selection, so its focus timers have nothing to
// write back (Home is no use: on macOS it does not move the caret).
async function selectCharFromEnd(editor: Locator, fromEnd: number, char: string) {
  for (let i = 1; i < fromEnd; i++) await editor.press("ArrowLeft");
  await editor.press("Shift+ArrowLeft");
  await expect.poll(() => editor.evaluate(() => window.getSelection()?.toString()), { message: `"${char}" is selected` }).toBe(char);
}

test.describe("Formatting in the CAT editor", () => {
  let projectIds: number[] = [];

  test.beforeEach(async ({ page }) => {
    test.slow();
    await login(page);
  });

  test.afterEach(async ({ request, page }) => {
    const headers = await authHeaders(page).catch(() => ({}));
    for (const id of projectIds) await deleteProjectForGood(request, id, headers);
    projectIds = [];
  });

  test("superscript added to unchanged words survives leaving the segment and is confirmed", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `formatting-${Date.now()}.xliff`,
      contentType: "application/xliff+xml",
      content: XLIFF,
      qaProfile: null,
    });
    await seedDrafts(page, job, ["No es compatible con la 4.a edición.", "Segunda línea."]);
    await job.navigateToEditor(/4th edition/);

    const cells = page.locator("[data-translation-cell]");
    const editor = segmentEditor(page).first();
    await cells.first().click();
    await expect(editor).toBeFocused({ timeout: 5000 });

    // The "a" of "4.a", 10 characters before the end of "…4.a edición.".
    await selectCharFromEnd(editor, 10, "a");
    await page.getByRole("button", { name: "X²", exact: true }).click();
    await expect(editor.locator("sup"), "the editor shows the superscript").toHaveText("a");

    // Leave the segment and come back, as a click elsewhere in the grid does.
    const draft = page.waitForResponse(r => r.url().includes("/draft") && r.request().method() === "PUT", { timeout: 10000 });
    await cells.nth(1).click();
    const draftResp = await draft;
    expect(draftResp.ok(), `draft save on leaving: ${draftResp.status()}`).toBe(true);
    await cells.first().click();
    await expect(editor.locator("sup"), "the superscript is still there after coming back").toHaveText("a", { timeout: 5000 });

    const [confirmResp] = await Promise.all([
      page.waitForResponse(r => /\/api\/files\/\d+\/translations\/\d+$/.test(r.url()) && r.request().method() === "PUT", { timeout: 10000 }),
      editor.press("ControlOrMeta+Enter"),
    ]);
    expect(confirmResp.status(), `confirm: ${await confirmResp.text()}`).toBe(200);

    // The confirm opens the next segment; the formatting buttons carry their hints.
    await expectHint(page.getByRole("button", { name: "B", exact: true }), "Bold (Ctrl+B)");
    await expectHint(page.getByRole("button", { name: "I", exact: true }), "Italic (Ctrl+I)");
    await expectHint(page.getByRole("button", { name: "X²", exact: true }), "Superscript");
    await expectHint(page.getByRole("button", { name: "X₂", exact: true }), "Subscript");

    const res = await page.request.get(`/api/jobs/${job.jobId}/translations`);
    expect(res.ok()).toBe(true);
    const saved = ((await res.json()).data as { segment_id: number; active_text: string; status: string }[])
      .sort((a, b) => a.segment_id - b.segment_id)[0];
    expect(saved.status).toBe("approved");
    expect(saved.active_text, "the confirmed text keeps the superscript").toContain("4.<sup>a</sup>");
  });
});
