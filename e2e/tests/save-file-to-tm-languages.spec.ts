import { test, expect } from "@playwright/test";
import { createIsolatedCATJob, login } from "./helpers";

/**
 * Save to TM on a file with several target languages lists them, all ticked;
 * the run covers only the ticked ones. The file's one segment is untranslated
 * in both languages, so the result counts one empty segment per language the
 * server went through.
 */
test.describe("Save a file to TM in chosen languages", () => {
  let job: Awaited<ReturnType<typeof createIsolatedCATJob>> | undefined;

  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test.afterEach(async () => {
    await job?.cleanup().catch(() => {});
    job = undefined;
  });

  test("saves only the ticked language", async ({ page }) => {
    job = await createIsolatedCATJob(page, {
      fileName: `save-to-tm-langs-${Date.now()}.txt`,
      content: "Hello world.\n",
      targetLanguages: ["de", "fr"],
      qaProfile: null,
    });
    await page.goto(`/projects/${job.projectId}/files`);
    await page.getByTestId(`save-file-to-tm-${job.fileId}`).click();

    const dialog = page.getByTestId("save-to-tm-dialog");
    await expect(dialog.getByTestId("save-to-tm-languages-de")).toBeChecked();
    await expect(dialog.getByTestId("save-to-tm-languages-fr")).toBeChecked();
    await dialog.getByTestId("save-to-tm-languages-fr").click();

    const saved = page.waitForResponse(
      r => r.request().method() === "POST" && r.url().endsWith(`/api/files/${job!.fileId}/save-to-tm`),
    );
    await dialog.getByTestId("save-to-tm-confirm").click();
    const res = await saved;
    expect(res.ok(), `save to TM: ${res.status()}`).toBe(true);
    expect(res.request().postDataJSON()).toEqual({ include_unconfirmed: false, target_languages: ["de"] });

    await expect(dialog.getByTestId("save-to-tm-skipped-empty")).toHaveText("1 segment: empty");
  });
});
