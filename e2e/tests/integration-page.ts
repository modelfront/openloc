import { expect, type Page } from "@playwright/test";

/**
 * Waits until the integration's own page has replaced the integrations list.
 * React Router renders a navigation in a transition: the URL changes first,
 * and on a slow machine the list's rows (each with its Added chip and Remove
 * button) stay on screen until the page commits. The URL alone is no signal
 * that page-wide locators see only the integration's page.
 */
export async function expectIntegrationPage(page: Page, id: string) {
  await expect(page).toHaveURL(new RegExp(`/integrations/${id}$`));
  await expect(page.locator(`[data-testid="integration-summary"][data-integration="${id}"]`)).toBeVisible();
}
