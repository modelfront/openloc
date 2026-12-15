import { test, expect, type Page } from "@playwright/test";
import { login, createIsolatedCATJob, createTMViaAPI, importTMXViaAPI, deleteTMViaAPI, segmentEditor } from "./helpers";
import { setProjectTMsViaAPI, deleteProjectViaAPI } from "../journeys/helpers";
import { wordEnds } from "./word-ends";

// The open row's source is drawn again when a late answer lands: the TM match
// it is diffed against, the glossary terms it underlines. Words the user has
// selected there by then stay selected, so the Concordance button, Ctrl/Cmd+K
// and the term quick-add use what the user sees. Only a real browser moves a
// selection when the text under it is replaced, hence E2E.

const RUN = Date.now();
const TMX = `<?xml version="1.0" encoding="UTF-8"?>
<tmx version="1.4">
  <header creationtool="source-selection" datatype="plaintext" segtype="sentence" adminlang="en" srclang="en"/>
  <body>
    <tu><tuv xml:lang="en"><seg>Order 12 boxes before Monday.</seg></tuv><tuv xml:lang="es"><seg>Pida 12 cajas antes del lunes.</seg></tuv></tu>
  </body>
</tmx>`;

const TM_MATCHES = /\/api\/jobs\/\d+\/tm-matches/;
const selected = (page: Page) => page.evaluate(() => getSelection()?.toString() ?? "");
const nextFrame = (page: Page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => r(null))));

test.describe("Source selection in the open row", () => {
  // Each delete is registered right after its create; the project goes
  // first, as its TM assignment blocks deleting the TM.
  let cleanups: (() => Promise<void>)[] = [];

  test.afterEach(async () => {
    for (const fn of cleanups) await fn();
    cleanups = [];
  });

  test("a word selected before the TM match arrives stays selected and prefills Concordance", async ({ page }) => {
    // A job, a TM and an import before the editor opens.
    test.slow();
    await login(page);
    const job = await createIsolatedCATJob(page, {
      fileName: `source-selection-${RUN}.txt`,
      content: "Order 12 boxes before Friday.\n",
      targetLanguages: ["es"],
      onCreated: (projectId) => cleanups.push(() => deleteProjectViaAPI(page, projectId)),
    });
    const tmId = await createTMViaAPI(page, `Source selection TM ${RUN}`, { source: "en", targets: ["es"] });
    cleanups.push(() => deleteTMViaAPI(page, tmId));
    await importTMXViaAPI(page, tmId, TMX);
    await setProjectTMsViaAPI(page, job.projectId, [
      { tm_id: tmId, source_language: "en", target_language: "es", mode: "read_write", priority: 0 },
    ]);

    // The TM answer is held until the word is selected, as a slow network
    // answers after the user's double-click.
    let release!: () => void;
    const held = new Promise<void>((r) => { release = r; });
    await page.route(TM_MATCHES, async (route) => {
      await held;
      await route.continue();
    });

    await job.navigateToEditor(/Order 12 boxes/);
    const terms = page.waitForResponse((r) => r.url().includes("/api/terminology/lookup"));
    await page.locator('[data-segment-idx="0"]').getByText("Order 12 boxes before Friday.").click();
    await expect(segmentEditor(page)).toBeFocused();
    await terms;
    await nextFrame(page);

    const source = page.getByTestId("active-source-text");
    const { from } = await wordEnds(source, "boxes");
    await page.mouse.dblclick(from.x + 2, from.y);
    expect(await selected(page)).toBe("boxes");

    const matches = page.waitForResponse((r) => TM_MATCHES.test(r.url()));
    release();
    await matches;
    await expect(source.locator("span", { hasText: /^Fri(day)?$/ }), "the source marks what differs from the TM match").toBeVisible();
    await nextFrame(page);
    expect(await selected(page), "the selection survives the redraw").toBe("boxes");
    // Firefox sends selectionchange after the redraw; Chrome does not. Send
    // one, so the Concordance check covers both.
    await page.evaluate(() => document.dispatchEvent(new Event("selectionchange")));

    const search = page.waitForResponse((r) => r.url().includes("/api/tms/concordance") && r.status() === 200);
    await page.getByRole("button", { name: "Concordance", exact: true }).click();
    await search;
    await expect(page.getByRole("dialog").getByPlaceholder("Search TM and terminology...")).toHaveValue("boxes");
  });
});
