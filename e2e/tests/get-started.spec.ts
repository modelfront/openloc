import { expect, type Page } from "@playwright/test";
import { login, test, waitForAppFont } from "./helpers";

// Start on a phone's width. The answers are faked: the steps of the shared
// seed organization depend on what other specs set up.

type Status = Record<string, unknown> & { steps: { id: string; state: string; detail?: string }[] };

async function openStart(page: Page, over: Status) {
  await page.route("**/api/get-started", (route) => route.fulfill({
    json: {
      data: {
        audience: "admin", hidden: false, mcp_connected: false, assistant_ready: true, trial_ai_credit: false,
        translation_ready: false, translation_skipped: true, has_project: false, ...over,
      },
    },
  }));
  await page.goto("/start");
}

/** The buttons that stick out of the box they are in, or lie on painted text of the step. */
async function misplaced(page: Page, step: string) {
  return page.getByTestId(`get-started-step-${step}`).evaluate((li) => {
    // The painted lines: text squeezed into a narrow element runs out of its box.
    const lines = (p: Element) => {
      const range = document.createRange();
      range.selectNodeContents(p);
      return [...range.getClientRects()];
    };
    return [...li.querySelectorAll("button")].flatMap((b) => {
      const r = b.getBoundingClientRect();
      const box = (b.closest('[data-testid^="get-started-"]:not(button)') ?? li).getBoundingClientRect();
      const out = r.right > box.right || r.left < box.left;
      // A link in a sentence sits on that sentence; on any other text it is misplaced.
      const others = [...li.querySelectorAll("p")].filter((p) => !p.contains(b)).flatMap(lines);
      const onText = others.some((t) => r.left < t.right && t.left < r.right && r.top < t.bottom && t.top < r.bottom);
      return out || onText ? [`${b.textContent}: ${out ? "out of its box" : "on the text"}`] : [];
    });
  });
}

test.describe("Start on a narrow window", () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
    await page.setViewportSize({ width: 375, height: 812 });
  });

  const done = (id: string, detail?: string) => ({ id, state: "done", detail });
  const todo = (id: string) => ({ id, state: "todo" });
  for (const [name, step, status] of [
    ["ai", "ai", { assistant_ready: false, trial_ai_credit: true, steps: [todo("ai"), todo("mcp")] }],
    // The assistant's credit on: the step stays open for translation, with its own credit and skip.
    ["half-done ai", "ai", { translation_skipped: false, trial_ai_credit: true, trial_ai_credit_assistant_on: true, steps: [done("ai", "trial_ai_credit"), todo("mcp")] }],
    ["mcp", "mcp", { steps: [done("ai", "claude"), todo("mcp")] }],
    ["store", "store", { steps: [done("ai", "claude"), todo("store")] }],
    ["integrations", "integrations", { steps: [done("ai", "claude"), todo("integrations")] }],
    ["invite", "invite", { steps: [done("ai", "claude"), todo("invite")] }],
  ] as [string, string, Status][]) {
    test(`the buttons of the ${name} step stay in the card, off the text`, async ({ page }) => {
      await openStart(page, status);
      await expect(page.getByTestId(`get-started-step-${step}`).getByRole("button").first()).toBeVisible();
      await waitForAppFont(page);
      expect(await misplaced(page, step)).toEqual([]);
    });
  }

  test("a finished step's arrow sits at the right end of its title row", async ({ page }) => {
    await openStart(page, { translation_skipped: false, trial_ai_credit: true, trial_ai_credit_assistant_on: true, steps: [done("ai", "trial_ai_credit"), done("mcp")] });
    const toggle = page.getByTestId("get-started-toggle-ai");
    await expect(toggle).toHaveAttribute("aria-expanded", "true");
    const [box, arrow, title] = await Promise.all([
      toggle.boundingBox(), toggle.locator("svg.lucide-chevron-down").boundingBox(), toggle.getByText("Set up AI").boundingBox(),
    ]);
    expect(arrow!.x + arrow!.width).toBeCloseTo(box!.x + box!.width, 0);
    expect(arrow!.x).toBeGreaterThan(title!.x + title!.width);
  });
});

test("the page does not scroll, and so does not cut the title, when every step fits the window", async ({ page }) => {
  await login(page);
  await page.setViewportSize({ width: 1440, height: 1200 });
  const todo = (id: string) => ({ id, state: "todo" });
  await openStart(page, { assistant_ready: false, trial_ai_credit: true, steps: ["ai", "mcp", "project", "invite", "integrations"].map(todo) });
  const last = page.getByTestId("get-started-step-integrations");
  await expect(last).toBeVisible();
  await waitForAppFont(page);
  const overflow = () => page.locator("main").evaluate((m) => m.scrollHeight - m.clientHeight);
  const bottom = await last.evaluate((li) => Math.ceil(li.getBoundingClientRect().bottom));
  // The space under the last step is the space above the title; 4px spare
  // absorbs sub-pixel rounding.
  const px = (v: string) => Math.ceil(parseFloat(v));
  const room = await page.locator('main > [data-slot="page-container"]').evaluate((c) => getComputedStyle(c).paddingBottom).then(px);
  const above = await page.locator("main").evaluate((m) => getComputedStyle(m).paddingTop).then(px);
  expect(room).toBe(above);

  await page.setViewportSize({ width: 1440, height: bottom + room + 4 });
  await expect.poll(overflow).toBe(0);

  // Too short for the steps: the title scrolls away with them.
  await page.setViewportSize({ width: 1440, height: bottom - 300 });
  await last.scrollIntoViewIfNeeded();
  await expect(page.getByRole("heading", { name: "Start", exact: true })).not.toBeInViewport();
});
