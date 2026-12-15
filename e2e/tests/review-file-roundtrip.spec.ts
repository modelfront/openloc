import { test, expect } from "@playwright/test";
import { login, createIsolatedCATJob } from "./helpers";
import { editReviewRow, readDocxPart, replaceDocxPart } from "../journeys/review-docx";

/**
 * The Word review file round trip, the way a project manager does it in the
 * CAT editor: download the review file, a reviewer edits it in Word with
 * Track Changes on, Update from file reads it back, the preview shows the change,
 * and Import applies it as confirmed under the reviewer's name.
 *
 * The API invariants (dry run writes nothing, re-import adds nothing twice,
 * locks, tenancy) live in J28 phase M and the Go tests. What only a browser
 * proves is that the menu item downloads a real file and that the picker,
 * the preview and its choices reach the server.
 */

const REVIEWER = "Anna Reviewer";
const NEW_TEXT = "Hola mundo, revisado";
const COMMENT = "Please keep it informal";

test.describe("Word review file round trip", () => {
  let job: Awaited<ReturnType<typeof createIsolatedCATJob>> | undefined;
  test.afterEach(async () => {
    await job?.cleanup().catch(() => {});
    job = undefined;
  });

  test("download from the editor, edit as Word would, preview, import as confirmed", async ({ page }) => {
    await login(page);
    job = await createIsolatedCATJob(page, {
      fileName: `review-rt-${Date.now()}.txt`,
      content: "Hello world\nSecond line",
    });
    const headers = { Authorization: `Bearer ${job.token}` };

    await job.navigateToEditor();

    // Download: one job in scope, so the bare .docx from the job route.
    await page.getByTestId("editor-download-btn").click();
    const [download] = await Promise.all([
      page.waitForEvent("download"),
      page.getByTestId("editor-download-review_docx").click(),
    ]);
    expect(download.suggestedFilename()).toMatch(/^review-rt-\d+_es_review\.docx$/);
    const chunks: Buffer[] = [];
    for await (const chunk of await download.createReadStream()) chunks.push(Buffer.from(chunk));
    const docx = Buffer.concat(chunks);

    // The reviewer types a translation for the first row with Track
    // Changes on, and leaves a note in the Comment column.
    const doc = readDocxPart(docx, "word/document.xml");
    const firstKey = doc.match(/w:val="openloc-seg:([^"]+)"/)?.[1];
    expect(firstKey, "the review file names each row's segment").toBeTruthy();
    const edited = replaceDocxPart(docx, "word/document.xml", editReviewRow(doc, firstKey!,
      `<w:p><w:ins w:id="9001" w:author="${REVIEWER}"><w:r><w:t>${NEW_TEXT}</w:t></w:r></w:ins></w:p>`,
      `<w:p><w:r><w:t>${COMMENT}</w:t></w:r></w:p>`));

    // Import file → a dry run → the preview.
    const dryRun = page.waitForResponse(r => r.url().includes(`/api/files/${job.fileId}/reimport?`) && r.url().includes("dry_run=true"));
    await page.getByTestId("import-file-input").setInputFiles({
      name: download.suggestedFilename(),
      mimeType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
      buffer: edited,
    });
    expect((await dryRun).status()).toBe(200);

    const preview = page.getByTestId("import-preview");
    await expect(preview.getByRole("heading", { name: "Update from review file" })).toBeVisible();
    await expect(preview.getByTestId("import-preview-summary")).toContainText("1 segment changed");
    await expect(preview.getByTestId("import-preview-change")).toContainText(NEW_TEXT);

    await preview.getByTestId("import-preview-status-confirmed").click();
    await preview.getByTestId("import-preview-reviewer").fill(REVIEWER);

    const apply = page.waitForResponse(r => r.url().includes(`/api/files/${job.fileId}/reimport?`) && !r.url().includes("dry_run"));
    await preview.getByTestId("import-preview-apply").click();
    const applied = await apply;
    expect(applied.status()).toBe(200);
    const query = new URL(applied.url()).searchParams;
    expect(query.get("confirm_changed"), "the Confirmed choice reaches the server").toBe("true");
    // A person's name goes in the form body, never in the URL; the comment's
    // author below shows it arrived (Playwright does not expose a body with a file).
    expect(query.has("reviewer")).toBe(false);
    await expect(preview).toBeHidden();
    await expect(page.getByText("Import applied: 1 segment updated, 1 comment added.")).toBeVisible();

    // The editor shows the reviewed text without a reload.
    await expect(page.getByText(NEW_TEXT)).toBeVisible();

    // Server state: the text is confirmed, and the comment is the reviewer's.
    const tRes = await page.request.get(`/api/files/${job.fileId}/translations?lang=es`, { headers });
    const translations = (await tRes.json()).data as { id: number; active_text: string | null; status: string }[];
    const reviewed = translations.find(t => t.active_text === NEW_TEXT);
    expect(reviewed, "the reviewed text is a segment's active text").toBeTruthy();
    expect(reviewed!.status).toBe("approved");
    const cRes = await page.request.get(`/api/translations/${reviewed!.id}/comments`, { headers });
    const comments = (await cRes.json()).data as { content: string; external_author: string | null }[];
    expect(comments).toEqual([expect.objectContaining({ content: COMMENT, external_author: REVIEWER })]);
  });
});
