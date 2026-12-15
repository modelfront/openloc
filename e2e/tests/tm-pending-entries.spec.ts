import { test, expect, type Page } from "@playwright/test";
import { login, createIsolatedCATJob, createTMViaAPI, deleteTMViaAPI, segmentEditor } from "./helpers";
import { setProjectTMsViaAPI, deleteProjectViaAPI } from "../journeys/helpers";

// A person's confirm writes a pending TM entry: the same project is offered
// it, marked Pending, another project is not, and the TM browser lists it
// under the Pending filter with the project that wrote it.

const RUN = Date.now();

const isConfirm = (page: Page) =>
  page.waitForResponse((r) => r.request().method() === "PUT" && /\/translations\/\d+$/.test(r.url()));

test.describe("TM pending entries", () => {
  // Registered right after each create; the projects go first, as their TM
  // assignments block deleting the TM.
  let cleanups: (() => Promise<void>)[] = [];

  test.afterEach(async () => {
    for (const fn of cleanups) await fn();
    cleanups = [];
  });

  test("a confirm is offered as Pending inside its project only", async ({ page }) => {
    // Two jobs, a TM, a confirm, a TM poll of up to 10 s and the TM browser.
    test.slow();
    await login(page);
    const own = await createIsolatedCATJob(page, {
      fileName: `pending-own-${RUN}.txt`,
      content: "Save your work.\nSave your work!\n",
      targetLanguages: ["es"],
    });
    cleanups.push(() => deleteProjectViaAPI(page, own.projectId));
    const other = await createIsolatedCATJob(page, {
      fileName: `pending-other-${RUN}.txt`,
      content: "Save your work!\n",
      targetLanguages: ["es"],
    });
    cleanups.push(() => deleteProjectViaAPI(page, other.projectId));
    const tmId = await createTMViaAPI(page, `Pending TM ${RUN}`, { source: "en", targets: ["es"] });
    cleanups.push(() => deleteTMViaAPI(page, tmId));
    for (const projectId of [own.projectId, other.projectId]) {
      await setProjectTMsViaAPI(page, projectId, [
        { tm_id: tmId, source_language: "en", target_language: "es", mode: "read_write", priority: 0 },
      ]);
    }

    await own.navigateToEditor(/Save your work\./);
    await page.locator('[data-segment-idx="0"]').getByText("Save your work.").first().click();
    await segmentEditor(page).first().click();
    await page.keyboard.type("Guarde su trabajo.");
    const confirm = isConfirm(page);
    await page.keyboard.press("ControlOrMeta+Enter");
    expect((await confirm).status()).toBe(200);

    const matchTargets = async (job: { jobId: number; token: string | null }) => {
      const res = await page.request.get(
        `/api/jobs/${job.jobId}/tm-matches?source_text=${encodeURIComponent("Save your work!")}`,
        { headers: { Authorization: `Bearer ${job.token}` } },
      );
      expect(res.ok()).toBe(true);
      return ((await res.json()).matches ?? []).map((m: { target_text: string }) => m.target_text);
    };
    await expect.poll(() => matchTargets(own), { timeout: 10000 }).toContain("Guarde su trabajo.");
    expect(await matchTargets(other), "another project is offered the pending entry").toEqual([]);

    // The next segment of the same project shows the match, marked Pending.
    await page.locator('[data-segment-idx="1"]').getByText("Save your work!").first().click();
    const card = page.getByTestId("editor-sidebar").getByTestId("tm-match-card").filter({ hasText: "Guarde su trabajo." });
    await expect(card.getByTestId("tm-entry-pending")).toBeVisible({ timeout: 10000 });

    // The TM browser lists it under Pending, linked to its project.
    const projectRes = await page.request.get(`/api/projects/${own.projectId}`, {
      headers: { Authorization: `Bearer ${own.token}` },
    });
    expect(projectRes.ok()).toBe(true);
    const projectName: string = (await projectRes.json()).data.name;
    await page.goto(`/memories/${tmId}`);
    await page.getByTestId("tm-status-filter").getByRole("radio", { name: "Pending" }).click();
    const projectLink = page.getByRole("link", { name: projectName });
    await expect(projectLink).toBeVisible({ timeout: 10000 });
    await expect(page.getByTestId("tm-entry-pending")).toHaveCount(1);
  });
});
