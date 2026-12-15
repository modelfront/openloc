import { test, expect } from "@playwright/test";
import { authHeaders, login } from "./helpers";

// The account email is shown as text: invitations and sign-in trust it, so it
// changes only through Change sign-in email, which proves the new address.
test.describe("Settings profile", () => {
  test("the email is not a field, and the profile API refuses to change it", async ({ page }) => {
    await login(page);
    await page.goto("/settings");
    const email = page.getByTestId("settings-email");
    await expect(email).toContainText("@");
    await expect(page.locator('[data-guide="settings.profile"] input[type="email"]')).toHaveCount(0);
    await expect(page.getByTestId("settings-change-email")).toBeVisible();
    const current = (await email.textContent())?.trim();

    const headers = await authHeaders(page);
    const res = await page.request.patch("/api/auth/me", { headers, data: { email: "someone-else@test.com" } });
    expect(res.status(), await res.text()).toBe(400);
    const me = await page.request.get("/api/auth/me", { headers });
    expect((await me.json()).data.email, "a refused change must leave the email as it was").toBe(current);
  });
});
