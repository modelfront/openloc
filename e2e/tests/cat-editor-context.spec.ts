import { test, expect, type Page } from "@playwright/test";
import { authHeaders, createIsolatedCATJob, login, uploadFileViaAPI, deleteProjectForGood } from "./helpers";

// The Resources sidebar's Context section shows what the uploaded file says
// about the open segment's string, and follows the segment the user opens,
// in the single-file editor and in the multi-file editor.

const STRINGS = `/* Button on the sign-in screen */
"login.confirm" = "Confirm";
"login.cancel" = "Cancel";
`;
const OTHER = `// Title of the settings page
"settings.title" = "Settings";
`;

let projectIds: number[] = [];

const context = (page: Page) => page.getByTestId("editor-sidebar").getByTestId("context-section");

async function open(page: Page, text: string) {
  await page.locator("[data-segment-idx]").filter({ hasText: text }).first().getByText(text).click();
}

test.describe("CAT editor Context section", () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  test.afterEach(async ({ request, page }) => {
    const headers = await authHeaders(page).catch(() => ({}));
    for (const id of projectIds) await deleteProjectForGood(request, id, headers);
    projectIds = [];
  });

  test("shows the open segment's key and developer note", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `context-${Date.now()}.strings`,
      content: STRINGS,
      targetLanguages: ["de"],
      qaProfile: null,
    });
    await job.navigateToEditor(/Confirm/);

    await expect(context(page)).toContainText("Select a segment");

    await open(page, "Confirm");
    await expect(context(page)).toContainText("login.confirm");
    await expect(context(page)).toContainText("Button on the sign-in screen");

    await open(page, "Cancel");
    await expect(context(page)).toContainText("login.cancel");
    await expect(context(page)).not.toContainText("login.confirm");
    await expect(context(page)).not.toContainText("Button on the sign-in screen");
  });

  test("follows the open segment across the files of the multi-file editor", async ({ page }) => {
    const stamp = Date.now();
    const a = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `context-a-${stamp}.strings`,
      content: STRINGS,
      targetLanguages: ["de"],
      qaProfile: null,
    });
    await uploadFileViaAPI(page, a.projectId, `context-b-${stamp}.strings`, OTHER);
    const headers = await authHeaders(page);
    const jobs = (await (await page.request.get(`/api/projects/${a.projectId}/jobs`, { headers })).json()).data as { id: number }[];
    const b = jobs.find(j => j.id !== a.jobId)!;

    await page.goto(`/projects/${a.projectId}/edit?jobs=${a.jobId},${b.id}`);
    await expect(page.getByTestId(`scope-file-header-${b.id}`)).toBeVisible({ timeout: 30_000 });

    await open(page, "Confirm");
    await expect(context(page)).toContainText("login.confirm");

    await open(page, "Settings");
    await expect(context(page)).toContainText("settings.title");
    await expect(context(page)).toContainText("Title of the settings page");
  });
});
