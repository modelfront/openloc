import { test, expect, type Page } from "@playwright/test";
import { authHeaders, login } from "./helpers";

// The seed's Azure connection lists its deployments on its Integrations page.
// An owner adds one there and it is saved with the connection.

const NAME = "e2e-gpt-4-1";

type Deployment = { name: string; base_model: string };
type Connection = { id: number; provider: string; deployments: Deployment[] };

async function azureConnection(page: Page): Promise<Connection> {
  const res = await page.request.get("/api/ai/vendors/connections", { headers: await authHeaders(page) });
  expect(res.status()).toBe(200);
  const conn = ((await res.json()).data as Connection[]).find((c) => c.provider === "azure");
  if (!conn) throw new Error("the seed has no Azure connection");
  return conn;
}

// Drops this spec's deployment, keeping the seed's own.
async function removeE2EDeployment(page: Page) {
  const conn = await azureConnection(page);
  const res = await page.request.patch(`/api/ai/vendors/azure/connections/${conn.id}`, {
    headers: await authHeaders(page),
    data: { deployments: conn.deployments.filter((d) => d.name !== NAME) },
  });
  expect(res.status()).toBe(200);
}

test.describe("Azure deployments", () => {
  test.afterAll(async ({ browser }) => {
    const page = await browser.newPage();
    await login(page);
    await removeE2EDeployment(page);
    await page.close();
  });

  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test("an owner adds a deployment and it is saved with the connection", async ({ page }) => {
    await removeE2EDeployment(page);
    const conn = await azureConnection(page);
    await page.goto("/integrations/azure");
    const panel = page.getByTestId("integration-keys").getByTestId("ai-connection-panel");
    await expect(panel).toBeVisible();
    // The endpoint form is the panel's last part, after the keys and the deployments.
    for (const id of ["ai-token-add", "ai-deployment-add", "ai-connection-base-url"]) {
      await expect(panel.getByTestId(id)).toBeVisible();
    }
    const order = await panel
      .locator('[data-testid="ai-token-add"], [data-testid="ai-deployment-add"], [data-testid="ai-connection-base-url"]')
      .evaluateAll((els) => els.map((el) => el.getAttribute("data-testid")));
    expect(order).toEqual(["ai-token-add", "ai-deployment-add", "ai-connection-base-url"]);
    await expect(panel.getByTestId("ai-connection-endpoint").getByTestId("ai-connection-base-url")).toHaveValue(/^https:\/\//);

    await page.getByTestId("ai-deployment-add").click();
    await page.getByTestId("ai-deployment-name").fill(NAME);
    await page.getByTestId("ai-deployment-base-model").fill("gpt-4.1");
    const [res] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith(`/api/ai/vendors/azure/connections/${conn.id}`) && r.request().method() === "PATCH"),
      page.getByTestId("ai-deployment-save").click(),
    ]);
    expect(res.status()).toBe(200);
    await expect(page.getByTestId(`ai-deployment-row-${NAME}`)).toContainText("runs gpt-4.1");

    const saved = await azureConnection(page);
    expect(saved.deployments).toContainEqual({ name: NAME, base_model: "gpt-4.1" });
  });
});
