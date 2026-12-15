import fs from "fs";
import path from "path";
import { test, expect, type Page } from "@playwright/test";
import { login, authHeaders, createIsolatedCATJob, seedDrafts, segmentRow, uploadFileViaAPI, deleteProjectForGood } from "./helpers";

// The document preview under the segment grid shows the file in its own
// layout: drafts in place, the open segment highlighted, typing shown live,
// and a click in the document opening that segment.

const row = segmentRow;
const frameOf = (page: Page) => page.frameLocator('[data-testid="document-preview-frame"]');
const HTML_DOC = "<html><body><h1>Welcome home</h1><p>Read the guide first.</p><p>Then call us.</p></body></html>";

test.describe("Document preview in the CAT editor", () => {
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

  async function openPreview(page: Page, jobId: number) {
    const loaded = page.waitForResponse(r => r.url().includes(`/api/jobs/${jobId}/preview`) && r.ok());
    await page.getByTestId("open-document-preview").click();
    await loaded;
  }

  test("shows drafts in place, follows the open segment, and opens a clicked one", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-${Date.now()}.html`,
      contentType: "text/html",
      content: HTML_DOC,
    });
    await seedDrafts(page, job, ["Bienvenue"]);
    await job.navigateToEditor(/Welcome home/);
    await openPreview(page, job.jobId);

    await expect(page.getByTestId("document-preview-frame")).toHaveAttribute("sandbox", "allow-same-origin");
    const frame = frameOf(page);
    await expect(frame.locator("h1")).toHaveText("Bienvenue");

    // A click in the document opens that segment and highlights it.
    await frame.getByText("Read the guide first.").click();
    await expect(page.getByTestId("active-source-text")).toHaveText("Read the guide first.");
    await expect(frame.locator(".ol-active")).toHaveText("Read the guide first.");

    // Typing shows in the document while the draft save is held back, so
    // only the live text can put it there.
    let releaseSave = () => {};
    const saveHeld = new Promise<void>(resolve => { releaseSave = resolve; });
    await page.route("**/api/files/*/translations/*/draft", async route => {
      await saveHeld;
      await route.continue();
    });
    await page.locator('[data-testid="segment-editor"] .ProseMirror').pressSequentially("Lisez le guide.");
    await expect(frame.locator(".ol-active")).toHaveText("Lisez le guide.");
    releaseSave();

    // Opening another segment in the grid moves the highlight.
    await row(page, 2).locator("[data-translation-cell]").click();
    await expect(page.getByTestId("active-source-text")).toHaveText("Then call us.");
    await expect(frame.locator(".ol-active")).toHaveText("Then call us.");
    await expect(frame.locator("p").first()).toHaveText("Lisez le guide.");
  });

  test("a click in the document on a segment far above the grid's view brings its row clear of the column header", async ({ page }) => {
    const lines = Array.from({ length: 40 }, (_, i) => `segment ${String(i + 1).padStart(2, "0")}`);
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-far-${Date.now()}.txt`,
      content: lines.join("\n") + "\n",
    });
    await job.navigateToEditor(/segment 01/);
    await openPreview(page, job.jobId);
    const header = page.getByTestId("segment-grid-header");
    await header.evaluate(el => { el.parentElement!.scrollTop = el.parentElement!.scrollHeight });
    await expect(row(page, 39)).toBeInViewport();

    await frameOf(page).getByText("segment 01").click();
    const active = page.locator("[data-active]");
    await expect(active).toContainText("segment 01");
    await expect.poll(async () => {
      const h = await header.boundingBox();
      const r = await active.boundingBox();
      return h && r ? Math.round(r.y - (h.y + h.height)) : -1;
    }).toBeGreaterThanOrEqual(0);
  });

  // An MDX page's `&nbsp;` is a tag in the editor; the opened segment's text
  // still matches what the preview shows, so its link stays a link.
  test("an MDX page renders, and opening a segment with a link and an entity keeps the link", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-${Date.now()}.mdx`,
      contentType: "text/markdown",
      content: "---\ntitle: Page title\n---\n\nimport Card from './Card'\n\n# Welcome home\n\nRead the <a href=\"/guide\">quality&nbsp;guide</a> first.\n\n<Card title=\"Card text\" />\n",
    });
    await job.navigateToEditor(/Welcome home/);
    await openPreview(page, job.jobId);
    const frame = frameOf(page);
    await expect(frame.locator(".mdx-meta-title")).toHaveText("Page title");
    await expect(frame.locator(".mdx-component")).toHaveText("Card text");

    await frame.locator("a").click();
    await expect(page.getByTestId("active-source-text")).toContainText("Read the");
    await expect(frame.locator(".ol-active").first()).toBeVisible();
    await expect(frame.locator("a")).toHaveText("quality guide");
  });

  test("the pane's controls leave the open segment open; Original shows the source text", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-side-${Date.now()}.html`,
      contentType: "text/html",
      content: HTML_DOC,
    });
    await seedDrafts(page, job, ["Bienvenue"]);
    await job.navigateToEditor(/Welcome home/);
    await openPreview(page, job.jobId);
    const frame = frameOf(page);
    await expect(frame.locator("h1")).toHaveText("Bienvenue");

    await row(page, 0).locator("[data-translation-cell]").click();
    await expect(page.getByTestId("segment-editor")).toBeVisible();

    // A click on the pane's header, outside any button, keeps it open.
    await page.getByTestId("document-preview").getByText("Preview", { exact: true }).click();
    await expect(page.getByTestId("segment-editor")).toBeVisible();

    const source = page.waitForResponse(r => r.url().includes(`/api/jobs/${job.jobId}/preview?side=source`) && r.ok());
    await page.getByTestId("preview-side-source").click();
    await source;
    await expect(frame.locator("h1")).toHaveText("Welcome home");
    await expect(page.getByTestId("segment-editor")).toBeVisible();
  });

  test("a Word file renders in its layout, highlighted and clickable", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-${Date.now()}.docx`,
      contentType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
      content: fs.readFileSync(path.join(__dirname, "../fixtures/preview-sample.docx")),
    });
    await job.navigateToEditor(/Welcome to OpenLoc/);
    await openPreview(page, job.jobId);
    const frame = frameOf(page);
    await expect(frame.getByText("Welcome to OpenLoc")).toBeVisible();

    await row(page, 2).locator("[data-translation-cell]").click();
    const active = frame.locator(".ol-active").first();
    await expect(active).toContainText("Translation");
    // The highlight's own style sheet survives the Word renderer.
    expect(await active.evaluate(el => getComputedStyle(el).backgroundColor)).not.toBe("rgba(0, 0, 0, 0)");

    await frame.getByText("Welcome to OpenLoc").click();
    await expect(page.getByTestId("active-source-text")).toHaveText("Welcome to OpenLoc");
  });

  test("an Excel sheet renders as a grid whose cells open their segment", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-${Date.now()}.xlsx`,
      contentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
      content: fs.readFileSync(path.join(__dirname, "../fixtures/journey-bilingual.xlsx")),
    });
    await job.navigateToEditor(/Hello world/);
    await openPreview(page, job.jobId);
    const frame = frameOf(page);
    await expect(frame.locator("td[data-seg]")).toHaveCount(3);

    await row(page, 0).locator("[data-translation-cell]").click();
    await expect(frame.locator("td.ol-active")).toHaveText("Hola mundo");

    await frame.locator("td[data-seg]", { hasText: "Gracias" }).click();
    await expect(page.getByTestId("active-source-text")).toHaveText("Thank you");
  });

  test("the pane opens at the height its tab is dragged to, resizes, and resets", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-resize-${Date.now()}.html`,
      contentType: "text/html",
      content: HTML_DOC,
    });
    // Tall enough for the standard height above the grid's minimum.
    await page.setViewportSize({ width: 1280, height: 1000 });
    await job.navigateToEditor(/Welcome home/);
    const pane = page.getByTestId("document-preview");
    const height = async () => Math.round((await pane.boundingBox())!.height);

    // Dragging the closed tab up pulls the pane out at about the drag distance.
    const tab = (await page.getByTestId("open-document-preview").boundingBox())!;
    const x = tab.x + tab.width / 2;
    await page.mouse.move(x, tab.y + tab.height / 2);
    await page.mouse.down();
    await page.mouse.move(x, tab.y + tab.height / 2 - 200, { steps: 8 });
    await page.mouse.up();
    await expect(pane).toBeVisible();
    await expect.poll(height).toBeGreaterThan(160);
    await expect.poll(height).toBeLessThan(240);
    const opened = await height();

    // Dragging its handle up makes it taller, and the height is kept.
    const hb = (await page.getByTestId("resize-document-preview").boundingBox())!;
    await page.mouse.move(x, hb.y + hb.height / 2);
    await page.mouse.down();
    await page.mouse.move(x, hb.y + hb.height / 2 - 100, { steps: 8 });
    await page.mouse.up();
    await expect.poll(height).toBeGreaterThan(opened + 60);
    const stored = Number(await page.evaluate(() => localStorage.getItem("cat-preview-height")));
    expect(Math.abs(stored - (await height()))).toBeLessThanOrEqual(2);

    // A double-click restores the default height.
    await page.getByTestId("resize-document-preview").dblclick();
    await expect.poll(height).toBe(320);
  });

  test("in a short window the pane leaves segment rows in view, in both editors, and a tall one gives its height back", async ({ page }) => {
    const stamp = Date.now();
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-short-${stamp}.html`,
      contentType: "text/html",
      content: HTML_DOC,
    });
    await uploadFileViaAPI(page, job.projectId, `preview-short-${stamp}.txt`, "Second file line.");
    const jobsRes = await page.request.get(`/api/projects/${job.projectId}/jobs`, { headers: await authHeaders(page) });
    const jobIds = ((await jobsRes.json()).data as { id: number }[]).map(j => j.id);

    // The pane open at a height chosen in a tall window.
    await page.addInitScript(() => {
      localStorage.setItem("cat-preview-height", "900");
      localStorage.setItem("cat-preview-open", "true");
    });
    await page.setViewportSize({ width: 1280, height: 720 });
    const pane = page.getByTestId("document-preview");
    const height = async () => Math.round((await pane.boundingBox())!.height);
    // The first segment row shows, whole, above the pane.
    const rowAbovePane = async () => {
      await expect(row(page, 0)).toBeInViewport({ ratio: 1 });
      const r = (await row(page, 0).boundingBox())!;
      expect(r.y + r.height).toBeLessThanOrEqual((await pane.boundingBox())!.y);
    };

    await job.navigateToEditor(/Welcome home/);
    await expect(pane).toBeVisible();
    await rowAbovePane();

    await page.goto(`/projects/${job.projectId}/edit?jobs=${jobIds.join(",")}`);
    await expect(page.getByTestId("scope-file-count")).toHaveText("2 files", { timeout: 30_000 });
    await expect(pane).toBeVisible();
    await rowAbovePane();

    await page.setViewportSize({ width: 1280, height: 1500 });
    await expect.poll(height).toBe(900);
    expect(await page.evaluate(() => localStorage.getItem("cat-preview-height"))).toBe("900");
  });

  test("pops out into a window that follows the editor", async ({ page }) => {
    // The pop-up window path: Playwright cannot drive Chrome's always-on-top
    // window, which shows the same page in a frame.
    await page.addInitScript(() => { delete (window as { documentPictureInPicture?: unknown }).documentPictureInPicture; });
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-popout-${Date.now()}.html`,
      contentType: "text/html",
      content: "<html><body><h1>Welcome home</h1><p>Read the guide first.</p></body></html>",
    });
    await job.navigateToEditor(/Welcome home/);
    await page.getByTestId("open-document-preview").click();
    await expect(page.getByTestId("document-preview-frame")).toBeVisible();

    const [popup] = await Promise.all([
      page.context().waitForEvent("page"),
      page.getByTestId("preview-pop-out").click(),
    ]);
    await expect(page.getByTestId("document-preview")).toHaveCount(0);
    await expect(popup).toHaveURL(new RegExp(`/projects/${job.projectId}/jobs/${job.jobId}/preview$`));
    const frame = popup.frameLocator('[data-testid="document-preview-frame"]');
    await expect(frame.locator("h1")).toHaveText("Welcome home");

    // The editor's open segment is highlighted in the window.
    await row(page, 0).locator("[data-translation-cell]").click();
    await expect(frame.locator(".ol-active")).toHaveText("Welcome home");

    // A click in the window opens the segment in the editor.
    await frame.getByText("Read the guide first.").click();
    await expect(page.getByTestId("active-source-text")).toHaveText("Read the guide first.");
    await popup.close();
  });

  test("a PowerPoint deck renders as slides whose text opens its segment", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-${Date.now()}.pptx`,
      contentType: "application/vnd.openxmlformats-officedocument.presentationml.presentation",
      content: fs.readFileSync(path.join(__dirname, "../fixtures/journey-deck.pptx")),
    });
    await job.navigateToEditor(/Quarterly results/);
    await openPreview(page, job.jobId);
    const frame = frameOf(page);
    await expect(frame.locator(".slide").first()).toBeVisible();
    await expect(frame.getByText("Slide 3 (hidden)")).toBeVisible();

    await row(page, 0).locator("[data-translation-cell]").click();
    await expect(frame.locator(".ol-active")).toHaveText("Quarterly results");
    await frame.getByText("Mention the new office.").click();
    await expect(page.getByTestId("active-source-text")).toHaveText("Mention the new office.");
  });

  test("an SVG drawing renders, its open text has a halo, and a click on a line opens its segment", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-${Date.now()}.svg`,
      contentType: "image/svg+xml",
      content: fs.readFileSync(path.join(__dirname, "../fixtures/journey-artwork.svg")),
    });
    await job.navigateToEditor(/Window sticker/);
    await openPreview(page, job.jobId);
    const frame = frameOf(page);
    await expect(frame.locator("svg").first()).toBeVisible();

    await row(page, 1).locator("[data-translation-cell]").click();
    const active = frame.locator("tspan.ol-active");
    await expect(active).toHaveText("Energy saving window");
    expect(await active.evaluate(el => getComputedStyle(el).paintOrder), "the halo is drawn under the letters").toContain("stroke");
    await frame.getByText("inside the house.").click();
    await expect(page.getByTestId("active-source-text")).toContainText("The frame keeps the warmth");
  });

  // As InDesign does with overset text, a frame whose translation does not
  // fit is marked and cut where it ends, also while its segment is open.
  test("an InDesign frame whose translation does not fit is marked and cut, also while open", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-${Date.now()}.idml`,
      contentType: "application/vnd.adobe.indesign-idml-package",
      content: fs.readFileSync(path.join(__dirname, "../fixtures/preview-frames.idml")),
    });
    await job.navigateToEditor(/Short heading/);
    await openPreview(page, job.jobId);
    const frame = frameOf(page);
    await expect(frame.getByText("Body text under the heading.")).toBeVisible();
    await expect(frame.locator(".bx.ol-overset")).toHaveCount(0);

    await row(page, 0).locator("[data-translation-cell]").click();
    await page.locator('[data-testid="segment-editor"] .ProseMirror')
      .pressSequentially("Un encabezado mucho más largo, que ocupa varias líneas y no cabe en su marco");
    const heading = frame.locator(".bx", { hasText: "Un encabezado" });
    const text = heading.locator(".tx");
    // The heading frame holds one line: the lines after it are hidden, a real
    // share of the text box at its bottom, while its segment is open and after.
    const cut = async () => {
      await expect(heading).toHaveClass(/\bol-overset\b/);
      const hidden = await text.evaluate(el => parseFloat((el as HTMLElement).style.getPropertyValue("--ol-cut")));
      expect(hidden, "a share of the text box is hidden").toBeGreaterThan(0);
      expect(hidden).toBeLessThan(100);
      expect(await text.evaluate(el => getComputedStyle(el).clipPath), "the hidden share is clipped").toMatch(/^inset\(/);
    };
    await cut();

    await row(page, 1).locator("[data-translation-cell]").click();
    await cut();
    await expect(frame.locator(".bx", { hasText: "Body text" })).not.toHaveClass(/\bol-overset\b/);
  });

  // The Markdown Default protects {{ … }}; the live draft keeps that code
  // while typing, as the editor shows it as a tag and the document as text.
  test("typing keeps the code a tag pattern protects in the live draft", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-pattern-${Date.now()}.md`,
      contentType: "text/markdown",
      content: "# Greeting\n\nHello {{ name }} today.\n",
    });
    await job.navigateToEditor(/Greeting/);
    await openPreview(page, job.jobId);
    const frame = frameOf(page);

    await row(page, 1).locator("[data-translation-cell]").click();
    await page.keyboard.press("ControlOrMeta+Shift+s");
    await expect(page.locator('[data-testid="segment-editor"] .xliff-tag[data-ctype="x-pattern"]')).toBeVisible();
    await page.locator('[data-testid="segment-editor"] .ProseMirror').press("End");
    await page.locator('[data-testid="segment-editor"] .ProseMirror').pressSequentially(" now");
    await expect(frame.locator("p")).toHaveText("Hello {{ name }} today. now");

    // Deleting the tag alone leaves the plain text as it was; the preview
    // still drops its code.
    // The draft can wrap onto two lines, and Home goes to the start of the
    // line, not of the text: step back from the end, which wrapping leaves put.
    const editor = page.locator('[data-testid="segment-editor"] .ProseMirror')
    await editor.press("End");
    for (let i = 0; i < " today. now".length; i++) await editor.press("ArrowLeft");
    await editor.press("Backspace");
    await expect(page.locator('[data-testid="segment-editor"] .xliff-tag[data-ctype="x-pattern"]')).toHaveCount(0);
    await expect(frame.locator("p")).toHaveText("Hello today. now");
  });

  test("a file type without a preview still has the tab, which says so", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-${Date.now()}.xml`,
      contentType: "application/xml",
      content: `<?xml version="1.0"?><messages><message>Hello again</message></messages>`,
    });
    let asked = false;
    page.on("request", r => { if (r.url().includes(`/api/jobs/${job.jobId}/preview`)) asked = true; });
    await job.navigateToEditor(/Hello again/);
    await page.getByTestId("open-document-preview").click();
    await expect(page.getByTestId("document-preview")).toContainText("Preview is not supported for this file type.");
    await expect(page.getByTestId("preview-pop-out")).toHaveCount(0);
    expect(asked).toBe(false);
  });

  test("the multi-file editor previews the file of the open row", async ({ page }) => {
    const stamp = Date.now();
    const a = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `preview-mf-a-${stamp}.html`,
      contentType: "text/html",
      content: "<html><body><h1>Alpha heading</h1></body></html>",
    });
    await uploadFileViaAPI(page, a.projectId, `preview-mf-b-${stamp}.txt`, "Beta line.");
    await uploadFileViaAPI(page, a.projectId, `preview-mf-c-${stamp}.xml`, `<?xml version="1.0"?><m>Gamma text</m>`, "application/xml");
    const jobsRes = await page.request.get(`/api/projects/${a.projectId}/jobs`, { headers: await authHeaders(page) });
    const jobs = ((await jobsRes.json()).data as { id: number; file_name: string }[]);
    const jobOf = (suffix: string) => jobs.find(j => j.file_name.endsWith(suffix))!.id;
    const [jobA, jobB, jobC] = [jobOf(".html"), jobOf(".txt"), jobOf(".xml")];

    await page.goto(`/projects/${a.projectId}/edit?jobs=${jobA},${jobB},${jobC}`);
    await expect(page.getByTestId("scope-file-count")).toHaveText("3 files", { timeout: 30_000 });
    const loadedA = page.waitForResponse(r => r.url().includes(`/api/jobs/${jobA}/preview`) && r.ok());
    await page.getByTestId("open-document-preview").click();
    await loadedA;
    const frame = frameOf(page);
    await expect(frame.locator("h1")).toHaveText("Alpha heading");

    // Opening a row of the text file shows that file, its segment highlighted.
    const loadedB = page.waitForResponse(r => r.url().includes(`/api/jobs/${jobB}/preview`) && r.ok());
    await page.locator('[data-segment-idx]', { hasText: "Beta line." }).locator("[data-translation-cell]").click();
    await loadedB;
    await expect(frame.locator(".ol-active")).toHaveText("Beta line.");

    // Back on the HTML file's row the pane shows that file again; a row of a
    // file type without a preview says so.
    await page.locator('[data-segment-idx]', { hasText: "Alpha heading" }).locator("[data-translation-cell]").click();
    await expect(frame.locator("h1")).toHaveText("Alpha heading");
    await page.locator('[data-segment-idx]', { hasText: "Gamma text" }).locator("[data-translation-cell]").click();
    await expect(page.getByTestId("document-preview")).toContainText("Preview is not supported for this file type.");
  });
});
