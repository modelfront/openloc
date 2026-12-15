import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect } from "@playwright/test";
import { createIsolatedCATJob, login } from "./helpers";

// A Trados segment made only of inline tags (a page-number field) is a
// segment: it is imported with its source tags as the target, shows them as
// chips, and is confirmed with no text. The synthetic SDLXLIFF's third
// segment is such a segment with an empty target.
const SDLXLIFF = readFileSync(join(__dirname, "../../internal/parser/testdata/tag_only.sdlxliff"), "utf8");

test.describe("Tag-only segments", () => {
  let cleanup: (() => Promise<void>) | undefined;

  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test.afterEach(async () => {
    await cleanup?.();
  });

  test("a tag-only segment shows its tags and is confirmed with them", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      fileName: `tag-only-${Date.now()}.sdlxliff`,
      content: SDLXLIFF,
      contentType: "application/octet-stream",
      targetLanguages: ["de"],
      qaProfile: null,
    });
    cleanup = job.cleanup;
    await job.navigateToEditor(/Introduction/);

    const rows = page.locator("[data-segment-idx]");
    await expect(rows, "every segment of the file, tag-only ones included").toHaveCount(7);
    const row = page.locator('[data-segment-idx="2"]');
    const target = row.getByTestId("segment-target-box");
    await expect(target.locator('[data-tag-id="13"]'), "the copied source tag").toBeVisible();
    await expect(target.getByTestId("empty-target")).toHaveCount(0);

    await row.locator("[data-translation-cell]").click();
    const [confirmResp] = await Promise.all([
      page.waitForResponse(r => /\/api\/files\/\d+\/translations\/\d+$/.test(r.url()) && r.request().method() === "PUT", { timeout: 10000 }),
      page.keyboard.press("ControlOrMeta+Enter"),
    ]);
    expect(confirmResp.status(), `confirm: ${await confirmResp.text()}`).toBe(200);
    await expect(row.getByRole("img", { name: "Approved" })).toBeVisible();

    const res = await page.request.get(`/api/jobs/${job.jobId}/translations`);
    expect(res.ok()).toBe(true);
    const saved = ((await res.json()).data as { segment_id: number; active_text: string | null; active_rich_text: string | null; status: string }[])
      .sort((a, b) => a.segment_id - b.segment_id)[2];
    expect(saved.status).toBe("approved");
    expect(saved.active_text).toBe("");
    expect(saved.active_rich_text).toContain('id="13"');
  });
});
