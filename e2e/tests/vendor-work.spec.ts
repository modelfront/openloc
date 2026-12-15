import {
  authHeaders, createProjectViaAPI, deleteProjectViaAPI, expect, login, openTaskSteps, openVendorPage, pageAs, pickComboboxValue, segmentEditor, test, uploadFileViaAPI,
} from "./helpers";
import { SEED_VENDOR_LINGUIST_EMAIL, SEED_VENDOR_ORG_NAME, SEED_VENDOR_PM_EMAIL } from "../seed-identity";

// A client assigns a task to its vendor org on the Tasks tab, the vendor's
// project manager gives it to one of its linguists (which accepts it), and
// that linguist works it
// in the client's editor and completes it. The task waits for the vendor's
// project manager, who delivers it; only then does the client see it
// completed. The client sees the vendor, never the linguist, and gets the
// comment the manager delivers with, never the linguist's own. A segment
// comment the linguist writes is the vendor's own until the manager shares it
// with the delivery: the linguist has no way to share, and their reply in a
// thread the client started stays with the vendor, until the client's owner
// turns on Comments from linguists for the vendor. When the client sends the
// job back, the task waits for
// the vendor's manager, who passes it on with a comment of their own: the
// linguist never reads the client's reason.

const TS = Date.now();
let projectId = 0;
/** The vendor's comment switch to turn off again after the test. */
let restoreComments: { path: string; headers: Record<string, string> } | null = null;

// Best-effort, in afterEach and not in a `finally`: a `finally` shares the
// test's time budget, and a cleanup failure must not hide a real result.
test.afterEach(async ({ page, request }) => {
  if (restoreComments) await request.put(restoreComments.path, { headers: restoreComments.headers, data: { allowed: false } }).catch(() => {});
  if (projectId) await deleteProjectViaAPI(page, projectId).catch(() => {});
  restoreComments = null;
  projectId = 0;
});

test("a client's project goes to its vendor, whose linguist works it and whose manager delivers it", async ({ page, browser }) => {
  // Full page loads in three browser contexts, the editor among them: 6s
  // alone, over 10s in the full suite.
  test.slow();
  await login(page);
  const headers = await authHeaders(page);
  const name = `E2E Vendor work ${TS}`;
  projectId = await createProjectViaAPI(page, name);
  await uploadFileViaAPI(page, projectId, `vendor-${TS}.txt`, "Hello from the client.");
  const vendors = (await (await page.request.get("/api/assignable-vendors", { headers })).json()).data as { id: number; name: string }[];
  const vendor = vendors.find(v => v.name === SEED_VENDOR_ORG_NAME);
  expect(vendor, "the seed vendor org is assignable").toBeTruthy();

  // The client selects the job on the Tasks tab and assigns it to the vendor.
  const jobs = (await (await page.request.get(`/api/projects/${projectId}/jobs`, { headers })).json()).data as { id: number }[];
  expect(jobs).toHaveLength(1);
  await page.goto(`/projects/${projectId}`);
  await openTaskSteps(page);
  await page.getByTestId(`task-select-job:${jobs[0].id}`).click();
  await page.getByTestId("bulk-assign-btn").click();
  await page.getByTestId(`bulk-assign-vendor-${vendor!.id}`).click();
  const [sent] = await Promise.all([
    page.waitForResponse(r => /\/api\/projects\/\d+\/tasks\/assign$/.test(r.url()) && r.request().method() === "POST"),
    page.getByTestId("assign-confirm-btn").click(),
  ]);
  expect(sent.status(), await sent.text()).toBe(200);

  // The vendor's project manager sees it waiting for an answer and gives it
  // to the linguist, which accepts it.
  const pm = await pageAs(browser, SEED_VENDOR_PM_EMAIL);
  await pm.goto("/tasks/answer");
  const card = pm.locator('[data-testid^="vendor-task-"]').filter({ hasText: `vendor-${TS}.txt` }).filter({ hasText: "Step: Translation" }).first();
  await expect(card).toBeVisible();
  const taskId = Number((await card.getAttribute("data-testid"))!.replace("vendor-task-", ""));
  await pm.getByTestId(`vendor-task-assign-${taskId}`).click();
  const candidates = (await (await pm.request.get(`/api/vendor-work/candidates?task_ids=${taskId}`)).json()).data as { id: number; email: string }[];
  const linguist = candidates.find(c => c.email === SEED_VENDOR_LINGUIST_EMAIL)!;
  await pickComboboxValue(pm, "assign-person", String(linguist.id));
  const [assigned] = await Promise.all([
    pm.waitForResponse(r => r.url().endsWith("/api/vendor-work/tasks/assign") && r.request().method() === "POST"),
    pm.getByTestId("assign-confirm").click(),
  ]);
  expect(assigned.status(), await assigned.text()).toBe(200);

  // The linguist opens it in the client's editor.
  const ling = await pageAs(browser, SEED_VENDOR_LINGUIST_EMAIL);
  await ling.goto("/tasks");
  const open = ling.getByTestId(`vendor-task-open-${taskId}`);
  await expect(open).toBeVisible();
  await ling.goto((await open.getAttribute("href"))!);
  await expect(ling.getByText("Hello from the client.").first()).toBeVisible({ timeout: 15_000 });

  // The linguist comments on the segment: the thread is internal to the
  // vendor, the linguist has no way to share it, and the client reads
  // nothing of it.
  await ling.locator("[data-translation-cell]").first().click();
  await expect(segmentEditor(ling).first()).toBeVisible({ timeout: 5000 });
  await expect(ling.getByTestId("comment-input")).toBeVisible();
  await expect(ling.getByTestId("comment-share-new")).toHaveCount(0);
  await ling.getByTestId("comment-input").click();
  await ling.keyboard.type("Is the greeting too casual?");
  const [commented] = await Promise.all([
    ling.waitForResponse(r => r.url().includes("/comments") && r.request().method() === "POST" && r.status() === 201),
    ling.getByTestId("comment-add").click(),
  ]);
  const thread = (await commented.json()).data as { id: number; translation_id: number };
  await expect(ling.getByTestId("comment-internal")).toBeVisible();
  await expect(ling.getByTestId("comment-share")).toHaveCount(0);
  const commentsPath = `/api/translations/${thread.translation_id}/comments`;
  const clientComments = async () => {
    const res = await page.request.get(commentsPath, { headers });
    return ((await res.json()).data as { id: number }[]).map(c => c.id);
  };
  expect(await clientComments()).toEqual([]);

  // The client asks on the segment. The linguist's reply stays with the
  // vendor, marked internal; the project manager's reply is the client's to read.
  const asked = await page.request.post(commentsPath, { headers, data: { content: "Is this the product name?" } });
  expect(asked.status(), await asked.text()).toBe(201);
  const question = (await asked.json()).data as { id: number };
  await ling.reload();
  await ling.locator("[data-translation-cell]").first().click();
  const clientThread = ling.locator(`[data-thread-id="${question.id}"]`);
  await expect(clientThread).toBeVisible();
  await clientThread.getByTestId("comment-reply").click();
  await expect(clientThread.getByTestId("comment-reply-internal-hint")).toBeVisible();
  await clientThread.getByTestId("comment-reply-input").click();
  await ling.keyboard.type("I think so, please confirm");
  const [replied] = await Promise.all([
    ling.waitForResponse(r => r.url().includes("/comments") && r.request().method() === "POST"),
    clientThread.getByTestId("comment-reply-add").click(),
  ]);
  expect(replied.status(), await replied.text()).toBe(201);
  await expect(clientThread.getByTestId("comment-reply-internal")).toBeVisible();
  expect(await clientComments()).toEqual([question.id]);
  const answered = await pm.request.post(commentsPath, { data: { content: "Yes, it is", parent_id: question.id } });
  expect(answered.status(), await answered.text()).toBe(201);
  const answer = (await answered.json()).data as { id: number };
  expect(await clientComments()).toEqual([question.id, answer.id]);

  // The linguist completes it: it is handed in, and they leave for their tasks.
  await ling.getByTestId("task-complete-btn").click();
  await expect(ling.getByTestId("complete-hand-in-note")).toBeVisible();
  await ling.getByLabel(/Comment for your organization/).fill("Internal: check the greeting with Vera");
  const [handedIn] = await Promise.all([
    ling.waitForResponse(r => r.url().includes(`/api/projects/${projectId}/editor/complete`) && r.request().method() === "POST"),
    ling.getByTestId("complete-confirm").click(),
  ]);
  expect(handedIn.status(), await handedIn.text()).toBe(200);
  expect((await handedIn.json()).data[0].outcome).toBe("handed_in");
  await expect(ling).toHaveURL(/\/tasks$/);
  await expect(ling.getByTestId(`vendor-task-${taskId}`)).toHaveCount(0);

  // The client's task is still in progress.
  const taskStatus = async () => {
    const res = await page.request.get(`/api/projects/${projectId}/tasks`, { headers });
    const rows = (await res.json()).data as { id: number; status: string }[];
    return rows.find(t => t.id === taskId)?.status;
  };
  expect(await taskStatus()).toBe("in_progress");

  // The project manager delivers it from Ready to deliver. The linguist's
  // comment is a draft in the Deliver dialog; the manager writes their own.
  await pm.goto("/tasks/ready");
  await expect(pm.getByTestId(`vendor-task-handed-in-${taskId}`)).toBeVisible();
  await pm.getByTestId(`vendor-task-deliver-${taskId}`).click();
  const comment = pm.getByTestId(`deliver-comment-${taskId}`);
  await expect(comment).toHaveValue("Internal: check the greeting with Vera");
  await comment.fill("Delivered with your glossary applied");
  await pm.getByLabel(/Share 1 internal comment thread with/).check();
  const [delivered] = await Promise.all([
    pm.waitForResponse(r => r.url().includes(`/api/projects/${projectId}/editor/complete`) && r.request().method() === "POST"),
    pm.getByTestId("deliver-confirm").click(),
  ]);
  expect(delivered.status(), await delivered.text()).toBe(200);
  expect(await taskStatus()).toBe("completed");

  // The client's next step carries the manager's comment, and nothing the
  // client reads about the job's steps holds the linguist's.
  const steps = await page.request.get(`/api/jobs/${jobs[0].id}/workflow/steps`, { headers });
  const stepsBody = await steps.text();
  const notes = (JSON.parse(stepsBody).data as { handoff_note: string | null }[]).map(s => s.handoff_note);
  expect(notes).toContain("Delivered with your glossary applied");
  expect(stepsBody).not.toContain("check the greeting with Vera");
  // The delivery shared the linguist's thread: the client reads it now, and
  // still not the linguist's reply in its own thread.
  expect(await clientComments()).toEqual([thread.id, question.id, answer.id]);

  // The client sends the job back. The task leaves the linguist and waits
  // for the vendor's project manager, with the client's reason.
  const rejected = await page.request.post(`/api/jobs/${jobs[0].id}/workflow/reject`, {
    headers, data: { reason: "Too formal for this customer" },
  });
  expect(rejected.status(), await rejected.text()).toBe(200);
  await ling.goto("/tasks");
  await expect(ling.getByRole("heading", { name: "Tasks" })).toBeVisible();
  await expect(ling.getByTestId(`vendor-task-${taskId}`)).toHaveCount(0);
  await pm.goto("/tasks/sent-back");
  await expect(pm.getByTestId(`vendor-task-sent-back-${taskId}`)).toBeVisible();

  // The manager passes it on: the reason is the draft, and they write their own.
  await pm.getByTestId(`vendor-task-assign-${taskId}`).click();
  const passOnNote = pm.getByTestId("assign-note");
  await expect(passOnNote).toHaveValue("Too formal for this customer");
  await passOnNote.fill("Please make the greeting warmer");
  const [passedOn] = await Promise.all([
    pm.waitForResponse(r => r.url().endsWith("/api/vendor-work/tasks/assign") && r.request().method() === "POST"),
    pm.getByTestId("assign-confirm").click(),
  ]);
  expect(passedOn.status(), await passedOn.text()).toBe(200);

  // The linguist has the task again and reads the manager's comment in the
  // editor, never the client's reason.
  await ling.goto("/tasks");
  const again = ling.getByTestId(`vendor-task-open-${taskId}`);
  await expect(again).toBeVisible();
  await ling.goto((await again.getAttribute("href"))!);
  await expect(ling.getByTestId("task-sent-back")).toContainText("Please make the greeting warmer");
  await expect(ling.getByText("Too formal for this customer")).toHaveCount(0);

  // The client's owner lets the vendor's linguists comment to the client, in
  // the vendor's window: the linguist can share from then on.
  const switchPath = `/api/vendor-orgs/${vendor!.id}/linguist-comments`;
  restoreComments = { path: switchPath, headers };
  const vendorPage = await openVendorPage(page, vendor!.id, SEED_VENDOR_ORG_NAME);
  const toggle = vendorPage.getByRole("switch", { name: "Comments from linguists" });
  await expect(toggle).not.toBeChecked();
  const [switched] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith(switchPath) && r.request().method() === "PUT"),
    toggle.click(),
  ]);
  expect(switched.status(), await switched.text()).toBe(200);
  await expect(toggle).toBeChecked();
  await ling.reload();
  await ling.locator("[data-translation-cell]").first().click();
  await expect(ling.getByLabel(/^Share with /)).not.toBeChecked();

  // The client's task list names the vendor, never the linguist.
  const tasks = await page.request.get(`/api/projects/${projectId}/tasks`, { headers });
  const body = await tasks.text();
  expect(body).toContain(SEED_VENDOR_ORG_NAME);
  expect(body).not.toContain(SEED_VENDOR_LINGUIST_EMAIL);
  expect(body).not.toContain("Lina");
});
