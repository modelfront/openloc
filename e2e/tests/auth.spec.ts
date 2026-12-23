import { test, expect } from "@playwright/test";
import { login, seedOrgToken, signInWithToken } from "./helpers";
import { SEED_ORG_NAME, SEED_OWNER_EMAIL } from "../seed-identity";

// These tests exercise the logged-OUT login/auth flows, so opt out of the
// global storageState (global-setup.ts) that pre-authenticates every other
// test — start each with an empty auth state.
test.use({ storageState: { cookies: [], origins: [] } });

test.describe.configure({ mode: "serial" });
test.describe("Authentication", () => {
  test("redirects unauthenticated users to login", async ({ page }) => {
    // Order matters: register the dev-login abort and clear state on
    // about:blank (no auto-login fires there) before any app page loads.
    // /signin auto-logs in on mount, and a route added after that request is
    // in flight does not catch it. Truly unauthenticated → redirect MUST land
    // on /signin. No OR-fallback.
    await page.goto("about:blank");
    await page.context().clearCookies();
    await page.route("**/api/auth/dev-login", (route) => route.abort());

    await page.goto("/templates");
    await expect(page).toHaveURL(/\/signin/, { timeout: 5000 });
  });

  test("dev login flow works (API returns token, app accepts it)", async ({
    page,
  }) => {
    // Test that the dev-login API endpoint works and the token grants access.
    // We test the API + token flow directly rather than the UI auto-login redirect,
    // which is timing-sensitive under parallel test load.
    const response = await page.request.post(
      "/api/auth/dev-login"
    );
    expect(response.ok()).toBe(true);
    const body = await response.json();
    expect(body.token).toBeTruthy();
    expect(body.user.email).toBe(SEED_OWNER_EMAIL);

    // Resolve a tenant token, inject it, and verify the app accepts it.
    const token = await seedOrgToken(page.request, body.token);
    await signInWithToken(page, token);
    await page.goto("/");

    await expect(
      page.getByRole("heading", { name: /projects/i })
    ).toBeVisible();
    await expect(page.getByRole("link", { name: /templates/i })).toBeVisible();
    await expect(page.getByRole("link", { name: /translation memor/i })).toBeVisible();
  });

  // A sign-in opens the org entered last (global-setup entered the seed org),
  // so dev auto-login skips the picker. The picker still lists both seed orgs
  // when opened, and selecting one enters the app; the header shows that org.
  test("org picker: dev auto-login opens the last org, selecting an org enters the app", async ({
    page,
  }) => {
    await page.context().clearCookies();
    await page.goto("/signin");
    await page.evaluate(() => localStorage.clear());

    await expect(page.getByRole("heading", { name: /projects/i })).toBeVisible();

    await page.goto("/select-org");
    await expect(
      page.getByRole("heading", { name: /select an organization/i })
    ).toBeVisible();
    await expect(page.getByRole("button", { name: SEED_ORG_NAME })).toBeVisible();
    await expect(page.getByRole("button", { name: /acme localization/i })).toBeVisible();

    // Enter the seed org → app. The workspace switcher shows the current
    // org's name in the top header, so it proves which org we landed in.
    await page.getByRole("button", { name: SEED_ORG_NAME }).click();
    await expect(page.getByRole("heading", { name: /projects/i })).toBeVisible();
    const switcher = page.getByRole("button", { name: new RegExp(`${SEED_ORG_NAME} — switch organization`, "i") });
    await expect(switcher).toBeVisible();
    // The name is on screen, not just in the accessible label.
    await expect(switcher).toHaveText(new RegExp(SEED_ORG_NAME));

    // Hovering opens the org menu, left-aligned under the trigger, listing
    // both orgs and nothing else of theirs (the test organization is in the
    // account menu); moving away closes it again.
    await switcher.hover();
    const menu = page.getByRole("menu");
    await expect(menu.getByRole("menuitem", { name: "Acme Localization", exact: true })).toBeVisible();
    await expect(menu.getByRole("menuitem", { name: SEED_ORG_NAME, exact: true })).toBeVisible();
    await expect(menu.getByRole("menuitem", { name: /test/i })).toHaveCount(0);
    // The popup zooms in from the trigger; measure once it has settled.
    await menu.evaluate(el => Promise.allSettled(el.getAnimations().map(a => a.finished)));
    const triggerBox = (await switcher.boundingBox())!;
    const menuBox = (await menu.boundingBox())!;
    expect(Math.abs(menuBox.x - triggerBox.x)).toBeLessThanOrEqual(2);
    expect(menuBox.y).toBeGreaterThanOrEqual(triggerBox.y + triggerBox.height);
    // The open menu covers the page below it, so move to a point clear of it.
    await page.mouse.move(menuBox.x + menuBox.width + 200, menuBox.y + menuBox.height + 200);
    await expect(menu).toBeHidden();

    // The account menu lists the org and its test organization as one
    // pick-one list, the org ticked while in it.
    await page.getByRole("button", { name: /account menu/i }).click();
    await expect(page.getByRole("menuitemradio", { name: SEED_ORG_NAME, exact: true })).toHaveAttribute("aria-checked", "true");
    await expect(page.getByRole("menuitemradio", { name: `${SEED_ORG_NAME} test`, exact: true })).toHaveAttribute("aria-checked", "false");
    await page.keyboard.press("Escape");
  });

  // A link opened without a session goes through sign-in (dev auto-login here,
  // which opens the last org), then opens the linked page, query string included.
  test("a link opened while signed out opens after sign-in", async ({ page }) => {
    await page.goto("/templates?probe=1");
    await expect(page).toHaveURL(/\/templates\?probe=1$/, { timeout: 8000 });
    await expect(page.getByRole("heading", { name: /templates/i })).toBeVisible();
  });

  // The org picker, shown when no org is open yet, hands on the linked page:
  // picking an org opens it, query string included.
  test("the org picker opens the linked page after picking an org", async ({ page }) => {
    await page.goto("/signin");
    await expect(page.getByRole("heading", { name: /projects/i })).toBeVisible();
    await page.goto("/select-org?next=%2Ftemplates%3Fprobe%3D1");
    await page.getByRole("button", { name: SEED_ORG_NAME }).click();
    await expect(page).toHaveURL(/\/templates\?probe=1$/);
    await expect(page.getByRole("heading", { name: /templates/i })).toBeVisible();
  });

  // A session that ended while a page was open (the server answers 401) sends
  // the person to sign in again, and back to that page afterwards.
  test("an ended session returns to the open page after signing in again", async ({ page }) => {
    await signInWithToken(page, "ended.session.token");
    await page.goto("/templates");
    await expect(page).toHaveURL(/\/signin\?signedout=1&next=%2Ftemplates$/);
    // Unrouting while the page still loads can drop its requests: wait for the form.
    const devLogin = page.getByRole("button", { name: /^dev login$/i });
    await expect(devLogin).toBeVisible();
    await page.unroute("**/api/auth/dev-login");
    await devLogin.click();
    await expect(page).toHaveURL(/\/templates$/);
    await expect(page.getByRole("heading", { name: /templates/i })).toBeVisible();
  });
});

test.describe("Organization switcher in a test organization", () => {
  test("a long name shortens and \"test\" stays in view on a wide screen", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.route("**/api/auth/me", async route => {
      const res = await route.fetch();
      const body = await res.json().catch(() => null);
      // Sign-in's first /me call has no organization yet.
      if (!body?.data?.tenant_id) return route.fulfill({ response: res });
      body.data = { ...body.data, tenant_name: "Northwind Localization and Translation Services", test_of: body.data.tenant_id };
      await route.fulfill({ response: res, json: body });
    });
    await login(page);
    const switcher = page.getByRole("button", { name: /Northwind .* test — switch organization/ });
    await expect(switcher).toBeVisible();
    const name = switcher.getByText(/^Northwind/);
    expect(await name.evaluate(el => el.scrollWidth > el.clientWidth), "the name is shortened").toBe(true);
    const word = switcher.getByText("test", { exact: true });
    await expect(word).toBeVisible();
    const [w, s] = [(await word.boundingBox())!, (await switcher.boundingBox())!];
    expect(w.x + w.width).toBeLessThanOrEqual(s.x + s.width);
  });
});
