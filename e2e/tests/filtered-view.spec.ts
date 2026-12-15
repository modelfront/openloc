import {
  authHeaders, createProjectViaAPI, expect, login, openTaskSteps, pageAs, pickComboboxValue, test, uploadFileViaAPI,
  deleteProjectForGood
} from "./helpers";
import { SEED_LINGUIST_EMAIL, SEED_LINGUIST_NAME } from "../seed-identity";

// A manager joins the Translation tasks of two files in a filtered view from
// the Tasks tab: select both tasks, Create view, which opens with one
// Repetitions task (the sentence both files share); give it and the rest to
// the seed linguist, Create 2 tasks. The server stores one view with a Repetitions
// and a Not captured task. The linguist sees both tasks on their Tasks list, each
// card opening the view's files on its own task, whose editor lists that
// task's rows only; the manager cancels the view from the step's Views
// list.

const TS = Date.now();
let projectId = 0;

test.afterAll(async ({ request }) => {
  // Best-effort, outside the test's own time budget. The run's storageState
  // signs the `request` fixture in as the seed owner.
  if (projectId) await deleteProjectForGood(request, projectId);
});

test("a manager joins two files in a view, its linguist sees the task, then the view is cancelled", async ({ page, browser }) => {
  // Two users, a background build and an editor load: longer than one page's test.
  test.slow();
  await login(page);
  const headers = await authHeaders(page);
  projectId = await createProjectViaAPI(page, `E2E View ${TS}`);
  const shared = "This sentence is in both files.";
  await uploadFileViaAPI(page, projectId, `view-a-${TS}.txt`, [shared, "Only the first file has this one."].join("\n"));
  await uploadFileViaAPI(page, projectId, `view-b-${TS}.txt`, [shared, "Only the second file has this one."].join("\n"));
  const jobs = (await (await page.request.get(`/api/projects/${projectId}/jobs`, { headers })).json()).data as {
    id: number; workflow_step?: { id: number };
  }[];
  expect(jobs).toHaveLength(2);
  for (const j of jobs) expect(j.workflow_step, "each job has a current task").toBeTruthy();

  await page.goto(`/projects/${projectId}`);
  await openTaskSteps(page);
  for (const j of jobs) await page.getByTestId(`task-select-job:${j.id}`).click();
  await page.getByTestId("bulk-filtered-view-btn").click();
  const dialog = page.getByTestId("filtered-view-dialog");
  await expect(dialog).toBeVisible();
  // One Repetitions task; the rest task holds the two sentences only one
  // file has.
  await expect(dialog.getByTestId("view-task-1")).toHaveCount(0);
  await expect(dialog.getByTestId("view-task-size-0")).toContainText("2 segments");
  await expect(dialog.getByTestId("view-task-size-rest")).toContainText("2 segments");

  // A range of one percent (task 3 of the band preset, 100–100): dragging
  // its dot moves that dot alone, never both.
  await dialog.getByTestId("view-preset-bands").click();
  const thumb = dialog.getByTestId("view-task-range-2-thumb-1");
  const box = (await thumb.boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.down();
  await page.mouse.move(box.x - 60, box.y + box.height / 2, { steps: 5 });
  await page.mouse.up();
  await expect(dialog.getByTestId("view-task-range-label-2")).toHaveText(/^(\d+)–100 %$/);
  await expect(dialog.getByTestId("view-task-range-label-2")).not.toHaveText("100–100 %");
  // Back to the Repetitions task alone for the rest of the test.
  await dialog.getByTestId("view-preset-repetitions").click();
  await expect(dialog.getByTestId("view-task-1")).toHaveCount(0);
  await expect(dialog.getByTestId("view-task-size-rest")).toContainText("2 segments");

  const members = (await (await page.request.get(`/api/assign-candidates?task_ids=${jobs.map(j => j.workflow_step!.id).join(",")}`, { headers })).json()).data.members as {
    id: number; name: string; qualified: boolean;
  }[];
  const linguist = members.find(m => m.name === SEED_LINGUIST_NAME)!;
  expect(linguist?.qualified, "the seed linguist may take the tasks").toBe(true);
  await pickComboboxValue(page, "view-task-assignee-0", String(linguist.id));
  await pickComboboxValue(page, "view-task-assignee-rest", String(linguist.id));

  const [created] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith(`/api/projects/${projectId}/views`) && r.request().method() === "POST"),
    dialog.getByTestId("view-create").click(),
  ]);
  expect(created.status(), await created.text()).toBe(201);
  await expect(dialog).toBeHidden();

  // The segments are matched in the background: wait for the view to be ready.
  type ViewJSON = { id: number; state: string; members: { job_id: number }[]; tasks: { id: number; kind: string; assigned_to: number | null }[] };
  const listViews = async () => (await (await page.request.get(`/api/projects/${projectId}/views`, { headers })).json()).data as ViewJSON[];
  await expect.poll(async () => (await listViews())[0]?.state, { timeout: 15_000 }).toBe("ready");
  const views = await listViews();
  expect(views).toHaveLength(1);
  const view = views[0];
  expect(view.members.map(m => m.job_id).sort()).toEqual(jobs.map(j => j.id).sort());
  expect(view.tasks.map(t => [t.kind, t.assigned_to])).toEqual([["repetitions", linguist.id], ["rest", linguist.id]]);

  // The linguist's Tasks list has each created task once, and no row of the
  // joined files of their own.
  const ling = await pageAs(browser, SEED_LINGUIST_EMAIL);
  // The seed linguist has many tasks: the search keeps this project's.
  await ling.goto(`/tasks?q=${encodeURIComponent(`E2E View ${TS}`)}`);
  const repsRow = ling.getByTestId(`task-row-view-${view.tasks[0].id}`);
  await expect(repsRow).toContainText("View: Repetitions · 2 files");
  await expect(ling.getByTestId(`task-row-view-${view.tasks[1].id}`)).toContainText("View: Not captured · 2 files");
  // Each card opens the files on its own task, so Complete task completes
  // that one.
  for (const t of view.tasks) {
    await expect(ling.getByTestId(`task-open-view-${t.id}`)).toHaveAttribute("href", new RegExp(`view_task=${t.id}$`));
  }
  for (const j of jobs) await expect(ling.getByTestId(`task-row-${j.id}`)).toHaveCount(0);
  // The Repetitions card opens an editor that lists that task's rows only:
  // the shared sentence of each file, and nothing of the Not captured task.
  const repsHref = await ling.getByTestId(`task-open-view-${view.tasks[0].id}`).getAttribute("href");
  const [indexResponse] = await Promise.all([
    ling.waitForResponse(r => r.url().includes("/editor/index?") && r.url().includes(`view_task=${view.tasks[0].id}`)),
    ling.goto(repsHref!),
  ]);
  expect(indexResponse.status(), await indexResponse.text()).toBe(200);
  const index = await indexResponse.json() as { data: { translation_ids: number[]; files: { job_id: number }[] } };
  // Two rows: the shared sentence of each file; the Not captured task's are not listed.
  expect(index.data.translation_ids).toHaveLength(2);
  expect(index.data.files.map(f => f.job_id).sort()).toEqual(jobs.map(j => j.id).sort());
  await expect(ling.locator("[data-segment-idx]")).toHaveCount(2);
  await ling.close();

  // On the Tasks tab the joined files sit under one group row, with no box
  // of their own; its Show views switches the step to its Views list,
  // which names each task's linguist and downloads a ticked task; with
  // every task ticked, Cancel view, after the confirm, cancels the view in
  // the background.
  await page.reload();
  await openTaskSteps(page);
  const group = page.getByTestId(`data-table-group-view-${view.id}`);
  await expect(group.getByTestId("view-chip")).toHaveText("View 1");
  await expect(group).toContainText("2 files");
  for (const j of jobs) await expect(page.getByTestId(`task-select-job:${j.id}`)).toHaveCount(0);
  // The group's one box picks both files; the bar then offers the view's
  // actions only.
  await group.getByRole("checkbox").check();
  await expect(page.getByTestId("bulk-cancel-view-btn")).toHaveText("Cancel view");
  await expect(page.getByTestId("bulk-assign-btn")).toHaveCount(0);
  await group.getByRole("checkbox").uncheck();
  await group.getByRole("button", { name: "Show views" }).click();
  const list = page.getByTestId(`step-view-${view.id}`);
  await expect(list).toContainText(SEED_LINGUIST_NAME);
  await expect(list.getByTestId(`step-view-task-${view.tasks[0].id}`)).toContainText("1 · Repetitions");
  // A ticked task gets the view tasks' bar; Download → Bilingual XLIFF gives
  // its segments, one XLIFF per file it holds segments of: a ZIP for two.
  await list.getByTestId(`step-view-select-${view.tasks[0].id}`).check();
  await expect(page.getByTestId("view-task-selected-count")).toHaveText("1 task selected");
  const [download] = await Promise.all([
    page.waitForEvent("download"),
    page.getByTestId("view-task-download-btn").click().then(() => page.getByTestId("view-task-download-xliff").click()),
  ]);
  expect(download.suggestedFilename()).toMatch(/_task-1_xliff\.zip$/);
  await list.getByTestId(`step-view-select-${view.tasks[0].id}`).uncheck();
  await expect(page.getByTestId("view-task-actions-bar")).toHaveCount(0);
  await list.getByTestId(`step-view-select-all-${view.id}`).check();
  await page.getByTestId("bulk-cancel-view-btn").click();
  const [cancelled] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith(`/api/views/${view.id}/rollback`) && r.request().method() === "POST"),
    page.getByTestId("bulk-cancel-view-confirm").click(),
  ]);
  expect(cancelled.status(), await cancelled.text()).toBe(200);
  // The cancel answers at once, cancelling; the view goes once the
  // background work has put the segments back.
  expect((await cancelled.json()).data.state).toBe("cancelling");
  await expect.poll(async () =>
    ((await (await page.request.get(`/api/projects/${projectId}/views`, { headers })).json()).data as unknown[]).length,
  ).toBe(0);
});
