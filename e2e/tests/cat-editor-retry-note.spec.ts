import { test, expect } from "@playwright/test";
import { authHeaders, createIsolatedCATJob, login, deleteProjectForGood } from "./helpers";

// A run that waits for its next attempt after an error: the CAT editor names
// the retry in its badge and shows the last attempt's error in a note under
// the toolbar. The job's state is the server's answer with the retry fields
// set: a real retry needs a provider that fails on demand.

const LABEL = "Retrying TM + MT pre-translation after an error";
const REASON = "Machine translation failed: OpenAI is limiting requests. Wait a minute and try again.";

test.describe("CAT editor retry note", () => {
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

  test("a job waiting for a retry shows what is retried and the last attempt's error", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      fileName: `retry-note-${Date.now()}.txt`,
      content: "Hello world\n",
      qaProfile: null,
      onCreated: id => projectIds.push(id),
    });
    await page.route(new RegExp(`/api/jobs/${job.jobId}$`), async (route) => {
      if (route.request().method() !== "GET") return route.continue();
      const res = await route.fetch();
      const body = await res.json();
      body.data = { ...body.data, pipeline_status: "queued", current_step: LABEL, error_message: REASON, translated_count: null, total_count: null };
      await route.fulfill({ response: res, json: body });
    });
    await job.navigateToEditor(/Hello world/);

    const note = page.getByTestId("task-retry-note");
    await expect(note).toContainText(LABEL);
    await expect(note).toContainText(REASON);
    // The task is not failed: the retry may still pass.
    await expect(page.getByTestId("task-error")).toHaveCount(0);

    await page.getByTestId("task-retry-note-toggle").click();
    await expect(note).toContainText(LABEL);
    await expect(note).not.toContainText(REASON);
  });
});
