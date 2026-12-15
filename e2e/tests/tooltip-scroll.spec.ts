import { test, expect } from "@playwright/test";
import { login } from "./helpers";

/**
 * A tooltip leaves with its trigger: once the trigger scrolls out of the
 * area that clips it (a picker's list, the page's `<main>`), the tooltip is
 * no longer shown outside that area.
 *
 * The tooltip is opened by keyboard focus, which a scroll does not move, so
 * only the anchor check can hide it. Read-only: the gallery page writes nothing.
 */
test.describe("Tooltip scrolling", () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test("a tooltip hides once its trigger scrolls out of view", async ({ page }) => {
    await page.goto("/debug");
    const trigger = page.getByTestId("gallery-button-tooltip");
    await trigger.scrollIntoViewIfNeeded();
    await trigger.focus();
    const tooltip = page.locator('[data-slot="tooltip-content"]', { hasText: "Rename" });
    await expect(tooltip).toBeVisible();

    // Scroll <main> until the trigger is above its visible area.
    await page.evaluate(() => {
      const main = document.querySelector("main")!;
      const button = document.querySelector('[data-testid="gallery-button-tooltip"]')!;
      main.scrollTop += button.getBoundingClientRect().bottom - main.getBoundingClientRect().top + 50;
    });
    await expect(trigger).toBeFocused();
    await expect(tooltip).toBeHidden();
  });

  test("an editor hint (data-tooltip) hides once its node scrolls out of view", async ({ page }) => {
    await page.goto("/debug");
    const node = page.getByTestId("gallery-data-tooltip");
    await node.scrollIntoViewIfNeeded();
    await node.focus();
    const tooltip = page.getByTestId("data-tooltip");
    await expect(tooltip).toHaveText("Thin space");
    await expect(tooltip).toBeVisible();

    await page.evaluate(() => {
      const main = document.querySelector("main")!;
      const el = document.querySelector('[data-testid="gallery-data-tooltip"]')!;
      main.scrollTop += el.getBoundingClientRect().bottom - main.getBoundingClientRect().top + 50;
    });
    await expect(node).toBeFocused();
    await expect(tooltip).toBeHidden();
  });
});
