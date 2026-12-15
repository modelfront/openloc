import { test, expect, type Page } from "@playwright/test";
import { login, authHeaders, createIsolatedCATJob, segmentEditor, segmentRow, waitForAppFont, deleteProjectForGood } from "./helpers";

// An Arabic translation in the CAT editor runs right to left. Its alignment,
// the tag chips' own direction and the empty editor's placeholder come from
// CSS, and the arrow keys from the browser's caret, which only a real browser
// applies, hence E2E.

const xliff = `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
<file source-language="en" target-language="ar" datatype="plaintext" original="rtl"><body>
<trans-unit id="1"><source>Welcome</source><target>مرحبا</target></trans-unit>
<trans-unit id="2"><source>New messages: <ph id="1">{count}</ph></source><target>رسائل جديدة: <ph id="1">{count}</ph></target></trans-unit>
<trans-unit id="3"><source>Sign out</source></trans-unit>
</body></file></xliff>`;

/** The open editor's caret: collapsed or not, and how many chips sit before it. */
function caret(page: Page) {
  return segmentEditor(page).evaluate(el => {
    const sel = getSelection()!;
    const r = document.createRange();
    r.selectNodeContents(el);
    r.setEnd(sel.focusNode!, sel.focusOffset);
    return { collapsed: sel.isCollapsed, chipsBefore: r.cloneContents().querySelectorAll(".xliff-tag").length };
  });
}

test.describe("Right-to-left translation in the CAT editor", () => {
  let projectIds: number[] = [];
  let headers: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    await login(page);
    headers = await authHeaders(page);
  });

  test.afterEach(async ({ request }) => {
    for (const id of projectIds) await deleteProjectForGood(request, id, headers);
    projectIds = [];
  });

  test("an Arabic translation sits at the right edge, its tags read left to right, and the arrow keys move through them", async ({ page }) => {
    test.setTimeout(30_000);
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `rtl-${Date.now()}.xlf`,
      contentType: "application/xliff+xml",
      content: xliff,
      targetLanguages: ["ar"],
      qaProfile: null,
    });
    await job.navigateToEditor(/Welcome/);
    // Every position below depends on the font.
    await waitForAppFont(page);

    // A short closed translation ends at the right edge of its box.
    const box = segmentRow(page, 0).getByTestId("segment-target-box");
    await expect(box).toHaveText("مرحبا");
    const edges = await box.evaluate(el => {
      const r = document.createRange();
      r.selectNodeContents(document.createTreeWalker(el, NodeFilter.SHOW_TEXT).nextNode()!);
      const text = r.getBoundingClientRect();
      const outer = el.getBoundingClientRect();
      const style = getComputedStyle(el);
      return {
        right: outer.right - parseFloat(style.paddingRight) - parseFloat(style.borderRightWidth) - text.right,
        left: text.left - outer.left,
      };
    });
    expect(edges.right, "gap between the text and the box's right edge").toBeLessThan(2);
    expect(edges.left, "the text keeps away from the left edge").toBeGreaterThan(40);

    // A tag chip inside the right-to-left text keeps its own left-to-right
    // label: as drawn, its first character sits left of its last.
    const chip = segmentRow(page, 1).getByTestId("segment-target-box").locator(".xliff-tag");
    await expect(chip).toHaveText("{count}");
    const label = await chip.evaluate(el => {
      const texts: Text[] = [];
      const w = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
      for (let n = w.nextNode(); n; n = w.nextNode()) if (n.textContent) texts.push(n as Text);
      const charLeft = (node: Text, i: number) => {
        const r = document.createRange();
        r.setStart(node, i);
        r.setEnd(node, i + 1);
        return r.getBoundingClientRect().left;
      };
      const last = texts[texts.length - 1];
      return { first: charLeft(texts[0], 0), last: charLeft(last, last.length - 1) };
    });
    expect(label.first, "the label's first character is drawn left of its last").toBeLessThan(label.last);

    // An empty translation opens with its placeholder at the start edge, the
    // right one in Arabic.
    await segmentRow(page, 2).getByTestId("segment-target-box").click();
    await expect(segmentEditor(page)).toBeFocused();
    const placeholder = segmentEditor(page).locator("p.is-editor-empty");
    await expect(placeholder).toHaveAttribute("data-placeholder", "Click to translate");
    expect(await placeholder.evaluate(el => getComputedStyle(el, "::before").float)).toBe("inline-start");

    // With the caret after the closing tag, ArrowLeft moves on toward the end
    // and leaves the tag alone; ArrowRight selects it, and ArrowRight again
    // puts the caret before it.
    await segmentRow(page, 1).getByTestId("segment-target-box").click();
    await expect(segmentEditor(page)).toBeFocused();
    // The caret at the end, through TipTap: Playwright's End scrolls on macOS.
    await segmentEditor(page).evaluate(el => {
      const editor = (el as HTMLElement & { editor: { state: { doc: { content: { size: number } } }; commands: { setTextSelection(pos: number): boolean } } }).editor;
      editor.commands.setTextSelection(editor.state.doc.content.size - 1);
    });
    const selectedChip = segmentEditor(page).locator(".xliff-tag.ProseMirror-selectednode");
    expect(await caret(page)).toEqual({ collapsed: true, chipsBefore: 1 });

    await page.keyboard.press("ArrowLeft");
    await expect(selectedChip).toHaveCount(0);
    expect(await caret(page)).toEqual({ collapsed: true, chipsBefore: 1 });

    await page.keyboard.press("ArrowRight");
    await expect(selectedChip).toHaveCount(1);

    await page.keyboard.press("ArrowRight");
    await expect(selectedChip).toHaveCount(0);
    expect(await caret(page)).toEqual({ collapsed: true, chipsBefore: 0 });
  });
});
