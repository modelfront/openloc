import type { Page } from "@playwright/test";
import { authHeaders, expect, test } from "./helpers";
import {
  SEED_DOMAIN_CUSTOMER_EMAIL, SEED_DOMAIN_CUSTOMER_NAME, SEED_REQUESTER_EMAIL, SEED_REQUESTER_NAME,
} from "../seed-identity";

// People > Customers: the org's email domain first, then each customer with
// what they may use in the portal. An owner gives a customer who joined
// through the domain rights of their own. Among the seed's customers are
// Rita, invited, with her own right to human workflows, and Dana, who joined
// through the domain and follows its rights; both sort onto the first page.

/** What the rights icon says, by whether human workflows are allowed. */
const RIGHTS_LABEL = { human: "AI and human translation", ai: "AI translation only" } as const;
const rightsLabel = (human: boolean) => (human ? RIGHTS_LABEL.human : RIGHTS_LABEL.ai);

/** A customer's portal rights to put back after the test (null: follow the domain). */
let restoreRights: { userId: number; human: boolean | null; headers: Record<string, string> } | undefined;

// In afterEach and not in a `finally`: the hook has its own time budget.
test.afterEach(async ({ request }) => {
  if (!restoreRights) return;
  const { userId, human, headers } = restoreRights;
  restoreRights = undefined;
  const res = await request.put(`/api/members/${userId}/portal-rights`, { headers, data: { human } });
  expect(res.ok(), `restore portal rights: ${res.status()} ${await res.text()}`).toBe(true);
});

/** A member of the org by email, with their own portal rights. */
async function member(page: Page, email: string): Promise<{ id: number; portal_human: boolean | null }> {
  const res = await page.request.get(`/api/members/page?q=${encodeURIComponent(email)}`, { headers: await authHeaders(page) });
  expect(res.ok(), `members page: ${res.status()}`).toBe(true);
  const m = ((await res.json()).data as { id: number; email: string; portal_human: boolean | null }[]).find(x => x.email === email);
  expect(m, `member ${email}`).toBeTruthy();
  return { id: m!.id, portal_human: m!.portal_human ?? null };
}

test("the owner gives a domain customer rights of her own, with human workflows", async ({ page }) => {
  const headers = await authHeaders(page);
  const settingsRes = await page.request.get("/api/org/settings", { headers });
  expect(settingsRes.ok(), `org settings: ${settingsRes.status()}`).toBe(true);
  const settings = (await settingsRes.json()) as { domain: string | null; domain_portal_human: boolean };
  expect(settings.domain, "the seed org has an email domain").toBeTruthy();
  const domain = settings.domain!;

  const dana = await member(page, SEED_DOMAIN_CUSTOMER_EMAIL);
  const rita = await member(page, SEED_REQUESTER_EMAIL);
  // Dana goes back to following the domain whatever happens below.
  restoreRights = { userId: dana.id, human: null, headers };
  expect(dana.portal_human, "precondition: Dana follows the domain").toBeNull();
  expect(rita.portal_human, "precondition: Rita has her own right to human workflows").toBe(true);

  await page.goto("/org/people/customers");

  const strip = page.getByTestId("customer-defaults");
  await expect(strip.getByTestId("customer-defaults-rights")).toContainText(settings.domain_portal_human ? "Yes" : "No, AI only");
  await expect(strip.getByTestId("customer-defaults-domain")).toContainText(`Portal sign-up for @${domain}`);

  // Dana is set to Default: the default's icon, marked Default.
  const danaRow = page.getByTestId(`customer-row-${dana.id}`);
  await expect(danaRow).toContainText(SEED_DOMAIN_CUSTOMER_NAME);
  await expect(danaRow).toContainText(SEED_DOMAIN_CUSTOMER_EMAIL);
  await expect(danaRow).toContainText("Email domain");
  await expect(page.getByTestId(`customer-rights-${dana.id}`)).toHaveAttribute("aria-label", rightsLabel(settings.domain_portal_human));
  await expect(page.getByTestId(`customer-rights-default-${dana.id}`)).toHaveText("Default");

  // Rita has her own rights, with human workflows.
  const ritaRow = page.getByTestId(`customer-row-${rita.id}`);
  await expect(ritaRow).toContainText(SEED_REQUESTER_NAME);
  await expect(ritaRow).toContainText("Invitation");
  await expect(page.getByTestId(`customer-rights-${rita.id}`)).toHaveAttribute("aria-label", RIGHTS_LABEL.human);
  await expect(page.getByTestId(`customer-rights-${rita.id}`)).toHaveAttribute("data-rights", "human");
  await expect(page.getByTestId(`customer-rights-default-${rita.id}`)).toHaveCount(0);

  // Dana's page: how she joined, and her rights.
  await danaRow.click();
  await expect(page).toHaveURL(new RegExp(`/org/people/customers/${dana.id}$`));
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("heading", { name: SEED_DOMAIN_CUSTOMER_NAME })).toBeVisible();
  await expect(page.getByTestId("customer-email")).toHaveText(SEED_DOMAIN_CUSTOMER_EMAIL);
  await expect(page.getByTestId("customer-joined")).toContainText(`Joined through @${domain}`);
  const rights = page.getByTestId("customer-rights");
  await expect(rights.locator('[aria-checked="true"]')).toHaveText("Default");
  await expect(page.getByTestId("customer-rights-save")).toBeDisabled();

  await page.getByTestId("customer-rights-yes").click();
  await expect(rights.locator('[aria-checked="true"]')).toHaveText("Yes");

  const [saved] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith(`/api/members/${dana.id}/portal-rights`) && r.request().method() === "PUT"),
    page.getByTestId("customer-rights-save").click(),
  ]);
  expect(saved.status(), await saved.text()).toBe(200);
  expect(saved.request().postDataJSON()).toEqual({ human: true });
  expect((await saved.json()).data.portal_human).toBe(true);

  // Saving goes back to the list, where she has her own rights, with the human icon.
  await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(/\/org\/people\/customers$/);
  await expect(page.getByTestId(`customer-rights-default-${dana.id}`)).toHaveCount(0);
  await expect(page.getByTestId(`customer-rights-${dana.id}`)).toHaveAttribute("aria-label", RIGHTS_LABEL.human);
  await expect(page.getByTestId(`customer-rights-${dana.id}`)).toHaveAttribute("data-rights", "human");

  // And the server keeps it.
  expect((await member(page, SEED_DOMAIN_CUSTOMER_EMAIL)).portal_human).toBe(true);
});
