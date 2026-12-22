import { test, expect } from "@playwright/test";
import { zipStored } from "./extension-zip";
import { authHeaders, createProjectViaAPI, login } from "./helpers";

/**
 * A whole MadCap Flare project as one zip: picked on the Files tab, it opens
 * its own dialog, adds its topics as project files, and comes back as one zip
 * per target language.
 */
const PROJECT_FILE = `<?xml version="1.0" encoding="utf-8"?>
<CatapultProject Version="1" xml:lang="en-us"></CatapultProject>
`;

const TOPIC = `<?xml version="1.0" encoding="utf-8"?>
<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd" xml:lang="en-us">
    <head>
        <title>Install the printer</title>
    </head>
    <body>
        <h1>Install the printer</h1>
        <p>Welcome to <MadCap:variable name="General.ProductName" />.</p>
        <p>Press <img src="../Resources/Images/logo.png" alt="Add printer" />.</p>
    </body>
</html>
`;

test.describe("MadCap Flare project zip", () => {
  const projectIds: number[] = [];
  let headers: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    await login(page);
    headers = await authHeaders(page);
  });

  test.afterEach(async ({ request }) => {
    for (const id of projectIds.splice(0)) await request.delete(`/api/projects/${id}`, { headers }).catch(() => {});
  });

  test("a zip picked on the Files tab adds its topics, and downloads translated per language", async ({ page }) => {
    // An upload, a background import and a download: more than the default 10s.
    test.setTimeout(30_000);
    // The .flprj says en-us: the project's source must share its base language.
    const projectId = await createProjectViaAPI(page, `flare package ${Date.now()}`, {
      source_language: "en", target_languages: ["de", "fr"],
    });
    projectIds.push(projectId);

    const zipName = `Printer-${Date.now()}.zip`;
    const zip = zipStored({
      "Printer/Printer.flprj": Buffer.from(PROJECT_FILE),
      "Printer/Content/Install.htm": Buffer.from(TOPIC),
      "Printer/Content/Resources/Images/logo.png": Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    });

    await page.goto(`/projects/${projectId}/files`);
    const files = page.getByTestId("project-files");
    const packages = `/api/projects/${projectId}/flare-packages`;

    const [uploaded] = await Promise.all([
      page.waitForResponse(r => new URL(r.url()).pathname === packages && r.request().method() === "POST"),
      files.locator('input[type="file"]').setInputFiles({ name: zipName, mimeType: "application/zip", buffer: zip }),
    ]);
    expect(uploaded.status(), await uploaded.text()).toBe(201);
    const pkg = (await uploaded.json()).data as { id: number; name: string; file_count: number };
    expect(pkg).toMatchObject({ name: zipName, file_count: 1 });

    const dialog = page.getByTestId("flare-package-dialog");
    await expect(dialog.getByTestId("flare-package-summary")).toContainText("1 file");

    const [imported] = await Promise.all([
      page.waitForResponse(r => new URL(r.url()).pathname === `${packages}/${pkg.id}/import` && r.request().method() === "POST"),
      dialog.getByTestId("flare-package-add").click(),
    ]);
    expect(imported.status(), await imported.text()).toBe(200);
    await expect(dialog).toBeHidden();

    // The topic is a project file under its path in the Flare project; the
    // image is not a file to translate.
    const card = page.getByTestId("flare-package-card");
    await expect(card).toContainText(zipName);
    await expect(files.getByText("Content/Install.htm", { exact: true })).toBeVisible({ timeout: 15_000 });
    await expect(files.getByText("logo.png")).toHaveCount(0);

    // Download stays disabled while the files are being added.
    const download = card.getByTestId("flare-package-download");
    await expect(download).toBeEnabled({ timeout: 15_000 });
    await download.click();
    const [file] = await Promise.all([
      page.waitForEvent("download"),
      page.getByTestId("flare-package-download-de").click(),
    ]);
    expect(file.suggestedFilename()).toBe(`de_${zipName}`);
  });
});
