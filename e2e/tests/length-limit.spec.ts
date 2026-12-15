import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect, type Response } from "@playwright/test";
import { authHeaders, createProjectViaAPI, fillEditorExactly, login, deleteProjectForGood } from "./helpers";

// A character limit column chosen at upload gives each row's segments a max
// length. The editor counts the translation against it while the user types,
// and the Length limit QA check, at error severity, blocks the confirm of a
// translation that is too long.
//
// The workbook's sheet Strings: Key in A, English in B, Max in C, with
// "Save" limited to 4, "Welcome back" to 30 and a third row without a limit.

test.describe("Length limit from an Excel column", () => {
  const projectIds: number[] = [];
  const qaProfileIds: number[] = [];
  let headers: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    await login(page);
    headers = await authHeaders(page);
  });

  test.afterEach(async ({ request }) => {
    for (const id of projectIds.splice(0)) await deleteProjectForGood(request, id, headers);
    for (const id of qaProfileIds.splice(0)) await request.delete(`/api/qa-profiles/${id}`, { headers }).catch(() => {});
  });

  test("the limit column sets the max length, the editor counts against it and the QA check blocks the confirm", async ({ page }) => {
    test.setTimeout(60_000);
    const stamp = Date.now();

    // A QA profile whose only check is the length limit, as an error.
    const profileRes = await page.request.post("/api/qa-profiles", { headers, data: { name: `e2e length limit ${stamp}` } });
    expect(profileRes.status()).toBe(201);
    const profileId: number = (await profileRes.json()).data.id;
    qaProfileIds.push(profileId);
    const ruleRes = await page.request.post(`/api/qa-profiles/${profileId}/rules`, {
      headers, data: { check_type: "length_limit", enabled: true, severity: "error" },
    });
    expect(ruleRes.status()).toBe(200);

    const projectId = await createProjectViaAPI(page, `length limit ${stamp}`, { target_languages: ["de"] });
    projectIds.push(projectId);
    const settingsRes = await page.request.patch(`/api/projects/${projectId}/settings`, {
      headers, data: { qa_profile_id: profileId, mt_on_upload: false, tm_on_upload: false },
    });
    expect(settingsRes.status()).toBe(200);

    // Upload, choosing column C as the character limit column.
    await page.goto(`/projects/${projectId}/files`);
    await page.getByRole("link", { name: /^files$/i }).click();
    await page.locator('input[type="file"]').setInputFiles({
      name: "strings-limits.xlsx",
      mimeType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
      buffer: readFileSync(join(__dirname, "../fixtures/strings-limits.xlsx")),
    });
    const dialog = page.locator('[data-slot="alert-dialog-content"]');
    const sheet = "upload-xlsx-strings-limits.xlsx-sheet-Strings";
    await expect(dialog.getByTestId(`${sheet}-toggle`)).toContainText("Column B");
    await dialog.getByTestId(`${sheet}-toggle`).click();
    await dialog.getByTestId(`${sheet}-limit-column`).click();
    // B is translated, so it is not offered as the limit column.
    await expect(page.getByTestId(`${sheet}-limit-column-option-B`)).toHaveCount(0);
    await page.getByTestId(`${sheet}-limit-column-option-C`).click();
    await expect(dialog.getByTestId(`${sheet}-toggle`)).toContainText("Column B · limit in C");

    const uploaded = page.waitForResponse(r => r.url().endsWith(`/api/projects/${projectId}/files`) && r.request().method() === "POST");
    await dialog.getByTestId("upload-confirm").click();
    const uploadRes = await uploaded;
    expect(uploadRes.status()).toBe(201);
    const file = (await uploadRes.json()).data;
    expect(file.segment_count).toBe(3);
    expect(file.xlsx_layout.sheets).toEqual([{ name: "Strings", header_row: true, columns: ["B"], limit_column: "C" }]);

    const segments = await page.request.get(`/api/files/${file.id}/segments`, { headers });
    expect(segments.ok()).toBe(true);
    const rows = (await segments.json()).data as { source_text: string; max_length: number | null }[];
    expect(rows.map(r => [r.source_text, r.max_length])).toEqual([["Save", 4], ["Welcome back", 30], ["Choose a plan to continue", null]]);

    // The editor: the Context section counts the translation while it is typed.
    const jobs = (await (await page.request.get(`/api/projects/${projectId}/jobs`, { headers })).json()).data as { id: number }[];
    expect(jobs).toHaveLength(1);
    await page.goto(`/projects/${projectId}/jobs/${jobs[0].id}/edit`);
    const cells = page.locator("[data-translation-cell]");
    await expect(cells).toHaveCount(3, { timeout: 15_000 });
    await cells.nth(0).click();
    const editor = page.locator('[data-testid="segment-editor"] .ProseMirror').first();
    await expect(editor).toBeVisible();
    const counter = page.getByTestId("editor-sidebar").getByTestId("context-max-length");
    const over = page.getByTestId("editor-sidebar").getByTestId("context-over-limit");
    await expect(counter).toHaveText("0 of 4 characters");

    await fillEditorExactly(editor, "Spei");
    await expect(counter).toHaveText("4 of 4 characters");
    await expect(over).toHaveCount(0);
    await fillEditorExactly(editor, "Speichern");
    await expect(counter).toContainText("9 of 4 characters");
    await expect(over).toHaveText("Over by 5");

    // The confirm is refused, and the finding says the length and the limit.
    const confirmKey = process.platform === "darwin" ? "ControlOrMeta+Enter" : "Control+Enter";
    const isConfirmPut = (r: Response) => /\/api\/files\/\d+\/translations\/\d+$/.test(r.url()) && r.request().method() === "PUT";
    const [blocked] = await Promise.all([page.waitForResponse(isConfirmPut), page.keyboard.press(confirmKey)]);
    expect(blocked.status()).toBe(422);
    await expect(page.getByTestId("qa-findings-section")).toContainText("Target has 9 characters; the limit is 4");

    // A translation that fits is confirmed.
    await cells.nth(0).click();
    await expect(editor).toBeVisible();
    await fillEditorExactly(editor, "Los");
    await expect(counter).toHaveText("3 of 4 characters");
    await expect(over).toHaveCount(0);
    const [allowed] = await Promise.all([page.waitForResponse(isConfirmPut), page.keyboard.press(confirmKey)]);
    expect(allowed.status()).toBe(200);

    // A row without a limit shows no max length.
    await cells.nth(2).click();
    await expect(page.getByTestId("editor-sidebar").getByTestId("context-section")).toContainText("Strings!B4");
    await expect(counter).toHaveCount(0);
  });
});
