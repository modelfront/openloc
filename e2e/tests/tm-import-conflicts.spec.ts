import { test, expect, type Page } from "@playwright/test";
import { authHeaders, createTMViaAPI, importTMXViaAPI, login } from "./helpers";

const tmx = (units: string) => `<?xml version="1.0" encoding="UTF-8"?>
<tmx version="1.4"><header creationtool="e2e" datatype="plaintext" segtype="sentence" adminlang="en" srclang="en"/>
<body>${units}</body></tmx>`;

const tu = (source: string, target: string, changedate = "") =>
  `<tu${changedate ? ` changedate="${changedate}"` : ""}><tuv xml:lang="en"><seg>${source}</seg></tuv><tuv xml:lang="de"><seg>${target}</seg></tuv></tu>`;

interface Entry {
  source_text: string;
  target_text: string;
}

test.describe("TM import conflicts", () => {
  // TMs the running test created, deleted in afterEach with headers read
  // right after login, so a test that times out still cleans up.
  const tmIds: number[] = [];
  let headers: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    await login(page);
    headers = await authHeaders(page);
  });

  test.afterEach(async ({ request }) => {
    for (const id of tmIds.splice(0)) await request.delete(`/api/tms/${id}`, { headers }).catch(() => {});
  });

  async function targets(page: Page, tmId: number): Promise<string[]> {
    const res = await page.request.get(`/api/tms/${tmId}/entries?limit=100`, { headers });
    expect(res.ok(), await res.text()).toBe(true);
    return ((await res.json()).data as Entry[]).map((e) => `${e.source_text}>${e.target_text}`).sort();
  }

  test("an import held for review waits until a person takes the incoming translation", async ({ page }) => {
    const tmId = await createTMViaAPI(page, `Conflicts ${Date.now()}`, { source: "en", targets: ["de"], onCreated: (id) => tmIds.push(id) });
    await importTMXViaAPI(page, tmId, tmx(tu("car", "Auto", "20260101T000000Z") + tu("bus", "Bus")), "first.tmx");
    await expect.poll(() => targets(page, tmId)).toEqual(["bus>Bus", "car>Auto"]);

    // The second file gives car another translation and asks to review it.
    await page.goto(`/memories/${tmId}`);
    await page.getByTestId("tm-import-input").setInputFiles({
      name: "vendor.tmx",
      mimeType: "application/xml",
      buffer: Buffer.from(tmx(tu("car", "Wagen") + tu("bus", "Bus"))),
    });
    await page.getByTestId("tm-import-on-conflict-review").click();
    await expect(page.getByTestId("tm-import-on-conflict-help")).toHaveText(
      "The unit waits until a person picks one translation in Review conflicts.",
    );
    await page.getByTestId("tm-file-import-confirm").click();

    const result = page.getByTestId("tm-import-history");
    await expect(result).toBeVisible({ timeout: 15000 });
    const row = result.getByTestId("tm-import-row").filter({ has: page.getByTestId("tm-import-breakdown") });
    await expect(row.getByTestId("tm-import-status")).toHaveText("Completed");
    await expect(row.getByTestId("tm-import-on-conflict")).toHaveText("Review each");
    await expect(row.getByTestId("tm-import-reason-held_for_review")).toContainText("1 Conflict: held for review");
    await expect(row.getByTestId("tm-import-reason-duplicate_in_tm")).toContainText("1 Duplicate of a TM entry");
    // Nothing changed yet.
    expect(await targets(page, tmId)).toEqual(["bus>Bus", "car>Auto"]);

    // The breakdown leads to the review: the entry's translation beside the incoming one.
    await row.getByTestId("tm-import-review-conflicts").click();
    const review = page.getByTestId("tm-conflict-review");
    await expect(review).toBeVisible();
    await expect(review.getByTestId("tm-conflicts-total")).toHaveText("1 conflict waits for a decision");
    const conflict = review.getByTestId("tm-conflict-row");
    await expect(conflict.getByTestId("tm-conflict-existing")).toContainText("Auto");
    await expect(conflict.getByTestId("tm-conflict-incoming")).toContainText("Wagen");

    await conflict.getByTestId("tm-conflict-decide").click();
    const resolved = page.waitForResponse((r) => r.url().includes(`/api/tms/${tmId}/conflicts/resolve`) && r.request().method() === "POST");
    await page.getByTestId("tm-conflict-decide-take_incoming").click();
    const res = await resolved;
    expect(res.status(), await res.text()).toBe(200);

    await expect(review).toBeHidden();
    expect(await targets(page, tmId)).toEqual(["bus>Bus", "car>Wagen"]);
    await expect(page.getByTestId("tm-conflicts-banner")).toBeHidden();
  });

  test("a held conflict shows a banner on the TM page until it is decided", async ({ page }) => {
    const tmId = await createTMViaAPI(page, `Conflict banner ${Date.now()}`, { source: "en", targets: ["de"], onCreated: (id) => tmIds.push(id) });
    await importTMXViaAPI(page, tmId, tmx(tu("car", "Auto")), "first.tmx");
    await expect.poll(() => targets(page, tmId)).toEqual(["car>Auto"]);
    await importTMXViaAPI(page, tmId, tmx(tu("car", "Wagen")), "second.tmx", "review");
    await expect
      .poll(async () => {
        const res = await page.request.get(`/api/tms/${tmId}/conflicts?limit=1`, { headers });
        return (await res.json()).total;
      })
      .toBe(1);

    await page.goto(`/memories/${tmId}`);
    const banner = page.getByTestId("tm-conflicts-banner");
    await expect(banner).toContainText("1 imported unit waits for a decision");
    await banner.getByTestId("tm-conflicts-banner-review").click();
    const review = page.getByTestId("tm-conflict-review");
    await review.getByTestId("tm-conflicts-decide-all").click();
    await page.getByTestId("tm-conflicts-decide-all-keep_both").click();
    const resolved = page.waitForResponse((r) => r.url().includes(`/api/tms/${tmId}/conflicts/resolve`) && r.request().method() === "POST");
    await page.getByTestId("tm-conflicts-decide-all-confirm").click();
    const res = await resolved;
    expect(res.status(), await res.text()).toBe(200);

    await expect(review).toBeHidden();
    await expect(page.getByTestId("tm-conflicts-banner")).toBeHidden();
    expect(await targets(page, tmId)).toEqual(["car>Auto", "car>Wagen"]);
  });
});
