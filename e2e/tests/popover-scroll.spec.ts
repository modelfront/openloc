import { test, expect } from "@playwright/test";
import { login } from "./helpers";

/**
 * A picker opens without moving the page, and a scroll made while it opens
 * stays where it was put. Playwright scrolls the page to an option before it
 * clicks; a page that jumps back a frame later moves the option away from
 * the point the click was aimed at.
 *
 * The app shell scrolls `<main>`, not the document, so the test gives the
 * document room to scroll. Read-only: the gallery page writes nothing.
 */
test.describe("Popover scrolling", () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test("a page scroll right after a picker opens is kept", async ({ page }) => {
    await page.goto("/debug");
    await expect(page.locator('[data-slot="combobox-trigger"]').first()).toBeVisible();
    // Open and scroll in one step, a frame or two apart, as Playwright's own
    // scroll to an option comes right after the open.
    const moved = await page.evaluate(async () => {
      const frame = () => new Promise((resolve) => requestAnimationFrame(resolve));
      document.body.style.paddingBottom = "2000px";
      const before = window.scrollY;
      (document.querySelector('[data-slot="combobox-trigger"]') as HTMLElement).click();
      for (let i = 0; i < 60 && !document.querySelector('[data-slot="popover-content"]'); i++) await frame();
      const opened = !!document.querySelector('[data-slot="popover-content"]');
      const onOpen = window.scrollY - before;
      window.scrollBy(0, 50);
      // A scroll listener runs on the next frame; read after two.
      await frame();
      await frame();
      return { opened, onOpen, afterScroll: window.scrollY - before };
    });
    expect(moved.opened, "the picker did not open").toBe(true);
    expect(moved.onOpen, "opening the picker scrolled the page").toBe(0);
    expect(moved.afterScroll, "the page scroll was undone").toBe(50);
  });
});
