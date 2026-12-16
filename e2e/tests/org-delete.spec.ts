import { test, expect } from "@playwright/test";
import { signInWithToken } from "./helpers";

// The owner deletes the organization from Organization > Settings. Always a
// throwaway organization this test makes: never the seed org.
test.describe("Delete organization", () => {
  let ownerToken: string | undefined;

  // A safety net when the test stopped before the button did it; a second
  // delete of an org already closed answers an error, which is fine here.
  test.afterEach(async ({ request }) => {
    if (!ownerToken) return;
    await request.delete("/api/tenants/current", { headers: { Authorization: `Bearer ${ownerToken}` } }).catch(() => {});
    ownerToken = undefined;
  });

  test("the owner deletes the org, leaves it, and the old sign-in is refused", async ({ page }) => {
    const runId = Date.now();
    const orgName = `Delete Me ${runId}`;
    const res = await page.request.post("/api/auth/dev-login", {
      data: { email: `org-delete-${runId}@example.com`, tenant_name: orgName },
    });
    expect(res.ok(), `provision a throwaway org: ${res.status()}`).toBe(true);
    const body = (await res.json()) as { token: string; user: { role: string } };
    expect(body.user.role).toBe("owner");
    ownerToken = body.token;
    const headers = { Authorization: `Bearer ${ownerToken}` };

    await signInWithToken(page, ownerToken);
    await page.goto("/org/settings");
    const section = page.getByRole("region", { name: "Delete organization" });
    await section.getByRole("button", { name: "Delete organization" }).click();

    const dialog = page.getByRole("alertdialog");
    await expect(dialog).toContainText(`${orgName} and everything in it is deleted`);
    await expect(dialog).toContainText("People who belong to no other organization lose their accounts too.");
    const deleted = page.waitForResponse(
      (r) => r.url().endsWith("/api/tenants/current") && r.request().method() === "DELETE",
    );
    await dialog.getByRole("button", { name: "Delete organization" }).click();
    expect((await deleted).status()).toBe(202);

    // Out of the org. The owner was in no other org, so their account goes
    // with it, on the worker or in the request: the page ends on the
    // create organization page or, once the account is gone, on sign-in.
    // While the account exists /api/auth/me answers 200 (pick an
    // organization), and accounts go only after the org's row: a 401 means
    // both are gone.
    await expect(page).toHaveURL(/\/(create-org|signin)/);
    await expect
      .poll(async () => (await page.request.get("/api/auth/me", { headers })).status(), { timeout: 10_000 })
      .toBe(401);
  });
});
