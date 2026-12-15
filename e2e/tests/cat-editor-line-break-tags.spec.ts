import { test, expect } from "@playwright/test";
import { authHeaders, createIsolatedCATJob, login, deleteProjectForGood } from "./helpers";

/**
 * A `<br />` in an XML source is a line-break tag: the source and the editor
 * show it as a chip on the same line, as other CAT tools do, a target that
 * lost it lists it as a missing tag, F8 puts back the tag and no new line, and
 * the saved translation keeps it, as a line break in its plain text, even when
 * line breaks are the segment's only tags.
 */
test.describe("Line-break tags in the CAT editor", () => {
  let projectIds: number[] = [];

  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test.afterEach(async ({ request, page }) => {
    const headers = await authHeaders(page).catch(() => ({}));
    for (const id of projectIds) await deleteProjectForGood(request, id, headers);
    projectIds = [];
  });

  test("a lost <br /> is a missing tag, and F8 puts it back", async ({ page }) => {
    test.setTimeout(30_000);
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `line-break-tags-${Date.now()}.xml`,
      content: '<?xml version="1.0" encoding="UTF-8"?>\n<doc><p>Line one<br />Line two</p></doc>\n',
      contentType: "application/xml",
      targetLanguages: ["de"],
      qaProfile: null,
    });
    await job.navigateToEditor(/Line one/);

    const row = page.locator('[data-segment-idx="0"]');
    await expect(row.locator('.xliff-tag[data-ctype="lb"]'), "the source shows the break as a tag").toHaveText("{1}");

    await row.locator("[data-translation-cell]").click();
    const editor = page.locator('[data-testid="segment-editor"] .ProseMirror').first();
    await editor.click();
    await page.keyboard.type("Zeile eins");

    const bar = page.getByTestId("missing-tags-bar");
    await expect(bar.getByTestId("missing-tag-chip")).toHaveCount(1);
    await expect(bar.getByTestId("missing-tag-chip")).toHaveAttribute("data-tag-id", "1");

    // With full tag names on, the bar chip reads like the source chip, and its
    // hover shows the source words around the tag.
    const toggle = page.getByRole("button", { name: "¶" });
    await toggle.click();
    const sourceChip = row.locator('.xliff-tag[data-ctype="lb"]').first();
    await expect(sourceChip, "full tag names are on").not.toHaveText("{1}");
    const label = (await sourceChip.textContent()) ?? "";
    await expect(bar.getByTestId("missing-tag-chip"), "the bar chip reads like the source chip").toHaveText(label);
    await bar.getByTestId("missing-tag-chip").hover();
    await expect(page.getByTestId("missing-tag-context").first()).toHaveText(`Line one ${label} Line two`);
    await toggle.click();
    await editor.focus();
    await page.keyboard.press("End");

    await page.keyboard.press("F8");
    await expect(bar).toHaveCount(0);
    await expect(editor.locator('.xliff-tag[data-ctype="lb"]'), "the inserted break shows its chip").toHaveText("{1}");
    await expect(editor.locator("br:not(.ProseMirror-trailingBreak)"), "F8 adds no new line").toHaveCount(0);
    await page.keyboard.type("Zeile zwei");

    const [confirmResp] = await Promise.all([
      page.waitForResponse(r => /\/api\/files\/\d+\/translations\/\d+$/.test(r.url()) && r.request().method() === "PUT", { timeout: 10000 }),
      page.keyboard.press("ControlOrMeta+Enter"),
    ]);
    expect(confirmResp.status(), `confirm: ${await confirmResp.text()}`).toBe(200);

    const res = await page.request.get(`/api/jobs/${job.jobId}/translations`);
    expect(res.ok()).toBe(true);
    const [saved] = (await res.json()).data as { active_text: string | null; active_rich_text: string | null }[];
    expect(saved.active_text).toBe("Zeile eins\nZeile zwei");
    expect(saved.active_rich_text).toBe('Zeile eins<x id="1" ctype="lb"/>Zeile zwei');
  });
});
