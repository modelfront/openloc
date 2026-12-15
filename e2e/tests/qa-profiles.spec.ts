import { test, expect, type Page } from "@playwright/test";
import { readFileSync } from "node:fs";
import { deleteViaAPI, login, pickComboboxOption, selectTargetLanguages } from "./helpers";

// Every profile createProfileViaUI made, recorded as soon as the server
// answers, so the afterEach below deletes it even when a later wait times out.
const madeByUI: number[] = [];
test.afterEach(async ({ page }) => {
  for (const id of madeByUI.splice(0)) {
    await page.request.delete(`/api/qa-profiles/${id}`).catch(() => {});
  }
});

/**
 * Create a QA profile through the New QA profile form on the list and return
 * its id, read from the POST response. Create opens the new profile's page.
 */
async function createProfileViaUI(page: Page, name: string, description?: string): Promise<number> {
  await page.goto("/quality");
  await page.getByRole("button", { name: /new qa profile/i }).click();
  await page.getByPlaceholder(/e\.g\. strict qa/i).fill(name);
  if (description) await page.getByPlaceholder(/optional description/i).fill(description);
  const [res] = await Promise.all([
    page.waitForResponse(r => /\/api\/qa-profiles\/?$/.test(r.url()) && r.request().method() === "POST"),
    page.getByRole("button", { name: /^create$/i }).click(),
  ]);
  expect(res.ok(), `create QA profile: ${res.status()}`).toBe(true);
  const id = (await res.json()).data.id as number;
  madeByUI.push(id);
  await expect(page).toHaveURL(new RegExp(`/quality/${id}$`));
  await expect(page.getByTestId("qa-rules-panel")).toBeVisible({ timeout: 10000 });
  return id;
}

/** A profile's rules as the server stores them: check type → "on/<severity>" or "off/<severity>". */
async function rulesViaAPI(page: Page, id: number): Promise<Record<string, string>> {
  const res = await page.request.get(`/api/qa-profiles/${id}`);
  expect(res.ok(), `get QA profile ${id}: ${res.status()}`).toBe(true);
  const rules = (await res.json()).data.rules as { check_type: string; enabled: boolean; severity: string }[];
  return Object.fromEntries(rules.map(r => [r.check_type, `${r.enabled ? "on" : "off"}/${r.severity}`]));
}

test.describe("QA profiles", () => {
  // A profile a test created, deleted best-effort after it with its own
  // timeout budget.
  let createdProfileId: number | undefined;
  // Profiles a test makes besides `createdProfileId` (a duplicate's copy).
  const extraProfileIds: number[] = [];

  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test.afterEach(async ({ page }) => {
    if (createdProfileId === undefined) return;
    await page.request.delete(`/api/qa-profiles/${createdProfileId}`).catch(() => {});
    createdProfileId = undefined;
  });

  test.afterEach(async ({ page }) => {
    for (const id of extraProfileIds.splice(0)) {
      await page.request.delete(`/api/qa-profiles/${id}`).catch(() => {});
    }
  });

  test("the list shows the seeded profile, and a row opens its page with its checks and severity options", async ({ page }) => {
    await page.getByRole("link", { name: /qa profiles/i }).click();
    await expect(page).toHaveURL(/\/quality/);
    await expect(page.getByRole("heading", { name: /qa profiles/i })).toBeVisible();
    await expect(page.getByText(/standard qa/i).first()).toBeVisible();
    await expect(page.getByText(/all checks enabled/i).first()).toBeVisible();
    await page.getByText(/standard qa/i).first().click();
    await expect(page).toHaveURL(/\/quality\/\d+$/);
    await expect(page.getByRole("navigation", { name: /breadcrumb/i }).getByRole("link", { name: "QA profiles" })).toBeVisible();

    // The checks load in their groups (wait for API).
    await expect(page.getByTestId("qa-group-completeness").getByText(/empty target/i)).toBeVisible({ timeout: 10000 });
    await expect(page.getByText(/tag checks/i).first()).toBeVisible();
    await expect(page.getByText(/number consistency/i).first()).toBeVisible();
    await expect(page.getByText(/punctuation/i).first()).toBeVisible();

    // Each rule offers the four severity options as chip-shaped buttons.
    await expect(page.getByRole("button", { name: "Disabled", exact: true }).first()).toBeVisible();
    await expect(page.getByRole("button", { name: "Error", exact: true }).first()).toBeVisible();
    await expect(page.getByRole("button", { name: "Warning", exact: true }).first()).toBeVisible();
  });

  test("clicking the active severity disables a rule; a severity re-enables it", async ({ page }) => {
    // Use a fresh profile so we don't mutate the shared demo data.
    const profileName = `E2E QA toggle ${Date.now()}`;
    const profileId = await createProfileViaUI(page, profileName);

    try {
      // The tag_checks sub-checks only render while the rule is enabled, so their
      // visibility is a clean observable signal of the enabled/disabled state.
      const tagRow = page.getByTestId("qa-rule-tag_checks");
      await expect(tagRow).toBeVisible({ timeout: 10000 });

      const ruleSaved = () =>
        page.waitForResponse(r => /\/qa-profiles\/\d+\/rules$/.test(r.url()) && r.request().method() === "POST");

      // Normalize to a known state: disabled -> no sub-checks.
      await Promise.all([ruleSaved(), tagRow.getByRole("button", { name: "Disabled", exact: true }).click()]);
      await expect(page.getByText(/missing tags/i)).toHaveCount(0);

      // Clicking a severity while disabled re-enables the rule -> sub-checks appear.
      await Promise.all([ruleSaved(), tagRow.getByRole("button", { name: "Warning", exact: true }).click()]);
      await expect(page.getByText(/missing tags/i).first()).toBeVisible({ timeout: 5000 });

      // Clicking the now-active severity again disables the rule -> sub-checks vanish.
      await Promise.all([ruleSaved(), tagRow.getByRole("button", { name: "Warning", exact: true }).click()]);
      await expect(page.getByText(/missing tags/i)).toHaveCount(0);
    } finally {
      await deleteViaAPI(page, `/api/qa-profiles/${profileId}`, `QA profile ${profileId}`);
    }
  });

  test("the number checks are listed, and the number format mode is saved", async ({ page }) => {
    const profileName = `E2E QA number format ${Date.now()}`;
    createdProfileId = await createProfileViaUI(page, profileName);

    const panel = page.getByTestId("qa-rules-panel");
    const numbers = page.getByTestId("qa-rule-number_consistency");
    await expect(numbers).toBeVisible({ timeout: 10000 });
    for (const label of ["Number format", "Dates", "Times", "Units"]) {
      await expect(panel.getByText(label, { exact: true })).toBeVisible();
    }

    const ruleSaved = () =>
      page.waitForResponse(r => /\/qa-profiles\/\d+\/rules$/.test(r.url()) && r.request().method() === "POST");
    const formatRow = page.getByTestId("qa-rule-number_format");

    // Enabling the rule saves the default mode and shows the mode toggle.
    const [enabled] = await Promise.all([ruleSaved(), formatRow.getByRole("button", { name: "Warning", exact: true }).click()]);
    expect(enabled.request().postDataJSON()).toMatchObject({ check_type: "number_format", enabled: true, severity: "warning", config: { mode: "allow" } });
    const mode = page.getByTestId("qa-number-format-mode");
    await expect(mode.getByRole("radio", { name: "Source or target format" })).toHaveAttribute("aria-checked", "true");

    const [switched] = await Promise.all([ruleSaved(), mode.getByRole("radio", { name: "Target format only" }).click()]);
    expect(switched.ok(), `save mode: ${switched.status()}`).toBe(true);
    expect(switched.request().postDataJSON()).toMatchObject({ check_type: "number_format", config: { mode: "require" } });

    // After a reload the profile still requires the target format.
    await page.reload();
    await expect(page.getByTestId("qa-number-format-mode").getByRole("radio", { name: "Target format only" }))
      .toHaveAttribute("aria-checked", "true", { timeout: 10000 });
  });

  test("languages' number format shows while the rule is on, and is kept while it is off", async ({ page }) => {
    const profileName = `E2E QA number languages ${Date.now()}`;
    createdProfileId = await createProfileViaUI(page, profileName);

    const formatRow = page.getByTestId("qa-rule-number_format");
    await expect(formatRow).toBeVisible({ timeout: 10000 });
    const block = page.getByTestId("qa-number-format-languages");
    await expect(block).toHaveCount(0);

    const ruleSaved = () =>
      page.waitForResponse(r => /\/qa-profiles\/\d+\/rules$/.test(r.url()) && r.request().method() === "POST");
    await Promise.all([ruleSaved(), formatRow.getByRole("button", { name: "Warning", exact: true }).click()]);
    await expect(block).toBeVisible();

    await selectTargetLanguages(page, block.getByTestId("lang"), ["es", "de"]);
    await pickComboboxOption(page, page.getByTestId("qa-number-format-new-format"), "1 234,56");
    const add = page.getByTestId("qa-number-format-add");
    await expect(add).toHaveText("Add 2 languages");
    const languages = [{ language: "es", decimal: ",", group: " " }, { language: "de", decimal: ",", group: " " }];
    const [saved] = await Promise.all([ruleSaved(), add.click()]);
    expect(saved.ok(), `save languages: ${saved.status()}`).toBe(true);
    expect(saved.request().postDataJSON()).toMatchObject({ check_type: "number_format", enabled: true, config: { mode: "allow", languages } });
    await expect(page.getByTestId("qa-number-format-es")).toContainText("1 234,56");
    await expect(page.getByTestId("qa-number-format-de")).toContainText("1 234,56");

    // Off: the list is hidden, and the save keeps it.
    const [off] = await Promise.all([ruleSaved(), formatRow.getByRole("button", { name: "Disabled", exact: true }).click()]);
    expect(off.request().postDataJSON()).toMatchObject({ check_type: "number_format", enabled: false, config: { languages } });
    await expect(block).toHaveCount(0);

    // After a reload, turning it back on shows the kept languages.
    await page.reload();
    await expect(formatRow).toBeVisible({ timeout: 10000 });
    await expect(block).toHaveCount(0);
    await Promise.all([ruleSaved(), formatRow.getByRole("button", { name: "Warning", exact: true }).click()]);
    await expect(page.getByTestId("qa-number-format-es")).toContainText("1 234,56", { timeout: 10000 });
    await expect(page.getByTestId("qa-number-format-de")).toContainText("1 234,56");

    // A language already in the list is not offered again.
    const popover = page.locator('[data-slot="popover-content"]');
    await page.getByTestId("qa-number-format-languages").getByTestId("lang").click();
    await expect(popover).toHaveCount(1);
    const search = popover.getByPlaceholder(/search languages/i);
    await search.fill("fr");
    await expect(popover.getByTestId("lang-option-fr")).toBeVisible();
    await search.fill("es");
    await expect(popover.getByTestId("lang-option-es-mx")).toBeVisible();
    await expect(popover.getByTestId("lang-option-es")).toHaveCount(0);
    await page.keyboard.press("Escape");
    await expect(popover).toHaveCount(0);
  });

  // The error under the name field takes its own line: the name and
  // description inputs and the buttons stay where they were, level.
  test("the name error moves nothing in the new-profile form", async ({ page }) => {
    await page.goto("/quality");
    await page.getByRole("button", { name: /new qa profile/i }).click();
    const name = page.getByPlaceholder(/e\.g\. strict qa/i);
    const description = page.getByPlaceholder(/optional description/i);
    const create = page.getByRole("button", { name: /^create$/i });
    const tops = async () => Promise.all([name, description, create].map(async l => (await l.boundingBox())!.y));
    const before = await tops();

    await name.fill("x");
    await name.fill("");
    await name.press("Tab");
    await expect(page.getByText(/name is required/i)).toBeVisible();

    expect(await tops()).toEqual(before);
    const [n, c] = [(await name.boundingBox())!, (await create.boundingBox())!];
    expect(Math.abs((n.y + n.height / 2) - (c.y + c.height / 2))).toBeLessThanOrEqual(1);
  });

  test("the new-profile form keeps its buttons inside the card, and stacks its fields on a phone", async ({ page }) => {
    // 780 px: just above the width where the row starts to wrap. 375 px: a phone.
    for (const width of [780, 375]) {
      await page.setViewportSize({ width, height: 900 });
      await page.goto("/quality");
      await page.getByRole("button", { name: /new qa profile/i }).click();
      const cancel = page.getByRole("button", { name: /^cancel$/i });
      const form = page.locator("form").filter({ has: cancel });
      const [f, c] = [(await form.boundingBox())!, (await cancel.boundingBox())!];
      expect(c.x + c.width, `Cancel inside the card at ${width}px`).toBeLessThanOrEqual(f.x + f.width);
    }
    const name = (await page.getByPlaceholder(/e\.g\. strict qa/i).boundingBox())!;
    const description = (await page.getByPlaceholder(/optional description/i).boundingBox())!;
    expect(description.y, "the description under the name on a phone").toBeGreaterThanOrEqual(name.y + name.height);
  });

  test("can create and delete a QA profile", async ({ page }) => {
    const profileName = `E2E QA ${Date.now()}`;
    const profileId = await createProfileViaUI(page, profileName, "Test profile");

    try {
      // The list deletes, behind a confirmation.
      await page.getByRole("navigation", { name: /breadcrumb/i }).getByRole("link", { name: "QA profiles" }).click();
      await expect(page.getByTestId(`qa-profile-row-${profileId}`)).toContainText(profileName);
      await page.getByTestId(`qa-profile-delete-${profileId}`).click();
      await Promise.all([
        page.waitForResponse(r => r.url().endsWith(`/api/qa-profiles/${profileId}`) && r.request().method() === "DELETE"),
        page.getByRole("alertdialog").getByRole("button", { name: /delete/i }).click(),
      ]);
      await expect(page.getByTestId(`qa-profile-row-${profileId}`)).toHaveCount(0);
    } finally {
      // 404 (already gone) when the UI delete above succeeded; removes the profile when it did not.
      await deleteViaAPI(page, `/api/qa-profiles/${profileId}`, `QA profile ${profileId}`);
    }
  });

  test("renaming a QA profile on its page saves it and the list shows the new name", async ({ page }) => {
    const initialName = `E2E QA Rename Happy ${Date.now()}`;
    const renamedName = `${initialName} (renamed)`;
    createdProfileId = await createProfileViaUI(page, initialName, "Rename test");

    await page.getByTestId("rename-qa-profile").click();
    const renameInput = page.getByRole("textbox", { name: /^rename$/i });
    await renameInput.fill(renamedName);
    const [saved] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith(`/api/qa-profiles/${createdProfileId}`) && r.request().method() === "PATCH"),
      renameInput.press("Enter"),
    ]);
    expect(saved.ok(), `rename: ${saved.status()}`).toBe(true);
    // The description is kept.
    expect(saved.request().postDataJSON()).toEqual({ name: renamedName, description: "Rename test" });
    await expect(page.getByText(/QA profile saved/i).first()).toBeVisible();

    await page.getByRole("navigation", { name: /breadcrumb/i }).getByRole("link", { name: "QA profiles" }).click();
    await expect(page.getByTestId(`qa-profile-row-${createdProfileId}`)).toContainText(renamedName);
  });

  test("a failed rename shows an error toast and keeps the old name", async ({ page }) => {
    const initialName = `E2E QA Rename Fail ${Date.now()}`;
    createdProfileId = await createProfileViaUI(page, initialName, "Failure test");

    // The PATCH fails with a 500: the page must say so.
    await page.route("**/api/qa-profiles/*", async route => {
      if (route.request().method() !== "PATCH") return route.continue();
      await route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ error: { message: "simulated server failure" } }) });
    });
    await page.getByTestId("rename-qa-profile").click();
    const renameInput = page.getByRole("textbox", { name: /^rename$/i });
    await renameInput.fill(`${initialName} (rename attempt)`);
    await renameInput.press("Enter");

    await expect(page.getByText(/Failed to save the QA profile/i).first()).toBeVisible();
    await expect(page.getByRole("navigation", { name: /breadcrumb/i })).toContainText(initialName);
    await expect(page.getByRole("navigation", { name: /breadcrumb/i })).not.toContainText("(rename attempt)");
    await page.unroute("**/api/qa-profiles/*");
  });

  test("a group's All control sets every check of the group in one request", async ({ page }) => {
    createdProfileId = await createProfileViaUI(page, `E2E QA group ${Date.now()}`);
    const groupSaved = () =>
      page.waitForResponse(r => /\/qa-profiles\/\d+\/rules$/.test(r.url()) && r.request().method() === "PUT");
    const numbers = ["number_consistency", "number_format", "date_consistency", "time_consistency", "unit_conversion"];
    const actions = page.getByTestId("qa-group-actions-numbers");

    const [on] = await Promise.all([groupSaved(), actions.getByRole("button", { name: "Error", exact: true }).click()]);
    expect(on.ok(), `group save: ${on.status()}`).toBe(true);
    expect(await rulesViaAPI(page, createdProfileId)).toEqual(Object.fromEntries(numbers.map(c => [c, "on/error"])));
    // Every row of the group shows it, and Number format's own settings appear.
    await expect(page.getByTestId("qa-number-format-mode")).toBeVisible();

    const [off] = await Promise.all([groupSaved(), actions.getByRole("button", { name: "Disabled", exact: true }).click()]);
    expect(off.ok(), `group save: ${off.status()}`).toBe(true);
    expect(await rulesViaAPI(page, createdProfileId)).toEqual(Object.fromEntries(numbers.map(c => [c, "off/error"])));
    await expect(page.getByTestId("qa-number-format-mode")).toHaveCount(0);

    // A collapsed group hides its checks; the others stay open.
    await page.getByTestId("qa-group-numbers").getByRole("button", { name: /numbers & locale/i }).click();
    await expect(page.getByTestId("qa-rule-number_consistency")).toHaveCount(0);
    await expect(page.getByTestId("qa-rule-empty_target")).toBeVisible();
  });

  test("Duplicate opens a copy with the same rules", async ({ page }) => {
    const profileName = `E2E QA dup ${Date.now()}`;
    createdProfileId = await createProfileViaUI(page, profileName);
    const typography = page.getByTestId("qa-group-actions-typography");
    await Promise.all([
      page.waitForResponse(r => /\/qa-profiles\/\d+\/rules$/.test(r.url()) && r.request().method() === "PUT"),
      typography.getByRole("button", { name: "Info", exact: true }).click(),
    ]);

    const [dup] = await Promise.all([
      page.waitForResponse(r => /\/qa-profiles\/\d+\/duplicate$/.test(r.url())),
      page.getByTestId("duplicate-qa-profile").click(),
    ]);
    expect(dup.status()).toBe(201);
    const copy = (await dup.json()).data as { id: number; name: string };
    extraProfileIds.push(copy.id);
    expect(copy.name).toBe(`${profileName} (copy)`);
    await expect(page).toHaveURL(new RegExp(`/quality/${copy.id}$`));
    await expect(page.getByRole("navigation", { name: /breadcrumb/i })).toContainText(copy.name);
    expect(await rulesViaAPI(page, copy.id)).toEqual(await rulesViaAPI(page, createdProfileId));
  });
});

test.describe("QA profile custom regex rules", () => {
  const created: number[] = [];

  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test.afterEach(async ({ page }) => {
    while (created.length) {
      await deleteViaAPI(page, `/api/qa-profiles/${created.pop()}`, "QA profile");
    }
  });

  test("add a regex rule with a non-breaking space, export the profile and import it back", async ({ page }) => {
    const profileName = `E2E QA regex ${Date.now()}`;
    created.push(await createProfileViaUI(page, profileName));

    await page.getByTestId("add-regex-rule").click();
    await page.getByTestId("regex-name").fill("Space before unit");
    const pattern = page.getByTestId("regex-pattern");
    await pattern.fill("\\d(kg)");
    await pattern.evaluate((el: HTMLInputElement) => el.setSelectionRange(2, 2));
    await page.getByRole("button", { name: "NBSP", exact: true }).first().click();
    await expect(page.getByTestId("special-space-preview")).toContainText("NBSP");
    await page.getByTestId("regex-message").fill("Use a non-breaking space before the unit.");
    const [saved] = await Promise.all([
      page.waitForResponse(r => /\/api\/qa-profiles\/\d+\/rules$/.test(r.url()) && r.request().method() === "POST"),
      page.getByTestId("regex-save").click(),
    ]);
    expect(saved.ok(), `save regex rule: ${saved.status()}`).toBe(true);
    const rule = (await saved.json()).data;
    expect(rule.config.pattern).toBe("\\d\u00a0(kg)");
    await expect(page.getByTestId(`regex-rule-${rule.id}`)).toContainText("Space before unit");

    const [download] = await Promise.all([
      page.waitForEvent("download"),
      page.getByTestId("export-qa-profile").click(),
    ]);
    const text = readFileSync(await download.path(), "utf8");
    expect(text).toContain("\\\\d\u00a0(kg)");

    await page.goto("/quality");
    const [imported] = await Promise.all([
      page.waitForResponse(r => /\/api\/qa-profiles\/import$/.test(r.url())),
      page.getByTestId("import-qa-profile-input").setInputFiles({ name: "profile.json", mimeType: "application/json", buffer: Buffer.from(text, "utf8") }),
    ]);
    expect(imported.status(), `import: ${await imported.text()}`).toBe(201);
    const copy = (await imported.json()).data;
    created.push(copy.id);
    expect(copy.name).toBe(`${profileName} (2)`);
    await expect(page).toHaveURL(new RegExp(`/quality/${copy.id}$`));
    await expect(page.getByTestId(/^regex-rule-/)).toContainText("Space before unit");
  });

  test("a pattern the server refuses shows its reason under the field", async ({ page }) => {
    const profileName = `E2E QA regex bad ${Date.now()}`;
    created.push(await createProfileViaUI(page, profileName));

    await page.getByTestId("add-regex-rule").click();
    await page.getByTestId("regex-name").fill("Broken");
    await page.getByTestId("regex-pattern").fill("a*");
    await page.getByTestId("regex-message").fill("Never shown.");
    const [res] = await Promise.all([
      page.waitForResponse(r => /\/api\/qa-profiles\/\d+\/rules$/.test(r.url()) && r.request().method() === "POST"),
      page.getByTestId("regex-save").click(),
    ]);
    expect(res.status()).toBe(400);
    await expect(page.getByText(/matches empty text/i)).toBeVisible();
  });

  // Rules whose config is a set of sub-checks: the one switched off, and one
  // that stays on.
  const subCheckRules = [
    {
      checkType: "placeables", name: "Placeables", off: /alphanumerics/i, stays: /variables/i,
      on: { urls_emails: true, codes: true, variables: true },
      saved: { urls_emails: true, codes: false, variables: true },
    },
    {
      checkType: "whitespace", name: "Whitespace", off: /space before punctuation/i, stays: /multiple spaces/i,
      on: { multiple_spaces: true, leading_trailing: true, before_punctuation: true },
      saved: { multiple_spaces: true, leading_trailing: true, before_punctuation: false },
    },
  ];
  for (const rule of subCheckRules) {
    test(`the ${rule.name} check saves its sub-checks`, async ({ page }) => {
      const profileName = `E2E QA ${rule.checkType} ${Date.now()}`;
      created.push(await createProfileViaUI(page, profileName));

      const row = page.getByTestId(`qa-rule-${rule.checkType}`);
      await expect(row).toBeVisible({ timeout: 10000 });
      const subs = page.getByTestId(`qa-sub-checks-${rule.checkType}`);
      await expect(subs).toHaveCount(0);
      const ruleSaved = () =>
        page.waitForResponse(r => /\/qa-profiles\/\d+\/rules$/.test(r.url()) && r.request().method() === "POST");

      const [on] = await Promise.all([ruleSaved(), row.getByRole("button", { name: "Warning", exact: true }).click()]);
      expect(on.request().postDataJSON()).toMatchObject({ check_type: rule.checkType, enabled: true, config: rule.on });
      await expect(subs.getByRole("checkbox")).toHaveCount(3);

      const [off] = await Promise.all([ruleSaved(), subs.getByLabel(rule.off).click()]);
      expect(off.ok(), `save sub-check: ${off.status()}`).toBe(true);
      expect(off.request().postDataJSON()).toMatchObject({ config: rule.saved });
      expect((await off.json()).data.config).toEqual(rule.saved);

      await page.reload();
      await expect(subs.getByLabel(rule.off)).not.toBeChecked({ timeout: 10000 });
      await expect(subs.getByLabel(rule.stays)).toBeChecked();
    });
  }

  test("a long regex rule is cut with an ellipsis and keeps the page inside the window", async ({ page }) => {
    const profileName = `E2E QA long regex ${Date.now()}`;
    const id = await createProfileViaUI(page, profileName);
    created.push(id);
    // One unbroken pattern, far wider than the page column: nothing in it lets the line wrap.
    const pattern = `(${Array.from({ length: 40 }, (_, i) => `Weekday${i}`).join("|")})`;
    const saved = await page.request.post(`/api/qa-profiles/${id}/rules`, {
      data: {
        check_type: "regex", enabled: true, severity: "warning",
        config: { name: "Weekdays", mode: "target_must_not_match", pattern, message: "Weekday", target_languages: [], ignore_case: false },
      },
    });
    expect(saved.ok(), `save regex rule: ${saved.status()}`).toBe(true);
    const ruleId: number = (await saved.json()).data.id;

    await page.reload();
    const row = page.getByTestId(`regex-rule-${ruleId}`);
    await expect(row.getByText(pattern)).toBeAttached();
    const layout = await row.evaluate((el, pat) => {
      const main = document.querySelector("main")!;
      // The line holding the pattern: one line, cut, with its full text still in it.
      const line = [...el.querySelectorAll<HTMLElement>(".truncate")].find(n => n.textContent?.includes(pat))!;
      return {
        main: main.clientWidth, content: main.scrollWidth,
        rowRight: el.getBoundingClientRect().right, mainRight: main.getBoundingClientRect().right,
        lineCut: line.scrollWidth > line.clientWidth,
      };
    }, pattern);
    expect(layout.content, "the page scrolls sideways").toBeLessThanOrEqual(layout.main);
    expect(layout.rowRight, "the rule row ends past the page").toBeLessThanOrEqual(layout.mainRight);
    expect(layout.lineCut, "the pattern line is not cut with an ellipsis").toBe(true);
  });
});
