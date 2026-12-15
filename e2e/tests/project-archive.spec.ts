import { test, expect } from "@playwright/test";
import { createProjectViaAPI, deleteProjectViaAPI, login } from "./helpers";

// Archive from the Projects list, find the project under the Archived status,
// and unarchive it from the banner on its page.
test.describe("Project archive", () => {
  let projectId: number | undefined;

  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test.afterEach(async ({ page }) => {
    if (projectId) await deleteProjectViaAPI(page, projectId);
    projectId = undefined;
  });

  test("archive from the list, find it under Archived, unarchive from its page", async ({ page }) => {
    test.setTimeout(20_000);
    const name = `E2E Archive ${Date.now()}-${test.info().workerIndex}`;
    projectId = await createProjectViaAPI(page, name);
    const id = projectId;
    const row = page.getByRole("link", { name: new RegExp(name) });

    await page.goto(`/projects?q=${encodeURIComponent(name)}`);
    await expect(row).toBeVisible();
    await expect(page.getByRole("button", { name: /^Status/ })).toContainText("Active");

    // The row action asks first, then archives without opening the project.
    await row.hover();
    await page.getByTestId(`archive-project-${id}`).click();
    await expect(page.getByRole("alertdialog")).toContainText(`Archive project "${name}"?`);
    const archived = page.waitForResponse(r => r.url().endsWith(`/api/projects/${id}/archive`) && r.request().method() === "POST");
    await page.getByTestId("confirm-archive-project").click();
    expect((await archived).ok()).toBe(true);
    await expect(page).toHaveURL(/\/projects\?/);
    await expect(row).toHaveCount(0);

    // The Archived status lists it, with its chip.
    await page.getByRole("button", { name: /^Status/ }).click();
    await page.getByTestId("filter-status-archived").click();
    await expect(page).toHaveURL(/status=archived/);
    await expect(row).toBeVisible();
    await expect(page.getByTestId(`project-archived-chip-${id}`)).toBeVisible();

    // Its page says it is archived; Unarchive brings it back.
    await row.click();
    const banner = page.getByTestId("project-archived-banner");
    await expect(banner).toBeVisible();
    const unarchived = page.waitForResponse(r => r.url().endsWith(`/api/projects/${id}/unarchive`) && r.request().method() === "POST");
    await page.getByTestId("unarchive-project").click();
    expect((await unarchived).ok()).toBe(true);
    await expect(banner).toHaveCount(0);

    await page.goto(`/projects?q=${encodeURIComponent(name)}`);
    await expect(row).toBeVisible();
  });
});
