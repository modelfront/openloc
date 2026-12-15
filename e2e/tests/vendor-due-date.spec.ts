import {
  authHeaders, createProjectViaAPI, deleteProjectViaAPI, expect, login, pageAs, pickComboboxValue, setDeadline, test, uploadFileViaAPI,
} from "./helpers";
import { SEED_VENDOR_LINGUIST_EMAIL, SEED_VENDOR_ORG_NAME, SEED_VENDOR_PM_EMAIL } from "../seed-identity";

// A vendor's project manager gives a client task its own due date, earlier
// than the client's deadline, from the Tasks page; the app refuses a later
// one. The linguist sees only the vendor's date, the client only its own.

const TS = Date.now();
let projectId = 0;

test.afterEach(async ({ page }) => {
  if (projectId) await deleteProjectViaAPI(page, projectId).catch(() => {});
  projectId = 0;
});

/** "yyyy-MM-dd" n days from today, in the browser's zone. */
const dayFromNow = (n: number) => {
  const d = new Date();
  d.setDate(d.getDate() + n);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
};

test("a vendor gives its linguist a due date before the client's deadline", async ({ page, browser }) => {
  test.slow();
  await login(page);
  const headers = await authHeaders(page);
  projectId = await createProjectViaAPI(page, `E2E Vendor due date ${TS}`);
  await uploadFileViaAPI(page, projectId, `due-${TS}.txt`, "Hello from the client.");
  const vendors = (await (await page.request.get("/api/assignable-vendors", { headers })).json()).data as { id: number; name: string }[];
  const vendor = vendors.find(v => v.name === SEED_VENDOR_ORG_NAME);
  expect(vendor, "the seed vendor org is assignable").toBeTruthy();

  // The client's Translation task: due in 10 days, sent to the vendor.
  const tasks = (await (await page.request.get(`/api/projects/${projectId}/tasks`, { headers })).json()).data as
    { id: number; job_id: number; step_order: number }[];
  const task = tasks.find(t => t.step_order === 0)!;
  const clientDue = `${dayFromNow(10)}T12:00:00Z`;
  const dated = await page.request.patch(`/api/jobs/${task.job_id}/workflow/steps/${task.id}/deadline`, { headers, data: { deadline: clientDue } });
  expect(dated.status(), await dated.text()).toBe(200);
  const sent = await page.request.post(`/api/jobs/${task.job_id}/workflow/steps/${task.id}/assign`, { headers, data: { vendor_org_id: vendor!.id } });
  expect(sent.status(), await sent.text()).toBe(200);

  // The vendor's project manager accepts the task, then picks it and sets a
  // due date.
  const pm = await pageAs(browser, SEED_VENDOR_PM_EMAIL);
  const accepted = await pm.request.post("/api/vendor-work/tasks/accept", { data: { task_ids: [task.id] } });
  expect(accepted.status(), await accepted.text()).toBe(200);
  await pm.goto("/tasks/queue");
  await expect(pm.getByTestId(`vendor-task-${task.id}`)).toBeVisible();
  await pm.getByTestId(`vendor-task-select-${task.id}`).click();
  await pm.getByTestId("vendor-tasks-due-date").click();
  const field = pm.getByTestId("vendor-due-date");

  // A date after the client's deadline cannot be saved.
  await setDeadline(pm, field, `${dayFromNow(12)}T09:00`);
  await expect(pm.getByText(/After the client's deadline/)).toBeVisible();
  await expect(pm.getByTestId("vendor-due-date-save")).toBeDisabled();

  await setDeadline(pm, field, `${dayFromNow(7)}T09:00`);
  const [saved] = await Promise.all([
    pm.waitForResponse(r => r.url().endsWith("/api/vendor-work/tasks/due-date") && r.request().method() === "POST"),
    pm.getByTestId("vendor-due-date-save").click(),
  ]);
  expect(saved.status(), await saved.text()).toBe(200);
  const vendorDue = (await saved.json()).data.due_date as string;
  await expect(pm.getByTestId(`vendor-task-client-due-${task.id}`)).toBeVisible();

  // The server refuses a later date too, whatever the page allows.
  const late = await pm.request.post("/api/vendor-work/tasks/due-date", { data: { task_ids: [task.id], due_date: `${dayFromNow(12)}T09:00:00Z` } });
  expect(late.status()).toBe(400);

  // Assigning keeps the date.
  await pm.getByTestId(`vendor-task-assign-${task.id}`).click();
  const candidates = (await (await pm.request.get(`/api/vendor-work/candidates?task_ids=${task.id}`)).json()).data as { id: number; email: string }[];
  const linguist = candidates.find(c => c.email === SEED_VENDOR_LINGUIST_EMAIL)!;
  await pickComboboxValue(pm, "assign-person", String(linguist.id));
  const [assigned] = await Promise.all([
    pm.waitForResponse(r => r.url().endsWith("/api/vendor-work/tasks/assign") && r.request().method() === "POST"),
    pm.getByTestId("assign-confirm").click(),
  ]);
  expect(assigned.status(), await assigned.text()).toBe(200);
  expect(JSON.parse(assigned.request().postData()!)).not.toHaveProperty("due_date");

  // The linguist sees one date: the vendor's.
  const ling = await pageAs(browser, SEED_VENDOR_LINGUIST_EMAIL);
  await ling.goto("/tasks");
  await expect(ling.getByTestId(`vendor-task-${task.id}`)).toBeVisible();
  await expect(ling.getByTestId(`vendor-task-client-due-${task.id}`)).toHaveCount(0);
  const mine = (await (await ling.request.get("/api/vendor-work/tasks?view=mine")).json()).data as
    { step_assignment_id: number; deadline: string; vendor_deadline?: string | null }[];
  const row = mine.find(t => t.step_assignment_id === task.id)!;
  expect(new Date(row.deadline).getTime()).toBe(new Date(vendorDue).getTime());
  expect(row.vendor_deadline ?? null).toBeNull();

  // The client never reads the vendor's date.
  const clientView = await (await page.request.get(`/api/projects/${projectId}/tasks`, { headers })).text();
  expect(clientView).not.toContain(vendorDue.slice(0, 10));
});
