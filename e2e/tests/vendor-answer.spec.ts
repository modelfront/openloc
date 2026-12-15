import {
  authHeaders, createProjectViaAPI, deleteProjectViaAPI, expect, login, openTaskSteps, pageAs, setDeadline, test, uploadFileViaAPI,
} from "./helpers";
import { SEED_VENDOR_ORG_NAME, SEED_VENDOR_PM_EMAIL } from "../seed-identity";

// A vendor answers the tasks its client sends: its project manager declines
// one with a reason, which goes back to the client unassigned, and proposes
// another deadline for the other, which the client approves on its Tasks tab.

const TS = Date.now();
let projectId = 0;

test.afterEach(async ({ page }) => {
  if (projectId) await deleteProjectViaAPI(page, projectId).catch(() => {});
  projectId = 0;
});

test("a vendor declines one task and proposes a deadline for another, which the client approves", async ({ page, browser }) => {
  // Two browser contexts and two full page loads each.
  test.slow();
  await login(page);
  const headers = await authHeaders(page);
  projectId = await createProjectViaAPI(page, `E2E Vendor answer ${TS}`);
  await uploadFileViaAPI(page, projectId, `decline-${TS}.txt`, "Please decline me.");
  await uploadFileViaAPI(page, projectId, `propose-${TS}.txt`, "Please propose a date.");
  const vendors = (await (await page.request.get("/api/assignable-vendors", { headers })).json()).data as { id: number; name: string }[];
  const vendor = vendors.find(v => v.name === SEED_VENDOR_ORG_NAME)!;
  expect(vendor, "the seed vendor org is assignable").toBeTruthy();
  const jobs = (await (await page.request.get(`/api/projects/${projectId}/jobs`, { headers })).json()).data as { id: number; file_name: string }[];
  expect(jobs).toHaveLength(2);
  for (const j of jobs) {
    const res = await page.request.post(`/api/jobs/${j.id}/assign`, { headers, data: { vendor_org_id: vendor.id } });
    expect(res.status(), await res.text()).toBe(200);
  }
  const declineJob = jobs.find(j => j.file_name.startsWith("decline-"))!;
  const proposeJob = jobs.find(j => j.file_name.startsWith("propose-"))!;

  // The vendor's project manager finds both waiting for an answer.
  const pm = await pageAs(browser, SEED_VENDOR_PM_EMAIL);
  await pm.goto("/tasks/answer");
  const card = (file: string) => pm.locator('[data-testid^="vendor-task-"]').filter({ hasText: file }).first();
  await expect(card(`decline-${TS}.txt`)).toBeVisible();
  const taskId = async (file: string) => Number((await card(file).getAttribute("data-testid"))!.replace("vendor-task-", ""));
  const declineTask = await taskId(`decline-${TS}.txt`);
  const proposeTask = await taskId(`propose-${TS}.txt`);
  await expect(pm.getByTestId(`vendor-task-answer-${declineTask}`)).toHaveText("Waiting for your answer");

  // Decline, with a reason.
  await pm.getByTestId(`vendor-task-${declineTask}-decline`).click();
  await pm.getByTestId("vendor-decline-reason").fill("No reviewer this week");
  const [declined] = await Promise.all([
    pm.waitForResponse(r => r.url().endsWith("/api/vendor-work/tasks/decline") && r.request().method() === "POST"),
    pm.getByTestId("vendor-decline-confirm").click(),
  ]);
  expect(declined.status(), await declined.text()).toBe(200);
  await expect(pm.getByTestId(`vendor-task-${declineTask}`)).toHaveCount(0);

  // Propose another deadline for the other one.
  await pm.getByTestId(`vendor-task-${proposeTask}-propose`).click();
  const nextYear = new Date().getFullYear() + 1;
  await setDeadline(pm, pm.getByTestId("vendor-propose-deadline"), `${nextYear}-03-10T17:00`);
  const [proposed] = await Promise.all([
    pm.waitForResponse(r => r.url().endsWith("/api/vendor-work/tasks/propose-deadline") && r.request().method() === "POST"),
    pm.getByTestId("vendor-propose-confirm").click(),
  ]);
  expect(proposed.status(), await proposed.text()).toBe(200);
  await expect(pm.getByTestId(`vendor-task-answer-${proposeTask}`)).toHaveText(/^Proposed due: /);

  // The client's Tasks tab: the declined task names the vendor, the other
  // waits for the client's verdict.
  await page.goto(`/projects/${projectId}`);
  await openTaskSteps(page);
  const row = (jobId: number) => page.getByTestId(`task-select-job:${jobId}`).locator("xpath=ancestor::tr[1]");
  await expect(row(declineJob.id).getByTestId("task-vendor-answer-chip")).toHaveText(`Declined by ${SEED_VENDOR_ORG_NAME}`);
  await expect(row(proposeJob.id).getByTestId("task-vendor-answer-chip")).toHaveText(/^Proposed due: /);

  // The client approves the proposed deadline from the chip's menu.
  await row(proposeJob.id).getByTestId("task-vendor-answer-chip").click();
  const [approved] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith("/api/vendor-deadlines") && r.request().method() === "POST"),
    page.getByTestId("chip-approve-deadline").click(),
  ]);
  expect(approved.status(), await approved.text()).toBe(200);
  await expect(row(proposeJob.id).getByTestId("task-vendor-answer-chip")).toHaveCount(0);

  const tasks = (await (await page.request.get(`/api/projects/${projectId}/tasks`, { headers })).json()).data as
    { id: number; vendor_answer: string | null; deadline: string | null; vendor_org_id: number | null }[];
  const approvedTask = tasks.find(t => t.id === proposeTask)!;
  expect(approvedTask.vendor_answer).toBe("accepted");
  expect(new Date(approvedTask.deadline!).getFullYear()).toBe(nextYear);
  const declinedTask = tasks.find(t => t.id === declineTask)!;
  expect(declinedTask.vendor_org_id).toBeNull();
  expect(declinedTask.vendor_answer).toBe("declined");
});
