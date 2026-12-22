---
title: "Your first project"
summary: "Create a project, upload a file, wait for its jobs, download the translation, and archive the project."
order: 20
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - internal/publicapi/**
related: [getting-started/authentication, reference/pagination]
---
Project management needs the **Owner**, **Admin** or **Project manager** role. A **Linguist** key can read and export the jobs assigned to it.

## 1. Create the project

```bash
curl {app_url}/api/v1/projects \
  -H "Authorization: Bearer $OPENLOC_KEY" \
  -H "Content-Type: application/json" \
  -d '{"name": "Spring catalog", "source_language": "en", "target_languages": ["de", "fr"], "workflow_id": 7}'
```

A project needs a workflow. Take a `workflow_id` from `GET /api/v1/workflows`, or pass `template_id` to set the project up from one of your templates; a template with a workflow brings it. Without a workflow from either, the create is refused with `workflow_id is required`.

The response holds the new project under `data`. Keep its `id`.

How files are read is set per file format by a [filter profile](/api-docs/guides/filter-profiles): the template's, or without a template the organization's default. A format neither names uses its Default. To read one file with another profile, send `filter_profile_id` with its upload.

The customer and the domain are labels. Find the value ids with `GET /api/v1/labels` (the built-in labels have `key` `customer` and `domain`), then set them:

```bash
curl -X PUT {app_url}/api/v1/projects/42/labels \
  -H "Authorization: Bearer $OPENLOC_KEY" \
  -H "Content-Type: application/json" \
  -d '{"value_ids": [17, 23]}'
```

`customer_id`, `client` and `domain` in a project create or `PATCH /api/v1/projects/{id}` body are refused with `400` and `customer and domain are labels: set them with PUT /projects/{projectID}/labels`.

## 2. Upload a file

Send the file as `multipart/form-data` in a field named `file`.

```bash
curl {app_url}/api/v1/projects/42/files \
  -H "Authorization: Bearer $OPENLOC_KEY" \
  -F "file=@catalog.docx"
```

Each upload makes one job per target language.

An Excel workbook without language codes in row 1 is translated cell by cell: every text cell of every visible sheet. To translate only some sheets, or some columns of a sheet, add an `xlsx_layout` field as JSON text:

```bash
curl {app_url}/api/v1/projects/42/files \
  -H "Authorization: Bearer $OPENLOC_KEY" \
  -F 'xlsx_layout={"sheets":[{"name":"Products","header_row":true,"columns":["B","D"]},{"name":"Notes"}]}' \
  -F "file=@catalog.xlsx"
```

`columns` holds column letters; a sheet without them is translated whole. `header_row: true` keeps row 1 out of the translation. A sheet you leave out is not translated, and each translation is written back into the cell its source came from. A sheet with `target_columns` (`[{"language": "fr", "column": "C"}]`, next to exactly one source column in `columns`) instead gets each language written into its own column, and keeps the source; see [Filter profiles](/api-docs/guides/filter-profiles). The file's `xlsx_layout` returns the layout as stored, and is `null` for any other file.

Left out, an Excel profile with column rules lays the workbook out. To read one file with another profile, add a `filter_profile_id` field; it must be a profile of the file's format, else the answer is `400`.

A MadCap Flare file with tracked changes is refused with `400` and a message that says so. Accept or reject the changes in Flare first, or add `tracked_changes=accept`: the file is then read as if every change were accepted, with deleted text left out and no change marks in the translated file. Any other value is `400`.

A layout the workbook cannot satisfy is a `400` whose message says what to fix, for example `The workbook has no sheet named "Products".`, `Sheet "Notes" is hidden. Show it in Excel to translate it.` or `The chosen sheets and columns hold no text to translate.` The same `400` answers an `xlsx_layout` sent with a file that is not an `.xlsx`, or with a layout that reads a language column of a workbook with language codes in row 1 (the whole first sheet, or a column headed with a code): that workbook is read by its codes.

A generic `.xml` file can carry a character limit. Add an `xml_limit` field as JSON text naming the attribute or tag that holds the most characters a translation may have:

```bash
curl {app_url}/api/v1/projects/42/files \
  -H "Authorization: Bearer $OPENLOC_KEY" \
  -F 'xml_limit={"kind":"attribute","name":"maxlength"}' \
  -F "file=@strings.xml"
```

`kind` is `attribute` or `tag`. An element with a limit stays one segment. `{"kind":"","name":""}` means no limit and wins over the file's filter profile; left out, the profile decides. Any other file answers `400` with `a character limit applies to generic .xml files only`. The file's `xml_limit` returns the answer as stored, and is `null` when none was given.

## 3. Wait for the jobs

```bash
curl {app_url}/api/v1/projects/42/jobs \
  -H "Authorization: Bearer $OPENLOC_KEY"
```

A job's `status` is `completed` when every segment is approved. If its `mt_skip_reason` is set, pre-translation found no machine translation engine for the target language, and a job on a pre-translation-only workflow stays open until the project's MT router covers the language and MT runs. Check every few minutes, not every second: keys have a [rate limit](/api-docs/reference/errors#rate-limits).

## 4. Download the translation

```bash
curl -o catalog.de.docx {app_url}/api/v1/jobs/7/export \
  -H "Authorization: Bearer $OPENLOC_KEY"
```

The export returns the file in its original format, with the translations filled in. Four other formats are one query parameter away: `?format=xliff` returns a bilingual XLIFF 1.2 file, `?format=sdlxliff` returns a bilingual SDLXLIFF to translate in Trados Studio (a file uploaded as SDLXLIFF comes back as that file), and `?format=review_docx` returns a Word table (segment number, source, target, an empty comment column, match, status) for a reviewer without a translation tool. `?format=review_xlsx` returns the same review file as an Excel workbook, with a read-only column of the segment's existing comments; a segment longer than 32,767 characters (an Excel cell) answers 400, so use `review_docx` for that file. Add `include_locked=false` to leave locked segments out of either review file.

## 5. Archive the project

```bash
curl -X POST {app_url}/api/v1/projects/42/archive \
  -H "Authorization: Bearer $OPENLOC_KEY"
```

It returns the project with `archived_at` set; its `status` stays as it was. `GET /api/v1/projects` leaves archived projects out, and `?status=archived` lists only them. A draft, or a project whose automation is still running, answers `409`.

While a project is archived, every write to it, its files, jobs and segments (a `PATCH`, labels, an upload, a segment draft, save to TM) answers `409` with the code `project_archived` ([status codes](/api-docs/reference/errors#status-codes)). Reads, downloads and `DELETE` on the project still work. `POST /api/v1/projects/42/unarchive` makes it editable again; `archived_at` is `null` and the status is the one it had.
