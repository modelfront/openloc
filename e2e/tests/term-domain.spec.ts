import { test, expect } from "@playwright/test";
import { expectHint, getSeedProjectId, login, openJob } from "./helpers";

/**
 * "Match term domain" on the seeded Term domain demo: "bank" is Bank in
 * Finance and Ufer in Geography, and the project's Domain label is Finance.
 * The editor lists Bank first as Preferred and Ufer below as Other domain,
 * underlines "bank" with the Finance translation, and F8 inserts Bank.
 * Nothing is saved: the F8 insert is undone before leaving.
 */
test.describe("Term domain in the CAT editor", () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test("the project's domain decides the panel order, the underline and F8", async ({ page }) => {
    test.setTimeout(30_000);
    const projectId = await getSeedProjectId(page, "Term domain demo");
    await page.goto(`/projects/${projectId}`);
    await openJob(page, { fileName: "banking.txt" });

    // Second segment: empty target, so F8 has something to insert.
    await page.locator("[data-translation-cell]").nth(1).click();
    const terms = page.getByTestId("terminology-section");
    await expect(terms.getByTestId("term-domain-preferred")).toBeVisible();
    await expect(terms.getByTestId("term-domain-other").first()).toBeVisible();
    const targets = await terms.locator("span.font-semibold").allTextContents();
    expect(targets[0]).toBe("Bank");
    expect(targets).toContain("Ufer");
    expect(targets.indexOf("Ufer")).toBeGreaterThan(0);

    // The underline names the Finance translation, not Ufer.
    await expectHint(page.getByTestId("active-source-text").getByText("bank", { exact: true }), /^Bank \(/);

    const editor = page.locator('[data-testid="segment-editor"] .ProseMirror').first();
    await editor.click();
    await page.keyboard.press("F8");
    await expect(editor).toHaveText("Bank");
    await page.keyboard.press("ControlOrMeta+z");
    await expect(editor).toHaveText("");
  });
});
