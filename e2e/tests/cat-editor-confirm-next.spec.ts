import { authHeaders, createIsolatedCATJob, expect, login, segmentEditor, test, deleteProjectForGood } from "./helpers";
import type { Page } from "@playwright/test";

// Ctrl+Enter confirms and opens the next segment that still awaits a confirm,
// skipping approved ones; Ctrl+Alt+Enter confirms and opens the next segment
// whatever its status.
test.describe("CAT editor — where a confirm moves", () => {
  // Each test's project, deleted after it with the `request` fixture: the hook
  // has its own budget, so a test that ran out of time is still cleaned up.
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

  const confirmSave = /\/api\/files\/\d+\/translations\/\d+$/;
  const confirm = (page: Page, keys: string) => Promise.all([
    page.waitForResponse(r => confirmSave.test(r.url().split("?")[0]) && r.request().method() === "PUT", { timeout: 15_000 }),
    page.keyboard.press(keys),
  ]);

  test("Ctrl+Enter skips approved segments, Ctrl+Alt+Enter does not", async ({ page }) => {
    test.setTimeout(60_000);
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `confirm-next-${Date.now()}.txt`,
      content: "first row\nsecond row\nthird row\n",
    });
    await job.navigateToEditor(/first row/);
    const editor = segmentEditor(page).first();
    const cells = page.locator("[data-translation-cell]");
    const active = page.locator("[data-active]");

    // Approve row 2.
    await cells.nth(1).click();
    await expect(editor).toBeVisible();
    await editor.fill("zweite");
    await confirm(page, "ControlOrMeta+Enter");

    // Row 1 → Ctrl+Enter lands on row 3: row 2 is approved.
    await cells.nth(0).click();
    await expect(active).toContainText("first row");
    await editor.fill("erste");
    await confirm(page, "ControlOrMeta+Enter");
    await expect(active).toContainText("third row");

    // Row 1 → Ctrl+Alt+Enter lands on row 2, approved or not.
    await cells.nth(0).click();
    await expect(active).toContainText("first row");
    await expect(editor).toContainText("erste");
    await confirm(page, "ControlOrMeta+Alt+Enter");
    await expect(active).toContainText("second row");
  });

  // The target can be far from the confirmed row (a wrap to the top, a long
  // run of approved rows): the grid scrolls to it and opens its editor.
  test("Ctrl+Enter on the last row wraps to the first and scrolls to it", async ({ page }) => {
    test.setTimeout(60_000);
    const lines = Array.from({ length: 40 }, (_, i) => `segment ${String(i + 1).padStart(2, "0")}`);
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `confirm-wrap-${Date.now()}.txt`,
      content: lines.join("\n") + "\n",
    });
    await job.navigateToEditor(/segment 01/);
    const active = page.locator("[data-active]");

    await page.keyboard.press("ControlOrMeta+g");
    await page.keyboard.type("40");
    await page.keyboard.press("Enter");
    await expect(active).toContainText("segment 40");
    await expect(segmentEditor(page).first()).toBeFocused();

    await confirm(page, "ControlOrMeta+Enter");
    await expect(active).toContainText("segment 01");
    await expect(active.locator('[data-testid="segment-editor"] .ProseMirror')).toBeInViewport();
    // Clear of the sticky column header, not under it.
    await expect.poll(async () => {
      const header = await page.getByTestId("segment-grid-header").boundingBox();
      const row = await active.boundingBox();
      return header && row ? Math.round(row.y - (header.y + header.height)) : -1;
    }).toBeGreaterThanOrEqual(0);
  });
});
