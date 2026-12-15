import { test, expect } from "@playwright/test";
import { login, createIsolatedCATJob, deleteProjectViaAPI, segmentEditor } from "./helpers";

// A translator puts a non-breaking space with Ctrl/Cmd+Shift+Space and any
// other symbol from the toolbar's symbols menu, at the caret; the confirmed
// translation keeps both characters.

test.describe("CAT editor — non-breaking space and symbols menu", () => {
  let projectId: number | null = null;

  test.afterEach(async ({ page }) => {
    if (projectId != null) await deleteProjectViaAPI(page, projectId).catch(() => {});
    projectId = null;
  });

  test("the shortcut and the menu insert at the caret, and the confirm saves them", async ({ page }) => {
    test.slow();
    await login(page);
    const job = await createIsolatedCATJob(page, {
      fileName: `special-chars-${Date.now()}.txt`,
      content: "The screen is 5.2 in wide.\n",
      targetLanguages: ["fr"],
      onCreated: id => { projectId = id; },
    });
    await job.navigateToEditor(/The screen is/);

    const menuButton = page.getByRole("button", { name: "Insert symbol" });
    await expect(menuButton, "off while no segment is open").toHaveAttribute("aria-disabled", "true");

    await page.locator('[data-segment-idx="0"]').getByText("The screen is").click();
    const editor = segmentEditor(page);
    await expect(editor).toBeVisible();
    await editor.click();
    await page.keyboard.type("5.2");
    await page.keyboard.press("ControlOrMeta+Shift+Space");
    await page.keyboard.type("in");

    await menuButton.click();
    await page.getByRole("menuitem", { name: /^Em dash/ }).click();
    await expect(page.getByRole("menu")).toHaveCount(0);
    // The caret is back in the segment, after the inserted dash.
    await page.keyboard.type("ok");
    await expect(editor).toHaveText("5.2\u00A0in\u2014ok");

    // From the keyboard: typing the start of a name in the open menu picks it.
    await menuButton.click();
    await expect(page.getByRole("menu")).toBeVisible();
    await page.keyboard.type("ell");
    await expect(page.getByRole("menuitem", { name: /^Ellipsis/ })).toHaveAttribute("data-highlighted");
    await page.keyboard.press("Enter");
    await expect(editor).toHaveText("5.2\u00A0in\u2014ok\u2026");

    const confirm = page.waitForResponse(r => r.request().method() === "PUT" && /\/translations\/\d+$/.test(r.url()));
    await page.keyboard.press("ControlOrMeta+Enter");
    const res = await confirm;
    expect(res.status()).toBe(200);
    expect(res.request().postDataJSON()?.human_text).toBe("5.2\u00A0in\u2014ok\u2026");
  });
});
