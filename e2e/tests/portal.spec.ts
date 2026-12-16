import { expect, type Page } from "@playwright/test";
import { authHeaders, login, pageAs, segmentEditor, test } from "./helpers";
import { SEED_LINGUIST_EMAIL, SEED_REQUESTER_EMAIL } from "../seed-identity";

// The translation portal: the admin tab, the not-set-up state, a customer's text
// translated on the spot and their files sent together as one request. The settings are read before a test changes them and put back
// after it, so other specs see the org as it was.
test.describe("Translation portal", () => {
  // One test removes the portal's setups; the others need it set up.
  test.describe.configure({ mode: "serial" });
  let saved: { body: unknown; headers: Record<string, string> } | undefined;
  // File requests a test sent, deleted by the customer who sent them, after it.
  const sentRequests: { id: number; page: import("@playwright/test").Page }[] = [];
  test.afterEach(async ({ request }) => {
    for (const { id, page } of sentRequests.splice(0)) {
      const headers = await authHeaders(page).catch(() => undefined);
      if (headers) await request.delete(`/api/portal/requests/${id}`, { headers }).catch(() => {});
    }
    if (!saved) return;
    await request.put("/api/portal/settings", { headers: saved.headers, data: saved.body }).catch(() => {});
    saved = undefined;
  });

  test("the Portal page has a Settings tab with the portal's setups; a setup renamed in its window saves on its own", async ({ page, request }) => {
    // A save and two page loads.
    test.slow();
    await login(page);
    const headers = await authHeaders(page);
    const current = await request.get("/api/portal/settings", { headers });
    expect(current.ok()).toBe(true);
    const before = (await current.json()).data;
    saved = { body: before, headers };

    await page.goto("/portal");
    await page.getByRole("navigation", { name: "Section" }).getByRole("link", { name: "Settings" }).click();
    await expect(page).toHaveURL(/\/portal\/settings$/);
    await expect(page.getByRole("region", { name: "Setups" })).toContainText("What people pick when they translate in the portal.");
    // Each setup says who works on it: the seed's setup has no human step, and
    // its AI shows as the logos of its engines.
    const who = page.getByTestId("portal-org-setup-kind-0");
    await expect(who.getByRole("img").first()).toBeVisible();
    await expect(who).not.toContainText("AI");
    await expect(who).not.toContainText("Human");
    // A row opens the setup in a window, with its workflow and Edit template.
    await page.getByTestId("portal-org-setup-item-0").click();
    const setup = page.getByTestId("portal-org-setup-0");
    await expect(setup.getByTestId("portal-org-setup-workflow-0").getByTestId("workflow-mode")).toBeVisible();
    await expect(setup.getByRole("link", { name: /^Edit template/ })).toHaveAttribute("target", "_blank");
    // The name saves as it is typed, with no Save button.
    const label = page.getByTestId("portal-org-setup-label-0");
    await expect(label).toHaveValue(before.org_setups[0].label);
    const renamed = `${before.org_setups[0].label} e2e`;
    const put = page.waitForResponse((r) => r.url().endsWith("/api/portal/settings") && r.request().method() === "PUT");
    await label.fill(renamed);
    const res = await put;
    expect(res.status(), await res.text()).toBe(200);
    await expect(page.getByRole("dialog", { name: "Edit setup" }).getByTestId("portal-settings-status")).toContainText("Saved");
    await setup.getByTestId("portal-org-setup-done").click();
    await expect(setup).toBeHidden();
    await page.reload();
    await expect(page.getByTestId("portal-org-setup-item-0")).toContainText(renamed);
    // An old link to the portal settings on the Organization page lands here.
    await page.goto("/org/portal");
    await expect(page).toHaveURL(/\/portal\/settings$/);
  });

  test("the Portal page says so while the portal is not set up", async ({ page, request }) => {
    await login(page);
    const headers = await authHeaders(page);
    const current = await request.get("/api/portal/settings", { headers });
    expect(current.ok(), `read portal settings: ${current.status()}`).toBe(true);
    const body = (await current.json()).data;
    saved = { body, headers };
    const cleared = await request.put("/api/portal/settings", { headers, data: { ...body, org_setups: [] } });
    expect(cleared.ok(), `remove the portal's setups: ${cleared.status()}`).toBe(true);

    await page.goto("/portal");
    await expect(page.getByText(/The translation portal is not set up yet\. Add a portal setup to start translating\./)).toBeVisible();
    await expect(page.getByTestId("portal-form")).toHaveCount(0);
    await expect(page.getByRole("link", { name: /^What the portal does/ })).toHaveAttribute("target", "_blank");
    // The portal is always on: Portal stays in the nav.
    await expect(page.getByTestId("nav-rail").getByRole("link", { name: "Portal" })).toBeVisible();
    // An owner is sent to set it up.
    await page.getByRole("link", { name: "Set up the portal" }).click();
    await expect(page).toHaveURL(/\/portal\/settings$/);
  });

  test("a linguist has no Portal in the nav and /portal sends them to Tasks", async ({ browser }) => {
    const linguist = await pageAs(browser, SEED_LINGUIST_EMAIL);
    await linguist.goto("/tasks");
    await expect(linguist.getByTestId("nav-rail").getByRole("link", { name: "Tasks" })).toBeVisible();
    await expect(linguist.getByTestId("nav-rail").getByRole("link", { name: "Portal" })).toHaveCount(0);
    await linguist.goto("/portal");
    await expect(linguist).toHaveURL(/\/tasks$/);
    const refused = await linguist.request.get("/api/portal/config", { headers: await authHeaders(linguist) });
    expect(refused.status()).toBe(403);
  });

  test("pointing at a request just sent scrolls only the page, never the app's frame around it", async ({ page }) => {
    // A short window: the nav is taller than it, and the new card sits low.
    await page.setViewportSize({ width: 900, height: 560 });
    await login(page);
    await page.goto("/portal");
    await expect(page.getByTestId("portal-targets")).toContainText("DE");
    const sent = page.waitForResponse((r) => r.url().endsWith("/api/portal/requests") && r.request().method() === "POST");
    await page.getByTestId("portal-files-input").setInputFiles([
      { name: "e2e-portal-scroll.txt", mimeType: "text/plain", buffer: Buffer.from("Scroll here.") },
    ]);
    const res = await sent;
    expect(res.status(), await res.text()).toBe(201);
    sentRequests.push({ id: (await res.json()).data.id, page });
    await expect(page.getByTestId("portal-result-frame")).toHaveAttribute("data-newest", "true");

    // Once the smooth scroll ends, nothing around the scrolling page moved:
    // the header still shows and the user can scroll back up.
    const shifted = await page.evaluate(() => new Promise<number>((resolve) => {
      let quiet = 0;
      const onScroll = () => window.clearTimeout(quiet) || (quiet = window.setTimeout(done, 300));
      const done = () => {
        document.removeEventListener("scroll", onScroll, true);
        let shifted = 0;
        for (let e = document.querySelector("main")!.parentElement; e; e = e.parentElement) shifted += e.scrollTop;
        resolve(shifted);
      };
      document.addEventListener("scroll", onScroll, true);
      quiet = window.setTimeout(done, 300);
    }));
    expect(shifted).toBe(0);
  });

  test("a customer pastes text and gets it translated on the spot", async ({ browser }) => {
    // The text runs through the real MT engine.
    test.setTimeout(60_000);
    const customer = await pageAs(browser, SEED_REQUESTER_EMAIL);
    // A customer lands on the portal from a page that is not theirs.
    await customer.goto("/memories");
    await expect(customer).toHaveURL(/\/portal/);

    // The workflow's template brings its target languages; Enter translates.
    await expect(customer.getByTestId("portal-targets")).toContainText("DE");
    await customer.getByTestId("portal-text").fill("Welcome to the portal.");
    const translated = customer.waitForResponse(
      (r) => r.url().endsWith("/api/portal/translate") && r.request().method() === "POST",
    );
    await customer.getByTestId("portal-text").press("Enter");
    const res = await translated;
    expect(res.status(), await res.text()).toBe(200);

    const translation = customer.getByTestId("portal-text-translation-de");
    await expect(translation).not.toHaveValue("");
    await expect(translation).not.toHaveValue("Welcome to the portal.");
  });

  test("a customer corrects their file in the CAT editor and completes it", async ({ browser }) => {
    // The file runs through the real pipeline and MT engine.
    test.setTimeout(90_000);
    const customer = await pageAs(browser, SEED_REQUESTER_EMAIL);
    // Every call the editor makes must be one a customer may make: a 403
    // means a route or gate misses something the editor needs, and a 404 on
    // concordance or term lookup means their own project was refused.
    const refused: string[] = [];
    const watch = (page: Page) => page.on("response", (r) => {
      const p = new URL(r.url()).pathname;
      if ((r.status() === 403 && p.startsWith("/api/")) || (r.status() === 404 && /^\/api\/(tms\/concordance|terminology\/lookup)$/.test(p))) {
        refused.push(`${r.request().method()} ${p} ${r.status()}`);
      }
    });
    watch(customer);
    await customer.goto("/portal");
    // A file goes the moment it is picked, in the workflow's languages.
    await expect(customer.getByTestId("portal-targets")).toContainText("DE");
    const sent = customer.waitForResponse((r) => r.url().endsWith("/api/portal/requests") && r.request().method() === "POST");
    await customer.getByTestId("portal-files-input").setInputFiles([
      { name: "e2e-portal-edit.txt", mimeType: "text/plain", buffer: Buffer.from("Good morning.") },
    ]);
    const res = await sent;
    expect(res.status(), await res.text()).toBe(201);
    sentRequests.push({ id: (await res.json()).data.id, page: customer });

    // Open in editor shows from the start, disabled; it becomes a link once the translation is done.
    const edit = customer.getByTestId(/^portal-result-edit-\d+-de$/);
    await expect(edit).toHaveAttribute("href", /\/projects\/\d+\/jobs\/\d+\/edit$/, { timeout: 60_000 });
    // The editor opens in its own tab; the portal keeps the result and its Download.
    const opened = customer.context().waitForEvent("page");
    await edit.click();
    const editor = await opened;
    watch(editor);
    await expect(editor).toHaveURL(/\/projects\/\d+\/jobs\/\d+\/edit$/);
    await expect(customer).toHaveURL(/\/portal\?request=\d+$/);
    await expect(customer.getByTestId(/^portal-result-download-\d+-de$/)).toBeVisible();
    await expect(editor.locator('[data-segment-idx="0"]')).toContainText("Good morning.", { timeout: 15_000 });

    await editor.locator("[data-translation-cell]").first().click();
    await expect(segmentEditor(editor).first()).toBeVisible({ timeout: 5_000 });
    await editor.keyboard.press("ControlOrMeta+A");
    await editor.keyboard.type("Guten Morgen, korrigiert.");
    const confirmed = editor.waitForResponse(
      (r) => /\/files\/\d+\/translations\/\d+$/.test(new URL(r.url()).pathname) && r.request().method() === "PUT",
    );
    await editor.keyboard.press("ControlOrMeta+Enter");
    const saved = await confirmed;
    expect(saved.status(), await saved.text()).toBe(200);

    await editor.getByRole("button", { name: /^complete final step/i }).click();
    const completed = editor.waitForResponse((r) => /\/jobs\/\d+\/complete$/.test(new URL(r.url()).pathname));
    await editor.getByTestId("complete-confirm").click();
    expect((await completed).status()).toBe(200);
    await expect(editor).toHaveURL(/\/portal\?request=\d+$/);
    await expect(editor.getByTestId("portal-result-line")).toContainText("Completed");
    expect(refused, "calls the editor made that a customer may not").toEqual([]);
    await editor.close();

    // The first tab still has the result and its Download.
    await expect(customer.getByTestId(/^portal-result-download-\d+-de$/)).toBeVisible();
  });

  test("a customer finds their file request under Projects and reads its tabs, with no Tasks anywhere", async ({ browser }) => {
    // The file runs through the real pipeline and MT engine.
    test.setTimeout(90_000);
    const customer = await pageAs(browser, SEED_REQUESTER_EMAIL);
    // Every call these pages make must be one a customer may make.
    const refused: string[] = [];
    customer.on("response", (r) => {
      const p = new URL(r.url()).pathname;
      if (r.status() === 403 && p.startsWith("/api/")) refused.push(`${r.request().method()} ${p}`);
    });
    await customer.goto("/portal");
    // German only: one job per file, so each task row opens the editor.
    await expect(customer.getByTestId("portal-targets")).toContainText("DE");
    await customer.getByTestId("portal-targets-remove-fr").click();
    await customer.getByTestId("portal-targets-remove-es").click();
    await expect(customer.getByTestId("portal-targets")).not.toContainText("ES");
    const sent = customer.waitForResponse((r) => r.url().endsWith("/api/portal/requests") && r.request().method() === "POST");
    await customer.getByTestId("portal-files-input").setInputFiles([
      { name: "e2e-portal-project.txt", mimeType: "text/plain", buffer: Buffer.from("Hello project.") },
    ]);
    const res = await sent;
    expect(res.status(), await res.text()).toBe(201);
    const id: number = (await res.json()).data.id;
    sentRequests.push({ id, page: customer });
    await expect(customer.getByTestId(/^portal-result-edit-\d+-de$/)).toHaveAttribute("href", /\/edit$/, { timeout: 60_000 });

    await customer.getByTestId("nav-rail").getByRole("link", { name: "Projects" }).click();
    await expect(customer).toHaveURL(/\/projects$/);
    await expect(customer.getByText("New project")).toHaveCount(0);
    await customer.getByTestId(`project-row-${id}`).click();
    await expect(customer).toHaveURL(new RegExp(`/projects/${id}/files$`));
    await expect(customer.getByTestId("project-files")).toBeVisible();
    await expect(customer.locator("[data-guide='project.tabs']").getByRole("link")).toHaveText(["Files", "Analyses", "Workflow", "Settings", "History"]);
    await expect(customer.getByRole("button", { name: "Upload files" })).toHaveCount(0);
    await expect(customer.getByTestId(/^task-row-open-\d+$/)).toHaveAttribute("href", new RegExp(`/projects/${id}/jobs/\\d+/edit$`));

    // The other tabs, read-only: nothing to run, change or open elsewhere.
    const tabs = customer.locator("[data-guide='project.tabs']");
    await tabs.getByRole("link", { name: "Analyses" }).click();
    await expect(customer).toHaveURL(new RegExp(`/projects/${id}/analyses$`));
    await expect(customer.getByRole("heading", { name: "Saved analyses" })).toBeVisible();
    await expect(customer.getByRole("button", { name: "New analysis" })).toHaveCount(0);
    await tabs.getByRole("link", { name: "Workflow" }).click();
    await expect(customer.getByTestId("workflow-picker")).toBeVisible();
    await expect(customer.getByTestId("use-workflow-select")).toBeDisabled();
    await tabs.getByRole("link", { name: "Settings" }).click();
    await expect(customer.getByTestId("tm-section")).toBeVisible();
    await expect(customer.getByTestId("mt-router-select")).toBeDisabled();
    await expect(customer.getByTestId("mt-router-open")).toHaveCount(0);
    await tabs.getByRole("link", { name: "History" }).click();
    await expect(customer.getByTestId("project-history-list")).toBeVisible();
    await expect(customer.getByTestId("history-filter-user")).toHaveCount(0);

    await expect(customer.getByTestId("nav-rail").getByRole("link", { name: "Tasks" })).toHaveCount(0);
    await customer.goto("/tasks");
    await expect(customer).toHaveURL(/\/portal$/);
    expect(refused, "calls these pages made that a customer may not").toEqual([]);
  });

  test("a customer sends two files as one request, Download all gives one zip, and Recent projects keeps it, renamed", async ({ browser }) => {
    // The files run through the real pipeline and MT engine.
    test.setTimeout(90_000);
    const customer = await pageAs(browser, SEED_REQUESTER_EMAIL);
    await customer.goto("/portal");
    await expect(customer.getByTestId("portal-targets")).toContainText("DE");

    let posts = 0;
    customer.on("request", (r) => {
      if (r.url().endsWith("/api/portal/requests") && r.method() === "POST") posts++;
    });
    const sent = customer.waitForResponse((r) => r.url().endsWith("/api/portal/requests") && r.request().method() === "POST");
    await customer.getByTestId("portal-files-input").setInputFiles([
      { name: "e2e-portal-one.txt", mimeType: "text/plain", buffer: Buffer.from("The first file.") },
      { name: "e2e-portal-two.txt", mimeType: "text/plain", buffer: Buffer.from("The second file.") },
    ]);
    const res = await sent;
    expect(res.status(), await res.text()).toBe(201);
    const id: number = (await res.json()).data.id;
    sentRequests.push({ id, page: customer });
    expect(posts).toBe(1);

    await expect(customer.getByTestId("portal-result")).toHaveCount(1);
    await expect(customer.getByTestId("portal-result-file")).toHaveCount(2);
    const downloadAll = customer.getByTestId("portal-result-download-all");
    await expect(downloadAll).not.toHaveAttribute("aria-disabled", "true", { timeout: 60_000 });
    const archive = customer.waitForResponse((r) => r.url().includes(`/api/portal/requests/archive?ids=${id}`));
    await downloadAll.click();
    const zip = await archive;
    expect(zip.status()).toBe(200);
    expect(zip.headers()["content-type"]).toContain("zip");
    // One entry per file and language (two files in the workflow's three
    // languages): a zip's central directory names each entry in the clear,
    // after the signature PK\x01\x02.
    const body = (await zip.body()).toString("latin1");
    expect(body.split("PK\x01\x02").length - 1).toBe(6);
    expect(body).toContain("e2e-portal-one");
    expect(body).toContain("e2e-portal-two");

    // Back on the portal later, the request is a row under Recent projects,
    // named after both files, with Download all and Open project in its menu.
    await customer.goto("/portal");
    const recent = customer.getByTestId(`portal-recent-${id}`);
    await expect(recent).toContainText("e2e-portal-one.txt, e2e-portal-two.txt");
    await expect(recent.getByTestId(`portal-recent-download-all-${id}`)).toBeVisible();
    await recent.getByTestId(`portal-recent-menu-${id}`).click();
    await expect(customer.getByTestId(`portal-recent-menu-${id}-open`)).toHaveAttribute("href", `/projects/${id}`);

    // The customer renames it from the same menu.
    await customer.getByRole("menuitem", { name: "Rename" }).click();
    const field = recent.getByRole("textbox", { name: "Project name" });
    await field.fill("e2e portal renamed");
    const patched = customer.waitForResponse((r) => r.url().endsWith(`/api/portal/requests/${id}`) && r.request().method() === "PATCH");
    await field.press("Enter");
    expect((await patched).status()).toBe(200);
    await expect(recent).toContainText("e2e portal renamed");
  });
});
