import type { APIRequestContext, Page } from "@playwright/test";
import {
  authHeaders, expect, freshContext, inviteMember, login, loginAs, openInviteDialog, openMemberPage, pageAs, pickComboboxValue, test,
} from "./helpers";
import { emailedLink } from "./outbox";
import {
  SEED_ORG_NAME, SEED_VENDOR_ADMIN_EMAIL, SEED_VENDOR_IDLE_ADMIN_EMAIL, SEED_VENDOR_IDLE_LINGUIST_EMAIL,
  SEED_VENDOR_LINGUIST_EMAIL, SEED_VENDOR_ORG_NAME,
} from "../seed-identity";

// Vendor organizations: a client's owner or admin invites a vendor by name and
// admin email; accepting creates the vendor org, linked to the client, with the
// invitee as its admin. A vendor org sees Projects (admin, project manager) and
// Tasks (everyone) only.

/** Invites to revoke after the test, each with the token of the org that sent it. */
let revokeAfter: { id: number; headers: Record<string, string> }[] = [];
/** Members to remove after the test. */
let removeAfter: { id: number; headers: Record<string, string> }[] = [];
/** A vendor's AI switches to put back after the test. */
let restoreAIAccess: { path: string; headers: Record<string, string>; data: unknown } | null = null;
/** Vendor orgs to turn back on after the test, with the client's token. */
let enableAfter: { id: number; headers: Record<string, string> }[] = [];

// Best-effort, in afterEach and not in a `finally`: a `finally` shares the
// test's time budget, and a cleanup failure must not hide a real result.
test.afterEach(async ({ request }) => {
  for (const { id, headers } of revokeAfter) {
    await request.delete(`/api/invites/${id}`, { headers }).catch(() => {});
  }
  for (const { id, headers } of removeAfter) {
    await request.delete(`/api/members/${id}`, { headers }).catch(() => {});
  }
  if (restoreAIAccess) {
    const { path, headers, data } = restoreAIAccess;
    await request.put(path, { headers, data }).catch(() => {});
  }
  for (const { id, headers } of enableAfter) {
    await request.put(`/api/vendor-orgs/${id}/status`, { headers, data: { status: "active" } }).catch(() => {});
  }
  revokeAfter = [];
  removeAfter = [];
  restoreAIAccess = null;
  enableAfter = [];
});

/** Submit an invite form and return the created invite. */
async function submitInvite(page: Page, prefix: string): Promise<{ id: number; role: string; kind: string }> {
  const created = page.waitForResponse((r) => r.url().endsWith("/api/invites") && r.request().method() === "POST");
  await page.getByTestId(`${prefix}-submit`).click();
  const res = await created;
  expect(res.status(), `invite: ${await res.text()}`).toBe(201);
  return (await res.json()).data;
}

/** The left rail's links, by visible name. */
// The labels only: a count chip beside an item (tasks to answer, ready to
// deliver) is not part of its name.
async function navLabels(page: Page): Promise<string[]> {
  return page.getByTestId("nav-rail").getByRole("navigation").getByRole("link").evaluateAll(links =>
    links.map(link => {
      const label = link.cloneNode(true) as HTMLElement;
      label.querySelector('[data-testid="nav-rail-count"]')?.remove();
      return (label.textContent ?? "").trim();
    }));
}

test("an owner invites a vendor org by name and admin email", async ({ page }) => {
  await login(page);
  const headers = await authHeaders(page);
  const stamp = `${Date.now()}-${process.pid}`;
  const vendorName = `E2E Vendor ${stamp}`;
  const email = `vendor-admin-${stamp}@test.com`;

  // Vendor invites show on the Vendors list under Show: Pending invites.
  await page.goto("/org/people?vstatus=pending");
  await openInviteDialog(page, "vendor-invite");
  await page.getByTestId("vendor-invite-org-name").fill(vendorName);
  await page.getByTestId("vendor-invite-email").fill(email);
  const invite = await submitInvite(page, "vendor-invite");
  revokeAfter.push({ id: invite.id, headers });
  expect(invite.kind).toBe("vendor_org");
  expect(invite.role).toBe("admin");

  const row = page.getByTestId(`org-invite-row-${invite.id}`);
  await expect(row).toContainText(email);
  await expect(row.getByTestId(`invite-vendor-name-${invite.id}`)).toHaveText(vendorName);
  await expect(row).toContainText("Vendor org admin");
});

test("the seeded vendor admin sees Projects, Tasks, Integrations, Dashboards and API only", async ({ page }) => {
  await loginAs(page, SEED_VENDOR_ADMIN_EMAIL);
  await page.goto("/memories");
  // Every page outside the vendor org's few goes home.
  await expect(page).toHaveURL(/\/projects$/);
  await expect.poll(() => navLabels(page)).toEqual(["Projects", "Tasks", "Integrations", "Dashboards", "API"]);
  // The seed sends the vendor a project of its client's; the page lists it.
  const sent = (await (await page.request.get("/api/vendor-work/projects", { headers: await authHeaders(page) })).json()).data as { id: number; name: string }[];
  expect(sent.length, "the seed's vendor project").toBeGreaterThan(0);
  await expect(page.getByTestId(`vendor-project-${sent[0].id}`)).toContainText(sent[0].name);
  await expect(page.getByRole("button", { name: "New project" })).toHaveCount(0);

  // The account menu: Organization settings and MCP settings (connecting an AI
  // tool), but no Learn. The assistant's keys are on Integrations and the
  // personal access keys on API, both in the left menu.
  await expect(page.getByTestId("nav-rail").getByRole("link", { name: "API", exact: true })).toBeVisible();
  await page.getByRole("button", { name: /account menu/ }).click();
  await expect(page.getByRole("menuitem", { name: "Organization settings" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "MCP settings" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Learn" })).toHaveCount(0);
  await page.getByRole("menuitem", { name: "Organization settings" }).click();

  await expect(page).toHaveURL(/\/org\/people$/);
  await expect(page.getByText(`Vendor for ${SEED_ORG_NAME}`)).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Section" })).toHaveCount(0);
  await expect(page.getByTestId("vendor-invite-email")).toHaveCount(0);
});

// Its own test: two invites through the dialog take most of a test's time.
test("the seeded vendor admin invites a project manager and a linguist", async ({ page }) => {
  await loginAs(page, SEED_VENDOR_ADMIN_EMAIL);
  // Team invites show on the Team list under Show: Pending invites.
  await page.goto("/org/people/team?status=pending");
  await expect(page.getByText(`Vendor for ${SEED_ORG_NAME}`)).toBeVisible();

  const headers = await authHeaders(page);
  const stamp = `${Date.now()}-${process.pid}`;
  const invited: [string, string, string][] = [
    [`vendor-pm-${stamp}@test.com`, "project_manager", "Project manager"],
    [`vendor-linguist-${stamp}@test.com`, "linguist", "Linguist"],
  ];
  for (const [email, role, label] of invited) {
    await openInviteDialog(page, "member-invite");
    await page.getByTestId("member-invite-email").fill(email);
    await pickComboboxValue(page, "member-invite-role", role);
    const invite = await submitInvite(page, "member-invite");
    revokeAfter.push({ id: invite.id, headers });
    expect(invite.role).toBe(role);
    const row = page.getByTestId(`org-invite-row-${invite.id}`);
    await expect(row).toContainText(email);
    await expect(row).toContainText(label);
    // The toast sits bottom-right, over where the next role picker opens.
    const toast = page.locator("[data-sonner-toast]").filter({ hasText: `Invite sent to ${email}` });
    await toast.getByRole("button", { name: /close/i }).click();
    await expect(toast).toHaveCount(0);
  }
});

test("a vendor admin has no assistant once the client switches it off", async ({ page, browser }) => {
  await login(page);
  const headers = await authHeaders(page);
  type Vendor = { id: number; name: string; ai_access: { mcp: boolean; assistant: boolean; edits: boolean } };
  const vendors = (await (await page.request.get("/api/vendor-orgs", { headers })).json()).data as Vendor[];
  const vendor = vendors.find((v) => v.name === SEED_VENDOR_ORG_NAME);
  expect(vendor, "the seeded vendor org").toBeTruthy();
  const path = `/api/vendor-orgs/${vendor!.id}/ai-access`;
  const on = { ...vendor!.ai_access, assistant: true };
  restoreAIAccess = { path, headers, data: vendor!.ai_access };

  expect((await page.request.put(path, { headers, data: on })).status()).toBe(200);
  const admin = await pageAs(browser, SEED_VENDOR_ADMIN_EMAIL);
  await admin.goto("/tasks");
  await expect(admin.getByTestId("chat-launcher")).toBeVisible();

  expect((await page.request.put(path, { headers, data: { ...on, assistant: false } })).status()).toBe(200);
  await admin.reload();
  await expect(admin.getByRole("heading", { name: "Tasks" })).toBeVisible();
  await expect(admin.getByTestId("chat-launcher")).toHaveCount(0);
});

test("the seeded vendor linguist sees Tasks and API only", async ({ page }) => {
  await loginAs(page, SEED_VENDOR_LINGUIST_EMAIL);
  await page.goto("/projects");
  await expect(page).toHaveURL(/\/tasks$/);
  await expect.poll(() => navLabels(page)).toEqual(["Tasks", "API"]);
  await page.goto("/org");
  await expect(page).toHaveURL(/\/tasks$/);
});

// Read-only: Enable is covered by the API and component tests, and no API
// disables a member again, so the seed's idle people stay disabled. One test
// per identity: each is a page load against a cold cache, and three in one
// test outgrow its budget. The Disabled chip is a label; the row opens the
// page that holds Enable. Nothing here clicks it.
test.describe("a member disabled for disuse", () => {
  test("the client sees its vendor's disabled admin, with Enable", async ({ page }) => {
    // The page starts as the seed owner, in the client org.
    await page.goto(`/org/people?vq=${encodeURIComponent(SEED_VENDOR_ORG_NAME)}`);
    const vendorRow = page.getByRole("region", { name: "Vendors", exact: true }).getByRole("row").filter({ hasText: SEED_VENDOR_ADMIN_EMAIL });
    await expect(vendorRow.getByTestId("member-disabled")).toBeVisible();
    await vendorRow.click();
    await expect(page).toHaveURL(/\/org\/people\/vendors\/\d+\?vq=/);
    const vendorPage = page.getByTestId("vendor-org-page");
    await expect(page.getByRole("dialog").getByRole("heading", { name: SEED_VENDOR_ORG_NAME })).toBeVisible();
    await expect(vendorPage.getByRole("button", { name: `Enable ${SEED_VENDOR_IDLE_ADMIN_EMAIL}` })).toBeVisible();
    // The client enables admins only, and an enabled admin has nothing to enable.
    await expect(vendorPage.getByText(SEED_VENDOR_IDLE_LINGUIST_EMAIL)).toHaveCount(0);
    await expect(vendorPage.getByRole("button", { name: `Enable ${SEED_VENDOR_ADMIN_EMAIL}` })).toHaveCount(0);
  });

  test("the vendor admin sees it, and can set it back to Active", async ({ browser }) => {
    const admin = await pageAs(browser, SEED_VENDOR_ADMIN_EMAIL);
    await admin.goto("/org");
    await expect(admin).toHaveURL(/\/org\/people\/team$/);
    const memberRow = admin.getByTestId(/^member-row-/).filter({ hasText: SEED_VENDOR_IDLE_LINGUIST_EMAIL });
    await expect(memberRow.getByTestId("member-disabled")).toBeVisible();
    await expect(admin.getByTestId(/^member-row-/).filter({ hasText: SEED_VENDOR_LINGUIST_EMAIL }).getByTestId("member-disabled")).toHaveCount(0);
    await memberRow.click();
    await expect(admin).toHaveURL(/\/org\/people\/team\/\d+$/);
    const memberPage = admin.getByTestId("member-page");
    await expect(memberPage.getByTestId("member-access-disabled")).toContainText("Access disabled");
    await expect(memberPage.getByTestId("member-status-current")).toContainText("Disabled");
    await expect(memberPage.getByTestId("member-status-picker-active")).toBeEnabled();
  });

  test("the member is told why", async ({ browser }) => {
    const idle = await pageAs(browser, SEED_VENDOR_IDLE_LINGUIST_EMAIL);
    await idle.goto("/tasks");
    await expect(idle).toHaveURL(/\/awaiting-approval$/);
    await expect(idle.getByRole("heading", { name: `Your access to ${SEED_VENDOR_ORG_NAME} is disabled` })).toBeVisible();
  });
});

// Accepting a vendor-org invite creates the vendor org. No API deletes a
// vendor org, so the org and its admin stay; a linguist a test adds is
// removed. One test per identity, with as few page loads as it can: each
// load is against a cold cache in a new session.

/**
 * A vendor-org invite from the seed owner, the test's own page, sent through
 * the API with no page load. Revoked after the test unless accepted.
 */
async function inviteVendor(owner: Page): Promise<{ vendorName: string; adminEmail: string; link: string }> {
  const ownerHeaders = await authHeaders(owner);
  const stamp = `${Date.now()}-${process.pid}`;
  const vendorName = `E2E Vendor ${stamp}`;
  const adminEmail = `vendor-admin-${stamp}@test.com`;
  const created = await owner.request.post("/api/invites", {
    headers: ownerHeaders,
    data: { email: adminEmail, role: "admin", vendor_org_name: vendorName },
  });
  expect(created.status(), `vendor invite: ${await created.text()}`).toBe(201);
  revokeAfter.push({ id: (await created.json()).data.id, headers: ownerHeaders });
  return { vendorName, adminEmail, link: await emailedLink(owner, adminEmail, "/invite/") };
}

test("accepting a vendor invite sets up the vendor org", async ({ page, browser }) => {
  const { vendorName, link } = await inviteVendor(page);

  const invitee = await (await freshContext(browser)).newPage();
  await invitee.route("**/api/auth/dev-login", (route) => route.abort());
  await invitee.goto(link);
  await expect(invitee.getByTestId("invite-vendor-copy")).toHaveText(
    `Set up ${vendorName} as a vendor for ${SEED_ORG_NAME}. You'll be its admin.`,
  );
  await invitee.getByLabel("Name").fill("E2E Vendor Admin");
  await invitee.getByLabel("Password", { exact: true }).fill("E2e-password-42");
  await invitee.getByLabel("Confirm password").fill("E2e-password-42");
  const accepted = invitee.waitForResponse((r) => r.url().includes("/api/auth/accept-invite"));
  await invitee.getByRole("button", { name: /create account & join/i }).click();
  expect((await accepted).status()).toBe(200);

  // Its admin accepts the Store Terms for it first: no form ticked them when
  // the invitation made the org.
  await expect(invitee).toHaveURL(/\/store-terms$/);
  await expect(invitee.getByRole("link", { name: /OpenLoc Integration Store Terms/ })).toBeVisible();
  await invitee.getByTestId("accept-papers").check();
  const termsAccepted = invitee.waitForResponse((r) => r.url().endsWith("/api/store-terms/accept") && r.request().method() === "POST");
  await invitee.getByTestId("store-terms-accept-submit").click();
  expect((await termsAccepted).status()).toBe(200);

  // The new org is open, limited like any vendor org, and names its client.
  await expect(invitee.getByRole("heading", { name: "Projects" })).toBeVisible();
  await expect(invitee.getByText(`Projects that ${SEED_ORG_NAME} sends to ${vendorName} appear here.`)).toBeVisible();
  await expect.poll(() => navLabels(invitee)).toEqual(["Projects", "Tasks", "Integrations", "Dashboards", "API"]);
  await invitee.goto("/org");
  await expect(invitee).toHaveURL(/\/org\/people\/team$/);
  await expect(invitee.getByText(`Vendor for ${SEED_ORG_NAME}`)).toBeVisible();
});

/**
 * A new vendor org of the seed owner, accepted through the API in the test's
 * own request context: the answer sets the new admin's session cookie, which
 * must not replace the owner's. Its admin accepts the Store Terms. Returns
 * the admin's token headers.
 */
async function acceptedVendor(owner: Page, request: APIRequestContext): Promise<{
  vendorName: string; adminEmail: string; vendorHeaders: Record<string, string>;
}> {
  const { vendorName, adminEmail, link } = await inviteVendor(owner);
  const accepted = await request.post("/api/auth/accept-invite", {
    data: { token: link.split("/invite/")[1], password: "E2e-password-42", name: "E2E Vendor Admin" },
  });
  expect(accepted.status(), `accept ${adminEmail}: ${await accepted.text()}`).toBe(200);
  const vendorHeaders = { Authorization: `Bearer ${(await accepted.json()).token}` };
  // The admin accepts the Store Terms, as the held page asks at sign-in.
  const terms = await request.post("/api/store-terms/accept", { headers: vendorHeaders });
  expect(terms.status(), `Store Terms of ${vendorName}: ${await terms.text()}`).toBe(200);
  return { vendorName, adminEmail, vendorHeaders };
}

test("a new vendor org's admin invites a linguist, who sees Tasks and API only", async ({ page, browser, request }) => {
  const { vendorHeaders } = await acceptedVendor(page, request);

  const linguistEmail = `vendor-linguist-${Date.now()}-${process.pid}@test.com`;
  const linguist = await inviteMember(page, linguistEmail, "linguist", vendorHeaders);
  removeAfter.push({ id: linguist.userId, headers: vendorHeaders });

  const linguistPage = await pageAs(browser, linguistEmail);
  await linguistPage.goto("/projects");
  await expect(linguistPage).toHaveURL(/\/tasks$/);
  await expect.poll(() => navLabels(linguistPage)).toEqual(["Tasks", "API"]);
});

// Offboarding turns access off without deleting anything. Each test works on
// a vendor org of its own, never the seed's, and turns it back on after.
test.describe("offboarding", () => {
  test("the client disables a vendor org, whose admin is then shut out", async ({ page, browser, request }) => {
    const { vendorName, adminEmail } = await acceptedVendor(page, request);
    await page.goto("/org/people");
    await page.getByTestId("vendor-search").fill(vendorName);
    // Wait for the search to reach the URL: a debounced write landing after
    // the row click would replace the vendor dialog's address.
    await expect(page).toHaveURL(/[?&]vq=/);
    const row = page.getByTestId(/^vendor-org-row-/).filter({ hasText: vendorName });
    await row.click();
    await expect(page).toHaveURL(/\/org\/people\/vendors\/\d+\?vq=/);
    const dialog = page.getByRole("dialog");
    await expect(dialog.getByRole("heading", { name: vendorName })).toBeVisible();
    await dialog.getByTestId("vendor-org-status-picker-disabled").click();
    await dialog.getByTestId("vendor-org-status-note").fill("Contract ended");
    await dialog.getByTestId("vendor-org-save").click();
    const disabled = page.waitForResponse((r) => /\/api\/vendor-orgs\/\d+\/status$/.test(r.url()));
    await page.getByTestId("vendor-org-save-confirm").click();
    const res = await disabled;
    expect(res.status(), `disable: ${await res.text()}`).toBe(200);
    const vendorId = Number(res.url().match(/vendor-orgs\/(\d+)\//)![1]);
    enableAfter.push({ id: vendorId, headers: await authHeaders(page) });
    // Save closes the dialog to the People page, still searched, whose row shows the status.
    await expect(dialog).toBeHidden();
    await expect(page).toHaveURL(/\/org\/people\/vendors\?vq=/);
    await expect(page.getByTestId("vendor-search")).toHaveValue(vendorName);
    await expect(row.getByTestId(`vendor-status-${vendorId}`)).toHaveText("Disabled");
    await row.click();
    await expect(page).toHaveURL(new RegExp(`/org/people/vendors/${vendorId}\\?vq=`));
    // The status chip sits in the dialog's header, beside the name.
    await expect(dialog.getByTestId("vendor-org-status-chip")).toHaveText("Disabled");
    await expect(dialog.getByTestId("vendor-org-status-current")).toContainText("Contract ended");

    const admin = await pageAs(browser, adminEmail);
    await admin.goto("/projects");
    await expect(admin).toHaveURL(/\/awaiting-approval$/);
    await expect(admin.getByRole("heading", { name: `${vendorName} is not available` })).toBeVisible();
  });

  test("a vendor admin puts a linguist on hold, then disables them without removing them", async ({ page, browser, request }) => {
    const { adminEmail, vendorHeaders } = await acceptedVendor(page, request);
    const linguistEmail = `vendor-offboarded-${Date.now()}-${process.pid}@test.com`;
    const linguist = await inviteMember(page, linguistEmail, "linguist", vendorHeaders);
    removeAfter.push({ id: linguist.userId, headers: vendorHeaders });

    const admin = await pageAs(browser, adminEmail);
    await admin.goto("/org");
    await expect(admin).toHaveURL(/\/org\/people\/team$/);
    const memberRow = admin.getByTestId(`member-row-${linguist.userId}`);
    const memberPage = await openMemberPage(admin, linguist.userId);
    const statusPath = `/api/members/${linguist.userId}/status`;
    await memberPage.getByTestId("member-status-picker-on_hold").click();
    const held = admin.waitForResponse((r) => r.url().endsWith(statusPath));
    await admin.getByTestId("member-save").click();
    expect((await held).status()).toBe(200);
    // Save closes the dialog to the Team list, whose row shows the status.
    await expect(memberPage).toBeHidden();
    await expect(memberRow.getByTestId("vendor-status-on_hold")).toBeVisible();

    await memberRow.click();
    await memberPage.getByTestId("member-status-picker-disabled").click();
    await memberPage.getByTestId("member-status-note").fill("Left the agency");
    await admin.getByTestId("member-save").click();
    const disabled = admin.waitForResponse((r) => r.url().endsWith(statusPath));
    await admin.getByTestId("member-save-confirm").click();
    expect((await disabled).status()).toBe(200);
    await expect(memberPage).toBeHidden();
    await expect(memberRow.getByTestId("member-offboarded")).toBeVisible();
    await memberRow.click();
    await expect(memberPage.getByTestId("member-access-disabled")).toContainText("An admin turned this access off.");
    // The chip sits in the member dialog's header, beside the name.
    await expect(admin.getByRole("dialog").getByTestId("member-offboarded")).toBeVisible();
  });
});
