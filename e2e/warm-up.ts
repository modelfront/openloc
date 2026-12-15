import { chromium, type Browser, type Page } from "@playwright/test";

/** What `login()` waits for: the first page every spec opens has rendered. */
export const firstPageHeading = (page: Page) => page.getByRole("heading", { name: /projects/i });

// Long enough for a cold dev server on a loaded machine; a stack whose first
// page still does not render by then is broken, not cold.
const WARM_UP_DEADLINE_MS = 180_000;
// One load's wait. A load on a stack that has just started can also fail
// outright, and a fresh load, not a longer wait on the same page, tells
// whether that has passed.
const LOAD_TIMEOUT_MS = 30_000;
// Between failed loads, so a load that fails at once does not spin.
const RETRY_PAUSE_MS = 1_000;
// Failed loads shown in the log: the first and the last few.
const SHOWN_EACH_END = 3;

type Load = { renderedMs: number | null; refused: boolean; url: string; seen: string[] };

/**
 * Loads the first page in a fresh browser context, as each worker's first spec
 * does, until one load renders it.
 *
 * Open ports do not mean the stack can serve a page: the first page load is
 * where the backend answers its first app requests and, on the Vite dev server,
 * where Vite pre-bundles the dependencies and transforms the module graph. That one-time cost lands
 * here, on the setup clock, instead of in the 10 s of the first specs. A load
 * that failed is logged with what the page saw, so a slow start says why.
 */
export async function warmUpFirstPage(baseURL: string, storageState: string): Promise<void> {
  const started = Date.now();
  const missed: string[] = [];
  const browser = await chromium.launch();
  try {
    for (let n = 1; ; n++) {
      const left = WARM_UP_DEADLINE_MS - (Date.now() - started);
      if (left <= 0) {
        throw new Error(
          `global-setup: the first page (${baseURL}/) did not render within ${WARM_UP_DEADLINE_MS / 1000}s\n${shown(missed)}`,
        );
      }
      const load = await loadFirstPage(browser, baseURL, storageState, Math.min(left, LOAD_TIMEOUT_MS));
      if (load.renderedMs !== null) {
        if (missed.length) console.log(`  first page: ${missed.length} failed load(s) before it rendered\n${shown(missed)}`);
        console.log(`  first page rendered in ${load.renderedMs} ms (load ${n})`);
        return;
      }
      missed.push([`  load ${n}: not rendered, at ${load.url}`, ...load.seen.map((s) => `    ${s}`)].join("\n"));
      if (load.refused) {
        throw new Error(`global-setup: ${baseURL} refused the connection: is the dev server running?\n${shown(missed)}`);
      }
      await new Promise((resolve) => setTimeout(resolve, RETRY_PAUSE_MS));
    }
  } finally {
    await browser.close();
  }
}

function shown(missed: string[]): string {
  if (missed.length <= 2 * SHOWN_EACH_END) return missed.join("\n");
  const hidden = missed.length - 2 * SHOWN_EACH_END;
  return [...missed.slice(0, SHOWN_EACH_END), `  … ${hidden} more failed load(s) …`, ...missed.slice(-SHOWN_EACH_END)].join("\n");
}

async function loadFirstPage(browser: Browser, baseURL: string, storageState: string, timeout: number): Promise<Load> {
  const context = await browser.newContext({ baseURL, storageState });
  const page = await context.newPage();
  const seen: string[] = [];
  const t0 = Date.now();
  const note = (what: string) => seen.push(`${((Date.now() - t0) / 1000).toFixed(1)}s ${what.slice(0, 300)}`);
  const path = (url: string) => url.replace(/^[a-z]+:\/\/[^/]+/, "");
  page.on("console", (m) => { if (m.type() === "error") note(`console: ${m.text()}`); });
  page.on("pageerror", (e) => note(`page error: ${e.message}`));
  page.on("response", (r) => { if (r.status() >= 400) note(`${r.status()} ${r.statusText()} ${path(r.url())}`); });
  page.on("requestfailed", (r) => note(`request failed: ${path(r.url())} ${r.failure()?.errorText ?? ""}`));
  let renderedMs: number | null = null;
  let refused = false;
  try {
    await page.goto("/", { timeout });
    await firstPageHeading(page).waitFor({ timeout: Math.max(1, timeout - (Date.now() - t0)) });
    renderedMs = Date.now() - t0;
  } catch (e) {
    const message = String(e instanceof Error ? e.message : e);
    refused = message.includes("ERR_CONNECTION_REFUSED");
    note(message.split("\n")[0]);
  }
  const url = path(page.url());
  await context.close();
  return { renderedMs, refused, url, seen };
}
