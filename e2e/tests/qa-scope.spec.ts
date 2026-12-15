import { test, expect } from "@playwright/test";
import { authHeaders, createIsolatedCATJob, lockTranslationViaAPI, login, seedDrafts, deleteProjectForGood } from "./helpers";

// QA scope: Run QA on a custom scope checks only the segments the run's scope
// keeps; the QA profile keeps its own scope.
test.describe("QA scope", () => {
  let projectIds: number[] = [];
  let qaProfileIds: number[] = [];
  let headers: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    await login(page);
    headers = await authHeaders(page);
  });

  test.afterEach(async ({ request }) => {
    for (const id of projectIds) await deleteProjectForGood(request, id, headers);
    projectIds = [];
    // After the projects: a profile a live project uses is not deleted.
    for (const id of qaProfileIds) await request.delete(`/api/qa-profiles/${id}`, { headers }).catch(() => {});
    qaProfileIds = [];
  });

  test("Run QA on a custom scope skips locked segments for this run only", async ({ page }) => {
    // Project setup, the editor, two runs and the API reads: past the default budget.
    test.slow();
    const job = await createIsolatedCATJob(page, {
      fileName: `qa-scope-${Date.now()}.txt`,
      content: "Order 42 items\nShip 7 boxes\n",
      qaProfile: null,
      onCreated: (id) => projectIds.push(id),
    });
    const created = await page.request.post("/api/qa-profiles", { headers, data: { name: `qa-scope-e2e-${Date.now()}` } });
    expect(created.ok()).toBe(true);
    const profileId: number = (await created.json()).data.id;
    qaProfileIds.push(profileId);
    expect((await page.request.post(`/api/qa-profiles/${profileId}/rules`, {
      headers, data: { check_type: "number_consistency", enabled: true, severity: "error" },
    })).ok()).toBe(true);
    expect((await page.request.patch(`/api/projects/${job.projectId}/settings`, { headers, data: { qa_profile_id: profileId } })).ok()).toBe(true);

    // Both targets drop their number; the first row is locked.
    const [locked, open] = await seedDrafts(page, job, ["Artikel bestellen", "Kisten versenden"], headers);
    await lockTranslationViaAPI(page, job, locked.id);
    await job.navigateToEditor(/Order 42 items/);

    await page.getByTestId("qa-menu-btn").click();
    await page.getByTestId("run-qa-scope-item").click();
    const dialog = page.getByTestId("qa-scope-run-dialog");
    await expect(dialog.getByTestId("qa-run-scope-locked")).toBeChecked();
    await dialog.getByTestId("qa-run-scope-locked").uncheck();

    const [runResp, reportResp] = await Promise.all([
      page.waitForResponse(r => r.url().includes(`/api/jobs/${job.jobId}/run-qa`) && r.request().method() === "POST"),
      page.waitForResponse(r => r.url().includes(`/api/jobs/${job.jobId}/qa-report`) && r.request().method() === "GET"),
      dialog.getByTestId("qa-run-scope-submit").click(),
    ]);
    expect(runResp.request().postDataJSON()).toEqual({
      scope: { exclude_locked: true, exclude_origins: [], exclude_statuses: [] },
    });
    expect((await runResp.json()).data).toMatchObject({ issues: 1, excluded: 1 });
    expect(reportResp.ok()).toBe(true);
    await expect(page.getByTestId("run-qa-btn")).toHaveText("QA (1)");
    await expect(page.getByText("QA completed: 1 issue(s) found; 1 segment left out by the QA scope")).toBeVisible();

    // The API shows the open row's finding only, and the profile kept its scope.
    const reportRes = await page.request.get(`/api/jobs/${job.jobId}/qa-report`, { headers });
    expect(reportRes.ok(), `qa-report: ${reportRes.status()} ${await reportRes.text()}`).toBe(true);
    const report = (await reportRes.json()).data;
    expect(report.results.map((r: { translation_id: number }) => r.translation_id)).toEqual([open.id]);
    expect(report.profile_scope).toEqual({ exclude_locked: false, exclude_origins: [], exclude_statuses: [] });

    // A plain Run QA is back in the profile's scope and checks the locked row.
    const rerun = await page.request.post(`/api/jobs/${job.jobId}/run-qa`, { headers });
    expect(rerun.ok(), `run-qa: ${rerun.status()}`).toBe(true);
    expect((await rerun.json()).data).toMatchObject({ issues: 2, excluded: 0 });
  });
});
