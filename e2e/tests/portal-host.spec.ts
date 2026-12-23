import type { Page } from "@playwright/test";
import { expect, freshContext, test } from "./helpers";
import { SEED_DOMAIN_CUSTOMER_EMAIL, SEED_PM_EMAIL } from "../seed-identity";

// Two hosts, one server: the app on localhost and the Portal on
// portal.localhost, same port. Each has its own sign-in and shows its own
// pages. The server knows the Portal's host from PORTAL_HOST; without it
// there is one host, and nothing here applies. To run it:
//
//   PORTAL_HOST=portal.localhost make fresh
//   npx playwright test tests/portal-host.spec.ts   (in e2e/, with APP_URL set)
//
// A run that must have two hosts sets E2E_PORTAL_HOST: there a server with one
// host fails these tests instead of skipping them.

const APP = new URL(process.env.APP_URL ?? "http://localhost:9000");
const PORTAL = new URL(APP);
PORTAL.hostname = "portal.localhost";
const onPortal = (path: string) => new URL(path, PORTAL).href;

test.beforeEach(async ({ request }) => {
  // Asked at the app's address with the Portal's name: the browser resolves
  // portal.localhost by itself, the test runner may not.
  const res = await request.get("/api/auth/config", { headers: { Host: PORTAL.host } });
  expect(res.ok(), `auth config: ${res.status()}`).toBe(true);
  const { portal_host } = (await res.json()) as { portal_host?: boolean };
  if (process.env.E2E_PORTAL_HOST) expect(portal_host, "E2E_PORTAL_HOST is set, but the server has no Portal host").toBe(true);
  test.skip(!portal_host, "This stack has one host. Start it with PORTAL_HOST=portal.localhost to run the two-host tests.");
});

/** Signs in with the open sign-in form as a seeded person. */
async function logInAs(page: Page, email: string) {
  await page.getByPlaceholder("you@newco.io").fill(email);
  await page.getByRole("button", { name: "Log in as" }).click();
}

async function openPortalAsManager(page: Page) {
  await page.goto(onPortal("/"));
  await expect(page.getByRole("heading", { name: "Sign in to the Portal" })).toBeVisible();
  await logInAs(page, SEED_PM_EMAIL);
  await expect(page.getByTestId("portal-shell")).toBeVisible();
  await expect(page).toHaveURL(onPortal("/portal"));
}

test("a session of the app does not open the Portal's host, where a manager sees the Portal alone", async ({ page }) => {
  test.slow();
  await page.goto("/projects");
  await expect(page.getByTestId("nav-rail").getByRole("link", { name: "Translation memories" })).toBeVisible();

  await openPortalAsManager(page);
  const links = page.getByTestId("nav-rail").locator("nav").getByRole("link");
  await expect(links).toHaveText(["Portal"]);
  for (const path of ["/projects", "/portal/settings", "/org/people"]) {
    await page.goto(onPortal(path));
    await expect(page.getByTestId("portal-shell")).toBeVisible();
    await expect(page).toHaveURL(onPortal("/portal"));
  }
});

test("a customer who signs in on the app's host is asked to join the team", async ({ browser }) => {
  const page = await (await freshContext(browser)).newPage();
  // The Portal's sign-in page is on its own host alone.
  await page.goto("/portal/sign-in?switch=1");
  await expect(page).toHaveURL(new URL("/signin?switch=1", APP).href);
  await expect(page.getByRole("heading", { name: "Sign in", exact: true })).toBeVisible();
  await logInAs(page, SEED_DOMAIN_CUSTOMER_EMAIL);
  await expect(page.getByRole("button", { name: "Request to join" })).toBeVisible();
  await expect(page.locator("body")).not.toContainText("Portal");
});

test("signing out of the Portal's host keeps the session of the app's", async ({ page }) => {
  test.slow();
  await openPortalAsManager(page);
  await page.getByRole("button", { name: /account menu/i }).click();
  await page.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(page).toHaveURL(onPortal("/portal/sign-in?signedout=1"));
  await expect(page.getByRole("heading", { name: "Sign in to the Portal" })).toBeVisible();

  await page.goto("/projects");
  await expect(page.getByTestId("nav-rail").getByRole("link", { name: "Translation memories" })).toBeVisible();
});
