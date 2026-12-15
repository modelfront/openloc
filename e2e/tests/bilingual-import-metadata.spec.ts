import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect } from "@playwright/test";
import { createIsolatedCATJob, login } from "./helpers";

// A bilingual upload keeps what the file says about each target. The
// synthetic SDLXLIFF has a locked 100% TM match left unconfirmed (as a CAT
// tool's pre-translation writes it), a 99% match, a translator's confirmed
// text, a confirmed MT target, a repetition Trados filled by auto-propagation
// at 100%, and one target the file says nothing about.
const SDLXLIFF = readFileSync(join(__dirname, "../../internal/parser/testdata/meta.sdlxliff"), "utf8");

test.describe("Bilingual import metadata", () => {
  let cleanup: (() => Promise<void>) | undefined;

  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test.afterEach(async () => {
    await cleanup?.();
  });

  test("the editor shows the file's match, confirmation and lock", async ({ page }) => {
    const job = await createIsolatedCATJob(page, {
      fileName: `meta-${Date.now()}.sdlxliff`,
      content: SDLXLIFF,
      contentType: "application/octet-stream",
      targetLanguages: ["de"],
    });
    cleanup = job.cleanup;
    await job.navigateToEditor(/Press the start button/);

    const row = (i: number) => page.locator(`[data-segment-idx="${i}"]`);
    // u1: 100% TM, locked, not confirmed.
    await expect(row(0)).toContainText("100%");
    await expect(row(0).getByRole("img", { name: "Locked" })).toBeVisible();
    await expect(row(0).getByRole("img", { name: "Approved" })).toHaveCount(0);
    // u2:2: the translator's confirmed text: Approved, no origin chip.
    await expect(row(1).getByRole("img", { name: "Approved" })).toBeVisible();
    await expect(row(1)).not.toContainText("File");
    // u2:3: a 99% match, unlocked.
    await expect(row(2)).toContainText("99%");
    await expect(row(2).getByRole("img", { name: "Locked" })).toHaveCount(0);
    // u3: confirmed MT.
    await expect(row(3)).toContainText("MT");
    await expect(row(3).getByRole("img", { name: "Approved" })).toBeVisible();
    // u5: a repetition of u1 shows the match the file recorded.
    await expect(row(5).getByTestId("repetition-badge")).toHaveText("⇢100%");
    // u6: the file says nothing, so it stays a File import.
    await expect(row(6)).toContainText("File");
  });
});
