import { test, expect, type Page } from "@playwright/test";
import { authHeaders, login, pickComboboxOption, selectLanguage, selectTargetLanguages } from "./helpers";
import { buildMockSignInZip } from "./extension-zip";

// Connecting a content connector by signing in: the form sends the browser to
// the vendor's page, the vendor sends it back through the server's callback,
// and a sign-in that does not finish leads back to the filled-in form.
// The browser gets a stand-in for the vendor's page. The server takes a code
// only to a public https address, so here its token request finds no server:
// the finished sign-in is covered by internal/cms/sign_in_integration_test.go.
// The server needs INTEGRATION_SIGN_IN_CLIENTS=mocksignin=… and dev mode.

const EXT_ID = "mocksignin";
const NAME = "E2E signed-in website";
// .invalid never resolves, so nothing leaves the stack.
const VENDOR = "https://login.mockcms.invalid";

let zip: Buffer;

async function removeConnector(page: Page) {
  const res = await page.request.delete(`/api/ai/extensions/${EXT_ID}`, { headers: await authHeaders(page) });
  expect([204, 404]).toContain(res.status());
}

test.describe("Connector sign-in", () => {
  test.beforeAll(async ({ browser }) => {
    // The first wasm build can take a while; Go caches it after that.
    test.setTimeout(180_000);
    zip = buildMockSignInZip(VENDOR);
    const page = await browser.newPage();
    await login(page);
    await removeConnector(page);
    const res = await page.request.post("/api/ai/extensions", {
      headers: await authHeaders(page),
      multipart: { file: { name: "mocksignin.zip", mimeType: "application/zip", buffer: zip } },
    });
    expect(res.status()).toBe(201);
    await page.close();
  });

  test.afterAll(async ({ browser }) => {
    const page = await browser.newPage();
    await login(page);
    await removeConnector(page);
    await page.close();
  });

  test("a sign-in goes to the vendor and back, and keeps the form when it does not finish", async ({ page }) => {
    test.setTimeout(60_000);
    await page.route(`${VENDOR}/authorize?*`, async (route) => {
      const q = new URL(route.request().url()).searchParams;
      const back = (answer: Record<string, string>) =>
        `${q.get("redirect_uri")}?${new URLSearchParams({ ...answer, state: q.get("state") ?? "" })}`.replaceAll("&", "&amp;");
      await route.fulfill({
        contentType: "text/html",
        body: `<h1>Allow access?</h1><a href="${back({ error: "access_denied" })}">Deny</a> <a href="${back({ code: "e2e-code" })}">Allow</a>`,
      });
    });
    await login(page);
    await page.goto(`/integrations/connections/new?ext=${EXT_ID}`);

    // Signing in is the first choice, and it asks for no key.
    const submit = page.getByTestId("connection-submit");
    await expect(submit).toHaveText("Sign in with Mock sign-in CMS");
    await expect(page.getByTestId("connection-token")).toHaveCount(0);
    await page.getByTestId("connection-name").fill(NAME);
    await page.getByTestId("connection-config-space").fill("website");
    await pickComboboxOption(page, page.getByTestId("connection-template"), /.+/);
    await selectLanguage(page, page.locator('[data-field="source_language"]').getByTestId("lang"), "en");
    await selectTargetLanguages(page, page.locator('[data-field="target_languages"]').getByTestId("lang"), ["fr"]);
    await submit.click();

    await expect(page.getByRole("heading", { name: "Allow access?" })).toBeVisible();
    const sent = new URL(page.url()).searchParams;
    expect(sent.get("client_id")).toBe("e2e-client");
    expect(sent.get("code_challenge_method")).toBe("S256");
    expect(sent.get("scope")).toBe("api refresh_token");
    await page.getByRole("link", { name: "Deny" }).click();

    const refusal = page.getByTestId("connector-sign-in-error");
    await expect(refusal).toContainText("Access was not allowed.");
    await page.getByTestId("connector-sign-in-back").click();
    await expect(page.getByTestId("connection-name")).toHaveValue(NAME);
    await expect(page.getByTestId("connection-config-space")).toHaveValue("website");

    // The filled-in form goes straight to the vendor again.
    await submit.click();
    const [finished] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith("/api/integrations/sign-in/finish")),
      page.getByRole("link", { name: "Allow" }).click(),
    ]);
    expect(finished.status()).toBe(400);
    await expect(refusal).toContainText("The sign-in server did not answer");

    const list = await page.request.get("/api/integrations/connections", { headers: await authHeaders(page) });
    expect(((await list.json()).data as Array<{ name: string }>).map((c) => c.name)).not.toContain(NAME);
  });
});
