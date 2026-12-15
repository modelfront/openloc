import { test, expect, type Page } from "@playwright/test";
import { getSeedProjectId, login } from "./helpers";
import { SEED_ORG_NAME } from "../seed-identity";

// iPhone 16. Below 768px the app switches to its phone layout: content wraps
// or scrolls inside its own box, never the whole page sideways.
test.use({ viewport: { width: 393, height: 852 } });

/** Whether <main> scrolls sideways — content wider than the screen. */
const mainScrollsSideways = (page: Page) =>
  page.locator("main").evaluate((m) => m.scrollWidth > m.clientWidth + 1);

test.describe("Phone layout", () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  // /integrations/deepl and the project files page are checked by the two tests below.
  test("each page fits the screen", async ({ page }) => {
    // Eleven page loads in one test.
    test.slow();
    for (const path of [
      "/portal", "/projects", "/tasks", "/issues", "/memories", "/memories/profiles",
      "/terminology", "/integrations", "/mcp-settings",
      // /org, /org/people/vendors and /org/people/customers all render the one People page.
      "/org", "/org/people/customers/domain",
    ]) {
      await page.goto(path);
      await expect.soft(page.locator("main h1, main nav[aria-label=Breadcrumb]").first(), `${path} shows its title`).toBeVisible();
      expect.soft(await mainScrollsSideways(page), `${path} fits the screen`).toBe(false);
    }
  });

  test("a provider's endpoint row stays inside its panel", async ({ page }) => {
    await page.goto("/integrations/deepl");
    const panel = page.getByTestId("ai-connection-endpoint");
    await expect(panel).toBeVisible();
    const [box, save] = await Promise.all([panel.boundingBox(), page.getByTestId("ai-connection-save").boundingBox()]);
    expect(save!.x + save!.width).toBeLessThanOrEqual(box!.x + box!.width + 1);
    expect(await mainScrollsSideways(page)).toBe(false);
  });

  test("a table wider than the screen scrolls inside its own box", async ({ page }) => {
    await page.goto(`/projects/${await getSeedProjectId(page)}/files`);
    const table = page.getByRole("table").first();
    await expect(table).toBeVisible();
    const box = await table.evaluate((t) => {
      const b = t.parentElement!;
      return { scrolls: b.scrollWidth > b.clientWidth, overflowX: getComputedStyle(b).overflowX };
    });
    expect(box).toEqual({ scrolls: true, overflowX: "auto" });
    expect(await mainScrollsSideways(page)).toBe(false);
  });

  test("the menu opens over the page and closes on a page pick or a tap beside it", async ({ page }) => {
    const rail = page.getByTestId("nav-rail");
    await expect(rail).toHaveAttribute("data-collapsed", "true");
    const mainWidth = () => page.locator("main").evaluate((m) => m.clientWidth);
    const before = await mainWidth();

    await page.getByTestId("nav-rail-toggle").click();
    await expect(rail).toHaveAttribute("data-collapsed", "false");
    await expect(page.getByTestId("nav-rail-backdrop")).toBeVisible();
    // Lying over the page, the open menu takes no width from it.
    expect(await mainWidth()).toBe(before);

    await page.getByTestId("nav-rail-backdrop").click({ position: { x: 380, y: 400 } });
    await expect(rail).toHaveAttribute("data-collapsed", "true");

    await page.getByTestId("nav-rail-toggle").click();
    await rail.getByRole("link", { name: "Translation memories" }).click();
    await expect(page).toHaveURL(/\/memories$/);
    await expect(rail).toHaveAttribute("data-collapsed", "true");
  });

  test("the organization switcher opens its menu on screen", async ({ page }) => {
    await page.getByRole("button", { name: /switch organization/ }).click();
    const current = page.getByRole("menuitem").first();
    await expect(current).toBeVisible();
    const right = await current.evaluate((el) => el.getBoundingClientRect().right);
    expect(right).toBeLessThanOrEqual(393);
    // The menu its hover opened still closes on Escape.
    await page.keyboard.press("Escape");
    await expect(page.getByRole("menu")).toBeHidden();
  });
});

test.describe("Phone layout in a test organization", () => {
  test("the organization switcher shows more than a letter of the name", async ({ page }) => {
    // A test organization as /me reports it. Faked: a real switch would move
    // the shared seed user, and dev sign-in in parallel tests would open it.
    await page.route("**/api/auth/me", async route => {
      const res = await route.fetch();
      const body = await res.json().catch(() => null);
      if (!body?.data?.tenant_id) return route.fulfill({ response: res });
      body.data = { ...body.data, test_of: body.data.tenant_id };
      await route.fulfill({ response: res, json: body });
    });
    await login(page);
    const switcher = page.getByRole("button", { name: `${SEED_ORG_NAME} test — switch organization` });
    const label = switcher.getByText(new RegExp(SEED_ORG_NAME));
    await expect(label).toBeVisible();
    // A few letters and the ellipsis, not one letter beside "test": the width
    // left of the edge of the nearest box that clips the name.
    const visible = await label.evaluate(el => {
      const r = el.getBoundingClientRect();
      let clip: Element | null = el;
      while (clip && getComputedStyle(clip).overflowX !== "hidden") clip = clip.parentElement;
      return (clip ? Math.min(r.right, clip.getBoundingClientRect().right) : r.right) - r.left;
    });
    expect(visible).toBeGreaterThanOrEqual(24);
  });
});
