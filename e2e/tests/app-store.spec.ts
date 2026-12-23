import http from "http";
import type { AddressInfo } from "net";
import { expect, type Browser, type Page } from "@playwright/test";
import { authHeaders, login, loginAs, sessionAs, test } from "./helpers";
import { buildMockQEZipAs } from "./extension-zip";
import { expectIntegrationPage } from "./integration-page";
import { fakeTracker, type FakeTracker } from "./fake-tracker";
import { trackerFlows } from "./tracker-flows";

// The Store's integrations on the Integrations page, against a fake
// Store: without a connection the list says to ask the platform admin; the
// platform admin connects on the Store page; the store's integration is
// then a row of the list, and an owner adds it from its page. The server talks
// to the store at the frontend port + 11 (APP_STORE_URL in the Makefile, the
// test stacks and CI), where this spec starts its fake store. The integration has an
// id of its own, so the specs that add the mock QE extension in the same
// organization never meet it. The issue tracker answers only with the store's
// instance key, so its specs run here too, after the connect, against a fake
// tracker at the frontend port + 14 (TRACKER_URL).
test.describe.configure({ mode: "serial" });

const OPERATOR = "ops@operators.example.com";
const APP_ID = "e2e-store-qe";
const APP_NAME = "Store QE";
const VERSION = "1.0.0";
const INSTANCE_KEY = "e2e-instance-key";

let store: http.Server;
let tracker: FakeTracker;
let storePort: number;
let zip: Buffer;
/** The version of the Store Terms the fake store serves at /v1/terms. */
let termsVersion = "";

/** Answers like the Store: health check, connect, exchange, heartbeat, catalog, download. */
function fakeStore(): http.Server {
  return http.createServer((req, res) => {
    const url = new URL(req.url ?? "/", "http://store.invalid");
    const json = (status: number, body: unknown) => {
      res.writeHead(status, { "Content-Type": "application/json" });
      res.end(JSON.stringify(body));
    };
    const keyed = () => {
      if (req.headers.authorization === `Bearer ${INSTANCE_KEY}`) return true;
      json(401, { code: "key_invalid", message: "The instance key is not valid." });
      return false;
    };
    const expires = new Date(Date.now() + 30 * 24 * 3600 * 1000).toISOString();
    // Every answer to an exchange or a heartbeat says the state of the access.
    const access = { state: "active", since: new Date().toISOString() };
    if (url.pathname === "/healthz") {
      res.writeHead(204);
      res.end();
      return;
    }
    if (url.pathname === "/connect") {
      // The admin picks "own content" on the store and is sent back.
      const back = new URL(url.searchParams.get("redirect_uri")!);
      back.searchParams.set("status", "connected");
      back.searchParams.set("code", "e2e-code");
      back.searchParams.set("state", url.searchParams.get("state")!);
      res.writeHead(302, { Location: back.toString() });
      res.end();
    } else if (url.pathname === "/v1/instances/exchange") {
      json(200, { instance_id: "e2e-instance", secret: "e2e-secret", plan: "own_content", key: INSTANCE_KEY, key_expires_at: expires, access });
    } else if (url.pathname === "/v1/instances/heartbeat") {
      json(200, { plan: "own_content", key: INSTANCE_KEY, key_expires_at: expires, access });
    } else if (url.pathname === "/v1/terms" && termsVersion) {
      json(200, { version: termsVersion, markdown: "# OpenLoc Integration Store Terms" });
    } else if (url.pathname === "/v1/catalog") {
      if (!keyed()) return;
      json(200, {
        apps: [{
          id: APP_ID, name: APP_NAME, summary: "Scores translations.", description: "", developer: "Example Ltd",
          developer_key: "", tier: "verified", capabilities: ["qe", "ape"], version: VERSION,
          pricing_note: "Free", updated_at: new Date().toISOString(),
        }],
      });
    } else if (url.pathname === `/v1/apps/${APP_ID}/versions/${VERSION}/download`) {
      if (!keyed()) return;
      res.writeHead(200, { "Content-Type": "application/zip" });
      res.end(zip);
    } else {
      json(404, { code: "not_found", message: "Not found." });
    }
  });
}

/** Removes the integration from the seed owner's organization, where the tests add it. */
async function removeApp(browser: Browser) {
  const page = await browser.newPage();
  try {
    await login(page);
    const res = await page.request.delete(`/api/ai/extensions/${APP_ID}`, { headers: await authHeaders(page) });
    expect([204, 404]).toContain(res.status());
  } finally {
    await page.close();
  }
}

/** Disconnects the store as the platform admin, from a page of its own: setup
 *  and cleanup run outside a test, where the sessions fixture does not. */
async function disconnect(browser: Browser) {
  const page = await browser.newPage();
  try {
    await loginAs(page, OPERATOR);
    const res = await page.request.delete("/api/platform/app-store", { headers: await authHeaders(page) });
    expect(res.status()).toBe(200);
  } finally {
    await page.close();
  }
}

test.describe("OpenLoc Integration Store", () => {
  test.beforeAll(async ({ browser }, info) => {
    // The first wasm build can take a while; Go caches it after that.
    test.setTimeout(180_000);
    zip = buildMockQEZipAs(APP_ID, APP_NAME, VERSION);
    storePort = Number(new URL(info.project.use.baseURL!).port) + 11;
    store = fakeStore();
    await new Promise<void>((resolve) => store.listen(storePort, "localhost", resolve));
    expect((store.address() as AddressInfo).port).toBe(storePort);
    const trackerPort = storePort + 3;
    tracker = fakeTracker(INSTANCE_KEY, trackerPort);
    await new Promise<void>((resolve) => tracker.server.listen(trackerPort, "localhost", resolve));
    // A run that died half-way leaves its integration and connection behind.
    await removeApp(browser);
    await disconnect(browser);
  });

  test.afterAll(async ({ browser }) => {
    try {
      await removeApp(browser);
      await disconnect(browser);
    } finally {
      await new Promise((resolve) => store?.close(resolve));
      await new Promise((resolve) => tracker?.server.close(resolve));
    }
  });

  const appRow = (page: Page) => page.locator(`[data-testid="integration-row"][data-integration="${APP_ID}"]`);

  test("without a connection the list asks for the platform admin", async ({ page }) => {
    await login(page);
    // /integrations/store redirects to the list.
    await page.goto("/integrations/store");
    await page.waitForURL(/\/integrations$/);
    const note = page.getByTestId("store-not-connected");
    await expect(note).toContainText("Ask your platform admin to connect it.");
    await expect(note).toHaveAttribute("data-state", "not_connected");
    // What OpenLoc ships with is still listed; the store's integration is not.
    await expect(page.locator('[data-testid="integration-row"][data-integration="deepl"]')).toBeVisible();
    await expect(appRow(page)).toHaveCount(0);
    // The notice stands above the filter row, not under the list.
    const noteBox = (await note.boundingBox())!;
    const barBox = (await page.getByTestId("integration-filter-bar").boundingBox())!;
    expect(noteBox.y + noteBox.height).toBeLessThanOrEqual(barBox.y);
  });

  test("New integration offers the upload and the store's developer platform", async ({ page }) => {
    await login(page);
    await page.goto("/integrations");
    await page.getByTestId("integration-new").click();
    const dialog = page.getByTestId("new-integration-dialog");
    await expect(dialog.getByTestId("new-integration-upload")).toBeVisible();
    // Publishing needs no connection: the link names the store this server talks to.
    await expect(dialog.getByTestId("new-integration-store-option").getByTestId("new-integration-developer-platform"))
      .toHaveAttribute("href", `http://localhost:${storePort}/developer`);
  });

  test("the old addresses lead to the new pages", async ({ page, browser }) => {
    await login(page);
    await page.goto("/ai-settings/store");
    await page.waitForURL(/\/integrations$/);
    await page.goto("/ai-settings");
    await page.waitForURL(/\/mcp-settings$/);
    const { page: ops } = await sessionAs(browser, OPERATOR);
    await ops.goto("/platform/app-store");
    await ops.waitForURL(/\/integrations-store$/);
  });

  test("an owner who is not the instance admin sees only the allowed integrations", async ({ page }) => {
    await login(page);
    await page.getByRole("button", { name: /account menu/ }).click();
    await page.getByTestId("user-menu-integrations-store").click();
    await page.waitForURL(/\/integrations-store$/);
    await expect(page.getByTestId("extension-policy")).toContainText("Allowed integrations");
    await expect(page.getByTestId("extension-policy-verified")).toBeEnabled();
    await expect(page.getByTestId("app-store-connection")).toHaveCount(0);
  });

  test("the platform admin connects the Store", async ({ browser }) => {
    const { page: ops } = await sessionAs(browser, OPERATOR);
    await ops.goto("/integrations-store");
    await ops.getByTestId("app-store-connect").click();
    await ops.waitForURL(/\/integrations-store\?result=connected/);
    await expect(ops.getByTestId("app-store-state")).toHaveText("Connected");
  });

  test("an owner accepts newer Store Terms from the banner", async ({ page, browser }) => {
    // The platform admin's sync reads the Store Terms' version after its
    // report. The Store names a version by the day it is in force from. The
    // first version is older than the seed's tick, which takes it; the second
    // is another day of this run, so the organization's record, from the
    // first or an earlier run, differs from it.
    const { page: ops } = await sessionAs(browser, OPERATOR);
    const sync = async (version: string) => {
      termsVersion = version;
      const res = await ops.request.post("/api/platform/app-store/sync", { headers: await authHeaders(ops) });
      expect(res.status(), await res.text()).toBe(200);
    };
    const day = new Date(Date.UTC(2000, 0, 1) + (Date.now() % 36500) * 86_400_000).toISOString().slice(0, 10);
    await sync("1999-01-01");
    await sync(day);

    await login(page);
    await page.goto("/projects");
    const banner = page.getByTestId("store-terms-banner");
    await expect(banner).toContainText("A new version of the OpenLoc Integration Store Terms");
    await expect(banner.getByRole("link", { name: /OpenLoc Integration Store Terms/ }))
      .toHaveAttribute("href", `http://localhost:${storePort}/terms`);
    const [res] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith("/api/store-terms/accept") && r.request().method() === "POST"),
      banner.getByRole("button", { name: "Accept" }).click(),
    ]);
    expect(res.status()).toBe(200);
    expect(JSON.parse(res.request().postData()!)).toEqual({ accept_papers: [{ id: "store-terms", version: day }] });
    await expect(banner).toHaveCount(0);
    const status = await page.request.get("/api/store-terms", { headers: await authHeaders(page) });
    expect((await status.json()).data.changed).toEqual([]);
  });

  trackerFlows(() => tracker, OPERATOR);

  test("an owner adds a Store integration from the list", async ({ page }) => {
    await login(page);
    await page.goto("/integrations");
    // The store's integration is a row of the one list, not added yet.
    const row = appRow(page);
    await expect(row.getByTestId("integration-row-link")).toHaveText(APP_NAME);
    await expect(row.getByTestId("integration-added")).toHaveCount(0);
    // Only an added integration has a status.
    await expect(row.getByTestId("integration-status")).toHaveCount(0);
    // Who vouches for it is on its own page.
    await expect(row.getByTestId("extension-tier-verified")).toHaveCount(0);
    await expect(page.getByTestId("store-not-connected")).toHaveCount(0);
    // Not added yet: the Show filter keeps it under Not added, and its page
    // shows the listing, with no keys.
    await page.goto("/integrations?show=not_added");
    await expect(row.getByTestId("integration-add")).toBeVisible();
    await row.getByTestId("integration-row-link").click();
    await expectIntegrationPage(page, APP_ID);
    const summary = page.getByTestId("integration-summary");
    await expect(page.getByTestId("integration-about")).toContainText("By Example Ltd · Free");
    // The card links to the integration's public page on the Store.
    await expect(page.getByTestId("integration-store-page")).toHaveAttribute("href", new RegExp(`/integrations/${APP_ID}$`));
    await expect(summary.getByTestId("extension-tier-verified")).toBeVisible();
    await expect(summary.getByTestId("integration-status")).toHaveCount(0);
    await expect(page.getByTestId("integration-added")).toHaveCount(0);
    await expect(page.getByTestId("integration-keys")).toHaveCount(0);
    await expect(page.getByTestId("integration-add")).toHaveText("Add integration");

    // Add in the list adds it in place: the list stays, the row turns Added.
    // The organization accepted the Store Terms when it was made, so nothing
    // more is asked.
    await page.goto("/integrations");
    const [res] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith(`/api/app-store/apps/${APP_ID}/install`) && r.request().method() === "POST"),
      row.getByTestId("integration-add").click(),
    ]);
    expect(res.status()).toBe(201);
    await expect(page.getByTestId("accept-papers")).toHaveCount(0);
    await expect(row.getByTestId("integration-added")).toBeVisible();
    await expect(page).toHaveURL(/\/integrations$/);

    // It is a provider like an uploaded one: its keys are on its page. Its
    // trust level comes from the zip's signature, not the listing: this test
    // zip is unsigned, so it reads Custom.
    await row.getByTestId("integration-row-link").click();
    await expectIntegrationPage(page, APP_ID);
    await expect(page.getByTestId("integration-added")).toBeVisible();
    await expect(page.getByTestId("integration-add")).toHaveCount(0);
    await expect(summary.getByTestId("extension-tier-sideloaded")).toBeVisible();
    await expect(page.getByTestId("integration-keys").getByTestId("ai-connection-panel")).toBeVisible();
    await expect(summary.getByTestId("integration-status")).toHaveText("No keys");

    // The list has it under Added, with Added in place of Add.
    await page.goto("/integrations?show=added");
    await expect(row.getByTestId("integration-added")).toBeVisible();
    await expect(row.getByTestId("integration-add")).toHaveCount(0);
    await expect(row.getByTestId("integration-status")).toHaveText("No keys");
    await expect(row.getByTestId("extension-tier-sideloaded")).toHaveText("Custom");
  });
});
