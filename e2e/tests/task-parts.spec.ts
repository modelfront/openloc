import {
  authHeaders, createProjectViaAPI, deleteProjectViaAPI, expect, login, openTaskSteps, pageAs, pickComboboxValue, test, uploadFileViaAPI,
} from "./helpers";
import { SEED_LINGUIST_EMAIL, SEED_LINGUIST_NAME } from "../seed-identity";

// A manager splits a job's current task into parts from the Tasks tab: select
// the task, Split, give each part a linguist, Save; the server stores two
// parts with their linguists. The first part's linguist opens the file,
// completes their part (after the confirm) and is sent back to Tasks; the
// other part stays open. The manager reopens it, then Merge (after its
// confirm) takes the parts away again.

const TS = Date.now();
let projectId = 0;

test.afterEach(async ({ page }) => {
  // Best-effort, outside the test's own time budget.
  if (projectId) await deleteProjectViaAPI(page, projectId).catch(() => {});
  projectId = 0;
});

test("a manager splits a task between two linguists, one completes their part, then the split is removed", async ({ page, browser }) => {
  await login(page);
  const headers = await authHeaders(page);
  projectId = await createProjectViaAPI(page, `E2E Split task ${TS}`);
  const text = Array.from({ length: 6 }, (_, i) => `This is sentence number ${i + 1} of the file.`).join("\n");
  await uploadFileViaAPI(page, projectId, `split-${TS}.txt`, text);
  const jobs = (await (await page.request.get(`/api/projects/${projectId}/jobs`, { headers })).json()).data as {
    id: number; workflow_step?: { id: number };
  }[];
  expect(jobs).toHaveLength(1);
  const job = jobs[0];
  expect(job.workflow_step, "the job has a current task").toBeTruthy();
  const partsURL = `/api/jobs/${job.id}/workflow/steps/${job.workflow_step!.id}/parts`;

  await page.goto(`/projects/${projectId}`);
  await openTaskSteps(page);
  await page.getByTestId(`task-select-job:${job.id}`).click();
  await page.getByTestId("bulk-split-btn").click();
  const dialog = page.getByTestId("split-task-dialog");
  await expect(dialog).toBeVisible();
  await expect(dialog.getByTestId("split-part-range-1")).toBeVisible();

  // Each part gets its own linguist: the seed linguist, and another member
  // the task's limits allow. The dialog's picker offers the same people.
  const members = (await (await page.request.get(`/api/assign-candidates?task_ids=${job.workflow_step!.id}`, { headers })).json()).data.members as {
    id: number; name: string; qualified: boolean;
  }[];
  const first = members.find(m => m.name === SEED_LINGUIST_NAME)!
  const second = members.find(m => m.qualified && m.id !== first?.id)!
  expect(first?.qualified, "the seed linguist may take the task").toBe(true);
  expect(second, "a second member may take the task").toBeTruthy();
  await pickComboboxValue(page, "split-part-assignee-0", String(first.id));
  await pickComboboxValue(page, "split-part-assignee-1", String(second.id));

  let puts = 0;
  page.on("request", r => { if (r.url().endsWith(partsURL) && r.method() === "PUT") puts++; });
  const save = await dialog.getByTestId("split-save").elementHandle();
  const [saved] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith(partsURL) && r.request().method() === "PUT"),
    dialog.getByTestId("split-save").click(),
  ]);
  expect(saved.status(), await saved.text()).toBe(200);
  // A second click while the dialog closes saves nothing again.
  await save!.evaluate(el => (el as HTMLElement).click()).catch(() => {});
  await expect(dialog).toBeHidden();
  await expect.poll(() => page.evaluate(() => document.querySelectorAll('[data-testid="split-save"]').length)).toBe(0);
  expect(puts, "one save, however fast the second click").toBe(1);

  const parts = (await (await page.request.get(`${partsURL}?progress=1`, { headers })).json()).data as {
    id: number; start_position: number; segments: number; assigned_to: number | null; status: string;
  }[];
  expect(parts).toHaveLength(2);
  expect(parts[0].start_position).toBe(0);
  expect(parts[0].segments + parts[1].segments).toBe(6);
  expect(parts.map(p => p.assigned_to)).toEqual([first.id, second.id]);

  // The first part's linguist opens the file and completes their part.
  const ling = await pageAs(browser, SEED_LINGUIST_EMAIL);
  await ling.goto(`/projects/${projectId}/jobs/${job.id}/edit`);
  await expect(ling.getByTestId("part-actions")).toContainText("Your part: segments 1–");
  await ling.getByTestId("part-complete-btn").click();
  const [completed] = await Promise.all([
    ling.waitForResponse(r => r.url().endsWith(`${partsURL}/${parts[0].id}/complete`) && r.request().method() === "POST"),
    ling.getByTestId("part-complete-confirm").click(),
  ]);
  expect(completed.status(), await completed.text()).toBe(200);
  // A completed part is read-only for its linguist: the editor goes back to Tasks.
  await expect(ling).toHaveURL(/\/tasks$/);
  await ling.close();
  const afterComplete = (await (await page.request.get(partsURL, { headers })).json()).data as { status: string }[];
  expect(afterComplete.map(p => p.status)).toEqual(["completed", "open"]);

  // The manager reopens the completed part from the dialog.
  await page.reload();
  await openTaskSteps(page);
  await page.getByTestId(`task-select-job:${job.id}`).click();
  await page.getByTestId("bulk-split-btn").click();
  const [reopened] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith(`${partsURL}/${parts[0].id}/reopen`) && r.request().method() === "POST"),
    dialog.getByTestId("split-part-reopen-0").click(),
  ]);
  expect(reopened.status(), await reopened.text()).toBe(200);
  await expect(dialog.getByTestId("split-part-assignee-0")).toBeEnabled();
  const afterReopen = (await (await page.request.get(partsURL, { headers })).json()).data as { status: string }[];
  expect(afterReopen.map(p => p.status)).toEqual(["open", "open"]);

  // Merge: the task is one task again.
  await dialog.getByTestId("split-merge").click();
  const [removed] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith(partsURL) && r.request().method() === "PUT"),
    page.getByTestId("split-merge-confirm").click(),
  ]);
  expect(removed.status(), await removed.text()).toBe(200);
  const after = (await (await page.request.get(partsURL, { headers })).json()).data as unknown[];
  expect(after).toHaveLength(0);
});
