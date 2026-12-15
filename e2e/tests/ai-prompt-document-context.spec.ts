import { test, expect, type Page } from "@playwright/test";
import { login, authHeaders } from "./helpers";

// A prompt's document context and TM-match count: chosen in the form's Context
// section, saved, shown again on the edit page, and changed. The MT prompt page
// is used because it has one prompt type and skips the type cards.
test.describe("AI prompt document context", () => {
  let promptId = 0;
  let headers: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    await login(page);
    headers = await authHeaders(page);
  });

  // Off the page, best-effort: a hung page must not hang the cleanup too.
  test.afterEach(async ({ request }) => {
    if (promptId) await request.delete(`/api/ai/prompts/${promptId}`, { headers }).catch(() => {});
    promptId = 0;
  });

  const openContext = async (page: Page) => {
    await page.getByTestId("ai-prompt-context-toggle").click();
    await expect(page.getByTestId("document-context")).toBeVisible();
  };
  const slider = (page: Page) => page.getByTestId("document-context-slider");
  const sliderKey = async (page: Page, key: string) => {
    await slider(page).getByLabel("Document context").focus();
    await page.keyboard.press(key);
  };

  test("create with ten nearby segments and three TM matches, then switch to Max", async ({ page }) => {
    // Creates, reloads and updates a prompt.
    test.slow();
    const name = `E2E context prompt ${Date.now()}-${test.info().workerIndex}`;

    await page.goto("/mt/prompts/new");
    const form = page.getByTestId("ai-prompt-form");
    await form.getByTestId("ai-prompt-name").fill(name);
    await openContext(page);

    // A new prompt starts in the middle of the slider and with the TM match on.
    await expect(slider(page)).toHaveAttribute("data-stop", "5");
    await expect(page.getByTestId("segment-context-tm_match")).toBeChecked();

    await sliderKey(page, "ArrowRight");
    await expect(slider(page)).toHaveAttribute("data-stop", "10");
    await page.getByTestId("ai-prompt-tm-match-limit").fill("3");
    // The preview shows the message the prompt now sends.
    await expect(page.getByTestId("document-context-preview")).toContainText("document_context");

    const [created] = await Promise.all([
      page.waitForResponse(
        (r) => new URL(r.url()).pathname === "/api/ai/prompts" && r.request().method() === "POST",
        { timeout: 15_000 },
      ),
      form.getByTestId("ai-prompt-submit").click(),
    ]);
    expect(created.ok(), `create: ${created.status()} ${await created.text()}`).toBe(true);
    const saved = (await created.json()).data as { id: number; document_context: string; neighbor_count: number; tm_match_limit: number };
    promptId = saved.id;
    expect({ mode: saved.document_context, n: saved.neighbor_count, tm: saved.tm_match_limit })
      .toEqual({ mode: "neighbors", n: 10, tm: 3 });

    // The edit page loads the stored values back into the form.
    await page.goto(`/mt/prompts/${promptId}`);
    await openContext(page);
    await expect(slider(page)).toHaveAttribute("data-stop", "10");
    await expect(page.getByTestId("ai-prompt-tm-match-limit")).toHaveValue("3");

    await sliderKey(page, "End");
    await expect(slider(page)).toHaveAttribute("data-stop", "Max");
    const [updated] = await Promise.all([
      page.waitForResponse(
        (r) => new URL(r.url()).pathname === `/api/ai/prompts/${promptId}` && r.request().method() === "PATCH",
        { timeout: 15_000 },
      ),
      page.getByTestId("ai-prompt-submit").click(),
    ]);
    expect(updated.ok(), `update: ${updated.status()} ${await updated.text()}`).toBe(true);
    const after = (await updated.json()).data as { document_context: string; tm_match_limit: number };
    expect({ mode: after.document_context, tm: after.tm_match_limit }).toEqual({ mode: "file", tm: 3 });
  });
});
