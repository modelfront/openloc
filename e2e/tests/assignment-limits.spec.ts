import type { Page } from "@playwright/test";
import {
  authHeaders, expect, getSeedProjectId, inviteMember, openMemberPage, openTaskSteps, openVendorPage, pageAs,
  pickMultiComboboxValues, test,
} from "./helpers";
import {
  SEED_GLOBEX_ADMIN_EMAIL, SEED_INITECH_ORG_NAME, SEED_LINGUIST_EMAIL, SEED_NEWCOMER_EMAIL, SEED_NEWCOMER_NAME,
} from "../seed-identity";

// Step and domain limits: the client's owner sets a member's and a vendor
// org's steps and domains; a vendor's admin picks only what the client
// allows, and is warned about what nobody can take; the Assign menu greys
// out whoever may not take the tasks.

interface Limits { steps: { id: number; name: string }[]; domains: { id: number; name: string }[] }

/** Members to remove, and limits to put back, after the test. */
let removeAfter: { id: number; headers: Record<string, string> }[] = [];
let restoreAfter: { path: string; headers: Record<string, string>; data: unknown }[] = [];

test.afterEach(async ({ request }) => {
  for (const { path, headers, data } of restoreAfter) {
    await request.put(path, { headers, data }).catch(() => {});
  }
  for (const { id, headers } of removeAfter) {
    await request.delete(`/api/members/${id}`, { headers }).catch(() => {});
  }
  restoreAfter = [];
  removeAfter = [];
});

/** The org's step definitions by name. */
async function stepId(page: Page, name: string): Promise<number> {
  const res = await page.request.get("/api/step-definitions", { headers: await authHeaders(page) });
  const step = ((await res.json()).data as { id: number; name: string }[]).find(s => s.name === name);
  expect(step, `step ${name}`).toBeTruthy();
  return step!.id;
}

/** A member of the page's org, by email, from the manager list. */
async function memberId(page: Page, email: string): Promise<number> {
  const res = await page.request.get("/api/members", { headers: await authHeaders(page) });
  const m = ((await res.json()).data as { id: number; email: string }[]).find(x => x.email === email);
  expect(m, `member ${email}`).toBeTruthy();
  return m!.id;
}

const ANY = { step_definition_ids: [], domain_value_ids: [] };

test("the owner limits a new member to Review on the member's page", async ({ page }) => {
  const email = `limits-${Date.now()}-${process.pid}@test.com`;
  const { userId } = await inviteMember(page, email, "linguist");
  removeAfter.push({ id: userId, headers: await authHeaders(page) });
  const review = await stepId(page, "Review");

  const memberPage = await openMemberPage(page, userId, email);
  // A linguist takes tasks, so their page also edits language pairs.
  await expect(memberPage.getByTestId("pair-row-0")).toBeVisible();
  await expect(memberPage.getByTestId("member-steps")).toContainText("Any step");
  await expect(memberPage.getByTestId("member-domains")).toContainText("Any domain");
  await pickMultiComboboxValues(page, "member-steps", [String(review)]);
  await expect(memberPage.getByTestId("member-steps")).not.toContainText("Any step");

  const saved = page.waitForResponse(r => r.url().endsWith(`/api/members/${userId}/limits`) && r.request().method() === "PUT");
  // Save sits in the member dialog's header, beside the name.
  await page.getByRole("dialog").getByTestId("member-save").click();
  const res = await saved;
  expect(res.status(), await res.text()).toBe(200);
  await expect(memberPage).toHaveCount(0);

  const page1 = await page.request.get(`/api/members/page?q=${encodeURIComponent(email)}`, { headers: await authHeaders(page) });
  const row = ((await page1.json()).data as { id: number; limits: Limits }[]).find(m => m.id === userId);
  expect(row?.limits.steps.map(s => s.name)).toEqual(["Review"]);
  expect(row?.limits.domains).toEqual([]);
});

test("the owner limits a vendor org's steps on the vendor's page", async ({ page }) => {
  const headers = await authHeaders(page);
  const list = await page.request.get(`/api/vendor-orgs?q=${encodeURIComponent(SEED_INITECH_ORG_NAME)}`, { headers });
  const vendor = ((await list.json()).data as { id: number; name: string }[]).find(v => v.name === SEED_INITECH_ORG_NAME)!;
  restoreAfter.push({ path: `/api/vendor-orgs/${vendor.id}/limits`, headers, data: ANY });
  const translation = await stepId(page, "Translation");

  const vendorPage = await openVendorPage(page, vendor.id, SEED_INITECH_ORG_NAME);
  // Save sits in the vendor dialog's header, beside the name.
  const save = page.getByRole("dialog").getByTestId("vendor-org-save");
  await expect(save).toBeDisabled();
  await pickMultiComboboxValues(page, "vendor-org-steps", [String(translation)]);

  const saved = page.waitForResponse(r => r.url().endsWith(`/api/vendor-orgs/${vendor.id}/limits`) && r.request().method() === "PUT");
  await save.click();
  const res = await saved;
  expect(res.status(), await res.text()).toBe(200);
  expect(((await res.json()).data as Limits).steps.map(s => s.name)).toEqual(["Translation"]);
  await expect(vendorPage).toHaveCount(0);

  const after = await page.request.get(`/api/vendor-orgs?q=${encodeURIComponent(SEED_INITECH_ORG_NAME)}`, { headers });
  const row = ((await after.json()).data as { id: number; limits: Limits }[]).find(v => v.id === vendor.id);
  expect(row?.limits.steps.map(s => s.name)).toEqual(["Translation"]);
});

test("a vendor admin picks only the client's allowed domains, and the warning follows", async ({ browser }) => {
  const admin = await pageAs(browser, SEED_GLOBEX_ADMIN_EMAIL);
  const headers = await authHeaders(admin);
  const options = (await (await admin.request.get("/api/vendor-work/limit-options", { headers })).json()).data as {
    domains: { id: number; name: string }[];
  };
  // The seed lets Globex work on Finance and Legal only.
  expect(options.domains.map(d => d.name).sort()).toEqual(["Finance", "Legal"]);
  const finance = options.domains.find(d => d.name === "Finance")!.id;
  const legal = options.domains.find(d => d.name === "Legal")!.id;
  // The page of an admin alone holds no steps or domains (they take no tasks),
  // so the test adds a linguist of the vendor's own, limited to Finance like
  // the seed's admin: nobody can work on Legal.
  const email = `globex-linguist-${Date.now()}-${process.pid}@test.com`;
  const { userId } = await inviteMember(admin, email, "linguist", headers);
  removeAfter.push({ id: userId, headers });
  const limited = await admin.request.put(`/api/members/${userId}/limits`, {
    headers, data: { step_definition_ids: [], domain_value_ids: [finance] },
  });
  expect(limited.status(), await limited.text()).toBe(200);

  await admin.goto(`/org/people/team?q=${encodeURIComponent(email)}`);
  await expect(admin.getByTestId("vendor-limits-warning")).toContainText("Nobody can work on domain “Legal”.");
  const memberPage = await openMemberPage(admin, userId);
  await memberPage.getByTestId("member-domains").click();
  const popover = admin.locator('[data-slot="popover-content"]');
  await expect(popover.getByRole("option")).toHaveCount(3); // Any domain, Finance, Legal
  await admin.keyboard.press("Escape");
  await pickMultiComboboxValues(admin, "member-domains", [String(legal)]);

  const saved = admin.waitForResponse(r => r.url().endsWith(`/api/members/${userId}/limits`) && r.request().method() === "PUT");
  await admin.getByRole("dialog").getByTestId("member-save").click();
  expect((await saved).status()).toBe(200);
  // Save goes back to the Team list, where the warning is gone.
  await expect(memberPage).toHaveCount(0);
  await expect(admin).toHaveURL(/\/org\/people\/team(\?|$)/);
  await expect(admin.getByTestId("vendor-limits-warning")).toHaveCount(0);
});

test("the Team list names the linguists with no language pair", async ({ page }) => {
  await page.goto("/org/people/team");
  await expect(page.getByTestId("members-no-pairs-banner")).toContainText(SEED_NEWCOMER_NAME);
});

test("the Assign menu greys out someone with no pair for the task, with the reason", async ({ page }) => {
  const projectId = await getSeedProjectId(page);
  const newcomer = await memberId(page, SEED_NEWCOMER_EMAIL);
  const linguist = await memberId(page, SEED_LINGUIST_EMAIL);
  await page.goto(`/projects/${projectId}`);
  await openTaskSteps(page);
  await page.locator('[data-testid^="task-select-job:"]').first().click();
  await page.getByTestId("bulk-assign-btn").click();

  const refused = page.getByTestId(`bulk-assign-user-${newcomer}`);
  await expect(refused).toHaveAttribute("data-disabled", /.*/);
  await expect(refused).toContainText("language pair");
  const offered = page.getByTestId(`bulk-assign-user-${linguist}`);
  await expect(offered).not.toHaveAttribute("data-disabled", /.*/);
  // Best match first: the linguist with the pair says why, above the refused newcomer.
  await expect(offered).toContainText("match");
  await expect(offered).toContainText(/active jobs?/);
  const order = await page.locator('[data-testid^="bulk-assign-user-"]').evaluateAll(els => els.map(el => el.getAttribute("data-testid")));
  expect(order.indexOf(`bulk-assign-user-${linguist}`)).toBeLessThan(order.indexOf(`bulk-assign-user-${newcomer}`));
  // A greyed name opens no confirmation.
  await refused.click({ force: true });
  await expect(page.getByTestId("assign-confirm-who")).toHaveCount(0);
});
