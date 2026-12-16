import { test, expect, type Page } from "@playwright/test";
import { authHeaders, login } from "./helpers";

// An owner sets a monthly token limit on an AI key from the limit chip in the
// key's row on Integrations, and the server keeps it. Uses the seed's
// Gemini engine key, which has no usage, so the Claude key's demo limits stay.
// Serial: both tests touch the one key.
test.describe.configure({ mode: "serial" });

type Token = { id: number; purpose: string };

async function geminiKeyID(page: Page): Promise<number> {
  const res = await page.request.get("/api/ai/vendors", { headers: await authHeaders(page) });
  expect(res.status()).toBe(200);
  const gemini = ((await res.json()).data as { provider: string; tokens: Token[] }[]).find((v) => v.provider === "gemini");
  const key = gemini?.tokens.find((t) => t.purpose === "engine");
  if (!key) throw new Error("the seed has no Gemini engine key");
  return key.id;
}

async function renameKey(page: Page, id: number, name: string) {
  const res = await page.request.patch(`/api/ai/vendors/gemini/tokens/${id}`, {
    headers: await authHeaders(page),
    data: { name },
  });
  expect(res.status()).toBe(200);
}

async function setLimit(page: Page, id: number, limit: number | null) {
  const res = await page.request.put(`/api/ai/vendors/gemini/tokens/${id}/limit`, {
    headers: await authHeaders(page),
    data: { tokens_limit: limit },
  });
  expect(res.status()).toBe(204);
}

test.describe("AI key token limits", () => {
  let keyID = 0;

  test.beforeEach(async ({ page }) => {
    await login(page);
    keyID = await geminiKeyID(page);
    await setLimit(page, keyID, null);
  });

  test.afterAll(async ({ browser }) => {
    const page = await browser.newPage();
    await login(page);
    const id = await geminiKeyID(page);
    await setLimit(page, id, null);
    await renameKey(page, id, "Default");
    await page.close();
  });

  test("an owner sets a key's monthly limit from its row and sees it in the Usage box", async ({ page }) => {
    await page.goto("/integrations/gemini");
    const row = page.getByTestId(`ai-token-row-${keyID}`);
    await row.getByTestId(`ai-token-limit-${keyID}`).click();
    await expect(row.getByTestId("key-limit-input")).toBeVisible();
    await expect(page.getByTestId("ai-token-form")).toHaveCount(0);

    await row.getByTestId("key-limit-input").fill("1,5x00");
    const saved = page.waitForResponse((r) => r.url().endsWith(`/tokens/${keyID}/limit`) && r.request().method() === "PUT");
    await row.getByTestId("key-limit-save").click();
    expect((await saved).status()).toBe(204);
    await expect(row.getByTestId(`ai-token-limit-${keyID}`)).toHaveText("0% of limit");

    await row.getByTestId(`ai-token-usage-${keyID}`).click();
    const section = page.locator(`[data-key-usage="${keyID}"]`);
    await expect(section).toHaveAttribute("data-attention", "");
    await expect(section.getByTestId("key-usage-tokens")).toHaveText(/^0 of 1,500/);

    const res = await page.request.get(`/api/ai/vendors/gemini/tokens/${keyID}/usage`, { headers: await authHeaders(page) });
    expect((await res.json()).data).toMatchObject({ tokens_limit: 1500 });
  });

  test("a bad limit is refused in the row and never sent", async ({ page }) => {
    let sent = false;
    page.on("request", (r) => { if (r.url().endsWith(`/tokens/${keyID}/limit`)) sent = true; });
    await page.goto("/integrations/gemini");
    const row = page.getByTestId(`ai-token-row-${keyID}`);
    await expect(row.getByTestId(`ai-token-limit-${keyID}`)).toHaveText("No limit");
    await row.getByTestId(`ai-token-limit-${keyID}`).click();
    await row.getByTestId("key-limit-input").fill("0");
    await expect(row.getByText("Enter a whole number above 0, or leave it empty.")).toBeVisible();
    await expect(row.getByTestId("key-limit-save")).toBeDisabled();
    // Enter submits the form; with a bad value it sends nothing and stays open.
    await row.getByTestId("key-limit-input").press("Enter");
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => r(null))));
    await expect(row.getByTestId("key-limit-input")).toBeVisible();
    expect(sent).toBe(false);
  });

  test("at tablet width a long key name and the limit form with its error both fit in the row", async ({ page }) => {
    await renameKey(page, keyID, "Production backup key for the marketing team in the EMEA region");
    await page.setViewportSize({ width: 768, height: 1024 });
    await page.goto("/integrations/gemini");
    const row = page.getByTestId(`ai-token-row-${keyID}`);
    await row.getByTestId(`ai-token-limit-${keyID}`).click();
    await row.getByTestId("key-limit-input").fill("0");
    await expect(row.getByRole("alert")).toBeVisible();

    const name = row.getByText(/^Production backup key/);
    const [r, n, f] = [(await row.boundingBox())!, (await name.boundingBox())!, (await row.locator("form").boundingBox())!];
    // The row grows: the name keeps its 7rem on the key's line, and the form
    // sits under that line, inside the row; both end inside it.
    expect(n.width).toBeGreaterThanOrEqual(112);
    expect(n.y + n.height).toBeLessThanOrEqual(f.y);
    await expect(row.getByTestId(`ai-token-limit-${keyID}`)).toBeVisible();
    expect(n.x + n.width).toBeLessThanOrEqual(r.x + r.width);
    expect(f.x + f.width).toBeLessThanOrEqual(r.x + r.width);
    expect(f.y + f.height).toBeLessThanOrEqual(r.y + r.height);
    // A cut name shows its ellipsis, not a hard edge.
    expect(await name.evaluate((el) => getComputedStyle(el).textOverflow)).toBe("ellipsis");
  });
  test("limits per model: a saved model opens ticked, its limit is emptied to none, then One limit replaces it", async ({ page }) => {
    const model = "gemini-2.5-pro";
    const put = await page.request.put(`/api/ai/vendors/gemini/tokens/${keyID}/limit`, {
      headers: await authHeaders(page),
      data: { model_limits: [{ model, tokens_limit: 5000 }] },
    });
    expect(put.status()).toBe(204);
    await page.goto("/integrations/gemini");
    const row = page.getByTestId(`ai-token-row-${keyID}`);
    await expect(row.getByTestId(`ai-token-limit-${keyID}`)).toHaveText("1 model on");
    await row.getByTestId(`ai-token-limit-${keyID}`).click();
    await expect(row.getByTestId("key-limit-mode-model")).toHaveAttribute("aria-checked", "true");

    const modelRow = row.locator(`li[data-model="${model}"]`);
    await expect(modelRow.getByRole("checkbox")).toBeChecked();
    const field = modelRow.getByRole("textbox");
    await expect(field).toHaveValue("5000");
    await field.fill("");
    const usage = async () => {
      const res = await page.request.get(`/api/ai/vendors/gemini/tokens/${keyID}/usage`, { headers: await authHeaders(page) });
      return (await res.json()).data as { tokens_limit: number | null; model_limits: { model: string; tokens_limit: number | null }[] };
    };
    let saved = page.waitForResponse((r) => r.url().endsWith(`/tokens/${keyID}/limit`) && r.request().method() === "PUT");
    await row.getByTestId("key-limit-save").click();
    expect((await saved).status()).toBe(204);
    // On with an empty field: the key calls the model with no limit.
    expect(await usage()).toMatchObject({ tokens_limit: null, model_limits: [{ model, tokens_limit: null }] });
    await expect(row.getByTestId(`ai-token-limit-${keyID}`)).toHaveText("1 model on");

    await row.getByTestId(`ai-token-limit-${keyID}`).click();
    await row.getByTestId("key-limit-mode-key").click();
    await row.getByTestId("key-limit-input").fill("100");
    saved = page.waitForResponse((r) => r.url().endsWith(`/tokens/${keyID}/limit`) && r.request().method() === "PUT");
    await row.getByTestId("key-limit-save").click();
    expect((await saved).status()).toBe(204);
    await expect(row.getByTestId(`ai-token-limit-${keyID}`)).toHaveText("0% of limit");
    expect(await usage()).toMatchObject({ tokens_limit: 100, model_limits: [] });
  });

  // A key is never edited in place: its row opens nothing.
  test("a click on a key row opens no key form", async ({ page }) => {
    await page.goto("/integrations/gemini");
    const row = page.getByTestId(`ai-token-row-${keyID}`);
    await row.click({ position: { x: 60, y: 12 } });
    await expect(page.getByTestId("ai-token-form")).toHaveCount(0);
    await expect(row.getByTestId("key-limit-input")).toHaveCount(0);
  });
});
