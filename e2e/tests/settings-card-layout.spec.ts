import { test, expect, type Locator } from "@playwright/test";
import { login } from "./helpers";
import { expectIntegrationPage } from "./integration-page";

// The header row and body spacing of a settings card, measured in a real
// browser (jsdom has no layout). The Trial AI credit card on the Assistant's
// page has a chip beside the title and a description with nothing under it;
// the test stack has no trial credit model configured, so the credit is
// offered through a stubbed GET /api/trial-ai-credit. The Email notifications
// card in Settings has a description with a body under it.

async function box(l: Locator) {
  const b = await l.boundingBox();
  expect(b).not.toBeNull();
  return b!;
}

test("a settings card centers its info chip and pads a lone description evenly", async ({ page }) => {
  await page.route("**/api/trial-ai-credit", async (route, req) => {
    if (req.method() !== "GET") return route.continue();
    await route.fulfill({ json: { data: { offered: true, assistant: { offered: true, limit_cents: 1000, on: true, spent_cents: 0 }, translation: { offered: true, limit_cents: 1000, on: true, spent_cents: 0 } } } });
  });
  await login(page);
  await page.goto("/integrations/claude-assistant");
  await expectIntegrationPage(page, "claude-assistant");

  const card = page.getByTestId("trial-ai-credit");
  await expect(card).toBeVisible();

  const title = await box(card.getByRole("heading", { level: 2, name: "Trial AI credit" }));
  const chip = await box(card.getByText("Trial only", { exact: true }));
  expect(Math.abs((chip.y + chip.height / 2) - (title.y + title.height / 2))).toBeLessThanOrEqual(0.5);

  const description = card.locator("p");
  const text = await box(description);
  const body = await box(description.locator(".."));
  expect(Math.abs((body.y + body.height - (text.y + text.height)) - (text.y - body.y))).toBeLessThanOrEqual(1);
});

test("a settings card keeps the gap between its description and the body under it", async ({ page }) => {
  await login(page);
  await page.goto("/settings");
  const card = page.getByRole("region", { name: "Email notifications" });
  await expect(card).toBeVisible();

  const description = card.locator("p", { hasText: "Opt out of email notifications" });
  const text = await box(description);
  const next = await box(description.locator("xpath=following-sibling::*[1]"));
  expect(next.y - (text.y + text.height)).toBeGreaterThanOrEqual(11);
});
