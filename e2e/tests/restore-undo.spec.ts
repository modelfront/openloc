import { test, expect, type Page } from "@playwright/test";
import { authHeaders, createIsolatedCATJob, login, segmentEditor, deleteProjectForGood } from "./helpers";

// Restore on a History row and Undo after Replace all both put an older text
// back as a draft.

type Job = Awaited<ReturnType<typeof createIsolatedCATJob>>;
interface Tr { id: number; segment_id: number; active_text: string | null; status: string }

async function translations(page: Page, job: Job): Promise<Tr[]> {
  const res = await page.request.get(`/api/jobs/${job.jobId}/translations`, { headers: await authHeaders(page) });
  expect(res.ok(), `list translations: ${res.status()}`).toBe(true);
  return ((await res.json()).data as Tr[]).sort((a, b) => a.segment_id - b.segment_id);
}

async function write(page: Page, method: "PUT" | "POST", path: string, data?: object): Promise<void> {
  const res = await page.request.fetch(path, { method, headers: await authHeaders(page), data });
  expect(res.ok(), `${method} ${path}: ${res.status()} ${await res.text()}`).toBe(true);
}

const confirm = (page: Page, job: Job, id: number, text: string) =>
  write(page, "PUT", `/api/files/${job.fileId}/translations/${id}`, { human_text: text });
const draft = (page: Page, job: Job, id: number, text: string) =>
  write(page, "PUT", `/api/files/${job.fileId}/translations/${id}/draft`, { human_text: text });
const clear = (page: Page, job: Job, id: number) =>
  write(page, "POST", `/api/files/${job.fileId}/translations/${id}/clear`);

const isDraftSave = (r: { url(): string; request(): { method(): string } }) =>
  /\/translations\/\d+\/draft$/.test(r.url()) && r.request().method() === "PUT";
const isBatchDraft = (r: { url(): string; request(): { method(): string } }) =>
  /\/translations\/batch-draft$/.test(r.url()) && r.request().method() === "PUT";

test.describe("Restore and Undo", () => {
  let projectIds: number[] = [];

  test.beforeEach(async ({ page }) => {
    test.slow();
    await login(page);
  });

  test.afterEach(async ({ request, page }) => {
    const headers = await authHeaders(page).catch(() => ({}));
    for (const id of projectIds) await deleteProjectForGood(request, id, headers);
    projectIds = [];
  });

  async function job(page: Page, lines: string[]): Promise<Job> {
    const stamp = Date.now();
    return createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `restore-undo-${stamp}.txt`,
      content: lines.map(l => `${l} ${stamp}`).join("\n") + "\n",
      qaProfile: null,
    });
  }

  async function replaceAll(page: Page, find: string, replace: string): Promise<void> {
    await page.getByTestId("find-strip-toggle").click();
    await page.getByPlaceholder("Find...").fill(find);
    await page.getByPlaceholder("Replace...").fill(replace);
    const [res] = await Promise.all([
      page.waitForResponse(r => /\/jobs\/\d+\/find-replace$/.test(r.url()) && r.request().method() === "POST"),
      page.getByRole("button", { name: /^replace all$/i }).click(),
    ]);
    expect(res.ok(), `find-replace: ${res.status()}`).toBe(true);
  }

  test("Restore puts an older History version back into the segment as a draft", async ({ page }) => {
    const j = await job(page, ["restore source"]);
    const [tr] = await translations(page, j);
    // A clear between the two confirms keeps the first one its own row: one
    // person's confirms in one step are otherwise one row with the last text.
    await confirm(page, j, tr.id, "primera version");
    await clear(page, j, tr.id);
    await confirm(page, j, tr.id, "segunda version");

    await j.navigateToEditor(/restore source/);
    await page.locator("[data-translation-cell]").first().click();
    const editor = segmentEditor(page).first();
    await expect(editor).toHaveText("segunda version");

    const rows = page.getByTestId("segment-history-row");
    await expect(rows).toHaveCount(3);
    const older = rows.filter({ hasText: "primera version" });
    // Only the older text offers it: not the segment's own text, not the clear.
    await expect(page.getByTestId("segment-history-restore")).toHaveCount(1);
    await expect(older.getByTestId("segment-history-restore")).toBeVisible();

    const [saved] = await Promise.all([
      page.waitForResponse(isDraftSave),
      older.getByTestId("segment-history-restore").click(),
    ]);
    expect(saved.ok(), `draft save: ${saved.status()}`).toBe(true);
    await expect(editor).toHaveText("primera version");

    const [after] = await translations(page, j);
    expect(after.active_text).toBe("primera version");
    expect(after.status, "a restore is a draft, not a confirm").toBe("needs_review");

    // Now the newer version is the one to go back to.
    await expect(rows.filter({ hasText: "segunda version" }).getByTestId("segment-history-restore")).toBeVisible();
    await expect(older.getByTestId("segment-history-restore")).toHaveCount(0);

    // Ctrl+Z in the editor takes the restore back, like any change there.
    await editor.click();
    await page.keyboard.press("ControlOrMeta+z");
    await expect(editor).toHaveText("segunda version");
  });

  test("a locked segment offers no Restore", async ({ page }) => {
    const j = await job(page, ["locked source"]);
    const [tr] = await translations(page, j);
    await confirm(page, j, tr.id, "primera version");
    await clear(page, j, tr.id);
    await confirm(page, j, tr.id, "segunda version");
    await write(page, "POST", `/api/files/${j.fileId}/translations/${tr.id}/lock`);

    await j.navigateToEditor(/locked source/);
    await page.locator("[data-translation-cell]").first().click();
    // The older version is listed, but it cannot be put back into a locked segment.
    await expect(page.getByTestId("segment-history-row").filter({ hasText: "primera version" })).toBeVisible();
    await expect(page.getByTestId("segment-history-restore")).toHaveCount(0);
  });

  test("Undo in the Replace all toast puts the old text back, and keeps a segment edited since", async ({ page }) => {
    const j = await job(page, ["undo one", "undo two", "undo three"]);
    const trs = await translations(page, j);
    await confirm(page, j, trs[0].id, "Hola mundo");
    await draft(page, j, trs[1].id, "Hola amigo");
    await draft(page, j, trs[2].id, "Adios amigo");

    await j.navigateToEditor(/undo one/);
    await replaceAll(page, "Hola", "Buenos dias");
    const toast = page.locator("[data-sonner-toast]").filter({ hasText: "in 2 segments" });
    await expect(toast.getByRole("button", { name: "Undo" })).toBeVisible();

    // Someone changes the second segment after the replace.
    await draft(page, j, trs[1].id, "Editado despues");

    const [undone] = await Promise.all([
      page.waitForResponse(isBatchDraft),
      toast.getByRole("button", { name: "Undo" }).click(),
    ]);
    expect(undone.ok(), `batch draft: ${undone.status()}`).toBe(true);
    await expect(page.locator("[data-sonner-toast]").filter({
      hasText: "Reverted 1 segment. 1 was changed since and was left as it is.",
    })).toBeVisible();

    const after = await translations(page, j);
    expect(after.map(t => t.active_text)).toEqual(["Hola mundo", "Editado despues", "Adios amigo"]);
    expect(after[0].status, "the approval the replace removed does not come back").toBe("needs_review");

    // Used once, it is gone from the strip too.
    await expect(page.getByTestId("find-replace-bar")).toBeVisible();
    await expect(page.getByTestId("find-undo-replace-all")).toHaveCount(0);
  });

  test("the Find and replace strip offers Undo of the last Replace all each time it opens", async ({ page }) => {
    const j = await job(page, ["strip one", "strip two"]);
    const trs = await translations(page, j);
    await draft(page, j, trs[0].id, "Hola uno");
    await draft(page, j, trs[1].id, "Hola dos");

    await j.navigateToEditor(/strip one/);
    await replaceAll(page, "Hola", "Chau");
    const toggle = page.getByTestId("find-strip-toggle");
    await toggle.click();
    await expect(page.getByTestId("find-replace-bar")).toHaveCount(0);
    await toggle.click();
    const undo = page.getByRole("button", { name: "Undo last Replace all (2 segments)" });
    await expect(undo).toBeVisible();

    const [undone] = await Promise.all([page.waitForResponse(isBatchDraft), undo.click()]);
    expect(undone.ok(), `batch draft: ${undone.status()}`).toBe(true);

    const after = await translations(page, j);
    expect(after.map(t => t.active_text)).toEqual(["Hola uno", "Hola dos"]);
    await expect(page.getByTestId("find-undo-replace-all")).toHaveCount(0);
  });
});
