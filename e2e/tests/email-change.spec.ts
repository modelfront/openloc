import { authHeaders, expect, freshContext, inviteMember, openMemberPage, pageAs, test } from "./helpers";
import { emailedLink } from "./outbox";
import { SEED_ORG_NAME } from "../seed-identity";

// A member changes their own email from Settings: the emailed link proves the
// new address, the change turns their access off, the owner enables them
// again from Members, where the previous address is shown, and the member
// then opens the org with the new email.

/** Members to remove after the test, with the owner's token. */
let removeAfter: { id: number; headers: Record<string, string> }[] = [];

// Best-effort, in afterEach and not in a `finally`: a `finally` shares the
// test's time budget, and a cleanup failure must not hide a real result.
test.afterEach(async ({ request }) => {
  for (const { id, headers } of removeAfter) {
    await request.delete(`/api/members/${id}`, { headers }).catch(() => {});
  }
  removeAfter = [];
});

test("a linguist changes their email, confirms the link, and the owner enables them", async ({ page, browser }) => {
  const stamp = `${Date.now()}-${process.pid}`;
  const oldEmail = `email-change-${stamp}@test.com`;
  const newEmail = `email-change-new-${stamp}@test.com`;
  const linguist = await inviteMember(page, oldEmail, "linguist");
  const ownerHeaders = await authHeaders(page);
  removeAfter.push({ id: linguist.userId, headers: ownerHeaders });

  const member = await pageAs(browser, oldEmail);
  await member.goto("/settings");
  await expect(member.getByTestId("settings-email")).toHaveText(oldEmail);
  await member.getByTestId("settings-change-email").click();
  const dialog = member.getByTestId("change-email-dialog");
  await expect(dialog.getByTestId("change-email-orgs")).toContainText(SEED_ORG_NAME);
  await dialog.getByTestId("change-email-input").fill(newEmail);
  const sent = member.waitForResponse((r) => r.url().endsWith("/api/auth/email-change") && r.request().method() === "POST");
  await dialog.getByTestId("change-email-send").click();
  expect((await sent).status()).toBe(202);
  await expect(dialog.getByTestId("change-email-sent")).toContainText(newEmail);

  await member.goto(await emailedLink(page, newEmail, "/confirm-email/", ownerHeaders.Authorization.replace("Bearer ", "")));
  const confirmed = member.waitForResponse((r) => r.url().endsWith("/api/auth/email-change/confirm"));
  await member.getByTestId("confirm-email-submit").click();
  expect((await confirmed).status()).toBe(200);
  await expect(member).toHaveURL(/\/select-org$/);
  await expect(member.getByTestId("org-picker-email")).toHaveText(newEmail);
  await expect(member.getByText("Ask an owner or admin to enable your access.")).toBeVisible();

  const teamList = `/org/people/team?q=${encodeURIComponent(newEmail)}`;
  await page.goto(teamList);
  const row = page.getByTestId(`member-row-${linguist.userId}`);
  await expect(row.getByTestId("member-email-changed")).toBeVisible();
  const memberPage = await openMemberPage(page, linguist.userId);
  // The state chip sits in the member dialog's header, beside the name.
  const memberDialog = page.getByRole("dialog");
  await expect(memberDialog.getByTestId("member-email-changed")).toBeVisible();
  await expect(memberPage.getByTestId("member-previous-email")).toHaveText(oldEmail);
  await expect(memberPage.getByTestId("member-new-email")).toHaveText(newEmail);
  const enabled = page.waitForResponse((r) => r.url().endsWith(`/api/members/${linguist.userId}/enable`));
  await memberPage.getByRole("button", { name: `Enable ${newEmail}` }).click();
  expect((await enabled).status()).toBe(200);
  await expect(memberDialog.getByTestId("member-email-changed")).toBeHidden();
  await page.goto(teamList);
  await expect(row).toBeVisible();
  await expect(row.getByTestId("member-email-changed")).toBeHidden();

  // Enabled again, the member opens the org from the picker with the new
  // email. The same browser comes back with the session cookie the confirm
  // set; a fresh context carries just that cookie, because pageAs stores the
  // pre-change token on every page load.
  const again = await (await freshContext(browser)).newPage();
  await again.context().addCookies(await member.context().cookies());
  await again.goto("/select-org");
  const orgRow = again.getByRole("button", { name: new RegExp(SEED_ORG_NAME) });
  await expect(orgRow).toBeEnabled();
  const selected = again.waitForResponse((r) => /\/api\/auth\/orgs\/\d+\/select$/.test(r.url()));
  await orgRow.click();
  expect((await selected).status()).toBe(200);
  // A disabled member would get the "Access disabled" page here, with no app
  // menu; /me flags them with membership_disabled.
  await expect(again.getByRole("link", { name: "Tasks" })).toBeVisible();
  const me = (await (await again.request.get("/api/auth/me")).json()).data;
  expect(me).toMatchObject({ email: newEmail, role: "linguist" });
  expect(me.membership_disabled).toBeUndefined();
});
