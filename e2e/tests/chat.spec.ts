import { test, expect } from "@playwright/test";
import { login } from "./helpers";

/**
 * Built-in AI chat — UI behavior against a route-mocked backend.
 *
 * The send path is mocked at the network boundary (page.route) with a
 * byte-realistic SSE body: the seed connects a FAKE Claude key, so an unmocked
 * send would call the real Anthropic API from CI — nondeterministic and slow.
 * What stays real: the panel, the fetch+ReadableStream parser, markdown
 * rendering, tool chips. The loop/tools chain is covered by Go integration
 * tests against the real MCP server.
 */

const SSE_BODY = [
  'event: tool_start\ndata: {"type":"tool_start","tool":"openloc_list_jobs"}',
  'event: tool_end\ndata: {"type":"tool_end","tool":"openloc_list_jobs","ok":true}',
  'event: text\ndata: {"type":"text","text":"You have **2 jobs** in progress."}',
  'event: done\ndata: {"conversation_id":123,"input_tokens":50,"output_tokens":10}',
  "",
].join("\n\n");

test.describe("Built-in chat", () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test("launcher opens the panel with the empty state; close restores launcher", async ({ page }) => {
    await expect(page.getByTestId("chat-launcher")).toBeVisible();
    await page.getByTestId("chat-launcher").click();

    await expect(page.getByTestId("chat-panel")).toBeVisible();
    await expect(page.getByText(/Ask about your projects/)).toBeVisible();
    // The title bar names the window; the mode picker under the message box
    // defaults to read-only and switches to write and back.
    await expect(page.getByRole("heading", { name: "AI assistant" })).toBeVisible();
    const mode = page.getByTestId("chat-mode-picker");
    await expect(mode).toContainText("Read-only");
    await mode.click();
    await page.getByTestId("chat-mode-write").click();
    await expect(mode).toContainText("Allow write");
    await mode.click();
    await page.getByTestId("chat-mode-read").click();
    await expect(mode).toContainText("Read-only");

    await page.getByTestId("chat-minimize").click();
    await expect(page.getByTestId("chat-panel")).not.toBeVisible();
    await expect(page.getByTestId("chat-launcher")).toBeVisible();
  });

  test("the resize grip is drawn from the panel's rounded top-left corner", async ({ page }) => {
    await page.getByTestId("chat-launcher").click();
    const panel = (await page.getByTestId("chat-panel").boundingBox())!;
    const handle = page.getByTestId("chat-resize-handle");
    const handleBox = (await handle.boundingBox())!;
    const grip = (await handle.locator("svg").boundingBox())!;

    // The panel's rounding clips the corner, so a grip drawn from the corner
    // keeps its body; one inset from it loses its tip to the curve.
    expect(handleBox.x - panel.x).toBeLessThanOrEqual(1);
    expect(handleBox.y - panel.y).toBeLessThanOrEqual(1);
    expect(Math.abs(grip.x - handleBox.x)).toBeLessThan(0.5);
    expect(Math.abs(grip.y - handleBox.y)).toBeLessThan(0.5);
    // Big enough to show past the curve, inside the grab area.
    expect(grip.width).toBeGreaterThanOrEqual(12);
    expect(grip.width).toBeLessThanOrEqual(handleBox.width);
  });

  test("Enlarge doubles the panel as far as a short window allows", async ({ page }) => {
    // 800x1120 is taller than this window: the panel's max-h fits it.
    await page.setViewportSize({ width: 1280, height: 720 });
    await page.getByTestId("chat-launcher").click();
    await page.getByTestId("chat-enlarge").click();
    await expect(page.getByTestId("chat-enlarge")).toHaveAccessibleName("Restore size");

    const panel = (await page.getByTestId("chat-panel").boundingBox())!;
    expect(panel.width).toBe(800);
    expect(panel.y).toBeGreaterThanOrEqual(0);
    expect(panel.y + panel.height).toBeLessThanOrEqual(720);
    expect(panel.height).toBe(720 - 96);
  });

  test("at the narrowest panel width the title bar buttons stay inside and a long model name shortens", async ({ page }) => {
    const label = "production-deployment-gpt-5 (gpt-5)";
    await page.route("**/api/chat/models", (route) =>
      route.fulfill({ json: { data: [{ provider: "openai", id: "long-model", label, connected: true, selectable: true, default: true }] } }),
    );
    await page.evaluate(() => localStorage.setItem("openloc-chat-panel-size", JSON.stringify({ w: 320, h: 560 })));
    await page.reload();
    await page.getByTestId("chat-launcher").click();
    const picker = page.getByTestId("chat-model-picker");
    await expect(picker).toContainText(label);

    const panel = (await page.getByTestId("chat-panel").boundingBox())!;
    for (const id of ["chat-history", "chat-new", "chat-enlarge", "chat-minimize", "chat-model-picker", "chat-mode-picker"]) {
      const box = (await page.getByTestId(id).boundingBox())!;
      expect(box.x + box.width, id).toBeLessThanOrEqual(panel.x + panel.width);
    }
    const name = picker.locator("span.truncate");
    expect(await name.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(true);
    // The cut name comes back in the tooltip.
    await picker.hover();
    await expect(page.locator('[data-slot="tooltip-content"]')).toContainText(label);
  });

  test("the history menu stays inside the panel, and a row shows its title with the trash icon at its right end", async ({ page }) => {
    const title = "A long conversation title that does not fit in the narrowest chat panel";
    await page.route("**/api/chat/conversations", (route) =>
      route.fulfill({ json: { data: [{ id: 7, title, created_at: "", updated_at: "2026-09-24T10:00:00Z" }] } }),
    );
    for (const w of [400, 320]) {
      await page.evaluate((width) => localStorage.setItem("openloc-chat-panel-size", JSON.stringify({ w: width, h: 560 })), w);
      await page.reload();
      await page.getByTestId("chat-launcher").click();
      await page.getByTestId("chat-history").click();
      const menu = page.getByRole("menu");
      await expect(menu).toBeVisible();
      // The menu zooms in on open: measure its full size, not a frame of the zoom.
      await menu.evaluate((el) => Promise.allSettled(el.getAnimations({ subtree: true }).map((a) => a.finished)));
      const panel = (await page.getByTestId("chat-panel").boundingBox())!;
      const box = (await menu.boundingBox())!;
      expect(box.x, `menu left at ${w}px`).toBeGreaterThanOrEqual(panel.x);
      expect(box.x + box.width, `menu right at ${w}px`).toBeLessThanOrEqual(panel.x + panel.width);
      const row = (await page.getByTestId("chat-history-7").boundingBox())!;
      const name = (await page.getByTestId("chat-history-7").getByText(title).boundingBox())!;
      const trash = (await page.getByTestId("chat-history-delete-7").boundingBox())!;
      // The title keeps most of the row; the trash button is a narrow column after it.
      expect(name.width, `title width at ${w}px`).toBeGreaterThan(120);
      expect(trash.width, `trash width at ${w}px`).toBeLessThan(48);
      expect(trash.x, `trash after the row at ${w}px`).toBeGreaterThanOrEqual(row.x + row.width - 1);
      await page.keyboard.press("Escape");
    }
  });

  test("the model and mode pickers sit in a row under the message box", async ({ page }) => {
    // A name longer than 96px still fits in the row at the default width.
    const label = "claude-sonnet-5 (latest)";
    await page.route("**/api/chat/models", (route) =>
      route.fulfill({ json: { data: [{ provider: "claude", id: "sonnet", label, connected: true, selectable: true, default: true }] } }),
    );
    await page.reload();
    await page.getByTestId("chat-launcher").click();
    const picker = page.getByTestId("chat-model-picker");
    await expect(picker).toContainText(label);
    // Send stays inside the box; the pickers sit below it.
    const send = (await page.getByTestId("chat-send").boundingBox())!;
    for (const id of ["chat-model-picker", "chat-mode-picker"]) {
      const box = (await page.getByTestId(id).boundingBox())!;
      expect(box.y, id).toBeGreaterThanOrEqual(send.y + send.height);
    }
    // With the row to itself, the name is not cut at the default width.
    const name = picker.locator("span.truncate");
    expect(await name.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  });

  test("send streams an answer: tool chip + markdown text render", async ({ page }) => {
    await page.route("**/api/chat", (route) =>
      route.fulfill({
        status: 200,
        contentType: "text/event-stream",
        body: SSE_BODY,
      }),
    );

    await page.getByTestId("chat-launcher").click();
    await page.getByTestId("chat-input").fill("how many jobs are running?");
    await page.getByTestId("chat-send").click();

    // User bubble immediately; assistant content after the stream parses.
    await expect(page.getByText("how many jobs are running?")).toBeVisible();
    await expect(page.getByTestId("chat-tool-chip")).toContainText("list_jobs");
    // **2 jobs** must have become <strong> — markdown rendered, not echoed.
    await expect(page.getByTestId("chat-messages").locator("strong")).toHaveText("2 jobs");

    // Minimize keeps the conversation: panel hides, launcher returns, and
    // reopening shows the same exchange (nothing unmounted, nothing refetched).
    await page.getByTestId("chat-minimize").click();
    await expect(page.getByTestId("chat-panel")).toBeHidden();
    await page.getByTestId("chat-launcher").click();
    await expect(page.getByTestId("chat-messages").locator("strong")).toHaveText("2 jobs");
  });

  test("client_action navigate moves the app to the server-built path", async ({ page }) => {
    const NAV_SSE = [
      'event: tool_start\ndata: {"type":"tool_start","tool":"navigate_to"}',
      'event: client_action\ndata: {"type":"client_action","action":"navigate","path":"/tasks","tool":"navigate_to"}',
      'event: tool_end\ndata: {"type":"tool_end","tool":"navigate_to","ok":true}',
      'event: text\ndata: {"type":"text","text":"I opened your Tasks page."}',
      'event: done\ndata: {"conversation_id":5}',
      "",
    ].join("\n\n");
    await page.route("**/api/chat", (route) =>
      route.fulfill({ status: 200, contentType: "text/event-stream", body: NAV_SSE }),
    );

    await page.getByTestId("chat-launcher").click();
    await page.getByTestId("chat-input").fill("take me to my tasks");
    await page.getByTestId("chat-send").click();

    // Real router navigation, panel still open on top of the new page.
    await expect(page).toHaveURL(/\/tasks$/);
    await expect(page.getByText("I opened your Tasks page.")).toBeVisible();
    await expect(page.getByTestId("chat-panel")).toBeVisible();
  });

  test("render_chart client_action draws a real chart", async ({ page }) => {
    const CHART = {
      type: "client_action",
      action: "render_chart",
      tool: "render_chart",
      chart: {
        title: "MT usage by engine",
        type: "bar",
        x_key: "mt_engine",
        series: ["words"],
        data: [
          { mt_engine: "DeepL", words: 120 },
          { mt_engine: "Claude", words: 80 },
        ],
      },
    };
    const CHART_SSE = [
      'event: tool_start\ndata: {"type":"tool_start","tool":"openloc_query_metrics"}',
      'event: tool_end\ndata: {"type":"tool_end","tool":"openloc_query_metrics","ok":true}',
      'event: tool_start\ndata: {"type":"tool_start","tool":"render_chart"}',
      `event: client_action\ndata: ${JSON.stringify(CHART)}`,
      'event: tool_end\ndata: {"type":"tool_end","tool":"render_chart","ok":true}',
      'event: text\ndata: {"type":"text","text":"DeepL leads."}',
      'event: done\ndata: {"conversation_id":7}',
      "",
    ].join("\n\n");
    await page.route("**/api/chat", (route) =>
      route.fulfill({ status: 200, contentType: "text/event-stream", body: CHART_SSE }),
    );

    await page.getByTestId("chat-launcher").click();
    await page.getByTestId("chat-input").fill("chart MT usage by engine");
    await page.getByTestId("chat-send").click();

    await expect(page.getByText("DeepL leads.")).toBeVisible();
    // A real browser gives ResponsiveContainer a size, so recharts must have
    // drawn actual SVG bars — jsdom can only pin the mount, this pins pixels.
    const chart = page.getByTestId("chat-chart");
    await expect(chart).toBeVisible();
    await expect(chart.getByText("MT usage by engine")).toBeVisible();
    await expect(chart.locator("svg .recharts-bar-rectangle")).toHaveCount(2);
  });

  test("412 no-key response shows the settings link, not an error blob", async ({ page }) => {
    await page.route("**/api/chat", (route) =>
      route.fulfill({
        status: 412,
        contentType: "application/json",
        // House envelope, matching httputil.ErrorCode — keep this byte-realistic.
        body: JSON.stringify({ error: { code: "no_claude_key", message: "No Claude assistant key is configured — add one under Integrations → Claude · Assistant." } }),
      }),
    );

    await page.getByTestId("chat-launcher").click();
    await page.getByTestId("chat-input").fill("hello");
    await page.getByTestId("chat-send").click();

    // The message names the selected model's provider; the link opens its Assistant integration.
    await expect(page.getByText(/^You haven't added an? .+ key\.$/)).toBeVisible();
    const setup = page.getByRole("button", { name: "Add a key" });
    await expect(setup).toBeVisible();
    await expect(setup).toHaveAttribute("href", /^\/integrations\/[a-z]+-assistant$/);
    await expect(page.getByTestId("chat-input")).toBeDisabled();
  });

  // --- UI guide and confirm cards ---

  const sse = (...events: string[]) => [...events, 'event: done\ndata: {"conversation_id":7}', ""].join("\n\n");
  const action = (payload: Record<string, unknown>) =>
    `event: client_action\ndata: ${JSON.stringify({ type: "client_action", ...payload })}`;

  async function ask(page: import("@playwright/test").Page, body: string, question: string) {
    await page.route("**/api/chat", (route) =>
      route.fulfill({ status: 200, contentType: "text/event-stream", body }),
    );
    await page.getByTestId("chat-launcher").click();
    await page.getByTestId("chat-input").fill(question);
    await page.getByTestId("chat-send").click();
  }

  // A guarded tool's confirm request and the SSE event that carries it.
  const confirmRequired = (request: { tool: string; args: Record<string, unknown>; summary: string }) => {
    const confirm = { ...request, token: "1790000000.test-token", expires_at: "2026-09-24T12:10:00Z" };
    return { confirm, event: `event: confirm_required\ndata: ${JSON.stringify({ type: "confirm_required", tool: confirm.tool, confirm })}` };
  };

  async function stubConfirmEndpoint(page: import("@playwright/test").Page, onPost?: (body: Record<string, unknown>) => void) {
    await page.route("**/api/chat/confirm", async (route) => {
      onPost?.(route.request().postDataJSON());
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { ok: true, message: "done" } }) });
    });
  }

  test("highlight spotlights the real element with the caption", async ({ page }) => {
    await ask(
      page,
      sse(action({ action: "highlight", anchor: "projects.new", caption: "Start a new project here.", path: "/projects" })),
      "where do I create a project?",
    );

    const popover = page.locator(".driver-popover.openloc-guide");
    await expect(popover).toContainText("Start a new project here.");
    await expect(page.locator('[data-guide="projects.new"]')).toHaveClass(/driver-active-element/);

    await popover.locator(".driver-popover-close-btn").click();
    await expect(popover).toHaveCount(0);
  });

  test("a tour moves across pages and minimizes the panel", async ({ page }) => {
    await ask(
      page,
      sse(action({
        action: "tour",
        steps: [
          { anchor: "nav.projects", title: "Projects", body: "All your work lives here." },
          { anchor: "tms.new", title: "Memories", body: "Create a translation memory.", path: "/memories" },
        ],
      })),
      "show me around",
    );

    const popover = page.locator(".driver-popover.openloc-guide");
    await expect(popover).toContainText("All your work lives here.");
    await expect(popover).toContainText("1 of 2");
    await expect(page.getByTestId("chat-panel")).toBeHidden();

    await popover.getByRole("button", { name: "Next" }).click();
    await expect(page).toHaveURL(/\/memories$/);
    await expect(popover).toContainText("Create a translation memory.");
    await expect(page.locator('[data-guide="tms.new"]')).toHaveClass(/driver-active-element/);

    await popover.getByRole("button", { name: "Done" }).click();
    await expect(popover).toHaveCount(0);
  });

  test("a guarded tool shows a confirm card; only the user's click posts the token", async ({ page }) => {
    const { confirm, event } = confirmRequired({
      tool: "openloc_delete_custom_palette",
      args: { id: "ocean" },
      summary: 'Delete your custom palette "Ocean". The colours cannot be recovered.',
    });
    let posted: Record<string, unknown> | null = null;
    await stubConfirmEndpoint(page, (body) => { posted = body; });
    await ask(
      page,
      sse(event, 'event: text\ndata: {"type":"text","text":"Confirm in the card to delete it."}'),
      "delete my ocean palette",
    );

    const card = page.getByTestId("chat-confirm");
    await expect(card).toHaveAttribute("data-state", "pending");
    await expect(card).toContainText("Needs your confirmation");
    expect(posted).toBeNull();

    await page.getByTestId("chat-confirm-review").click();
    await page.getByRole("button", { name: "Delete" }).click();
    await expect(card).toHaveAttribute("data-state", "done");
    expect(posted).toEqual({ conversation_id: 7, tool: confirm.tool, args: { id: "ocean" }, confirm_token: confirm.token });
  });

  test("a toast's close button sits inside its top-right corner, clear of the text", async ({ page }) => {
    await stubConfirmEndpoint(page);
    const { event } = confirmRequired({ tool: "openloc_delete_custom_palette", args: { id: "ocean" }, summary: 'Delete your custom palette "Ocean".' });
    await ask(page, sse(event), "delete my ocean palette");
    await page.getByTestId("chat-confirm-review").click();
    await page.getByRole("button", { name: "Delete" }).click();

    // Measured once the toast has slid in: Sonner moves it up from below.
    const toast = page.locator("[data-sonner-toast]").filter({ hasText: "Done." });
    await expect(toast).toHaveAttribute("data-mounted", "true");
    await toast.evaluate(async (el) => {
      for (let a = el.getAnimations(); a.length; a = el.getAnimations()) await Promise.allSettled(a.map((x) => x.finished));
    });
    const toastBox = (await toast.boundingBox())!;
    const closeBox = (await toast.getByRole("button", { name: "Close toast" }).boundingBox())!;
    const textBox = (await toast.getByText("Done.").boundingBox())!;

    expect(closeBox.x).toBeGreaterThanOrEqual(toastBox.x + toastBox.width / 2);
    expect(closeBox.x + closeBox.width).toBeLessThanOrEqual(toastBox.x + toastBox.width);
    expect(closeBox.y).toBeGreaterThanOrEqual(toastBox.y);
    expect(closeBox.y + closeBox.height).toBeLessThanOrEqual(toastBox.y + toastBox.height / 2 + closeBox.height);
    expect(textBox.x + textBox.width).toBeLessThanOrEqual(closeBox.x);
  });

  test("at the narrowest panel width the confirm card keeps its summary full-width and its buttons inside", async ({ page }) => {
    await page.evaluate(() => localStorage.setItem("openloc-chat-panel-size", JSON.stringify({ w: 320, h: 560 })));
    const { confirm, event } = confirmRequired({
      tool: "openloc_report_issue",
      args: { title: "Export fails", description: "The export button does nothing." },
      summary: 'Report the issue "Export fails" with the details below.',
    });
    await ask(page, sse(event), "report a bug");

    const card = page.getByTestId("chat-confirm");
    await expect(card).toHaveAttribute("data-state", "pending");
    const cardBox = (await card.boundingBox())!;
    const summaryBox = (await card.getByText(confirm.summary).boundingBox())!;
    const reviewBox = (await page.getByTestId("chat-confirm-review").boundingBox())!;

    expect(summaryBox.width).toBeGreaterThan(cardBox.width * 0.8);
    expect(summaryBox.y).toBeGreaterThanOrEqual(reviewBox.y + reviewBox.height);
    expect(reviewBox.x + reviewBox.width).toBeLessThanOrEqual(cardBox.x + cardBox.width);
  });
});
