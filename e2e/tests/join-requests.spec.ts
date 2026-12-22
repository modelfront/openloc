import { test, expect } from "@playwright/test";
import { authHeaders, login, pickComboboxValue } from "./helpers";

// The seed files a request to join the seed organization from this person
// (cmd/seed/join_request_demo.go).
const ASKER = "jo@seed.example.com";

test.describe("Join requests", () => {
  // The invite the test sent, revoked after it so the request is open again
  // for the next run. In an afterEach: the hook has its own time budget.
  let createdInvite: { id: number; headers: Record<string, string> } | undefined;
  test.afterEach(async ({ request }) => {
    if (!createdInvite) return;
    await request.delete(`/api/invites/${createdInvite.id}`, { headers: createdInvite.headers }).catch(() => {});
    createdInvite = undefined;
  });

  test("an owner invites a person who asked to join, from the Team list", async ({ page }) => {
    await login(page);
    await page.goto("/org/people/team?status=requests");
    const list = page.getByTestId("join-requests");
    const row = list.locator('[data-testid^="join-request-row-"]').filter({ hasText: ASKER });
    await expect(row).toBeVisible();

    await row.locator('[data-testid^="join-request-invite-"]').click();
    await expect(page.getByTestId("member-invite-email")).toHaveValue(ASKER);
    // No role is picked for a person who asked: Add waits for one.
    await expect(page.getByTestId("member-invite-submit")).toBeDisabled();
    await pickComboboxValue(page, "member-invite-role", "linguist");
    const invited = page.waitForResponse((r) => r.url().endsWith("/api/invites") && r.request().method() === "POST");
    await page.getByTestId("member-invite-submit").click();
    const res = await invited;
    expect(res.status(), await res.text()).toBe(201);
    createdInvite = { id: (await res.json()).data.id, headers: await authHeaders(page) };

    await expect(page.getByText(`Invite sent to ${ASKER}`)).toBeVisible();
    // An invited person's request leaves the list.
    await expect(row).toHaveCount(0);
  });
});
