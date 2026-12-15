import { authHeaders, expect, inviteMember, openMemberPage, pageAs, test } from "./helpers";
import { SEED_ORG_NAME } from "../seed-identity";

// An owner or admin turns a member's access off without removing them, for a
// member whose role is below theirs, and turns it on again.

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

test("the owner disables a linguist, who is shut out, then enables them", async ({ page, browser }) => {
  const email = `disabled-linguist-${Date.now()}-${process.pid}@test.com`;
  const linguist = await inviteMember(page, email, "linguist");
  removeAfter.push({ id: linguist.userId, headers: await authHeaders(page) });

  const teamList = `/org/people/team?q=${encodeURIComponent(email)}`;
  const row = page.getByTestId(`member-row-${linguist.userId}`);
  const memberPage = await openMemberPage(page, linguist.userId, email);
  // The state chip sits in the member dialog's header, beside the name.
  const memberDialog = page.getByRole("dialog");
  await memberPage.getByTestId("member-disable").click();
  await expect(page.getByTestId("member-disable-confirm")).toBeVisible();
  const disabled = page.waitForResponse((r) => r.url().endsWith(`/api/members/${linguist.userId}/disable`));
  await page.getByTestId("member-disable-confirm").click();
  expect((await disabled).status()).toBe(200);
  // Disabling stays on the member's page: the notice and the state chip show there.
  await expect(memberPage.getByTestId("member-access-disabled")).toContainText("An admin turned this access off.");
  await expect(memberDialog.getByTestId("member-offboarded")).toBeVisible();
  // The Team list's row carries the same chip.
  await page.goto(teamList);
  await expect(row.getByTestId("member-offboarded")).toBeVisible();

  const shutOut = await pageAs(browser, email);
  await shutOut.goto("/tasks");
  await expect(shutOut).toHaveURL(/\/awaiting-approval$/);
  await expect(shutOut.getByRole("heading", { name: `Your access to ${SEED_ORG_NAME} is disabled` })).toBeVisible();

  await openMemberPage(page, linguist.userId);
  const enabled = page.waitForResponse((r) => r.url().endsWith(`/api/members/${linguist.userId}/enable`));
  await memberPage.getByRole("button", { name: `Enable ${email}` }).click();
  expect((await enabled).status()).toBe(200);
  // Enabling stays on the member's page too.
  await expect(page).toHaveURL(new RegExp(`/org/people/team/${linguist.userId}(\\?|$)`));
  await expect(memberPage.getByTestId("member-access-disabled")).toBeHidden();
  await expect(memberDialog.getByTestId("member-offboarded")).toBeHidden();
  await page.goto(teamList);
  await expect(row).toBeVisible();
  await expect(row.getByTestId("member-offboarded")).toBeHidden();
});
