import { test, expect } from "@playwright/test";
import { login, authHeaders, createIsolatedCATJob, seedDrafts, waitForAppFont, deleteProjectForGood } from "./helpers";

// A line break in a segment's source or translation shows as a line break in
// the grid, in a closed row as in the open one: innerText follows the CSS, so
// it reads what the user sees. A closed translation keeps its spaces too, so
// opening the row does not move the text.

test.describe("Line breaks and spaces in the CAT editor grid", () => {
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

  test("source and translation keep their line breaks in closed and open rows", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `line-breaks-${Date.now()}.json`,
      contentType: "application/json",
      content: JSON.stringify({ greeting: "Hello there\nGeneral" }),
    });
    await seedDrafts(page, job, ["Eins\n\nZwei"]);
    await job.navigateToEditor(/Hello there/);

    const targetCell = page.locator("[data-translation-cell]").first();
    const sourceCell = targetCell.locator("..").locator(":scope > div").nth(1);
    const shown = (cell: import("@playwright/test").Locator) => cell.evaluate(el => (el as HTMLElement).innerText.trim());

    expect(await shown(sourceCell), "closed row source").toBe("Hello there\nGeneral");
    expect(await shown(targetCell), "closed row translation").toBe("Eins\n\nZwei");

    await targetCell.click();
    await expect(page.getByTestId("active-source-text")).toBeVisible();
    expect(await shown(page.getByTestId("active-source-text")), "open row source").toBe("Hello there\nGeneral");
  });

  test("a closed translation keeps its spaces, so opening the row does not move the text", async ({ page }) => {
    const translation = "mide   8 km   ";
    const job = await createIsolatedCATJob(page, {
      onCreated: id => projectIds.push(id),
      fileName: `spaces-${Date.now()}.json`,
      contentType: "application/json",
      content: JSON.stringify({ trail: "The trail is 5 miles long." }),
    });
    await seedDrafts(page, job, [translation]);
    await job.navigateToEditor(/The trail is/);

    // Where "8" starts and where the text after it ends, trailing spaces
    // included, on screen.
    const place = (box: import("@playwright/test").Locator) => box.evaluate(el => {
      const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
      let node: Text | null = null;
      while (walker.nextNode()) {
        if ((walker.currentNode as Text).data.includes("8")) node = walker.currentNode as Text;
      }
      if (!node) throw new Error(`no "8" in ${el.textContent}`);
      const rest = document.createRange();
      rest.setStart(node, node.data.indexOf("8"));
      rest.setEnd(node, node.data.length);
      const { left, right } = rest.getBoundingClientRect();
      return { digit: Math.round(left), end: Math.round(right) };
    });

    // Every position below depends on the font.
    await waitForAppFont(page);
    const closed = page.getByTestId("segment-target-box").first();
    expect.soft(await closed.evaluate(el => (el as HTMLElement).innerText), "closed row translation").toBe(translation);
    const before = await place(closed);

    await closed.click();
    const editor = page.locator(".segment-editor .ProseMirror").first();
    await expect(editor).toBeVisible();
    await expect.poll(() => place(editor), { message: "where the text sits once the row opens" }).toEqual(before);
  });
});
