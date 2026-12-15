import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect, type Response } from "@playwright/test";
import { authHeaders, createProjectViaAPI, fillEditorExactly, login, deleteProjectForGood } from "./helpers";

// A generic XML file may store a character limit in an attribute or a tag.
// When its name suggests a limit, the upload asks where the limit is; the
// answer gives each element's segment a max length and keeps it one segment.
//
// The fixture: "Save" limited to 4 and a two-sentence string limited to 60 in
// the maxlen attribute, a two-sentence string without a limit, and an order
// attribute whose numbers are no limit.

const LIMITS = { name: "strings-limits.xml", mimeType: "application/xml", buffer: readFileSync(join(__dirname, "../fixtures/strings-limits.xml")) };

// Numbers under a name that does not suggest a limit.
const NO_LIMIT = {
  name: "strings-plain.xml",
  mimeType: "application/xml",
  buffer: Buffer.from('<strings>\n  <string id="1">Save</string>\n  <string id="2">Welcome back. Pick up where you left off.</string>\n</strings>\n'),
};

test.describe("Length limit from an XML attribute", () => {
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

  test("the upload asks where the limit is, the editor shows the max length and the QA check blocks the confirm", async ({ page }) => {
    test.setTimeout(60_000);
    const stamp = Date.now();

    // A QA profile whose only check is the length limit, as an error.
    const profileRes = await page.request.post("/api/qa-profiles", { headers, data: { name: `e2e xml length limit ${stamp}` } });
    expect(profileRes.status()).toBe(201);
    const profileId: number = (await profileRes.json()).data.id;
    qaProfileIds.push(profileId);
    const ruleRes = await page.request.post(`/api/qa-profiles/${profileId}/rules`, {
      headers, data: { check_type: "length_limit", enabled: true, severity: "error" },
    });
    expect(ruleRes.status()).toBe(200);

    const projectId = await createProjectViaAPI(page, `xml length limit ${stamp}`, { target_languages: ["de"] });
    projectIds.push(projectId);
    const settingsRes = await page.request.patch(`/api/projects/${projectId}/settings`, {
      headers, data: { qa_profile_id: profileId, mt_on_upload: false, tm_on_upload: false },
    });
    expect(settingsRes.status()).toBe(200);

    // Upload: the dialog asks about the limit, with maxlen chosen already.
    await page.goto(`/projects/${projectId}/files`);
    await page.getByRole("link", { name: /^files$/i }).click();
    await page.locator('input[type="file"]').setInputFiles(LIMITS);
    const dialog = page.locator('[data-slot="alert-dialog-content"]');
    const field = dialog.getByTestId("upload-xml-limit-strings-limits.xml");
    await expect(dialog.getByTestId("upload-xml-limits")).toContainText("Character limit");
    await expect(field).toContainText("maxlen");
    await expect(field).toContainText("Attribute");

    const uploaded = page.waitForResponse(r => r.url().endsWith(`/api/projects/${projectId}/files`) && r.request().method() === "POST");
    await dialog.getByTestId("upload-confirm").click();
    const uploadRes = await uploaded;
    expect(uploadRes.status()).toBe(201);
    const file = (await uploadRes.json()).data;
    expect(file.xml_limit).toEqual({ kind: "attribute", name: "maxlen" });

    // An element with a limit is one segment; the one without is split.
    const segments = await page.request.get(`/api/files/${file.id}/segments`, { headers });
    expect(segments.ok()).toBe(true);
    const rows = (await segments.json()).data as { source_text: string; max_length: number | null }[];
    expect(rows.map(r => [r.source_text, r.max_length])).toEqual([
      ["Save", 4],
      ["Welcome back. Pick up where you left off.", 60],
      ["Choose a plan.", null],
      ["You can change it later.", null],
    ]);

    // The editor: Max length counts the translation while it is typed.
    const jobs = (await (await page.request.get(`/api/projects/${projectId}/jobs`, { headers })).json()).data as { id: number }[];
    expect(jobs).toHaveLength(1);
    await page.goto(`/projects/${projectId}/jobs/${jobs[0].id}/edit`);
    const cells = page.locator("[data-translation-cell]");
    await expect(cells).toHaveCount(4, { timeout: 15_000 });
    await cells.nth(0).click();
    const editor = page.locator('[data-testid="segment-editor"] .ProseMirror').first();
    await expect(editor).toBeVisible();
    const sidebar = page.getByTestId("editor-sidebar");
    const counter = sidebar.getByTestId("context-max-length");
    await expect(sidebar.getByTestId("context-section")).toContainText("Max length");
    await expect(counter).toHaveText("0 of 4 characters");

    await fillEditorExactly(editor, "Speichern");
    await expect(counter).toContainText("9 of 4 characters");
    await expect(sidebar.getByTestId("context-over-limit")).toHaveText("Over by 5");

    // The confirm is refused, and the Length limit finding says why.
    const confirmKey = process.platform === "darwin" ? "ControlOrMeta+Enter" : "Control+Enter";
    const isConfirmPut = (r: Response) => /\/api\/files\/\d+\/translations\/\d+$/.test(r.url()) && r.request().method() === "PUT";
    const [blocked] = await Promise.all([page.waitForResponse(isConfirmPut), page.keyboard.press(confirmKey)]);
    expect(blocked.status()).toBe(422);
    await expect(page.getByTestId("qa-findings-section")).toContainText("Target has 9 characters; the limit is 4");

    // A segment without a limit shows no max length.
    await cells.nth(2).click();
    await expect(sidebar.getByTestId("context-section")).toBeVisible();
    await expect(counter).toHaveCount(0);
  });

  // The New project wizard has no upload dialog, so it asks in its own; the
  // file's row changes the answer while the project is a draft.
  test("a draft's XML file is asked about in the wizard, and its row changes the answer", async ({ page }) => {
    const draftId = await createProjectViaAPI(page, `xml limit draft ${Date.now()}`, { status: "draft" });
    projectIds.push(draftId);
    await page.goto(`/projects/new?draft=${draftId}`);
    await page.locator('[data-testid="create-file-dropzone"] input[type="file"]').setInputFiles(LIMITS);

    const dialog = page.getByTestId("xml-limit-dialog");
    await expect(dialog).toContainText("strings-limits.xml may store a character limit for its texts.");
    await expect(dialog.getByTestId("xml-limit")).toContainText("maxlen");
    const uploaded = page.waitForResponse(r => r.url().endsWith(`/api/projects/${draftId}/files`) && r.request().method() === "POST");
    await dialog.getByTestId("xml-limit-submit").click();
    const file = (await (await uploaded).json()).data;
    expect(file.xml_limit).toEqual({ kind: "attribute", name: "maxlen" });
    await expect(page.getByTestId(`create-file-${file.id}`)).toContainText("(4 segments)");

    // No limit: the second string is split into its two sentences again.
    await page.getByTestId(`create-file-xml-limit-${file.id}`).click();
    await expect(dialog.getByTestId("xml-limit")).toContainText("maxlen");
    await dialog.getByTestId("xml-limit").click();
    await page.getByTestId("xml-limit-option-").click();
    const saved = page.waitForResponse(r => r.url().endsWith(`/files/${file.id}/xml-limit`) && r.request().method() === "PUT");
    await dialog.getByTestId("xml-limit-submit").click();
    expect((await saved).status()).toBe(200);
    await expect(dialog).toBeHidden();
    await expect(page.getByTestId(`create-file-${file.id}`)).toContainText("(5 segments)");
  });

  test("an XML file with no likely limit uploads with no extra step", async ({ page }) => {
    const draftId = await createProjectViaAPI(page, `xml no limit ${Date.now()}`, { status: "draft" });
    projectIds.push(draftId);
    await page.goto(`/projects/new?draft=${draftId}`);
    const uploaded = page.waitForResponse(r => r.url().endsWith(`/api/projects/${draftId}/files`) && r.request().method() === "POST");
    await page.locator('[data-testid="create-file-dropzone"] input[type="file"]').setInputFiles(NO_LIMIT);

    // The upload starts by itself: a question would hold it until answered.
    const uploadRes = await uploaded;
    expect(uploadRes.status()).toBe(201);
    const file = (await uploadRes.json()).data;
    expect(file.xml_limit).toBeNull();
    await expect(page.getByTestId(`create-file-${file.id}`)).toContainText("(3 segments)");
    await expect(page.getByTestId("xml-limit-dialog")).toHaveCount(0);

    // The project page's upload dialog shows no character limit block for it.
    const projectId = await createProjectViaAPI(page, `xml no limit live ${Date.now()}`, { target_languages: ["de"] });
    projectIds.push(projectId);
    await page.goto(`/projects/${projectId}/files`);
    await page.getByRole("link", { name: /^files$/i }).click();
    await page.locator('input[type="file"]').setInputFiles(NO_LIMIT);
    const confirmDialog = page.locator('[data-slot="alert-dialog-content"]');
    const confirm = confirmDialog.getByTestId("upload-confirm");
    await expect(confirm).toBeEnabled();
    await expect(confirmDialog.getByTestId("upload-xml-limits")).toHaveCount(0);
    const second = page.waitForResponse(r => r.url().endsWith(`/api/projects/${projectId}/files`) && r.request().method() === "POST");
    await confirm.click();
    expect((await second).status()).toBe(201);
  });

  // The question is optional: when the read before the upload fails, the
  // file uploads without an answer, in both homes.
  test("an XML file that cannot be read for the question still uploads, with no dialog", async ({ page }) => {
    let reads = 0;
    await page.route("**/api/projects/*/files/inspect", route => {
      reads++;
      return route.fulfill({ status: 503, contentType: "application/json", body: '{"error":"Service unavailable"}' });
    });

    const draftId = await createProjectViaAPI(page, `xml read fails ${Date.now()}`, { status: "draft" });
    projectIds.push(draftId);
    await page.goto(`/projects/new?draft=${draftId}`);
    const uploaded = page.waitForResponse(r => r.url().endsWith(`/api/projects/${draftId}/files`) && r.request().method() === "POST");
    await page.locator('[data-testid="create-file-dropzone"] input[type="file"]').setInputFiles(LIMITS);
    const uploadRes = await uploaded;
    expect(uploadRes.status()).toBe(201);
    const file = (await uploadRes.json()).data;
    expect(file.xml_limit).toBeNull();
    // No limit: the two-sentence strings are split.
    await expect(page.getByTestId(`create-file-${file.id}`)).toContainText("(5 segments)");
    await expect(page.getByTestId("xml-limit-dialog")).toHaveCount(0);
    expect(reads).toBe(1);

    const projectId = await createProjectViaAPI(page, `xml read fails live ${Date.now()}`, { target_languages: ["de"] });
    projectIds.push(projectId);
    await page.goto(`/projects/${projectId}/files`);
    await page.getByRole("link", { name: /^files$/i }).click();
    await page.locator('input[type="file"]').setInputFiles(LIMITS);
    const confirmDialog = page.locator('[data-slot="alert-dialog-content"]');
    const confirm = confirmDialog.getByTestId("upload-confirm");
    await expect(confirm).toBeEnabled();
    await expect(confirmDialog.getByTestId("upload-xml-limits")).toHaveCount(0);
    await expect(confirmDialog.getByRole("button", { name: /retry/i })).toHaveCount(0);
    const second = page.waitForResponse(r => r.url().endsWith(`/api/projects/${projectId}/files`) && r.request().method() === "POST");
    await confirm.click();
    const secondRes = await second;
    expect(secondRes.status()).toBe(201);
    expect((await secondRes.json()).data.xml_limit).toBeNull();
    expect(reads).toBe(2);
  });
});
