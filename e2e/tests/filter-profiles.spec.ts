import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect, type Page } from "@playwright/test";
import { authHeaders, createProjectViaAPI, login, pickComboboxValue, signInWithToken, deleteProjectForGood } from "./helpers";

/**
 * Filter profiles: an Excel profile made on its page reads a workbook's
 * column B under a header row, so an upload that picks it asks nothing.
 */
const catalog = () => readFileSync(join(__dirname, "..", "fixtures", "catalog-columns.xlsx"));

/** The File import settings list, every format open (each starts closed). */
async function openFilterProfilesList(page: Page) {
  await page.goto("/file-configurations/filter-profiles");
  await page.getByTestId("filter-profiles-expand-all").click();
  await expect(page.getByTestId("filter-profiles-expand-all")).toHaveText("Collapse all");
}

test.describe("Filter profiles", () => {
  const projectIds: number[] = [];
  const profileIds: number[] = [];
  let headers: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    await login(page);
    headers = await authHeaders(page);
  });

  test.afterEach(async ({ request }) => {
    for (const id of projectIds.splice(0)) await deleteProjectForGood(request, id, headers);
    for (const id of profileIds.splice(0)) await request.delete(`/api/filter-profiles/${id}`, { headers }).catch(() => {});
  });

  test("an Excel profile created on its page lays out an upload that picks it", async ({ page }) => {
    // UI create, list, project create and an upload: more than the default 10s on a shared stack.
    test.setTimeout(30_000);
    const name = `E2E column B ${Date.now()}`;
    await page.goto("/file-configurations/filter-profiles");
    await expect(page.getByRole("navigation", { name: "Section" }).getByRole("link", { name: "File import settings" })).toHaveAttribute("aria-current", "page");
    // The formats listed here are not every supported format: the page links to the full list.
    await expect(page.getByTestId("supported-file-types-link")).toHaveAttribute("href", "/docs/reference/file-formats");
    await page.getByTestId("filter-profile-new").click();
    await expect(page).toHaveURL(/\/file-configurations\/filter-profiles\/new$/);

    await pickComboboxValue(page, "filter-profile-format", "xlsx");
    await page.getByTestId("filter-profile-name").fill(name);
    await page.getByTestId("filter-xlsx-header-row").click();
    const popover = page.locator('[data-slot="popover-content"]');
    await page.getByTestId("filter-xlsx-columns").click();
    await popover.getByTestId("filter-xlsx-columns-option-B").click();
    await page.keyboard.press("Escape");
    await expect(popover).toHaveCount(0);
    // The IDs in A describe each row's text: context, never translated.
    await page.getByTestId("filter-xlsx-context-column").click();
    await popover.getByTestId("filter-xlsx-context-column-option-A").click();
    await expect(popover).toHaveCount(0);

    const [created] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith("/api/filter-profiles") && r.request().method() === "POST"),
      page.getByTestId("filter-profile-save").click(),
    ]);
    expect(created.status()).toBe(201);
    const profile = (await created.json()).data;
    profileIds.push(profile.id);
    expect(profile).toMatchObject({ name, format: "xlsx", builtin: false });
    expect(profile.options.xlsx).toEqual({ sheets: [], header_row: true, columns: ["B"], target_columns: [], context_column: "A", limit_column: "" });

    // The list shows it under its format, with a summary of its rules.
    await openFilterProfilesList(page);
    await expect(page.getByRole("row").filter({ hasText: name })).toContainText("Column B · context in A · header row");
    await expect(page.getByTestId("data-table-group-xlsx")).toContainText("Excel");

    // A search by name opens the formats that have a match and hides the others.
    await page.reload();
    const row = page.getByTestId(`filter-profile-row-${profile.id}`);
    await expect(row).toHaveCount(0);
    await page.getByTestId("filter-profile-list-search").fill(name);
    await expect(row).toBeVisible();
    await expect(page.getByTestId("data-table-group-xlsx")).toContainText("1 configuration");
    await expect(page.getByTestId("data-table-group-json_i18n")).toHaveCount(0);
    await page.getByTestId("filter-profile-list-search").fill(`no such ${name}`);
    await expect(page.getByText("No file configurations match the search.")).toBeVisible();

    // New file configuration can start as a copy: the picked one fills the form.
    await page.goto("/file-configurations/filter-profiles/new");
    await pickComboboxValue(page, "filter-profile-copy-from", String(profile.id));
    await expect(page).toHaveURL(new RegExp(`/new\\?from=${profile.id}$`));
    await expect(page.getByTestId("filter-profile-name")).toHaveValue(`${name} (copy)`);
    await expect(page.getByTestId("filter-profile-format-label")).toHaveText("Excel");

    // An upload that picks the profile is laid out by its rules.
    const projectId = await createProjectViaAPI(page, `filter profile ${Date.now()}`, { target_languages: ["de"] });
    projectIds.push(projectId);
    const res = await page.request.post(`/api/projects/${projectId}/files`, {
      headers,
      multipart: {
        file: { name: "catalog.xlsx", mimeType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", buffer: catalog() },
        filter_profile_id: String(profile.id),
      },
    });
    expect(res.status(), await res.text()).toBe(201);
    const file = (await res.json()).data;
    expect(file.xlsx_layout.sheets).toEqual([{ name: "Products", header_row: true, columns: ["B"], context_column: "A" }]);
    expect(file.segment_count).toBe(2);
    const segments = await page.request.get(`/api/files/${file.id}/segments`, { headers });
    expect(segments.ok()).toBe(true);
    const rows = (await segments.json()).data as { source_text: string; context: string }[];
    expect(rows.map(r => [r.source_text, r.context])).toEqual([["Blue chair", "P-1"], ["Red table", "P-2"]]);
  });

  // A multilingual workbook: the source in B and an empty column per language.
  // Each language's export fills its own column and keeps the source.
  test("an Excel profile with target columns exports each language into its column", async ({ page }) => {
    // UI create, an upload, three saves and six exports and uploads: more than the default 10s.
    test.setTimeout(60_000);
    const name = `E2E multilingual ${Date.now()}`;
    await page.goto("/file-configurations/filter-profiles/new");
    await pickComboboxValue(page, "filter-profile-format", "xlsx");
    await page.getByTestId("filter-profile-name").fill(name);
    await page.getByTestId("filter-xlsx-header-row").click();
    const popover = page.locator('[data-slot="popover-content"]');
    await page.getByTestId("filter-xlsx-columns").click();
    await popover.getByTestId("filter-xlsx-columns-option-B").click();
    await page.keyboard.press("Escape");
    await expect(popover).toHaveCount(0);
    for (const [i, [lang, column]] of [["fr", "C"], ["de", "D"], ["es", "E"]].entries()) {
      await page.getByTestId("filter-xlsx-target-add").click();
      await pickComboboxValue(page, `filter-xlsx-target-language-${i}`, lang);
      await page.getByTestId(`filter-xlsx-target-column-${i}`).fill(column.toLowerCase());
    }
    // A column that overlaps the source is refused before the save.
    await page.getByTestId("filter-xlsx-target-column-2").fill("b");
    await page.getByTestId("filter-profile-save").click();
    await expect(page.getByText("Column B holds the source text, so es cannot be written into it.")).toBeVisible();
    await page.getByTestId("filter-xlsx-target-column-2").fill("e");

    const [created] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith("/api/filter-profiles") && r.request().method() === "POST"),
      page.getByTestId("filter-profile-save").click(),
    ]);
    expect(created.status()).toBe(201);
    const profile = (await created.json()).data;
    profileIds.push(profile.id);
    expect(profile.options.xlsx).toEqual({
      sheets: [], header_row: true, columns: ["B"],
      target_columns: [{ language: "fr", column: "C" }, { language: "de", column: "D" }, { language: "es", column: "E" }],
      context_column: "", limit_column: "",
    });
    await openFilterProfilesList(page);
    await expect(page.getByRole("row").filter({ hasText: name })).toContainText("Column B · Translations in FR C, DE D, ES E · header row");

    const projectId = await createProjectViaAPI(page, `multilingual ${Date.now()}`, { target_languages: ["fr", "de", "es"] });
    projectIds.push(projectId);
    const upload = async (fileName: string, buffer: Buffer, fields: Record<string, string>) => {
      const res = await page.request.post(`/api/projects/${projectId}/files`, {
        headers,
        multipart: { file: { name: fileName, mimeType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", buffer }, ...fields },
      });
      expect(res.status(), await res.text()).toBe(201);
      return (await res.json()).data as { id: number; segment_count: number; xlsx_layout: unknown };
    };
    const sources = async (fileId: number) => {
      const res = await page.request.get(`/api/files/${fileId}/segments`, { headers });
      expect(res.ok(), `list segments: ${res.status()}`).toBe(true);
      return ((await res.json()).data as { id: number; source_text: string }[]);
    };

    const workbook = readFileSync(join(__dirname, "..", "fixtures", "catalog-multilingual.xlsx"));
    const file = await upload("catalog-multilingual.xlsx", workbook, { filter_profile_id: String(profile.id) });
    expect(file.segment_count).toBe(2);
    expect(file.xlsx_layout).toEqual({ sheets: [{ name: "Products", header_row: true, columns: ["B"], target_columns: profile.options.xlsx.target_columns }] });
    const segments = await sources(file.id);
    expect(segments.map(s => s.source_text)).toEqual(["Blue chair", "Red table"]);

    // Every cell of B to E, read back by uploading the export with a layout
    // of those columns: row by row, left to right, empty cells left out.
    const readBack = { sheets: [{ name: "Products", header_row: true, columns: ["B", "C", "D", "E"] }] };
    for (const lang of ["fr", "de", "es"]) {
      const list = await page.request.get(`/api/files/${file.id}/translations?lang=${lang}`, { headers });
      expect(list.ok(), `list translations: ${list.status()}`).toBe(true);
      for (const t of (await list.json()).data as { id: number; segment_id: number }[]) {
        const source = segments.find(s => s.id === t.segment_id)!.source_text;
        const saved = await page.request.put(`/api/files/${file.id}/translations/${t.id}`, {
          headers, data: { human_text: `${lang.toUpperCase()}:${source}`, editing_time_ms: 0 },
        });
        expect(saved.ok(), `save ${lang}: ${saved.status()} ${await saved.text()}`).toBe(true);
      }
      const exported = await page.request.get(`/api/files/${file.id}/export?lang=${lang}`, { headers });
      expect(exported.ok(), `export ${lang}: ${exported.status()}`).toBe(true);
      const back = await upload(`export-${lang}.xlsx`, await exported.body(), { xlsx_layout: JSON.stringify(readBack) });
      const L = lang.toUpperCase();
      expect((await sources(back.id)).map(s => s.source_text), `${lang} export`)
        .toEqual(["Blue chair", `${L}:Blue chair`, "Red table", `${L}:Red table`]);
    }

    // The Files tab downloads the file's three jobs together: one workbook,
    // every language in its own column, read row by row from B to E.
    const jobsRes = await page.request.get(`/api/projects/${projectId}/jobs`, { headers });
    expect(jobsRes.ok(), `list jobs: ${jobsRes.status()}`).toBe(true);
    const jobs = ((await jobsRes.json()).data as { id: number; file_id: number; file_multilingual: boolean }[])
      .filter(j => j.file_id === file.id);
    expect(jobs.map(j => j.file_multilingual)).toEqual([true, true, true]);
    const combined = await page.request.post(`/api/projects/${projectId}/download`, {
      headers, data: { format: "source", job_ids: jobs.map(j => j.id) },
    });
    expect(combined.ok(), `combined download: ${combined.status()}`).toBe(true);
    expect(combined.headers()["content-type"]).not.toBe("application/zip");
    const all = await upload("export-all.xlsx", await combined.body(), { xlsx_layout: JSON.stringify(readBack) });
    expect((await sources(all.id)).map(s => s.source_text)).toEqual([
      "Blue chair", "FR:Blue chair", "DE:Blue chair", "ES:Blue chair",
      "Red table", "FR:Red table", "DE:Red table", "ES:Red table",
    ]);
  });

  // A Markdown profile with a preset pattern: the matched code becomes a tag
  // whose label is the code, the source text leaves it out, and the export
  // writes it back around the translation.
  test("a Markdown profile's tag pattern protects code through upload and export", async ({ page }) => {
    // UI create, an upload, a save and an export: more than the default 10s.
    test.setTimeout(30_000);
    const name = `E2E brackets ${Date.now()}`;
    await page.goto("/file-configurations/filter-profiles/new");
    await pickComboboxValue(page, "filter-profile-format", "markdown");
    await page.getByTestId("filter-profile-name").fill(name);
    await page.getByTestId("filter-tag-pattern-presets").click();
    await page.getByTestId("filter-tag-pattern-preset-Square brackets").click();
    await expect(page.getByTestId("filter-tag-pattern-name-0")).toHaveValue("Square brackets");

    const [created] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith("/api/filter-profiles") && r.request().method() === "POST"),
      page.getByTestId("filter-profile-save").click(),
    ]);
    expect(created.status()).toBe(201);
    const profile = (await created.json()).data;
    profileIds.push(profile.id);
    expect(profile).toMatchObject({ format: "markdown", options: { tag_patterns: [{ name: "Square brackets", pattern: String.raw`\[[^\[\]]+\]` }] } });
    await openFilterProfilesList(page);
    await expect(page.getByRole("row").filter({ hasText: name })).toContainText("1 tag pattern");

    const projectId = await createProjectViaAPI(page, `tag patterns ${Date.now()}`, { target_languages: ["de"] });
    projectIds.push(projectId);
    const res = await page.request.post(`/api/projects/${projectId}/files`, {
      headers,
      multipart: {
        file: { name: "guide.md", mimeType: "text/markdown", buffer: Buffer.from("Click [Save] to keep Tom & Jerry.\n") },
        filter_profile_id: String(profile.id),
      },
    });
    expect(res.status(), await res.text()).toBe(201);
    const file = (await res.json()).data as { id: number };
    const segRes = await page.request.get(`/api/files/${file.id}/segments`, { headers });
    expect(segRes.ok()).toBe(true);
    const [segment] = (await segRes.json()).data as { id: number; source_text: string; source_rich_text: string }[];
    expect(segment.source_text).toBe("Click  to keep Tom & Jerry.");
    const chip = /<x id="1" ctype="x-pattern"[^>]*\/>/.exec(segment.source_rich_text)?.[0];
    expect(chip, segment.source_rich_text).toContain('original_markup="[Save]"');

    const list = await page.request.get(`/api/files/${file.id}/translations?lang=de`, { headers });
    expect(list.ok()).toBe(true);
    const [t] = (await list.json()).data as { id: number }[];
    const saved = await page.request.put(`/api/files/${file.id}/translations/${t.id}`, {
      headers, data: { human_text: "Klicken Sie  für Tom & Jerry.", human_rich_text: `Klicken Sie ${chip} für Tom & Jerry.`, editing_time_ms: 0 },
    });
    expect(saved.ok(), `save: ${saved.status()} ${await saved.text()}`).toBe(true);
    const exported = await page.request.get(`/api/files/${file.id}/export?lang=de`, { headers });
    expect(exported.ok(), `export: ${exported.status()}`).toBe(true);
    expect(await exported.text()).toBe("Klicken Sie [Save] für Tom & Jerry.\n");
  });

  test("an SVG profile made on its page decides what an upload reads", async ({ page }) => {
    // UI create, then an upload: more than the default 10s.
    test.setTimeout(30_000);
    const name = `E2E artwork ${Date.now()}`;
    await page.goto("/file-configurations/filter-profiles/new");
    await pickComboboxValue(page, "filter-profile-format", "svg");
    await page.getByTestId("filter-profile-name").fill(name);
    await page.getByTestId("filter-svg-title-desc").click();
    const popover = page.locator('[data-slot="popover-content"]');
    await page.getByTestId("filter-svg-skip").click();
    await page.keyboard.type("g");
    await popover.getByTestId("filter-svg-skip-action-create-option").click();
    await page.keyboard.press("Escape");
    await expect(popover).toHaveCount(0);

    const [created] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith("/api/filter-profiles") && r.request().method() === "POST"),
      page.getByTestId("filter-profile-save").click(),
    ]);
    expect(created.status()).toBe(201);
    const profile = (await created.json()).data;
    profileIds.push(profile.id);
    expect(profile).toMatchObject({
      format: "svg",
      options: { svg: { skip_elements: ["g"], no_translate: [{ name: "translate", value: "no" }], title_and_desc: false } },
    });
    await openFilterProfilesList(page);
    await expect(page.getByRole("row").filter({ hasText: name })).toContainText("No title or description · skips g");

    const projectId = await createProjectViaAPI(page, `svg profile ${Date.now()}`, { target_languages: ["de"] });
    projectIds.push(projectId);
    const drawing = '<svg xmlns="http://www.w3.org/2000/svg"><title>Brochure</title>' +
      '<text x="0" y="10">Energy saving</text><g><text x="0" y="20">Small print</text></g></svg>';
    const res = await page.request.post(`/api/projects/${projectId}/files`, {
      headers,
      multipart: { file: { name: "artwork.svg", mimeType: "image/svg+xml", buffer: Buffer.from(drawing) }, filter_profile_id: String(profile.id) },
    });
    expect(res.status(), await res.text()).toBe(201);
    const file = (await res.json()).data as { id: number };
    const segRes = await page.request.get(`/api/files/${file.id}/segments`, { headers });
    expect(segRes.ok()).toBe(true);
    expect(((await segRes.json()).data as { source_text: string }[]).map(s => s.source_text)).toEqual(["Energy saving"]);
  });

  test("an InDesign profile made on its page leaves parent pages out of an upload", async ({ page }) => {
    // UI create, then an upload: more than the default 10s.
    test.setTimeout(30_000);
    const name = `E2E no parent pages ${Date.now()}`;
    await page.goto("/file-configurations/filter-profiles/new");
    await pickComboboxValue(page, "filter-profile-format", "idml");
    await page.getByTestId("filter-profile-name").fill(name);
    const parentPages = page.getByTestId("filter-idml-parent-pages");
    await expect(parentPages).toBeChecked();
    await parentPages.click();
    await expect(parentPages).not.toBeChecked();

    const [created] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith("/api/filter-profiles") && r.request().method() === "POST"),
      page.getByTestId("filter-profile-save").click(),
    ]);
    expect(created.status()).toBe(201);
    const profile = (await created.json()).data;
    profileIds.push(profile.id);
    expect(profile).toMatchObject({ format: "idml", options: { idml: { parent_pages: false } } });
    await openFilterProfilesList(page);
    await expect(page.getByRole("row").filter({ hasText: name })).toContainText("Parent pages skipped");

    const projectId = await createProjectViaAPI(page, `idml profile ${Date.now()}`, { target_languages: ["de"] });
    projectIds.push(projectId);
    const res = await page.request.post(`/api/projects/${projectId}/files`, {
      headers,
      multipart: {
        file: { name: "parent-pages.idml", mimeType: "application/vnd.adobe.indesign-idml-package", buffer: readFileSync(join(__dirname, "..", "fixtures", "parent-pages.idml")) },
        filter_profile_id: String(profile.id),
      },
    });
    expect(res.status(), await res.text()).toBe(201);
    const file = (await res.json()).data as { id: number };
    const segRes = await page.request.get(`/api/files/${file.id}/segments`, { headers });
    expect(segRes.ok()).toBe(true);
    // The header is on a document page too; the designer note and its callout are only on the parent page.
    expect(((await segRes.json()).data as { source_text: string }[]).map(s => s.source_text)).toEqual(["Body text.", "Header", "Unplaced"]);
  });

  test("an XML profile's attributes are translated through upload and export", async ({ page }) => {
    // UI create, an upload, a save and an export: more than the default 10s.
    test.setTimeout(30_000);
    const name = `E2E contents ${Date.now()}`;
    await page.goto("/file-configurations/filter-profiles/new");
    await pickComboboxValue(page, "filter-profile-format", "xml");
    await page.getByTestId("filter-profile-name").fill(name);
    await page.getByTestId("filter-xml-attr-add").click();
    await page.getByTestId("filter-xml-attr-row-0").getByLabel("Element", { exact: true }).fill("TocEntry");
    const popover = page.locator('[data-slot="popover-content"]');
    // A link is never text: the form says so and sends nothing.
    await page.getByTestId("filter-xml-attr-attributes-0").click();
    await page.keyboard.type("href");
    await popover.getByTestId("filter-xml-attr-attributes-0-action-create-option").click();
    await page.keyboard.press("Escape");
    await expect(popover).toHaveCount(0);
    await page.getByTestId("filter-profile-save").click();
    await expect(page.getByText('The attribute "href" cannot be translated: identifiers, links, languages, styles and scripts are never text.')).toBeVisible();
    await page.getByRole("button", { name: "Remove href" }).click();
    await page.getByTestId("filter-xml-attr-attributes-0").click();
    await page.keyboard.type("Title");
    await popover.getByTestId("filter-xml-attr-attributes-0-action-create-option").click();
    await page.keyboard.press("Escape");
    await expect(popover).toHaveCount(0);

    const [created] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith("/api/filter-profiles") && r.request().method() === "POST"),
      page.getByTestId("filter-profile-save").click(),
    ]);
    expect(created.status()).toBe(201);
    const profile = (await created.json()).data;
    profileIds.push(profile.id);
    expect(profile).toMatchObject({ format: "xml", options: { xml: { attributes: { TocEntry: ["Title"] } } } });
    await openFilterProfilesList(page);
    await expect(page.getByRole("row").filter({ hasText: name })).toContainText("attributes of TocEntry");

    const projectId = await createProjectViaAPI(page, `xml attributes ${Date.now()}`, { target_languages: ["de"] });
    projectIds.push(projectId);
    const toc = '<?xml version="1.0" encoding="utf-8"?>\n<CatapultToc Version="1">\n' +
      '  <TocEntry Title="Getting started" Link="/Content/Start.htm">\n    <TocEntry Title="Install" Link="/Content/Install.htm" />\n  </TocEntry>\n</CatapultToc>\n';
    const res = await page.request.post(`/api/projects/${projectId}/files`, {
      headers,
      multipart: { file: { name: "contents.xml", mimeType: "application/xml", buffer: Buffer.from(toc) }, filter_profile_id: String(profile.id) },
    });
    expect(res.status(), await res.text()).toBe(201);
    const file = (await res.json()).data as { id: number };
    const segRes = await page.request.get(`/api/files/${file.id}/segments`, { headers });
    expect(segRes.ok()).toBe(true);
    expect(((await segRes.json()).data as { source_text: string }[]).map(s => s.source_text)).toEqual(["Getting started", "Install"]);

    const list = await page.request.get(`/api/files/${file.id}/translations?lang=de`, { headers });
    expect(list.ok()).toBe(true);
    const [first] = (await list.json()).data as { id: number }[];
    const saved = await page.request.put(`/api/files/${file.id}/translations/${first.id}`, {
      headers, data: { human_text: 'Erste "Schritte" & mehr', editing_time_ms: 0 },
    });
    expect(saved.ok(), `save: ${saved.status()} ${await saved.text()}`).toBe(true);
    const exported = await page.request.get(`/api/files/${file.id}/export?lang=de`, { headers });
    expect(exported.ok(), `export: ${exported.status()}`).toBe(true);
    // Only the translated value changes; the untranslated attribute keeps its source.
    expect(await exported.text()).toBe(toc.replace('Title="Getting started"', 'Title="Erste &quot;Schritte&quot; &amp; mehr"'));
  });

  // The org default changes what every new project of the org starts with, so
  // this test runs in an organization of its own: specs running beside it in
  // the seed org never see it. A fresh org has no "Standard" workflow, so its
  // project is a draft.
  test("an org default set on the list starts new projects without a template", async ({ page }) => {
    test.setTimeout(30_000);
    const runId = Date.now();
    const provisioned = await page.request.post("/api/auth/dev-login", {
      data: { email: `filter-default-${runId}@example.com`, tenant_name: `Filter default ${runId}` },
    });
    expect(provisioned.ok(), `provision an org: ${provisioned.status()}`).toBe(true);
    const token = (await provisioned.json()).token as string;
    await signInWithToken(page, token);
    const own = { Authorization: `Bearer ${token}` };

    const name = `Plain JSON ${runId}`;
    const created = await page.request.post("/api/filter-profiles", {
      headers: own, data: { name, format: "json_i18n", options: { inline_html: false } },
    });
    expect(created.status()).toBe(201);
    const profile = (await created.json()).data;

    // Every format starts closed; its group row names no default until one is set.
    await page.goto("/file-configurations/filter-profiles");
    const jsonGroup = page.getByTestId("data-table-group-json_i18n");
    const jsonToggle = page.getByTestId("filter-profile-group-json_i18n");
    const row = page.getByTestId(`filter-profile-row-${profile.id}`);
    await expect(jsonToggle).toHaveAttribute("aria-expanded", "false");
    await expect(row).toHaveCount(0);
    await expect(jsonGroup).toContainText("3 configurations");
    // With none set, the format's Default built-in is the default in effect.
    await expect(jsonGroup).toContainText("Org default: Default (built-in)");
    // A click opens that format alone.
    await jsonToggle.click();
    await expect(jsonToggle).toHaveAttribute("aria-expanded", "true");
    await expect(row).toBeVisible();
    await expect(page.getByTestId("filter-profiles-expand-all")).toHaveText("Expand all");
    const [set] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith("/api/filter-profiles/defaults") && r.request().method() === "PUT"),
      page.getByTestId(`filter-profile-set-default-${profile.id}`).click(),
    ]);
    expect(set.status()).toBe(200);
    await expect(page.getByTestId(`filter-profile-org-default-${profile.id}`)).toHaveText("Org default");
    // The row carries the label, and the format's group row names the default.
    await expect(row).toContainText("Org default");
    await expect(jsonGroup).toContainText(`Org default: ${name}`);
    // Expand all opens every format; Collapse all closes them again.
    const expandAll = page.getByTestId("filter-profiles-expand-all");
    await expandAll.click();
    await expect(expandAll).toHaveText("Collapse all");
    await expandAll.click();
    await expect(jsonToggle).toHaveAttribute("aria-expanded", "false");

    // A project created without a template takes it.
    const projectRes = await page.request.post("/api/projects", {
      headers: own, data: { name: `Org default ${runId}`, source_language: "en", target_languages: ["de"], status: "draft" },
    });
    expect(projectRes.status()).toBe(201);
    const projectId = (await projectRes.json()).data.id;
    const settings = await page.request.get(`/api/projects/${projectId}/settings`, { headers: own });
    expect(settings.ok()).toBe(true);
    expect((await settings.json()).data.project.filter_profiles).toContainEqual({ format: "json_i18n", id: profile.id, name });

    // Deleting the default is refused until it is removed.
    const refused = await page.request.delete(`/api/filter-profiles/${profile.id}`, { headers: own });
    expect(refused.status()).toBe(409);
    await openFilterProfilesList(page);
    const [unset] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith("/api/filter-profiles/defaults") && r.request().method() === "PUT"),
      page.getByTestId(`filter-profile-unset-default-${profile.id}`).click(),
    ]);
    expect(unset.status()).toBe(200);
    await expect(page.getByTestId(`filter-profile-org-default-${profile.id}`)).toHaveCount(0);

    // Once it is not the default it can go; a draft project is deleted with it.
    expect((await page.request.delete(`/api/projects/${projectId}`, { headers: own })).status()).toBe(204);
    expect((await page.request.delete(`/api/filter-profiles/${profile.id}`, { headers: own })).status()).toBe(204);
  });
  // A file ending OpenLoc does not know is read with the
  // configuration that names it, in that configuration's format.
  test("an extra file ending added on the page lets an upload with that ending in", async ({ page }) => {
    test.setTimeout(30_000);
    const stamp = Date.now() % 1_000_000;
    const name = `E2E ending ${stamp}`;
    const ending = `.e2e${stamp}`;
    await page.goto("/file-configurations/filter-profiles/new");
    // Plain text, which has an org configuration in the seed already: a new
    // JSON one would make other specs' .json drops ask for a configuration.
    await pickComboboxValue(page, "filter-profile-format", "txt");
    await page.getByTestId("filter-profile-name").fill(name);
    const popover = page.locator('[data-slot="popover-content"]');
    await page.getByTestId("filter-profile-extensions").click();
    // Typed without the dot and in capitals: stored as the ending.
    await page.keyboard.type(ending.slice(1).toUpperCase());
    await expect(popover.getByTestId("filter-profile-extensions-action-create-option")).toHaveText(`Add ${ending}`);
    await page.keyboard.press("Enter");
    await page.keyboard.press("Escape");
    await expect(popover).toHaveCount(0);
    const [created] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith("/api/filter-profiles") && r.request().method() === "POST"),
      page.getByTestId("filter-profile-save").click(),
    ]);
    expect(created.status(), await created.text()).toBe(201);
    const profile = (await created.json()).data;
    profileIds.push(profile.id);
    expect(profile.extensions).toEqual([ending]);

    await openFilterProfilesList(page);
    await expect(page.getByTestId(`filter-profile-extensions-${profile.id}`)).toHaveText(ending);

    // The project's file picker offers the ending, and an upload with it is read as plain text.
    const projectId = await createProjectViaAPI(page, `file ending ${stamp}`, { target_languages: ["de"] });
    projectIds.push(projectId);
    await page.goto(`/projects/${projectId}/files`);
    await expect(page.getByTestId("project-files").locator('input[type="file"]')).toHaveAttribute("accept", new RegExp(`\\${ending}(,|$)`));
    const res = await page.request.post(`/api/projects/${projectId}/files`, {
      headers,
      multipart: { file: { name: `app_en${ending}`, mimeType: "application/octet-stream", buffer: Buffer.from("Hello\nBye\n") } },
    });
    expect(res.status(), await res.text()).toBe(201);
    const file = (await res.json()).data;
    expect(file.format).toBe("txt");
    expect(file.segment_count).toBe(2);
    // The Files tab names the configuration it was read with.
    await page.reload();
    await expect(page.getByTestId(`file-configuration-${file.id}`)).toHaveText(name);
  });

  // A text file OpenLoc has no parser for is read by the rules of a regex
  // text configuration made on its page, through the configuration's ending.
  test("a regex text configuration made on its page reads an upload with its ending by its rules", async ({ page }) => {
    test.setTimeout(30_000);
    const stamp = Date.now() % 1_000_000;
    const name = `E2E regex text ${stamp}`;
    const ending = `.rx${stamp}`;
    await page.goto("/file-configurations/filter-profiles/new");
    await pickComboboxValue(page, "filter-profile-format", "regex");
    await page.getByTestId("filter-profile-name").fill(name);
    // Neither an ending nor a rule yet: the form says what is missing.
    await page.getByTestId("filter-profile-save").click();
    await expect(page.getByText("Add at least one file ending")).toBeVisible();
    await expect(page.getByText("Add at least one rule with a source group.")).toBeVisible();

    await page.getByTestId("filter-profile-extensions").click();
    await page.keyboard.type(ending);
    await page.keyboard.press("Enter");
    await page.keyboard.press("Escape");
    await page.getByTestId("filter-regex-rule-presets").click();
    await page.getByTestId("filter-regex-rule-preset-Key = text").click();
    const [created] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith("/api/filter-profiles") && r.request().method() === "POST"),
      page.getByTestId("filter-profile-save").click(),
    ]);
    expect(created.status(), await created.text()).toBe(201);
    const profile = (await created.json()).data;
    profileIds.push(profile.id);
    expect(profile).toMatchObject({ format: "regex", extensions: [ending], options: { regex: { rules: [{ name: "Key = text" }] } } });

    await openFilterProfilesList(page);
    await expect(page.getByTestId(`filter-profile-summary-${profile.id}`)).toHaveText("1 rule");

    const projectId = await createProjectViaAPI(page, `regex text ${stamp}`, { target_languages: ["de"] });
    projectIds.push(projectId);
    const res = await page.request.post(`/api/projects/${projectId}/files`, {
      headers,
      multipart: { file: { name: `app${ending}`, mimeType: "application/octet-stream", buffer: Buffer.from("# comment\ntitle = Welcome\nbutton = Save\n") } },
    });
    expect(res.status(), await res.text()).toBe(201);
    const file = (await res.json()).data as { id: number; format: string };
    expect(file.format).toBe("regex");
    const segRes = await page.request.get(`/api/files/${file.id}/segments`, { headers });
    expect(segRes.ok()).toBe(true);
    expect(((await segRes.json()).data as { source_text: string }[]).map(s => s.source_text)).toEqual(["Welcome", "Save"]);
  });
});
