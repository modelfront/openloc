import type { Locator, Page } from "@playwright/test";
import { expect, login, sessionAs, test } from "./helpers";
import type { FakeTracker } from "./fake-tracker";

// The issue tracker as the app uses it, against the fake tracker: the report
// form sends to it, Reported issues frames its pages, and the assistant's
// reports reach it with their screenshot, action trail and recording. A
// question or feedback goes with no priority, from the form or from the
// assistant's card. The tracker needs the server's Store key, so these run in
// the store spec, after the platform admin connects the store (one connection
// per server).

const sse = (...events: string[]) => [...events, 'event: done\ndata: {"conversation_id":7}', ""].join("\n\n");
const action = (payload: Record<string, unknown>) =>
  `event: client_action\ndata: ${JSON.stringify({ type: "client_action", ...payload })}`;
const text = (t: string) => `event: text\ndata: ${JSON.stringify({ type: "text", text: t })}`;

/** The report card the assistant's stream ends with. */
function reportCard(args: Record<string, unknown>, verification?: string) {
  const confirm = {
    tool: "openloc_report_issue", args, summary: `Send “${args.title}” to the support team.`,
    token: "1790000000.unused", expires_at: "2026-12-31T00:00:00Z", verification_token: verification,
  };
  return `event: confirm_required\ndata: ${JSON.stringify({ type: "confirm_required", tool: confirm.tool, confirm })}`;
}

/** A token the browser made up: the server keeps no check with it. */
const FORGED = "4102444800.bm90LWEtcmVhbC1zaWduYXR1cmU";

/** Sends the open report form and waits for the server's answer. */
async function submit(page: Page, dialog: Locator): Promise<number> {
  const [res] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith("/api/issues") && r.request().method() === "POST"),
    dialog.getByTestId("report-issue-submit").click(),
  ]);
  expect(res.status()).toBe(201);
  return (await res.json()).data.id;
}

/** `operator` is a platform admin of the server, which offers the support team's view (TRACKER_TEAM_VIEW). */
export function trackerFlows(tracker: () => FakeTracker, operator: string) {
  const report = (id: number) => tracker().reports.find(r => r.id === id)!;
  // The team's view is given to nobody unless a test names them.
  test.afterEach(() => { tracker().team = []; });

  test("a report from the account menu reaches the tracker as the member", async ({ page }) => {
    await login(page);
    await page.getByRole("button", { name: /account menu/ }).click();
    await page.getByTestId("user-menu-report-issue").click();
    const dialog = page.getByTestId("report-issue-dialog");
    const title = `Export does nothing ${Date.now()}`;
    await dialog.getByTestId("report-issue-priority-high").click();
    await dialog.getByTestId("report-issue-title").fill(title);
    await dialog.getByTestId("report-issue-description").fill("The export button does nothing.");
    const id = await submit(page, dialog);
    const r = report(id);
    expect(r.fields).toMatchObject({ kind: "bug", reported_priority: "high", title });
    expect(r.actor.user.role).toBe("owner");
    expect(r.actor.org.name).toBeTruthy();
  });

  test("a question from the form has no title or priority to fill in, and is titled by its first words", async ({ page }) => {
    await login(page);
    await page.getByRole("button", { name: /account menu/ }).click();
    await page.getByTestId("user-menu-report-issue").click();
    const dialog = page.getByTestId("report-issue-dialog");
    await dialog.getByTestId("report-issue-kind-question").click();
    await expect(dialog.getByTestId("report-issue-title")).toHaveCount(0);
    await expect(dialog.getByTestId("report-issue-priority")).toHaveCount(0);
    await expect(dialog.getByTestId("report-issue-severity")).toHaveCount(0);
    await expect(dialog.getByTestId("report-issue-submit")).toHaveText("Send question");
    const question = `How do I export a bilingual file ${Date.now()}?`;
    await dialog.getByTestId("report-issue-description").fill(question);
    const id = await submit(page, dialog);
    const r = report(id);
    expect(r.fields).toMatchObject({ kind: "question", title: question, description: question });
    expect(r.fields.reported_priority).toBeUndefined();
    expect(r.fields.severity).toBeUndefined();
    await expect(page.getByText("Thanks, the support team will answer your question.")).toBeVisible();
  });

  test("feedback the assistant drafted goes from its card at once, with the page and the trail", async ({ page }) => {
    await login(page);
    const title = `The editor is slow ${Date.now()}`;
    const args = { kind: "feedback", areas: ["editor"], title, description: "The editor takes ten seconds to open a long file.\n\nI would like it faster." };
    const sends: Record<string, unknown>[] = [];
    await page.route("**/api/chat", async route => {
      sends.push(route.request().postDataJSON());
      await route.fulfill({ status: 200, contentType: "text/event-stream", body: sse(text("Here is your feedback. You can send it from the card."), reportCard(args)) });
    });
    await page.getByTestId("chat-launcher").click();
    await page.getByTestId("chat-give-feedback").click();
    await expect(page.getByTestId("chat-input")).toHaveValue("My feedback for the support team: ");
    expect(sends).toEqual([]);
    await page.getByTestId("chat-input").pressSequentially("the editor is slow");
    await page.getByTestId("chat-send").click();
    await expect.poll(() => sends.length).toBe(1);
    expect(sends[0].message).toBe("My feedback for the support team: the editor is slow");

    const card = page.getByTestId("chat-confirm");
    await expect(card.getByTestId("chat-report-text")).toHaveText(args.description);
    await expect(card).toContainText("The page you are on and your recent actions go with it.");
    await expect(card.getByRole("link", { name: "What’s sent" })).toHaveAttribute("href", /\/guides\/report-an-issue#what-goes-with-your-report$/);
    // The mocked chat's conversation is not stored, so recording the outcome
    // in it is the Go tests' part (TestIntegrationChatIssueReported*).
    const [res] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith("/api/issues") && r.request().method() === "POST"),
      card.getByTestId("chat-report-send").click(),
    ]);
    expect(res.status()).toBe(201);
    const r = report((await res.json()).data.id);
    expect(r.fields).toMatchObject({ kind: "feedback", title });
    // A browser sends a form's line breaks as CRLF.
    expect(r.fields.description.replace(/\r\n/g, "\n")).toBe(args.description);
    expect(r.fields.reported_priority).toBeUndefined();
    expect(r.fields.severity).toBeUndefined();
    expect(r.files).toEqual([]);
    expect(JSON.parse(r.fields.context).via).toBe("AI assistant");
    expect(JSON.parse(r.fields.trail).some((e: { kind: string }) => e.kind === "page")).toBe(true);
    await expect(card).toHaveAttribute("data-state", "done");
    await expect(page.getByText("Thanks, the support team reads every feedback.")).toBeVisible();
    await expect(page.getByTestId("report-issue-dialog")).toHaveCount(0);

    await page.getByTestId("chat-input").fill("the export is slow");
    await page.getByTestId("chat-history").click();
    await page.getByTestId("chat-menu-give-feedback").click();
    await expect(page.getByTestId("chat-input")).toHaveValue("My feedback for the support team: the export is slow");
    await expect(page.getByTestId("chat-input")).toBeFocused();
    expect(sends.length).toBe(1);
  });

  test("Reported issues frames the tracker's pages and follows them", async ({ page }) => {
    await login(page);
    await page.goto("/issues/12");
    const frame = page.frameLocator('[data-testid="issues-frame"]');
    // The pass opened the issue in the address.
    await expect(frame.getByTestId("fake-tracker-hash")).toContainText("#/issues/12?pass=");
    // The page moves on: the app's address follows without a new pass.
    const passes: string[] = [];
    page.on("request", r => { if (r.url().endsWith("/api/issues/embed-pass")) passes.push(r.url()); });
    await frame.getByTestId("fake-tracker-open").click();
    await page.waitForURL(/\/issues\/7$/);
    // Its "Report an issue" opens the app's own form: a later message of the
    // same frame, so a pass the move asked for would have gone by now.
    await frame.getByTestId("fake-tracker-report").click();
    await expect(page.getByTestId("report-issue-dialog")).toBeVisible();
    expect(passes).toEqual([]);
  });

  test("a platform admin's Reported issues is the support team's view, under /platform", async ({ browser }) => {
    tracker().team = [operator];
    const { page: ops } = await sessionAs(browser, operator);
    await ops.goto("/projects");
    await ops.getByRole("button", { name: /account menu/ }).click();
    const pass = ops.waitForResponse(r => r.url().endsWith("/api/platform/issues/embed-pass"));
    await ops.getByTestId("user-menu-reported-issues").click();
    expect((await pass).status()).toBe(201);
    await ops.waitForURL(/\/platform\/issues$/);
    const frame = ops.frameLocator('[data-testid="issues-frame"]');
    await expect(frame.getByTestId("fake-tracker-view")).toHaveText("team");
    // The frame moves on: the address follows, still under /platform.
    await frame.getByTestId("fake-tracker-open").click();
    await ops.waitForURL(/\/platform\/issues\/7$/);
  });

  test("a platform admin the tracker does not know is told how to get the team's view", async ({ browser }) => {
    const { page: ops } = await sessionAs(browser, operator);
    const pass = ops.waitForResponse(r => r.url().endsWith("/api/platform/issues/embed-pass"));
    await ops.goto("/platform/issues");
    expect((await pass).status()).toBe(403);
    await expect(ops.getByTestId("issues-team-refused")).toContainText("Sign in to the issue tracker");
    await expect(ops.getByTestId("issues-frame")).toHaveCount(0);
  });

  test("the assistant's report reaches the tracker with its screenshot and trail, without a forged check", async ({ page }) => {
    test.setTimeout(30_000);
    await login(page);
    const title = `Grid stays empty ${Date.now()}`;
    const args = {
      kind: "bug", severity: "major", priority: "medium", area: "editor", title, description: "The grid stays empty after the upload.",
      verification: "verified", verification_note: "The screenshot shows the empty grid.",
    };
    const sends: Record<string, unknown>[] = [];
    await page.route("**/api/chat", async route => {
      sends.push(route.request().postDataJSON());
      const body = sends.length === 1
        ? sse(text("Oh no! Could you add a screenshot?"), action({ action: "ask_screenshot", reason: "So the team sees the empty grid." }))
        : sse(text("Got it. Have a look in the form."),
          reportCard({ ...args, attachment_upload_ids: [sends[1].screenshot_upload_id] }, FORGED));
      await route.fulfill({ status: 200, contentType: "text/event-stream", body });
    });
    await page.getByTestId("chat-launcher").click();
    await page.getByTestId("chat-input").fill("the grid is empty");
    await page.getByTestId("chat-send").click();
    await page.getByTestId("chat-screenshot-take").click();
    await expect(page.getByTestId("chat-screenshot-preview")).toBeVisible();
    await page.getByTestId("chat-screenshot-send").click();
    await expect.poll(() => sends.length).toBe(2);

    await page.getByTestId("chat-confirm-review").click();
    const dialog = page.getByTestId("report-issue-dialog");
    await expect(dialog.getByTestId("report-issue-files-file")).toHaveCount(1);
    await expect(dialog).not.toContainText("Verified");
    // The mocked chat's conversation is not stored, so recording the outcome
    // in it is the Go tests' part (TestIntegrationChatIssueReported*).
    const id = await submit(page, dialog);
    const r = report(id);
    expect(r.files).toHaveLength(1);
    expect(JSON.parse(r.fields.trail).some((e: { kind: string }) => e.kind === "page")).toBe(true);
    expect(JSON.parse(r.fields.context).via).toBe("AI assistant");
    // The browser sent a forged token; the server dropped the check.
    expect(r.fields.verification).toBeUndefined();
    expect(r.fields.verification_token_id).toBeUndefined();
  });

  test("the steps the user repeats go with the report as a recording", async ({ page }) => {
    test.setTimeout(30_000);
    await login(page);
    const typed = `typed while recording ${Date.now()}`;
    const args = { kind: "bug", severity: "minor", priority: "low", area: "other", title: `Search breaks ${Date.now()}`, description: "Searching breaks the list." };
    const sends: Record<string, unknown>[] = [];
    await page.route("**/api/chat", async route => {
      sends.push(route.request().postDataJSON());
      const body = sends.length === 1
        ? sse(text("Could you do it once more while I record?"), action({ action: "ask_repeat", reason: "So the team sees each step." }))
        : sse(text("Thanks! Have a look in the form."), reportCard(args));
      await route.fulfill({ status: 200, contentType: "text/event-stream", body });
    });
    await page.getByTestId("chat-launcher").click();
    await page.getByTestId("chat-input").fill("search breaks sometimes");
    await page.getByTestId("chat-send").click();
    await page.getByTestId("chat-repeat-start").click();
    await page.getByTestId("project-search").fill(typed);
    await page.evaluate(() => fetch("/api/no-such-route-for-the-recording"));
    await page.getByTestId("chat-recording-done").click();
    await expect.poll(() => sends.length).toBe(2);
    // Nothing of the recording goes to the assistant.
    expect(JSON.stringify(sends[1])).not.toContain(typed);

    await page.getByTestId("chat-confirm-review").click();
    const dialog = page.getByTestId("report-issue-dialog");
    await expect(dialog.getByTestId("report-issue-files-file")).toHaveText(/recording-first-error\.jpg/);
    const id = await submit(page, dialog);
    const recording = report(id).fields.recording;
    expect(recording).toContain(typed);
    expect(recording).toContain("/api/no-such-route-for-the-recording");
  });
}
