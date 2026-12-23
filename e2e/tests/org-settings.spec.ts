import { authHeaders, expect, freshContext, inviteMember, login, openInviteDialog, openMemberPage, signInWithToken, test } from "./helpers";
import { emailedLink } from "./outbox";
import { totpCode } from "./totp";

const API = "";

test.describe("Org Settings", () => {
  // A member a test created, removed after it with the owner's token. In an
  // afterEach rather than the test's finally: the hook has its own time
  // budget, so a slow test body cannot leave the member behind.
  let createdMember: { userId: number; ownerHeaders: Record<string, string> } | undefined;
  // An invite a test created, revoked after it the same way.
  let createdInvite: { id: number; headers: Record<string, string> } | undefined;
  // The address of a person who asked for access, whose open request is dismissed.
  let asker: { email: string; headers: Record<string, string> } | undefined;
  test.afterEach(async ({ request }) => {
    if (asker) {
      const { email, headers } = asker;
      asker = undefined;
      const res = await request.get(`${API}/api/join-requests?q=${encodeURIComponent(email)}`, { headers }).catch(() => null);
      const open = res?.ok() ? ((await res.json()).data as { id: number }[]) : [];
      for (const { id } of open) await request.delete(`${API}/api/join-requests/${id}`, { headers }).catch(() => {});
    }
    if (createdInvite) {
      await request.delete(`${API}/api/invites/${createdInvite.id}`, { headers: createdInvite.headers }).catch(() => {});
      createdInvite = undefined;
    }
    if (!createdMember) return;
    await request.delete(`${API}/api/members/${createdMember.userId}`, { headers: createdMember.ownerHeaders }).catch(() => {});
    createdMember = undefined;
  });

  test.beforeEach(async ({ page }) => {
    await login(page);
    await page.getByRole("button", { name: /account/i }).click();
    await page.getByText(/organization settings/i).click();
  });

  // The org settings a test changed, put back after it with the owner's token.
  let restoreSettings: { data: Record<string, unknown>; headers: Record<string, string> } | undefined;
  test.afterEach(async ({ request }) => {
    if (!restoreSettings) return;
    const res = await request.put(`${API}/api/org/settings`, { headers: restoreSettings.headers, data: restoreSettings.data });
    restoreSettings = undefined;
    expect(res.ok(), `restore org settings: ${res.status()} ${await res.text()}`).toBe(true);
  });

  // Both tests change the same tenant-wide switch, so they run one after the other.
  test.describe("Portal sign-up", () => {
    test.describe.configure({ mode: "serial" });

    test("the email domain page turns domain sign-up on and off", async ({ page }) => {
      const headers = await authHeaders(page);
      const before = await page.request.get(`${API}/api/org/settings`, { headers });
      expect(before.ok(), `read org settings: ${before.status()}`).toBe(true);
      const { open_registration: initial, domain } = (await before.json()) as { open_registration: boolean; domain: string | null };
      expect(domain, "the seed org has an email domain").toBeTruthy();
      // The flag is tenant-wide: the afterEach puts the original value back even when a step below fails.
      restoreSettings = { data: { open_registration: initial }, headers };

      await page.goto("/org/people/customers");
      await page.getByTestId("customer-defaults-change").click();
      await expect(page).toHaveURL(/\/org\/people\/customers\/domain$/);
      await expect(page.getByRole("dialog").getByRole("heading", { name: `Everyone at @${domain}` })).toBeVisible();
      const toggle = page.getByRole("switch", { name: `Anyone at @${domain} can sign up on the Portal` });
      await expect(toggle).toHaveAttribute("aria-checked", String(initial));

      const save = page.getByTestId("customer-domain-save");
      const settingsSaved = () =>
        page.waitForResponse(r => r.url().endsWith("/api/org/settings") && r.request().method() === "PUT");
      const saveFlipped = async (to: boolean) => {
        await toggle.click();
        await expect(toggle).toHaveAttribute("aria-checked", String(to));
        // The switch is a draft: the footer Save sends it, then the window closes on the Customers list.
        const [res] = await Promise.all([settingsSaved(), save.click()]);
        expect(res.ok(), `save domain sign-up: ${res.status()}`).toBe(true);
        expect(res.request().postDataJSON(), "only the changed field is sent").toEqual({ open_registration: to });
        expect((await res.json()).open_registration, "the PUT stores the new value").toBe(to);
        await expect(page.getByRole("dialog")).toHaveCount(0);
        await expect(page).toHaveURL(/\/org\/people\/customers$/);
      };
      await expect(save).toBeDisabled();
      await saveFlipped(!initial);
    });

    test("the Portal's sign-in page lets a new person in, or sends the admins a request while it is off", async ({ page, browser }) => {
      // Two people, and full page loads after each sign-in.
      test.slow();
      const headers = await authHeaders(page);
      const before = await page.request.get(`${API}/api/org/settings`, { headers });
      const { open_registration: initial, domain } = (await before.json()) as { open_registration: boolean; domain: string };
      restoreSettings = { data: { open_registration: initial }, headers };
      const openPortal = async (on: boolean) => {
        const res = await page.request.put(`${API}/api/org/settings`, { headers, data: { open_registration: on } });
        expect(res.ok(), `turn Portal sign-up ${on ? "on" : "off"}: ${res.status()}`).toBe(true);
      };
      const email = `portal-${Date.now()}@${domain}`;

      await openPortal(false);
      const visitor = await (await freshContext(browser)).newPage();
      await visitor.goto("/portal/sign-in");
      await expect(visitor.getByRole("heading", { name: "Sign in to the Portal" })).toBeVisible();
      await visitor.getByPlaceholder("you@newco.io").fill(email);
      await visitor.getByRole("button", { name: "Log in as" }).click();
      await expect(visitor.getByRole("heading", { name: "The Portal is off for your organization" })).toBeVisible();
      const me = await visitor.request.get(`${API}/api/auth/me`);
      expect(me.ok(), `the visitor's identity: ${me.status()}`).toBe(true);
      const userId = (await me.json()).data.id;
      expect(userId, "the visitor's id").toBeGreaterThan(0);
      createdMember = { userId, ownerHeaders: headers };
      asker = { email, headers };
      const asked = visitor.waitForResponse((r) => r.url().endsWith("/api/auth/portal/request"));
      await visitor.getByRole("button", { name: "Request access" }).click();
      expect((await asked).status()).toBe(204);
      await expect(visitor.getByTestId("join-request-sent")).toBeVisible();

      // The owner finds the request, and its Invite opens Invite customer.
      await page.goto(`/org/people/team?status=requests&q=${encodeURIComponent(email)}`);
      const row = page.locator('[data-testid^="join-request-row-"]').filter({ hasText: email });
      await expect(row).toContainText("Portal");
      await row.locator('[data-testid^="join-request-invite-"]').click();
      await expect(page.getByTestId("customer-invite-email")).toHaveValue(email);
      await page.keyboard.press("Escape");

      // The app's own sign-in makes nobody a customer, even while the Portal is on.
      await openPortal(true);
      await visitor.goto("/");
      await expect(visitor).toHaveURL(/\/create-org$/);

      const joined = visitor.waitForResponse((r) => r.url().endsWith("/api/auth/portal/join"));
      await visitor.goto("/portal/sign-in");
      expect((await joined).ok(), "the join lets the visitor in").toBe(true);
      await expect(visitor).toHaveURL(/\/portal$/);
      await expect(visitor.getByTestId("portal-shell")).toBeVisible();

      // The customer role alone leads back to the Portal's page, also in a
      // browser that never opened it.
      await visitor.evaluate(() => localStorage.removeItem("openloc.portal-sign-in"));
      await visitor.reload();
      await expect(visitor.getByTestId("portal-shell")).toBeVisible();
      await visitor.getByRole("button", { name: /account/i }).click();
      await visitor.getByRole("menuitem", { name: "Sign out" }).click();
      await expect(visitor).toHaveURL(/\/portal\/sign-in\?signedout=1$/);
      await expect(visitor.getByRole("heading", { name: "Sign in to the Portal" })).toBeVisible();
    });
  });

  // Owners and admins invite team members, vendors and customers from the
  // People tab: one page with the three lists stacked, no second tab row.
  test("the Organization page has People, Settings and Usage tabs", async ({ page }) => {
    const sectionNav = page.getByRole("navigation", { name: "Section" });
    await expect(sectionNav).toHaveCount(1);
    await expect(sectionNav.getByRole("link")).toHaveText(["People", "Settings", "Usage"]);
    await expect(page).toHaveURL(/\/org\/people$/);

    await openInviteDialog(page, "member-invite");
    await expect(page.getByTestId("member-invite-email")).toBeVisible();
    await page.keyboard.press("Escape");

    await openInviteDialog(page, "vendor-invite");
    await expect(page.getByTestId("vendor-invite-email")).toBeVisible();
    await page.keyboard.press("Escape");

    await openInviteDialog(page, "customer-invite");
    await expect(page.getByTestId("customer-invite-email")).toBeVisible();
  });

  test("a project manager has no Organization page", async ({ page }) => {
    // Five full page loads — sign-in, then each redirect checked from a fresh
    // load — which is more than the default budget under a busy run.
    test.slow();
    const email = `pm-org-${Date.now()}@test.com`;
    const ownerHeaders = await authHeaders(page);
    const pm = await inviteMember(page, email);
    createdMember = { userId: pm.userId, ownerHeaders };
    await signInWithToken(page, pm.token);
    await page.goto("/projects");
    await page.getByRole("button", { name: /account/i }).click();
    await expect(page.getByRole("menuitem", { name: "Settings", exact: true })).toBeVisible();
    await expect(page.getByText(/organization settings/i)).toHaveCount(0);

    for (const path of ["/org", "/org/people/team", "/org/people/customers", "/org/settings", "/org/vendors", "/vendors"]) {
      await page.goto(path);
      await expect(page, `${path} sends a project manager to Projects`).toHaveURL(/\/projects$/);
    }
  });

  test("can change member role", async ({ page }) => {
    // Self-isolated: invites a second member via API, performs the role
    // change in the UI, asserts the toast; the afterEach removes the member.
    test.setTimeout(20_000);
    const memberEmail = `org-role-test-${Date.now()}@test.com`;
    // Setup: create a second member so the role-change UI has someone to act on.
    // beforeEach already opened the Team list and the member only appears after
    // a fresh load, so create THEN open the list searched for them (it is paged).
    const ownerHeaders = await authHeaders(page);
    const { userId: memberUserId } = await inviteMember(page, memberEmail);
    createdMember = { userId: memberUserId, ownerHeaders };

    await page.goto(`/org/people/team?q=${encodeURIComponent(memberEmail)}`);
    // Scope by the new member's row testid: a text-filtered ancestor also
    // contains the owner's row, and changing the owner's role is rejected.
    const newMemberRow = page.getByTestId(`member-row-${memberUserId}`);
    await expect(
      newMemberRow,
      "newly invited member row should be visible",
    ).toBeVisible({ timeout: 5000 });
    const roleChip = newMemberRow.getByTestId(`member-role-${memberUserId}`);
    await expect(roleChip, "role chip for new member").toHaveText("Project manager");

    // Invite created them as project_manager; switch to linguist on their page.
    const newRole = "linguist";
    const memberPage = await openMemberPage(page, memberUserId);
    // The window keeps the Team list's search in the address.
    await expect(page).toHaveURL(new RegExp(`/org/people/team/${memberUserId}\\?q=`));
    // One Roles picker: add Linguist, then remove Project manager.
    const popover = page.locator('[data-slot="popover-content"]');
    await memberPage.getByTestId("member-roles").click();
    await expect(popover).toHaveCount(1, { timeout: 3000 });
    const linguistRow = popover.getByTestId(`member-roles-option-${newRole}`);
    await linguistRow.click();
    await expect(linguistRow).toHaveAttribute("data-checked", "true");
    const pmRow = popover.getByTestId("member-roles-option-project_manager");
    await pmRow.click();
    await expect(pmRow).toHaveAttribute("data-checked", "false");
    await page.keyboard.press("Escape");
    await expect(popover).toHaveCount(0, { timeout: 3000 });
    // Save sits in the member dialog's header, beside the name.
    await page.getByRole("dialog").getByTestId("member-save").click();

    // Downgrading an existing member to linguist prompts a confirmation that
    // explains they'll be added to the Vendors list. Confirm to proceed.
    const confirm = page.locator('[data-slot="alert-dialog-content"]');
    await expect(confirm).toBeVisible({ timeout: 3000 });
    await expect(confirm).toContainText(/only the tasks assigned to them/i);
    const saved = page.waitForResponse(r => r.url().includes(`/api/members/${memberUserId}/role`) && r.request().method() === "PUT");
    await confirm.getByRole("button", { name: /change to linguist/i }).click();
    expect((await saved).ok(), "role change request should succeed").toBe(true);

    // OBSERVABLE OUTCOME: toast confirms the role change, Save goes back to the
    // Team list, still searched, and the row's chip reflects it.
    await expect(page.getByText(/is now/i).first()).toBeVisible({ timeout: 5000 });
    await expect(page).toHaveURL(/\/org\/people\/team\?q=/);
    await expect(memberPage).toHaveCount(0);
    await expect(page.getByTestId("member-search")).toHaveValue(memberEmail);
    await expect(roleChip, `row should show new role "${newRole}"`).toHaveText("Linguist");

    // Round-trip via API to confirm the change actually persisted, not just the UI.
    const verifyRes = await page.request.get(`${API}/api/members`, { headers: ownerHeaders });
    expect(verifyRes.ok(), "members list should load").toBe(true);
    const members = (await verifyRes.json()).data;
    const updated = members.find((m: any) => m.id === memberUserId);
    expect(updated, "updated member should still be in the list").toBeTruthy();
    expect(updated.role, `member ${memberEmail} role should be persisted as "${newRole}"`).toBe(newRole);
  });

  test("an owner resets two-step sign-in of a member who lost their codes", async ({ page, playwright, baseURL }) => {
    const email = `org-two-step-${Date.now()}@test.com`;
    const ownerHeaders = await authHeaders(page);
    const { userId, token } = await inviteMember(page, email);
    createdMember = { userId, ownerHeaders };

    // The member turns it on. Their own request context, so the owner's page
    // keeps its session cookie.
    const member = await playwright.request.newContext({ baseURL, extraHTTPHeaders: { Authorization: `Bearer ${token}` } });
    try {
      const setup = await member.post("/api/auth/two-step/setup");
      expect(setup.ok(), `setup: ${setup.status()} ${await setup.text()}`).toBe(true);
      const { secret } = (await setup.json()).data as { secret: string };
      const enable = await member.post("/api/auth/two-step/enable", { data: { code: totpCode(secret) } });
      expect(enable.ok(), `enable: ${enable.status()} ${await enable.text()}`).toBe(true);

      const memberPage = await openMemberPage(page, userId, email);
      const card = memberPage.getByTestId("member-two-step");
      await expect(card).toContainText("On");
      await card.getByTestId("two-step-reset").click();
      const isReset = (r: { url(): string; method(): string }) => r.url().endsWith(`/api/members/${userId}/two-step/reset`) && r.method() === "POST";
      let resets = 0;
      page.on("request", r => { if (isReset(r)) resets++; });
      const reset = page.waitForResponse(r => isReset(r.request()));
      // A double click: the dialog is still fading out at the second click.
      await page.getByTestId("two-step-reset-confirm").dblclick();
      expect((await reset).status()).toBe(204);

      // The page reloads the member, who has nothing left to reset.
      await expect(card).toHaveCount(0);
      expect(resets, "a double click resets once").toBe(1);
      const status = await member.get("/api/auth/two-step");
      expect(status.ok(), `status: ${status.status()}`).toBe(true);
      expect((await status.json()).data.enabled).toBe(false);
    } finally {
      await member.dispose();
    }
  });

  // The API never returns invite links, so Resend is how a lost one comes back.
  test("Resend emails a new invite link from the pending invites list", async ({ page }) => {
    const headers = await authHeaders(page);
    const email = `org-resend-${Date.now()}@test.com`;

    const res = await page.request.post(`${API}/api/invites`, {
      headers,
      data: { email, role: "project_manager" },
    });
    expect(res.status(), `invite: ${await res.text()}`).toBe(201);
    const inviteId: number = (await res.json()).data.id;
    createdInvite = { id: inviteId, headers };
    const firstLink = await emailedLink(page, email, "/invite/");

    // Team invites show under the Team list's Show filter: Pending invites.
    await page.goto("/org/people/team?status=pending");
    await expect(page.getByTestId("pending-invites")).toBeVisible();
    const resendPromise = page.waitForResponse(
      (r) => r.url().endsWith(`/api/invites/${inviteId}/resend`) && r.request().method() === "POST",
    );
    await page.getByTestId(`org-invite-resend-${inviteId}`).click();
    expect((await resendPromise).status()).toBe(200);
    await expect(page.getByText(`Invite sent again to ${email}`)).toBeVisible();

    const secondLink = await emailedLink(page, email, "/invite/");
    expect(secondLink, "resend must email a new link").not.toBe(firstLink);
    const lookup = async (link: string) =>
      (await page.request.get(`${API}/api/invites/lookup/${link.split("/").pop()}`)).status();
    expect(await lookup(firstLink), "the old link must stop working").toBe(404);
    expect(await lookup(secondLink), "the new link must work").toBe(200);
  });
});
