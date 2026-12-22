import { expect, type Page } from "@playwright/test";
import { login, pageAs, test } from "./helpers";
import { SEED_REQUESTER_EMAIL } from "../seed-identity";

// The app shell is one window high and never scrolls itself; <main> scrolls the
// page. An absolute element with no positioned ancestor (a `sr-only` label in a
// long list) must not make the document taller than the window, or the whole
// page, shell and all, scrolls under the wheel.
//
// Anti-tautology: removing `relative` from appShellClass
// (web/src/components/layout/shell-styles.ts) makes both tests fail on the
// scrollHeight check.

/** The document's height and scroll, after a wheel turn over <main> that
 *  would scroll the document if it were taller than the window. */
async function documentScroll(page: Page) {
  await page.locator("main").hover();
  await page.mouse.wheel(0, 5000);
  await page.mouse.wheel(0, 5000);
  return page.evaluate(() => ({
    scrollHeight: document.documentElement.scrollHeight,
    innerHeight: window.innerHeight,
    scrollTop: document.scrollingElement!.scrollTop,
  }));
}

function expectWindowHigh(s: { scrollHeight: number; innerHeight: number; scrollTop: number }) {
  expect(s.scrollHeight, "the document is taller than the window").toBeLessThanOrEqual(s.innerHeight);
  expect(s.scrollTop, "the document itself scrolled").toBe(0);
}

test.describe("App shell", () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test("the portal stays one window high after a translation", async ({ page }) => {
    // The text runs through the real MT engine.
    test.setTimeout(60_000);
    await page.goto("/portal");
    await expect(page.getByTestId("portal-targets")).toContainText("DE");
    await page.getByTestId("portal-text").fill("Welcome to the portal.");
    const translated = page.waitForResponse(
      (r) => r.url().endsWith("/api/portal/translate") && r.request().method() === "POST",
    );
    await page.getByTestId("portal-text").press("Enter");
    const res = await translated;
    expect(res.status(), await res.text()).toBe(200);
    await expect(page.getByTestId("portal-text-translation-de")).not.toHaveValue("");

    expectWindowHigh(await documentScroll(page));
  });

  test("People stays one window high", async ({ page }) => {
    await page.goto("/org/people");
    await expect(page.locator("main h1").first()).toBeVisible();
    await expect(page.getByRole("table").first()).toBeVisible();

    expectWindowHigh(await documentScroll(page));
  });
});

// Every banner at the top of the window runs from its left edge to its right
// edge, over the nav rail too, in the app and in a customer's portal.
//
// The answers are faked: a real test organization would move the shared seed
// user, and a real open step on Start depends on what other specs set up.

/** /me as a test organization: the test-organization banner shows. */
async function asTestOrg(page: Page) {
  await page.route("**/api/auth/me", async (route) => {
    const res = await route.fetch();
    const body = await res.json().catch(() => null);
    if (!body?.data?.tenant_id) return route.fulfill({ response: res });
    body.data = { ...body.data, test_of: body.data.tenant_id };
    await route.fulfill({ response: res, json: body });
  });
}

/** Start with a step left, not hidden: the Start strip shows. */
async function withGetStartedLeft(page: Page) {
  await page.route("**/api/get-started", (route) => route.fulfill({
    json: {
      data: {
        audience: "admin", hidden: false, mcp_connected: false, assistant_ready: true, trial_ai_credit: false, translation_ready: false, has_project: false,
        steps: [{ id: "store", state: "todo" }, { id: "integrations", state: "todo" }],
      },
    },
  }));
}

/** Every element with `testId` (at least one) runs from the window's left edge to its right edge. */
async function expectFullWidth(page: Page, testId: string) {
  await expect(page.getByTestId(testId).first()).toBeVisible();
  const width = await page.evaluate(() => document.documentElement.clientWidth);
  for (const banner of await page.getByTestId(testId).all()) {
    const box = (await banner.boundingBox())!;
    expect(Math.round(box.x), `${testId} starts at the window's left edge`).toBe(0);
    expect(Math.round(box.width), `${testId} spans the window`).toBe(width);
  }
}

test.describe("Banners", () => {
  test("the Start strip spans the app's window", async ({ page }) => {
    await withGetStartedLeft(page);
    await page.goto("/projects");
    await expectFullWidth(page, "get-started-strip");
  });

  test("the test-organization banner spans the app's window", async ({ page }) => {
    await asTestOrg(page);
    await page.goto("/projects");
    await expect(page.getByTestId("session-banner").filter({ hasText: "completely separate from prod" })).toBeVisible();
    await expectFullWidth(page, "session-banner");
  });

  test("the test-organization banner spans a customer's portal", async ({ browser }) => {
    const customer = await pageAs(browser, SEED_REQUESTER_EMAIL);
    await asTestOrg(customer);
    await customer.goto("/portal");
    await expect(customer.getByTestId("portal-shell")).toBeVisible();
    await expect(customer.getByTestId("session-banner").filter({ hasText: "completely separate from prod" })).toBeVisible();
    await expectFullWidth(customer, "session-banner");
  });
});
