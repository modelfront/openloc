import { test, expect, type Locator, type Page } from "@playwright/test";
import { SEED_LINGUIST_NAME } from "../seed-identity";
import { authHeaders, login, getSeedProjectId, createIsolatedCATJob, expectSelectionBarPins, openBulkPretranslate, openTaskSteps, setProjectWorkflowStepsViaAPI, deleteProjectForGood } from "./helpers";

// Bulk actions on the project page's Tasks tab: selecting task cells reveals
// the bar above the matrix; Apply TM / Apply MT queue the selection in one
// request, the other buttons fan out across it (see BulkJobActionsBar +
// useBulkJobActions). These run on the
// page's step sections: each job once, holding its current task.
test.describe("Bulk job actions", () => {
  let projectIds: number[] = [];

  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  test.afterEach(async ({ request, page }) => {
    const headers = await authHeaders(page).catch(() => ({}));
    for (const id of projectIds) await deleteProjectForGood(request, id, headers);
    projectIds = [];
  });

  // Row select boxes in order: Demo Project's de/es/fr jobs all sit at
  // Translation, so boxes 0, 1 and 2 are three different jobs.
  const cells = (page: Page) => page.locator('[data-testid^="task-select-job:"]');

  /** The job id behind a row select box (`task-select-job:<id>`). */
  const jobIdOf = async (cell: Locator) => (await cell.getAttribute("data-testid"))!.replace("task-select-job:", "");

  test("selecting tasks reveals the bar with a live count and every job action; a step header selects its tasks; Clear dismisses it", async ({ page }) => {
    const projectId = await getSeedProjectId(page, "Demo Project");
    await page.goto(`/projects/${projectId}`);
    await openTaskSteps(page);
    await expect(cells(page).first()).toBeVisible();

    // Bar is conditionally rendered — absent from the DOM with nothing selected.
    const bar = page.getByTestId("bulk-actions-bar");
    await expect(bar).toHaveCount(0);

    await cells(page).nth(0).click();
    await expect(bar).toBeVisible();
    await expect(page.getByTestId("bulk-selected-count")).toHaveText("1 task selected");

    await cells(page).nth(2).click();
    await expect(page.getByTestId("bulk-selected-count")).toHaveText("2 tasks selected");

    await page.getByTestId("bulk-clear-selection").click();
    await expect(bar).toHaveCount(0);
    await expect(cells(page).nth(0)).not.toBeChecked();
    await expect(cells(page).nth(2)).not.toBeChecked();

    // A step header selects every task of that step: all jobs sit at Translation.
    const jobCount = await page.locator('[data-testid^="task-row-job:"]').count();
    await page.locator('[data-testid^="task-select-all-"]').first().click();
    await expect(page.getByTestId("bulk-selected-count")).toHaveText(`${jobCount} tasks selected`);
    await page.getByTestId("bulk-clear-selection").click();
    await expect(bar).toHaveCount(0);

    // With one task selected the bar offers every job action. The Pre-translate
    // menu is checked last: it stays open.
    await cells(page).nth(0).click();
    for (const id of [
      "bulk-download-btn",
      "bulk-pretranslate-btn",
      "bulk-complete-btn",
      "bulk-assign-btn",
      "bulk-deadline-btn",
      "bulk-clear-btn",
      "bulk-delete-btn",
    ]) {
      await expect(page.getByTestId(id)).toBeVisible();
    }
    // Stop only appears for jobs with a pipeline run in flight; the seed
    // project's jobs are idle, so the bar must not offer it.
    await expect(page.getByTestId("bulk-stop-btn")).toHaveCount(0);
    // Apply TM / Apply MT live in the Pre-translate menu.
    await expect(await openBulkPretranslate(page, "tm")).toBeVisible();
    await expect(page.getByTestId("bulk-apply-mt-btn")).toBeVisible();
    // QP+APE is a workflow step, not a project-page bulk action.
    await expect(page.getByTestId("bulk-apply-predict-btn")).toHaveCount(0);
  });

  test("the bar stays solid and flush under the header while the task list scrolls, with square top corners", async ({ page }) => {
    // A short window, so the Demo Project's task list scrolls.
    await page.setViewportSize({ width: 1280, height: 420 });
    const projectId = await getSeedProjectId(page, "Demo Project");
    await page.goto(`/projects/${projectId}`);
    await openTaskSteps(page);
    await cells(page).nth(0).click();
    await expectSelectionBarPins(page, page.getByTestId("bulk-actions-bar"));
  });

  test("the Assign menu stays inside a short window and scrolls to every name", async ({ page }) => {
    // A short window, so the list of names is taller than the room it has. The
    // click on a task leaves the bar near the window's bottom edge, with a
    // thin strip under the Assign button and most of the window above it.
    const windowHeight = 420;
    await page.setViewportSize({ width: 1280, height: windowHeight });
    const projectId = await getSeedProjectId(page, "Demo Project");
    await page.goto(`/projects/${projectId}`);
    await openTaskSteps(page);
    await cells(page).nth(0).click();
    await page.getByTestId("bulk-assign-btn").click();
    await expect(page.locator('[data-testid^="bulk-assign-user-"]').first()).toBeVisible();

    const menu = page.locator('[data-slot="dropdown-menu-content"]');
    // Polled: the menu grows into place as it opens.
    await expect.poll(async () => {
      const box = (await menu.boundingBox())!;
      return box.y >= 0 && box.y + box.height <= windowHeight;
    }).toBe(true);
    // The search box is a fixed header; the names scroll in the list under it.
    const list = menu.locator('[data-slot="dropdown-menu-list"]');
    expect(await list.evaluate(el => el.scrollHeight > el.clientHeight), "the names must not all fit, or this test proves nothing").toBe(true);
    expect(await menu.evaluate(el => el.scrollHeight > el.clientHeight), "the menu itself must not scroll").toBe(false);

    const names = menu.getByRole("menuitem");
    // The menu opens on the side of the button that has room. The other specs
    // add vendors while this one runs, so the last row is a one-line name or a
    // name with its reason line: the list holds two rows of either kind.
    // Layout sizes, which the opening zoom does not scale.
    await expect.poll(() => list.evaluate(el => {
      const rows = el.querySelectorAll<HTMLElement>('[role="menuitem"]');
      return el.clientHeight / rows[rows.length - 1].offsetHeight;
    }), "the menu must open where it has room, not squeeze into the strip under its button").toBeGreaterThanOrEqual(2);
    await names.last().scrollIntoViewIfNeeded();
    await expect(names.last()).toBeInViewport({ ratio: 1 });
    // The search box stays at the top of the menu, and the list starts under it.
    expect(await list.evaluate(el => el.scrollTop)).toBeGreaterThan(0);
    const search = page.getByTestId("bulk-assign-menu-search");
    await expect(search).toBeInViewport({ ratio: 1 });
    const searchBox = (await search.boundingBox())!;
    const fromMenuTop = searchBox.y - (await menu.boundingBox())!.y;
    expect(fromMenuTop).toBeGreaterThanOrEqual(0);
    expect(fromMenuTop).toBeLessThan(16);
    expect((await list.boundingBox())!.y).toBeGreaterThanOrEqual(searchBox.y + searchBox.height);

    await names.first().scrollIntoViewIfNeeded();
    await expect(names.first()).toBeInViewport({ ratio: 1 });
  });

  test("typing in the Assign menu's search keeps only the matching names, and Enter picks the match", async ({ page }) => {
    const projectId = await getSeedProjectId(page, "Demo Project");
    await page.goto(`/projects/${projectId}`);
    await openTaskSteps(page);
    await cells(page).nth(0).click();
    await page.getByTestId("bulk-assign-btn").click();
    const menu = page.getByTestId("bulk-assign-menu");
    const names = menu.getByRole("menuitem");
    const vendorsHeading = menu.getByText("Vendors", { exact: true });
    const vendorsLine = menu.locator('[data-slot="dropdown-menu-separator"]');
    await expect(page.locator('[data-testid^="bulk-assign-vendor-"]').first()).toBeVisible();
    await expect(vendorsHeading).toBeVisible();
    await expect(vendorsLine).toBeVisible();
    const all = await names.count();
    expect(all).toBeGreaterThan(2);

    const search = page.getByTestId("bulk-assign-menu-search");
    await search.fill(SEED_LINGUIST_NAME.slice(0, 5).toLowerCase());
    await expect(names).toHaveCount(1);
    await expect(names).toContainText(SEED_LINGUIST_NAME);
    // With no vendor among the matches, the Vendors heading and its line leave too.
    await expect(vendorsHeading).toBeHidden();
    await expect(vendorsLine).toBeHidden();

    await search.fill("no such person");
    await expect(names).toHaveCount(0);
    await expect(menu).toContainText("No matches");

    await search.fill("");
    await expect(names).toHaveCount(all);

    // Enter picks the highlighted match, which opens the confirmation for that person; nothing is written.
    await search.fill(SEED_LINGUIST_NAME);
    await search.press("Enter");
    await expect(page.getByTestId("assign-confirm-who")).toContainText(SEED_LINGUIST_NAME);
  });

  test("the Assign confirmation keeps a long file name and its due date inside the window", async ({ page }) => {
    // A name far wider than the confirmation window, with nowhere to wrap.
    const fileName = `assign-confirm-${"long-file-name-".repeat(8)}${Date.now()}.txt`;
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName,
      content: "Hello world",
      qaProfile: null,
    });
    await page.goto(`/projects/${job.projectId}`);
    await openTaskSteps(page);
    await cells(page).nth(0).click();
    await page.getByTestId("bulk-assign-btn").click();
    await page.locator('[data-testid^="bulk-assign-user-"]').first().click();

    const dialog = page.locator('[data-slot="alert-dialog-content"]');
    const task = page.getByTestId("assign-confirm-tasks").getByRole("listitem");
    await expect(task).toContainText(fileName);
    const due = task.getByTestId("deadline-pill");
    await expect(due).toHaveText("No due date");
    // Polled: the window grows into place as it opens.
    await expect.poll(async () => {
      const edge = async (l: Locator) => { const b = (await l.boundingBox())!; return b.x + b.width; };
      return { list: (await edge(task)) <= (await edge(dialog)), due: (await edge(due)) <= (await edge(task)) };
    }, "the task line, and the due date in it, must end inside the confirmation window").toEqual({ list: true, due: true });
  });

  test("bulk Apply MT queues exactly the selected tasks' jobs in one request", async ({ page }) => {
    test.setTimeout(60_000);
    const projectId = await getSeedProjectId(page, "Demo Project");
    await page.goto(`/projects/${projectId}`);
    await openTaskSteps(page);
    await expect(cells(page).first()).toBeVisible();

    const selectedJobIds = [await jobIdOf(cells(page).nth(0)), await jobIdOf(cells(page).nth(2))];
    await cells(page).nth(0).click();
    await cells(page).nth(2).click();
    await expect(page.getByTestId("bulk-selected-count")).toHaveText("2 tasks selected");

    const [res] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith(`/api/projects/${projectId}/pretranslate`) && r.request().method() === "POST"),
      (await openBulkPretranslate(page, "mt")).click(),
    ]);
    expect(res.ok(), await res.text()).toBe(true);
    const body = res.request().postDataJSON() as { job_ids: number[]; phase: string };
    expect(body.phase).toBe("mt");
    expect(body.job_ids.map(String).sort()).toEqual([...selectedJobIds].sort());
    await expect(page.getByText(/Apply MT: 2 job\(s\) queued/)).toBeVisible({ timeout: 30_000 });
  });

  test("bulk Delete removes the selected jobs", async ({ page }) => {
    test.setTimeout(60_000);
    // Isolated project so the destructive action can't touch shared seed data.
    const job = await createIsolatedCATJob(page, {
      fileName: `bulk-delete-${Date.now()}.txt`,
      content: "Hello world\nSecond line",
      targetLanguages: ["es", "fr"],
    });
    try {
      await page.goto(`/projects/${job.projectId}`);
      await openTaskSteps(page);
      await expect(cells(page)).toHaveCount(2); // es, fr, both at Translation

      // The Translation header selects both jobs' first task.
      await page.locator('[data-testid^="task-select-all-"]').first().click();
      await expect(page.getByTestId("bulk-selected-count")).toHaveText("2 tasks selected");

      await page.getByTestId("bulk-delete-btn").click();
      // ConfirmDialog → confirm.
      await page.getByRole("button", { name: "Delete", exact: true }).click();

      await expect(page.getByText(/Delete: 2 job\(s\) done/)).toBeVisible({ timeout: 30_000 });
      // No jobs left, so no tasks: the page moves to Files.
      await expect(page).toHaveURL(new RegExp(`/projects/${job.projectId}/files`));
      await expect(page.getByTestId("bulk-actions-bar")).toHaveCount(0);
    } finally {
      await job.cleanup();
    }
  });

  // Both paths can move `projects.status`
  // via auto-complete, and the badge must follow with no reload. The
  // CAT-editor Complete races its own invalidation, so it isn't an E2E target.
  // RED by dropping `invalidateProjectStatus` from the call site.
  test("auto-completing via bulk Complete step updates the project badge without a reload", async ({
    page,
  }) => {
    test.setTimeout(60_000);
    const job = await createIsolatedCATJob(page, {
      fileName: `inc1240-bulk-${Date.now()}.txt`,
      content: "Bulk complete line.",
      targetLanguages: ["es"],
    });
    try {
      // The helper's project runs Translation → Review; the auto-complete under
      // test fires when the job's FINAL step completes, so pin a one-step
      // workflow (dropping the unreached Review is allowed while the job runs).
      await setProjectWorkflowStepsViaAPI(page, job.projectId, [{ name: "Translation" }]);
      // Complete needs an approved segment, and /complete needs the job to be
      // on its final step — one confirm via the API gives both.
      const token = await page.evaluate(() => localStorage.getItem("token"));
      const headers = { Authorization: `Bearer ${token}` };
      const trs = await page.request.get(`/api/files/${job.fileId}/translations?lang=es`, { headers });
      expect(trs.ok(), "seed: list translations").toBe(true);
      for (const tr of (await trs.json()).data) {
        const put = await page.request.put(`/api/files/${job.fileId}/translations/${tr.id}`, {
          headers,
          data: { human_text: "Aprobado.", editing_time_ms: 0 },
        });
        expect(put.ok(), "seed: approve segment").toBe(true);
      }

      await page.goto(`/projects/${job.projectId}`);
      await openTaskSteps(page);
      await expect(page.getByTestId("project-status-badge-in_progress")).toBeVisible();

      await cells(page).first().click();
      await page.getByTestId("bulk-complete-btn").click();
      // ConfirmDialog → confirm.
      await page.getByRole("button", { name: "Complete", exact: true }).click();
      await expect(page.getByText(/Complete step: 1 job\(s\) done/)).toBeVisible({ timeout: 30_000 });

      // The whole point: no reload between the action and this assertion.
      await expect(page.getByTestId("project-status-badge-completed")).toBeVisible({ timeout: 15_000 });
    } finally {
      await job.cleanup();
    }
  });

  test("deleting the last unfinished file updates the project badge without a reload", async ({
    page,
  }) => {
    test.setTimeout(60_000);
    const stamp = Date.now();
    const job = await createIsolatedCATJob(page, {
      fileName: `inc1240-keep-${stamp}.txt`,
      content: "Kept line.",
      targetLanguages: ["es"],
    });
    try {
      // One-step workflow so /complete below finds the job on its final step
      // (the helper's project runs Translation → Review).
      await setProjectWorkflowStepsViaAPI(page, job.projectId, [{ name: "Translation" }]);
      const token = await page.evaluate(() => localStorage.getItem("token"));
      const headers = { Authorization: `Bearer ${token}` };

      // A second file whose job stays unfinished — so the project hinges on it.
      const form = {
        file: { name: `inc1240-drop-${stamp}.txt`, mimeType: "text/plain", buffer: Buffer.from("Dropped line.") },
      };
      const up = await page.request.post(`/api/projects/${job.projectId}/files`, { headers, multipart: form });
      expect(up.ok(), "seed: upload second file").toBe(true);
      const dropFileId = (await up.json()).data.id;

      // Finish the first file's job outright, leaving only the second pending.
      const done = await page.request.post(`/api/jobs/${job.jobId}/complete`, { headers });
      expect(done.ok(), "seed: complete the kept job").toBe(true);
      // The fixture must be quiescent: a pipeline enqueued by either upload
      // lands asynchronously and rewrites a completed job back to in_progress.
      // Checking the job's own status here is useless —
      // it still reads 'completed' until the worker lands — so assert instead
      // that nothing is queued, which is true the moment setup goes wrong.
      const seeded = await page.request.get(`/api/projects/${job.projectId}/jobs`, { headers });
      const queued = (await seeded.json()).data.filter(
        (j: { pipeline_status: string }) => j.pipeline_status === "queued",
      );
      expect(
        queued,
        "seed: a pre-translate pipeline is pending and will overwrite the completed job",
      ).toHaveLength(0);

      await page.goto(`/projects/${job.projectId}/files`);
      await expect(page.getByTestId("project-status-badge-in_progress")).toBeVisible();

      const del = page.waitForResponse(
        (r) => r.url().endsWith(`/files/${dropFileId}`) && r.request().method() === "DELETE",
      );
      await page.getByTestId(`delete-file-${dropFileId}`).click();
      await page.getByRole("button", { name: "Delete", exact: true }).click();
      expect((await del).status()).toBe(204);

      await expect(page.getByTestId("project-status-badge-completed")).toBeVisible({ timeout: 15_000 });
    } finally {
      await job.cleanup();
    }
  });
});
