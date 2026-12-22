import { test, expect } from "@playwright/test";
import { authHeaders, createProjectViaAPI, login, pickComboboxValue } from "./helpers";

/**
 * MadCap Flare files: a Flare configuration made on its page starts from
 * Flare's defaults, and a topic uploaded under it comes back translated with
 * everything but its text and its language as it was.
 */
const TOPIC = `<?xml version="1.0" encoding="utf-8"?>
<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd" xml:lang="en-us">
    <head>
        <title>Install the printer</title>
    </head>
    <body>
        <h1>Install the printer</h1>
        <p>Welcome to <MadCap:variable name="General.ProductName" />.</p>
        <p>See <MadCap:xref href="Paper.htm">"Paper sizes" on page 4</MadCap:xref> first.</p>
        <p><MadCap:xref href="Safety.htm">See "Safety"</MadCap:xref></p>
        <MadCap:snippetBlock src="../Resources/Snippets/Warning.flsnp" />
        <pre>lpadmin -p office -E</pre>
        <p><img src="add.png" alt="Add printer" /></p>
    </body>
</html>
`;

test.describe("MadCap Flare upload", () => {
  const projectIds: number[] = [];
  const profileIds: number[] = [];
  let headers: Record<string, string> = {};

  test.beforeEach(async ({ page }) => {
    await login(page);
    headers = await authHeaders(page);
  });

  test.afterEach(async ({ request }) => {
    for (const id of projectIds.splice(0)) await request.delete(`/api/projects/${id}`, { headers }).catch(() => {});
    for (const id of profileIds.splice(0)) await request.delete(`/api/filter-profiles/${id}`, { headers }).catch(() => {});
  });

  test("a Flare configuration made on its page reads a topic, and the export keeps all but the text", async ({ page }) => {
    // UI create, an upload, two saves and an export: more than the default 10s.
    test.setTimeout(30_000);
    const name = `E2E help topics ${Date.now()}`;
    await page.goto("/file-configurations/filter-profiles/new");
    // XML first: picking Flare after it must bring Flare's own defaults.
    await pickComboboxValue(page, "filter-profile-format", "xml");
    await expect(page.getByTestId("filter-xml-ref-elements")).toContainText("meta-ref");
    await pickComboboxValue(page, "filter-profile-format", "flare");
    await page.getByTestId("filter-profile-name").fill(name);
    await expect(page.getByTestId("filter-xml-options")).toContainText("Write a MadCap name without its prefix");
    await expect(page.getByTestId("filter-xml-ref-elements")).toContainText("xref");
    await expect(page.getByTestId("filter-xml-ref-elements")).not.toContainText("meta-ref");
    await expect(page.getByTestId("filter-xml-skip")).toContainText("codeSnippetBody");

    const [created] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith("/api/filter-profiles") && r.request().method() === "POST"),
      page.getByTestId("filter-profile-save").click(),
    ]);
    expect(created.status()).toBe(201);
    const profile = (await created.json()).data;
    profileIds.push(profile.id);
    expect(profile.format).toBe("flare");
    // The page's defaults are the server's: every option equals the built-in Default's.
    const listed = await page.request.get("/api/filter-profiles", { headers });
    expect(listed.ok()).toBe(true);
    const builtin = ((await listed.json()).data as { builtin_key: string | null; options: { xml?: unknown } }[])
      .find(p => p.builtin_key === "builtin:flare-default@1");
    expect(builtin?.options.xml, "the built-in Flare Default").toBeTruthy();
    expect(profile.options.xml).toEqual(builtin!.options.xml);

    const projectId = await createProjectViaAPI(page, `flare topic ${Date.now()}`, { target_languages: ["de"] });
    projectIds.push(projectId);
    const res = await page.request.post(`/api/projects/${projectId}/files`, {
      headers,
      multipart: { file: { name: "Install.htm", mimeType: "text/html", buffer: Buffer.from(TOPIC) }, filter_profile_id: String(profile.id) },
    });
    expect(res.status(), await res.text()).toBe(201);
    const file = (await res.json()).data as { id: number; format: string };
    expect(file.format).toBe("flare");

    const segRes = await page.request.get(`/api/files/${file.id}/segments`, { headers });
    expect(segRes.ok()).toBe(true);
    const segments = (await segRes.json()).data as { id: number; source_text: string }[];
    // The variable and the cross-reference are tags; the paragraph that is one
    // cross-reference, the snippet and <pre> give nothing.
    expect(segments.map(s => s.source_text)).toEqual([
      "Install the printer", "Install the printer", "Welcome to .", "See  first.", "Add printer",
    ]);

    const list = await page.request.get(`/api/files/${file.id}/translations?lang=de`, { headers });
    expect(list.ok()).toBe(true);
    const translations = (await list.json()).data as { id: number; segment_id: number }[];
    const save = async (segment: { id: number }, text: string) => {
      const translation = translations.find(t => t.segment_id === segment.id);
      expect(translation, `translation of segment ${segment.id}`).toBeTruthy();
      const saved = await page.request.put(`/api/files/${file.id}/translations/${translation!.id}`, {
        headers, data: { human_text: text, editing_time_ms: 0 },
      });
      expect(saved.ok(), `save: ${saved.status()} ${await saved.text()}`).toBe(true);
    };
    await save(segments[0], "Drucker einrichten");
    await save(segments[4], 'Drucker "hinzufügen" & mehr');

    const exported = await page.request.get(`/api/files/${file.id}/export?lang=de`, { headers });
    expect(exported.ok(), `export: ${exported.status()}`).toBe(true);
    // Only the two translations and the file's language change.
    expect(await exported.text()).toBe(
      TOPIC.replace('xml:lang="en-us"', 'xml:lang="de"')
        .replace("<title>Install the printer</title>", "<title>Drucker einrichten</title>")
        .replace('alt="Add printer"', 'alt="Drucker &quot;hinzufügen&quot; &amp; mehr"'),
    );
  });
});
