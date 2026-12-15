import fs from "fs";
import path from "path";
import zlib from "zlib";
import { test, expect, type Page, type Request } from "@playwright/test";
import { login, authHeaders, createIsolatedCATJob, seedDrafts, deleteProjectForGood } from "./helpers";

// A join across paragraphs in a Word file: the fix for a sentence a scan
// (OCR) broke over several paragraphs. The editor warns first; the
// translated file holds the joined text in the first paragraph, and the
// other paragraphs, with the empty line between them, are gone.

const DOCX = "application/vnd.openxmlformats-officedocument.wordprocessingml.document";

/** The text of each paragraph in a .docx file's body, read from
 *  word/document.xml through the zip's local file headers. */
function docxParagraphs(file: Buffer): string[] {
  let at = 0;
  while (at + 30 <= file.length && file.readUInt32LE(at) === 0x04034b50) {
    const method = file.readUInt16LE(at + 8);
    const size = file.readUInt32LE(at + 18);
    const nameLen = file.readUInt16LE(at + 26);
    const extraLen = file.readUInt16LE(at + 28);
    const name = file.subarray(at + 30, at + 30 + nameLen).toString();
    const start = at + 30 + nameLen + extraLen;
    if (name === "word/document.xml") {
      const raw = file.subarray(start, start + size);
      const xml = (method === 8 ? zlib.inflateRawSync(raw) : raw).toString("utf8");
      return [...xml.matchAll(/<w:p[ >][\s\S]*?<\/w:p>/g)].map(p =>
        [...p[0].matchAll(/<w:t(?: [^>]*)?>([^<]*)<\/w:t>/g)].map(t => t[1]).join(""),
      );
    }
    at = start + size;
  }
  throw new Error("word/document.xml not found");
}

/** A join request; `dryRun` picks the check the editor sends before its
 *  warning, or the join itself. */
const isJoin = (r: Request, dryRun: boolean) =>
  r.url().endsWith("/segments/join") && r.method() === "POST" && (r.postData() ?? "").includes('"dry_run":true') === dryRun;

const joinResponse = (page: Page, dryRun = false) => page.waitForResponse(r => isJoin(r.request(), dryRun));

test.describe("Join across paragraphs", () => {
  let projectIds: number[] = [];
  let headers: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    test.slow();
    await login(page);
    headers = await authHeaders(page);
  });

  test.afterEach(async ({ request }) => {
    for (const id of projectIds) await deleteProjectForGood(request, id, headers);
    projectIds = [];
  });

  test("warns, joins three paragraphs into one, and removes the others from the Word file", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `ocr-${Date.now()}.docx`,
      contentType: DOCX,
      content: fs.readFileSync(path.join(__dirname, "../fixtures/ocr-broken-lines.docx")),
    });
    await seedDrafts(page, job, ["Bericht", "Das ist", "ein weiterer", "Test."], headers);
    await job.navigateToEditor(/Report/);
    await expect(page.getByText("another", { exact: true })).toBeVisible();

    let joins = 0;
    page.on("request", r => { if (isJoin(r, false)) joins++; });
    const dialog = page.getByRole("alertdialog");

    // A heading with body text: the check refuses, with the reason, and no
    // warning; the rows stay selected.
    await page.getByTestId("segment-select-1").click();
    await page.getByTestId("segment-select-2").click({ modifiers: ["Shift"] });
    let check = joinResponse(page, true);
    await page.getByTestId("segment-bulk-join").click();
    expect((await check).status()).toBe(400);
    await expect(page.getByText(/These paragraphs cannot be joined/)).toBeVisible();
    await expect(dialog).toHaveCount(0);
    await expect(page.getByTestId("segment-selected-count")).toHaveText("2 segments selected");
    // Leave the heading out: unselect both, then select 2 to 4 (a Shift+click
    // extends from the last plain click).
    await page.getByTestId("segment-select-1").click();
    await page.getByTestId("segment-select-2").click();
    await page.getByTestId("segment-select-2").click();
    await page.getByTestId("segment-select-4").click({ modifiers: ["Shift"] });
    await expect(page.getByTestId("segment-selected-count")).toHaveText("3 segments selected");

    // Cancel sends nothing.
    check = joinResponse(page, true);
    await page.getByTestId("segment-bulk-join").click();
    expect((await check).status()).toBe(200);
    await expect(dialog).toContainText("This joins two paragraphs into one in the translated file.");
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(dialog).toHaveCount(0);
    expect(joins).toBe(0);

    const join = joinResponse(page);
    await page.getByTestId("segment-bulk-join").click();
    await page.getByTestId("join-paragraphs-confirm").click();
    expect((await join).status()).toBe(200);
    await expect(page.getByText("This is another test.", { exact: true })).toBeVisible();

    const res = await page.request.get(`/api/files/${job.fileId}/export?lang=es`, { headers });
    expect(res.ok(), `export: ${res.status()}`).toBe(true);
    expect(docxParagraphs(await res.body())).toEqual(["Bericht", "Das ist ein weiterer Test."]);
  });

  test("undoes a join with Ctrl+Z, and again from History", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `ocr-undo-${Date.now()}.docx`,
      contentType: DOCX,
      content: fs.readFileSync(path.join(__dirname, "../fixtures/ocr-broken-lines.docx")),
    });
    await seedDrafts(page, job, ["Bericht", "Das ist", "ein weiterer", "Test."], headers);
    await job.navigateToEditor(/Report/);
    await expect(page.getByText("another", { exact: true })).toBeVisible();
    const joinTwoThree = async () => {
      await page.getByTestId("segment-select-2").click();
      await page.getByTestId("segment-select-3").click({ modifiers: ["Shift"] });
      const check = joinResponse(page, true);
      await page.getByTestId("segment-bulk-join").click();
      expect((await check).status()).toBe(200);
      const join = joinResponse(page);
      await page.getByTestId("join-paragraphs-confirm").click();
      expect((await join).status()).toBe(200);
      await expect(page.getByText("This is another", { exact: true })).toBeVisible();
    };
    const unjoin = () => page.waitForResponse(r => r.url().endsWith("/segments/unjoin") && r.request().method() === "POST");

    // Ctrl+Z in the joined row, before typing in it.
    await joinTwoThree();
    const editor = page.getByTestId("segment-editor").locator(".ProseMirror");
    await expect(editor).toBeFocused();
    let undone = unjoin();
    await page.keyboard.press("ControlOrMeta+z");
    expect((await undone).status()).toBe(200);
    await expect(page.getByText("another", { exact: true })).toBeVisible();
    await expect(page.getByTestId("segment-select-3")).toBeVisible();

    // History's newest row, the join, offers Undo join.
    await joinTwoThree();
    undone = unjoin();
    await page.getByTestId("segment-history-undo-join").click();
    expect((await undone).status()).toBe(200);
    await expect(page.getByText("another", { exact: true })).toBeVisible();

    const res = await page.request.get(`/api/files/${job.fileId}/export?lang=es`, { headers });
    expect(docxParagraphs(await res.body())).toEqual(["Bericht", "Das ist", "ein weiterer", "Test."]);

    // Once you type in the joined row, Ctrl+Z undoes the typing, not the join.
    await joinTwoThree();
    await expect(editor).toBeFocused();
    let unjoins = 0;
    page.on("request", r => { if (r.url().endsWith("/segments/unjoin")) unjoins++; });
    await page.keyboard.press("End");
    await page.keyboard.type("X");
    await expect(editor).toHaveText("Das ist ein weitererX");
    await page.keyboard.press("ControlOrMeta+z");
    await expect(editor).toHaveText("Das ist ein weiterer");
    expect(unjoins).toBe(0);
  });
});
