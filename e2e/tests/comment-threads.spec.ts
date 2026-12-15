import { test, expect } from "@playwright/test";
import { authHeaders, createIsolatedCATJob, login, seedDrafts, segmentEditor } from "./helpers";

// Comment threads in the CAT editor: a comment on selected source words with
// an @mention, a reply, resolve and reopen, and the grid's comment mark that
// counts open threads only.
test.describe("Comment threads", () => {
  let job: Awaited<ReturnType<typeof createIsolatedCATJob>> | null = null;

  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test.afterEach(async () => {
    await job?.cleanup().catch(() => {});
    job = null;
  });

  test("comment on selected words with a mention, reply, resolve and reopen", async ({ page }) => {
    test.setTimeout(60_000);
    job = await createIsolatedCATJob(page, {
      fileName: `comment-threads-${Date.now()}.txt`,
      content: "Press the green button.\nSecond sentence here.",
    });
    await job.navigateToEditor(/Press the green button/);

    const rows = page.locator("[data-translation-cell]");
    await rows.first().click();
    await expect(segmentEditor(page).first()).toBeVisible({ timeout: 5000 });

    // Select "green" in the open segment's source.
    await page.evaluate(() => {
      const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
      for (let n = walker.nextNode(); n; n = walker.nextNode()) {
        const at = n.textContent?.indexOf("green") ?? -1;
        if (at >= 0 && !n.parentElement?.closest(".ProseMirror, [data-testid='editor-sidebar']")) {
          const range = document.createRange();
          range.setStart(n, at);
          range.setEnd(n, at + 5);
          document.getSelection()?.removeAllRanges();
          document.getSelection()?.addRange(range);
          return;
        }
      }
      throw new Error("source word not found");
    });
    await page.getByTestId("comment-on-selection").click();
    await expect(page.getByTestId("comment-pending-anchor")).toHaveText(/On the source: “green”/);

    // Mention the first person the list offers.
    const input = page.getByTestId("comment-input");
    await input.click();
    await page.keyboard.type("Is this the right shade? @");
    const option = page.getByTestId("mention-option").first();
    await expect(option).toBeVisible();
    const mentioned = (await option.innerText()).trim();
    // A real click: the pick empties the list under the pointer, and the
    // segment and the comment box must stay as they were.
    await option.click();
    await expect(input.locator("[data-mention]")).toHaveText(`@${mentioned}`);
    await expect(input).toBeFocused();
    await expect(page.getByTestId("segment-editor")).toHaveCount(1);

    const created = page.waitForResponse(
      (r) => r.url().includes("/comments") && r.request().method() === "POST" && r.status() === 201,
    );
    await page.getByTestId("comment-add").click();
    const root = (await (await created).json()).data;
    expect(root.anchor_side).toBe("source");
    expect(root.anchor_quote).toBe("green");
    expect(root.content).toMatch(/^Is this the right shade\? @\[user:\d+\]$/);

    const thread = page.getByTestId("comment-thread");
    await expect(thread).toHaveCount(1);
    await expect(thread.getByTestId("comment-anchor")).toHaveText(/“green”/);
    await expect(thread.getByTestId("comment-mention")).toHaveText(`@${mentioned}`);
    const indicator = page.getByTestId("segment-comment-indicator");
    await expect(indicator).toHaveAttribute("data-comment-count", "1");

    // A reply joins the thread and is not counted as a second thread.
    await thread.getByTestId("comment-reply").click();
    await thread.getByTestId("comment-reply-input").click();
    await page.keyboard.type("Yes, brand colour.");
    const replied = page.waitForResponse(
      (r) => r.url().includes("/comments") && r.request().method() === "POST" && r.status() === 201,
    );
    await thread.getByTestId("comment-reply-add").click();
    expect((await (await replied).json()).data.parent_id).toBe(root.id);
    await expect(thread.getByText("Yes, brand colour.")).toBeVisible();
    await expect(indicator).toHaveAttribute("data-comment-count", "1");

    // Resolve: the thread leaves the open list and the grid mark goes away.
    const resolved = page.waitForResponse((r) => r.url().endsWith(`/comments/${root.id}/resolve`) && r.status() === 204);
    await thread.getByTestId("comment-resolve").click();
    await resolved;
    await expect(page.getByTestId("comment-thread")).toHaveCount(0);
    await expect(indicator).toHaveCount(0, { timeout: 5000 });

    // Reopen from the resolved list: both come back.
    await page.getByTestId("comment-show-resolved").click();
    const reopened = page.waitForResponse((r) => r.url().endsWith(`/comments/${root.id}/reopen`) && r.status() === 204);
    await page.getByTestId("comment-reopen").click();
    await reopened;
    await expect(page.locator('[data-testid="comment-thread"]:not([data-resolved])')).toHaveCount(1);
    await expect(indicator).toHaveAttribute("data-comment-count", "1", { timeout: 5000 });

    // The @ list of a reply box, which sits inside the scrolling thread list,
    // is not cut off by that list's edge.
    const open = page.locator('[data-testid="comment-thread"]:not([data-resolved])')
    await open.getByTestId("comment-reply").click();
    await open.getByTestId("comment-reply-input").click();
    await page.keyboard.type("@");
    await expect(page.getByTestId("mention-option").first()).toBeInViewport({ ratio: 1 });
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    await expect(open.getByTestId("comment-reply-input")).toHaveCount(0);

    // The server agrees: one open thread with its reply.
    const list = await page.request.get(`/api/translations/${root.translation_id}/comments`, { headers: await authHeaders(page) });
    const comments = (await list.json()).data as { id: number; parent_id: number | null; resolved_at: string | null }[];
    expect(comments.map((c) => [c.parent_id, c.resolved_at])).toEqual([[null, null], [root.id, null]]);
  });

  test("a link to a reply scrolls the Resources panel to that reply", async ({ page }) => {
    test.setTimeout(60_000);
    job = await createIsolatedCATJob(page, {
      fileName: `comment-link-${Date.now()}.txt`,
      content: Array.from({ length: 40 }, (_, i) => `Sentence number ${i + 1}.`).join("\n"),
    });
    const headers = await authHeaders(page);
    // A segment far down the grid: the grid scrolls to it while the panel
    // scrolls to the reply.
    const tr = (await seedDrafts(page, job, Array.from({ length: 40 }, (_, i) => `Satz Nummer ${i + 1}.`)))[30];
    const post = async (content: string, parent_id?: number): Promise<number> => {
      const res = await page.request.post(`/api/translations/${tr.id}/comments`, { headers, data: { content, parent_id } });
      expect(res.status(), `post comment: ${await res.text()}`).toBe(201);
      return (await res.json()).data.id;
    };
    // A thread taller than the thread list, so its last reply starts out of view.
    const root = await post("Is this the right shade?");
    let last = root;
    for (let i = 1; i <= 8; i++) last = await post(`Reply ${i}\nwith a second line`, root);

    await page.goto(`/projects/${job.projectId}/jobs/${job.jobId}/edit?seg=${tr.segment_id}&comment=${last}`);
    await expect(segmentEditor(page).first()).toBeVisible();
    await expect(page.locator(`[data-comment-id="${last}"]`)).toBeInViewport({ ratio: 1 });
    // The link is used up; the segment stays open.
    await expect(page).toHaveURL(new RegExp(`[?]seg=${tr.segment_id}$`));
  });
});
