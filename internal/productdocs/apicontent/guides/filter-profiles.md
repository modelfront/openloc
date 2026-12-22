---
title: "Filter profiles"
summary: "Copy a built-in filter profile, change its import options and file endings, and use it for a single upload or as your organization's default."
order: 20
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - internal/publicapi/filter_profiles.go
  - internal/publicapi/projects.go
  - internal/publicapi/openapi/filter-profiles.yaml
  - internal/publicapi/openapi/projects.yaml
  - internal/publicapi/openapi/files.yaml
  - internal/filterprofile/service.go
  - internal/filterprofile/pick.go
  - internal/filterprofile/options.go
  - internal/filterprofile/defaults.go
related: [getting-started/first-project, guides/segmentation-profiles, reference/errors]
---
Every member can list and read filter profiles. Creating, replacing,
deleting and setting the organization's default need the **Owner**, **Admin**
or **Project manager** role.

A filter profile holds the import options of one `format`: `html`, `xlsx`,
`json_i18n`, `po` (`.po` and `.pot`), `txt`, `markdown`, `mdx`, `xml` (generic XML,
not Android string resources), `svg` or `flare` (MadCap Flare: topics, meaning
`.htm` and `.html` files whose root `<html>` declares the MadCap namespace and
has no `data-mc-target-type` attribute, which marks a page of a built output, and
`.flsnp`, `.flmsp`, `.fltoc`, `.flbrs`, `.flvar`, `.flglo`, `.flmco`, `.flpgl`,
`.fllng` and `.fltar`), `idml` (InDesign) or `regex` (regex text: any UTF-8
text file OpenLoc has no reader for, read by the profile's own rules). Other
formats have no filter profiles. A project takes one
profile per format from its template, or without a template from the
organization's defaults; a format neither names uses its built-in `Default`. An
upload can name another for its file. A file keeps the options it was uploaded
with. `regex` is the exception: it has no
`Default`, and no project, template or organization default names a `regex`
profile. A file reaches one only through the profile's extra file endings.

The app calls a filter profile a **file configuration** (**File
configurations** → **File import settings**). The paths and fields here keep
`filter_profile`; the `message` of an error says "file configuration".

## 1. Find a profile to start from

```bash
curl "{app_url}/api/v1/filter-profiles?format=xlsx" \
  -H "Authorization: Bearer $OPENLOC_KEY"
```

Built-ins have `"builtin": true` and a `builtin_key` such as
`builtin:xlsx-default@1`. Every format but `regex` has a `Default`; `json_i18n`, `po`, `txt`
and `xlsx` also have `Plain text strings`. Built-ins are read-only: a `PUT` or a
`DELETE` answers `409`.

## 2. Copy it

```bash
curl {app_url}/api/v1/filter-profiles \
  -H "Authorization: Bearer $OPENLOC_KEY" \
  -H "Content-Type: application/json" \
  -d '{"name": "Product sheet", "from_id": 12, "options": {"inline_html": true, "xlsx": {"sheets": [], "header_row": true, "columns": ["B"]}}}'
```

A copy takes the format of the profile it copies, and its options when you
leave `options` out. Send `format` and `options` instead of `from_id` to start
from scratch; `options` is required then, and an `html`, `xml`, `flare` or `idml` profile
with empty options (`{}`) starts from the format's defaults. Names are unique per format: a name in use is `409`.

The response holds only the options of the profile's format:

- `inline_html` — `json_i18n`, `po`, `txt`, `xlsx`: tags in strings become
  protected tags; `false` reads them as plain text. Tags only: attribute text
  is not translated, and `html` options do not apply to these strings.
- `tag_patterns` — `json_i18n`, `po`, `txt`, `xlsx`, `markdown`, `mdx`, `svg` and `regex`:
  `[{"name": "Template output", "pattern": "\\{\\{[\\s\\S]*?\\}\\}"}]`. Text a
  pattern matches becomes a protected tag, and the export writes the source's
  text back unchanged. A pattern is a Go (RE2) regular expression. At most 20
  patterns, each at most 200 characters, a name at most 100. A pattern that
  does not compile or can match empty text is `400`, and the message names the
  pattern's number. `html`, `xml` and `flare` have no `tag_patterns`. The `markdown`
  `Default` protects `{% … %}`, `{{ … }}` and HTML tags such as `<b>`, each
  tag with its attributes (an image's `alt` text is not translated).
- `json` — `json_i18n` only: `{"json": {"exclude_keys": ["^@"]}}`. Each entry is
  a Go (RE2) regular expression matched against the dotted key path of every
  string (for example `@title.placeholders.name.type`). A matched string is not
  a segment and the export writes it back unchanged; `^@` leaves out the
  metadata of a Flutter `.arb` file. At most 20 patterns, each at most 200
  characters. A pattern that does not compile, or matches an empty key, is
  `400` (`Key pattern 2 matches every key.`). Left out, every key is translated;
  a `json_i18n` profile is stored and returned as `{"exclude_keys": []}`.
- `xlsx` — `sheets` (names; empty: every visible sheet), `header_row`,
  `columns` (letters; empty: every text cell) and `target_columns`
  (`[{"language": "fr", "column": "C"}]`; empty: each translation replaces its
  source cell). With `target_columns`, `columns` must hold exactly one letter,
  the source column, which keeps its text, and each language's export writes
  into its own column on the same row. A target column that is the source
  column or another language's, a language listed twice or a code that is not
  a language is `400`. Exporting a language with no column fails with a message
  that names the columns; a regional job (`fr-CA`) uses its base language's
  column. `context_column` (a letter; empty: none) names a column whose cell
  is the context of its row's segments and is never translated; it cannot be
  one of `columns` or `target_columns` (`400`). `limit_column` (a letter, for
  example `E`; empty: none) names a column whose cell is the most characters
  the translation of its row may have: a whole number above 0 is the limit
  (`30.0` reads as 30), any other value means no limit for that row and never
  fails an upload. It is never translated, and it cannot be one of `columns`,
  `target_columns` or `context_column` (`400`). Empty rules leave the column
  choice to the upload. A workbook with language codes in row 1 ignores them.
- `html` — `attributes` (element name to the attributes translated),
  `meta_description` and `skip_pre`. Only text attributes can be translated:
  `alt`, `title`, `placeholder`, `abbr`, `label`, `summary`, the text `aria-*`
  attributes such as `aria-label`, and `value` on an `input`; any other, or
  any attribute of `meta`, `link`, `base`, `html` or `head`, is `400`. Send the
  whole object: a field you leave out is empty, not the default.
- `xml` — `inline_elements`, `no_translate` (`[{"name": "translate", "value": "no"}]`;
  a marker needs a value), `ref_elements`, `ref_attributes`, `skip_elements`
  and `attributes` (`{"image": ["title"], "*": ["alt"]}`: an element name, or
  `*` for every element, to the attributes translated; empty in the `Default`).
  Each translated attribute value is a segment of its own, and the export
  writes the translation back into the attribute. Write names without a
  namespace prefix (`title`, not `xlink:title`) and in their case; a prefixed
  name, or `xmlns`, `id`, `lang`, `space`, `base`, `href`, `src`, `class`,
  `style` or an event handler (`on` followed by letters, such as `onclick`),
  in any case (`HREF`), is `400`. Send the whole object, as for `html`.
  `limit` (`{"kind": "attribute", "name": "maxlength"}`; leave it out for no
  limit) names where an element stores the most characters its translation
  may have. An `attribute` is read on the element that holds the text, else on
  its nearest parent that has it; a `tag` is read next to the text under the
  same parent and is never translated. A whole number above 0 is the limit,
  any other value means no limit for that element. An element with a limit
  stays one segment; a translated attribute value has no limit. A `kind` other
  than `attribute` or `tag`, a `kind` without a valid XML `name`, or a `name`
  without a `kind` is `400`. An upload's own `xml_limit` form field wins over
  the profile's `limit`.
- `flare` — the same `xml` object and fields, with the Flare defaults when you
  leave it out (not the generic XML ones). Write names without the `MadCap:`
  prefix. `inline_html` is not set. Whatever the profile, a Flare system token
  (`[%=…%]`) inside a text or attribute value is a tag; a text or value that
  holds only tokens and a block that holds only a cross-reference give no
  segment.
- `svg` — `skip_elements` (`style`, `script`, `metadata` and `foreignObject`
  are always skipped), `no_translate` (as for `xml`; the built-in `Default`
  uses `translate="no"`) and `title_and_desc` (translate the drawing's title
  and description; `true` in the `Default`). Send the whole object.
- `idml` — `parent_pages` (`{"idml": {"parent_pages": true}}`; `true` in the
  `Default`). `false` leaves text placed only on InDesign parent (master) pages,
  and frames anchored in it, out of the import: it stays in the source language
  on export. Text also placed on a document page is always translated.
- `regex` — `rules`, 1 to 20 of `{"name": "Entry", "pattern": "^(?P<key>\\w+)=(?P<source>.*)$"}`
  (`{"regex": {"rules": [...]}}`; `options` cannot be empty). A pattern is a Go
  (RE2) regular expression, at most 1000 characters, a name at most 100, that
  matches no empty text. It needs a group named `source` (the text to
  translate) and may have `target` (an existing translation, imported for
  review) and `key` (the string's name);
  no other group may be named. Rules run over the whole file, `^` and `$`
  matching at each line, and a match may span lines (`(?s)` lets `.` match a
  line break). Where matches overlap, the one that starts first wins, then the
  rule listed first. Text outside the matches is never translated. The export
  writes a translation into the match's `target` group when the rule has one,
  else over the `source` text, and keeps everything else byte for byte. The
  file must be UTF-8, and tags in strings are plain text. A rule problem is
  `400` with a message such as `Add at least one rule with a source group.`
  `tag_patterns` apply as for the other formats.

## 3. Change it

`PUT` replaces the name and the whole `options`; the format never changes. Send
the `updated_at` you read; when the profile changed since, the answer is `409`
and you read it again.

```bash
curl -X PUT {app_url}/api/v1/filter-profiles/42 \
  -H "Authorization: Bearer $OPENLOC_KEY" \
  -H "Content-Type: application/json" \
  -d '{"name": "Product sheet", "updated_at": "2026-10-29T09:30:12.512304Z", "options": {"inline_html": false, "xlsx": {"sheets": ["Products"], "header_row": true, "columns": ["B", "C"]}}}'
```

Projects that use the profile read their next uploads with the change; files
already uploaded keep their options.

### Extra file endings

`extensions` lists file endings OpenLoc does not read itself, such as `.arb`
on a `json_i18n` profile or `.properties` on a `txt` profile. An upload with
one of them is read in the profile's format, with this profile unless the
upload names another profile of that format in `filter_profile_id`. Endings
are stored lower case with the dot (`"ARB"` becomes `".arb"`), at most 20, and
none on `flare` profiles or built-ins. A `regex` profile needs at least one:
a create or a `PUT` that leaves it with none is `400`.

```bash
curl -X PUT {app_url}/api/v1/filter-profiles/43 \
  -H "Authorization: Bearer $OPENLOC_KEY" \
  -H "Content-Type: application/json" \
  -d '{"name": "Flutter ARB", "updated_at": "2026-12-21T09:30:12.512304Z", "options": {}, "extensions": [".arb"]}'
```

A `PUT` without `extensions` keeps them, and `[]` removes them. A create
without them, a copy with `from_id` included, starts with none. An ending
OpenLoc already reads, such as `.json`, is `400`; an ending another profile of
the organization has is `409`, with a message that names that profile.
Deleting a profile frees its endings.

## 4. Use it

A project takes its profile per format from its template; without a template,
the organization's default (section 5), else the format's `Default`. A project
create that names `filter_profile_ids` is refused (`400`, `error.field`
`filter_profile_ids`). A `regex` profile cannot be the organization's default
(`400`: "Regex text configurations cannot be an organization default: a file
reaches one only through its file endings.").

Pick it for one upload with the `filter_profile_id` form field. It must be a
profile of the file's format, else the answer is `400`; an `xml` pick on a file
OpenLoc reads as Android string resources is ignored. An `.htm` or `.html`
file is a Flare topic or a web page by its root element: an `html` profile for
a topic, or a `flare` profile for a web page, is ignored and the project's
profile of the format OpenLoc reads (else the `Default`) applies. A profile of
any other format is `400` with a message such as
`The file configuration "<name>" is for <its format> files, not flare.` An Excel profile with
column rules lays the workbook out when you send no `xlsx_layout`.

```bash
curl {app_url}/api/v1/projects/310/files \
  -H "Authorization: Bearer $OPENLOC_KEY" \
  -F "file=@catalog.xlsx" \
  -F "filter_profile_id=42"
```

## 5. Make it the organization's default

```bash
curl -X PUT {app_url}/api/v1/filter-profiles/defaults \
  -H "Authorization: Bearer $OPENLOC_KEY" \
  -H "Content-Type: application/json" \
  -d '{"format": "xlsx", "filter_profile_id": 42}'
```

Projects and templates created without a template then start with it for that
format; existing ones keep their picks. `"filter_profile_id": null` goes back
to the built-in `Default`. The answer lists the formats that have a default, and
`org_default` is `true` on that profile when you list or read it.

A profile that a template uses, or that is the organization's default, cannot
be deleted (`409`). Deleting a profile
puts the projects that use it back on the format's `Default`. A project's own
profiles cannot be changed: send `filter_profile_id` with an upload to read that
file with another one.
