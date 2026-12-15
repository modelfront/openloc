import {
  authHeaders, createProjectViaAPI, deleteProjectViaAPI, expect, login, openVendorPage, pageAs, test, uploadFileViaAPI,
} from "./helpers";
import { SEED_VENDOR_ADMIN_EMAIL, SEED_VENDOR_ORG_NAME } from "../seed-identity";

// A client keeps a vendor's work online only: its owner turns on Online only
// in the vendor's window, and the vendor, in the client's editor, has no
// Download menu, no Update from file and no Download QA report (the QA menu
// keeps Run QA on a custom scope); the server refuses the download too.

const TS = Date.now();
let projectId = 0;
/** The vendor's switch to put back after the test. */
let restore: { path: string; headers: Record<string, string> } | null = null;
/** The QA profile the project gets, so Run QA and its menu are on. */
let qaProfile: { id: number; headers: Record<string, string> } | null = null;

// Best-effort, in afterEach and not in a `finally`: a `finally` shares the
// test's time budget, and a cleanup failure must not hide a real result.
test.afterEach(async ({ page, request }) => {
  if (restore) await request.put(restore.path, { headers: restore.headers, data: { online_only: false } }).catch(() => {});
  if (projectId) await deleteProjectViaAPI(page, projectId).catch(() => {});
  if (qaProfile) await request.delete(`/api/qa-profiles/${qaProfile.id}`, { headers: qaProfile.headers }).catch(() => {});
  restore = null;
  projectId = 0;
  qaProfile = null;
});

test("a client switches its vendor to online only, and the vendor's editor has no downloads", async ({ page, browser }) => {
  // Two browser contexts and the editor's full page load.
  test.slow();
  await login(page);
  const headers = await authHeaders(page);
  const vendors = (await (await page.request.get("/api/vendor-orgs", { headers })).json()).data as { id: number; name: string; online_only: boolean }[];
  const vendor = vendors.find((v) => v.name === SEED_VENDOR_ORG_NAME);
  expect(vendor, "the seeded vendor org").toBeTruthy();
  expect(vendor!.online_only, "the seeded vendor starts with downloads allowed").toBe(false);
  const path = `/api/vendor-orgs/${vendor!.id}/online-only`;
  restore = { path, headers };

  // A task of the client's, sent to the vendor.
  projectId = await createProjectViaAPI(page, `E2E Online only ${TS}`);
  await uploadFileViaAPI(page, projectId, `online-only-${TS}.txt`, "Keep this text online.");
  const profile = await page.request.post("/api/qa-profiles", { headers, data: { name: `online-only-qa-${TS}` } });
  expect(profile.ok(), await profile.text()).toBe(true);
  qaProfile = { id: (await profile.json()).data.id, headers };
  expect((await page.request.patch(`/api/projects/${projectId}/settings`, { headers, data: { qa_profile_id: qaProfile.id } })).ok()).toBe(true);
  const jobs = (await (await page.request.get(`/api/projects/${projectId}/jobs`, { headers })).json()).data as { id: number }[];
  expect(jobs).toHaveLength(1);
  const jobId = jobs[0].id;
  let stepId = 0;
  await expect.poll(async () => {
    const steps = (await (await page.request.get(`/api/jobs/${jobId}/workflow/steps`, { headers })).json()).data as { id: number; status: string }[];
    stepId = steps.find((s) => s.status === "in_progress")?.id ?? 0;
    return stepId;
  }).not.toBe(0);
  const sent = await page.request.post(`/api/jobs/${jobId}/workflow/steps/${stepId}/assign`, { headers, data: { vendor_org_id: vendor!.id } });
  expect(sent.status(), await sent.text()).toBe(200);

  // The owner turns it on on the vendor's page.
  const vendorPage = await openVendorPage(page, vendor!.id, SEED_VENDOR_ORG_NAME);
  await expect(page.getByRole("dialog").getByRole("heading", { name: SEED_VENDOR_ORG_NAME })).toBeVisible();
  const toggle = vendorPage.getByRole("switch", { name: "Online only" });
  await expect(toggle).not.toBeChecked();
  const [saved] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith(path) && r.request().method() === "PUT"),
    toggle.click(),
  ]);
  expect(saved.status(), await saved.text()).toBe(200);
  await expect(toggle).toBeChecked();

  // The vendor's admin accepts the task and opens it: the editor works, with
  // no way to take the file out.
  const admin = await pageAs(browser, SEED_VENDOR_ADMIN_EMAIL);
  const accepted = await admin.request.post("/api/vendor-work/tasks/accept", { data: { task_ids: [stepId] } });
  expect(accepted.status(), await accepted.text()).toBe(200);
  await admin.goto(`/projects/${projectId}/jobs/${jobId}/edit`);
  await expect(admin.getByText("Keep this text online.").first()).toBeVisible({ timeout: 15_000 });
  await expect(admin.getByTestId("run-qa-btn")).toBeVisible();
  await expect(admin.locator('[data-testid^="editor-download"]')).toHaveCount(0);
  await expect(admin.getByTestId("editor-reimport-btn")).toHaveCount(0);
  await admin.getByTestId("qa-menu-btn").click();
  await expect(admin.getByTestId("run-qa-scope-item")).toBeVisible();
  await expect(admin.getByTestId("export-qa-report-item")).toHaveCount(0);
  await admin.keyboard.press("Escape");

  const refused = await admin.request.get(`/api/jobs/${jobId}/export?format=xliff`);
  expect(refused.status()).toBe(403);
  expect((await refused.json()).error.code).toBe("vendor_online_only");
});
