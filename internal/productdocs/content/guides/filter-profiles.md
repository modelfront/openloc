---
title: "File configurations"
summary: "Choose how each file format is read: whether strings contain HTML, which Excel sheets and columns to translate, which HTML attributes and XML elements count, and which other file endings a format takes in. A configuration per format for each project and template, and another one for a single upload when you need it."
order: 86
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - web/src/pages/filter-profiles/**
  - web/src/components/filter-profiles/**
  - web/src/components/settings/FileConfigurationsSection.tsx
  - web/src/components/project/files/UploadFilterProfile*.tsx
  - web/src/hooks/useFilterProfiles.ts
  - web/src/hooks/useUploadFilterPicks.ts
  - web/src/lib/source-file-formats.ts
  - web/src/lib/filter-options.ts
  - web/src/lib/filter-formats.ts
  - internal/filterprofile/**
  - internal/parser/xlsx_targets.go
  - internal/parser/tag_patterns.go
  - internal/parser/regex_text.go
  - internal/parser/json_options.go
  - internal/parser/svg_options.go
  - internal/parser/flare_options.go
  - internal/parser/idml_options.go
related:
  - reference/file-formats
  - guides/segmentation
  - guides/projects-and-files
  - reference/settings
  - reference/roles-and-permissions
limitations:
  - tag-patterns-html-xml
  - svg-pattern-joins
---

## What a file configuration is

A file configuration holds the import options of one file format: what in a file
of that format is text to translate, and how its tags are read.

| Format | Files | Options |
|---|---|---|
| HTML | `.html`, `.htm` | Attributes to translate, meta description, preformatted text |
| Excel | `.xlsx` | Strings contain HTML, tag patterns, sheets, header row, columns, target columns, context column, character limit column |
| JSON | `.json` | Strings contain HTML, tag patterns, keys to leave out |
| PO | `.po`, `.pot` | Strings contain HTML, tag patterns |
| Plain text | `.txt` | Strings contain HTML, tag patterns |
| Markdown | `.md` | Tag patterns |
| MDX | `.mdx` | Tag patterns |
| XML | `.xml` (not Android string resources) | Elements to skip, do-not-translate markers, inline elements, references, attributes to translate, character limit |
| SVG | `.svg` | Title and description, elements to skip, do-not-translate markers, tag patterns |
| InDesign | `.idml` | Translate text on parent pages |
| MadCap Flare | `.htm`, `.html` topics (the `html` element declares the MadCap namespace; a page of a built output is HTML), `.flsnp`, `.flmsp`, `.fltoc`, `.flbrs`, `.flvar`, `.flglo`, `.flmco`, `.flpgl`, `.fllng`, `.fltar` | Elements to skip, do-not-translate markers, inline elements, references, attributes to translate, character limit |
| Regex text | None of its own: the file endings of a configuration | Rules, tag patterns |

Other formats are read the same way every time; [File formats](/docs/reference/file-formats)
says how.

Every format but Regex text has a built-in **Default** configuration, the one a file is read with
when nothing else is picked. The Markdown **Default** protects template code in
`{% … %}` and `{{ … }}`, and HTML tags such as `<b>`; a tag is protected with its
attributes, so an image's `alt` text is not translated. The MDX **Default** protects HTML
and JSX tags, `{ }` expressions and HTML entities such as `&nbsp;` inside text. JSON, PO, plain text and Excel also have a built-in
**Plain text strings** configuration. Built-in configurations cannot be changed; duplicate one
to make your own. Your organization can keep any number of its own per
format, each under its own name.

## Pick a template's configurations

Each template names one file configuration per format, in the **File
configurations** card of its settings, under **File import settings**. The
list is closed at first; its heading names the formats that have a pick, or
says **All Default**. Click it to see one picker per format. A
format shows **Default (built-in)** until you pick another configuration, and
picking it again goes back to it. Your organization's default carries an
**Org default** label in the picker.

Regex text has no pick: a file reaches such a configuration only through its
[file endings](#regex-text).

A project has no pickers of its own. A project made from a template takes the
template's configurations, and one made with **Duplicate** keeps the original
project's. Any other new project, and a template made from scratch, starts
with your organization's default for each format (below). Each file
then gets its own pick when it is uploaded (below).

Each file keeps the options it was read with. A change of a configuration
applies to files uploaded afterwards; files already in a project stay as they
are. A project's **Files** tab names each file's configuration after its
format.

### Your organization's default

The **File import settings** tab lists the configurations in one table,
grouped under their format. Each format is closed at first, with its
organization default beside its name; click a format, or **Expand all**, to
see its configurations. A built-in configuration shows its name with a
**Built-in** chip, and the search matches names only. **Complete list of supported file
types**, under the table, opens the formats OpenLoc reads, including those
that need no configuration.

**Set as org default** on a configuration makes it the starting pick of its format
for new projects and templates made without a template; the configuration shows an **Org default** label. A built-in configuration can
be the default too. **Remove org default** goes back to the built-in
**Default**, which carries the **Org default** label while no other
configuration is set. Changing the default leaves existing projects and
templates as they are. Regex text configurations cannot be the default.

## Pick the configuration for a file

The upload dialog on a project's **Files** tab shows a **File configuration** row
for each file whose format has configurations: the file's name, its format, and a pick set
to the project's configuration for that format, from its template or your
organization's default. Pick another one to read just that file with it. An XML configuration picked for a `.xml` file that turns out to be Android
string resources is ignored. OpenLoc reads an `.htm` or `.html` file before the dialog
asks: a MadCap Flare topic gets the MadCap Flare configurations, a web page the HTML ones.

On the **New project** page, a file you drop asks the same way when its format
has more than one configuration; a format with one uploads straight away. The
form is saved to the draft before the upload; if that fails, **Draft not
saved** appears with the reason and nothing is uploaded.

## Create or change a configuration

Owners, admins and project managers manage file configurations, set the
organization's defaults and pick configurations for templates and uploaded files. [Roles and permissions](/docs/reference/roles-and-permissions)
says who else can read them.

1. In the left menu, open **File configurations**, then the **File import
   settings** tab.
2. Click **New file configuration**. To start from an existing configuration,
   pick it under **Copy from (optional)**, or click **Duplicate** on it in the
   list: the form starts with its format and options.
3. Choose the **Format** and enter a **Name**. A copy keeps the format of the
   configuration it copies; the format of a saved configuration never changes.
4. Add any **Extra file endings** (below). A Regex text configuration needs at
   least one, and the field is called **File endings**.
5. Set the **Import options** (below) and save. On a new configuration, choosing
   XML or MadCap Flare as the format fills the options with that format's defaults.

A name is used once per format. If someone else saved the configuration while you
were editing it, the save is refused: reload it and make your changes again.

Deleting a configuration is refused while a template uses it or while it is your
organization's default: pick another configuration for those templates, or another
default, first. Projects that use it go back to the format's **Default**.

## Extra file endings

Many files are a known format under another ending: a Flutter `.arb` file is
JSON, a `.pxml` file is XML, a Java `.properties` file is plain text with a
key before each value. Add such endings to a configuration under **Extra file
endings**, and files with them are read in the configuration's format, with that
configuration. In the list, a configuration shows them under its name, and
the format's row adds them to the format's own endings.

- Type the ending with or without the dot, in any case: `ARB` is saved as `.arb`.
- Only endings OpenLoc does not read already. `.json`, `.xml` and the other
  endings of [File formats](/docs/reference/file-formats) keep the project's
  configuration for their format.
- Each ending belongs to one configuration of your organization.
- MadCap Flare configurations have no extra endings.
- A copy starts with none.

In the upload dialog, such a file's **File configuration** row starts with the
configuration that names its ending; you can pick another of the same format.
The [Translation portal](/docs/guides/translation-portal) takes these endings
too. Deleting the configuration frees its endings, and files with them are
refused again.

A JSON configuration leaves a Flutter `.arb` file's metadata (descriptions,
placeholder types) out of the segments with [Keys to leave out](#keys-to-leave-out).

For `.properties`, a plain text configuration with a tag pattern such as
`^[^=:]+[=:]` keeps each key as a protected tag, so only the value is translated.

## Import options

### Strings contain HTML

JSON, PO, plain text and Excel. When on, tags in the strings, such as `<b>`,
become protected tags. Turn it off when the strings are plain text: a `<b>`
is then ordinary text, and the translation is written exactly as typed. It
covers tags only: text in attributes, such as `title` or `alt`, is not
translated, and the options of HTML configurations do not apply to these strings.

### Tag patterns

JSON, PO, plain text, Excel, Markdown, MDX, SVG and Regex text. Each row is a regular expression
(Go RE2 syntax) with an optional name. Text a pattern matches becomes a
protected tag that translators cannot change, such as `{{ user.name }}`; the
editor shows its code, shortened, instead of a number, and the translated file
gets the source's original text back. A configuration has at most 20 patterns of at most 200
characters each, and a pattern that matches empty text is refused.

**Add pattern** adds an empty row. The arrow beside it lists common patterns
to add in one click: **Template output** `{{ … }}`, **Template tag** `{% … %}`,
**Placeholder** `{ … }`, **Square brackets** `[ … ]` and **printf placeholder**
`%s`, `%1$d`. HTML, XML and MadCap Flare configurations have no tag patterns.

### Keys to leave out

JSON only. Each entry is a regular expression (Go RE2 syntax) matched against
the dotted key path of every string, such as `@title.placeholders.name.type`.
A string whose path matches is not a segment and is exported unchanged. `^@`
leaves out the metadata of a Flutter `.arb` file: the `@key` entries and
`@@locale`. A configuration has at most 20 patterns of at most 200 characters
each, and a pattern that matches an empty key is refused. None by default; the
list offers `^@` as **Flutter .arb metadata**.

### Regex text

Any UTF-8 text file that OpenLoc has no reader for, such as a game's `.lng`
string table, read by the configuration's **Rules**. A file is read with
a Regex text configuration only when its ending is one of the configuration's
**File endings**; no project, template or organization default names one.

Each rule is a regular expression (Go RE2 syntax) run over the whole file, with
`^` and `$` at each line. A match may span lines. Where two matches overlap,
the first wins. Named groups say what a match holds:

- `source` — the text to translate. Required.
- `target` — a translation already in the file, imported as the translation to
  review.
- `key` — the string's name.

For example, a line `title<Tab>Welcome<Tab>Bienvenue` is read by the rule
`^(?P<key>[^\t\n]*)\t(?P<source>[^\t\n]*)\t(?P<target>[^\t\n]*)$`: the
segment is "Welcome", with "Bienvenue" as its translation and `title` as its
key.

A configuration has at most 20 rules of at most 1,000 characters each. **Add
rule** adds an empty row; the arrow beside it adds **Key = text**, **Quoted
text** or **Key, text and translation in tabs**. Strings are plain text, and
[tag patterns](#tag-patterns) apply to them.

The translated file has each translation in the `target` group of its match, or
in place of the `source` group when the rule has none. Everything outside the
matches is kept byte for byte. Windows line ends (`\r\n`) count as line ends,
so `$` matches before them. The upload refuses a file that is not UTF-8, a
file in which a rule's `target` group matches nothing for some text (the
message names the line), and a file too large for its rules to read in time.

### Excel sheets and columns

These rules choose what to translate in a workbook whose row 1 does not hold
language codes:

- **Sheets** — the sheet names to translate. Empty: every visible sheet.
- **Row 1 is a header** — row 1 names the columns and is not translated.
- **Columns** — the column letters to translate, such as B. Empty: every
  text cell.
- **Target columns** — for a multilingual workbook: one row per language,
  each with the column its translation goes into, such as French in C and
  German in D. Choose exactly one column under **Columns**: it holds the
  source text, which stays as it is. Empty: each translation replaces its
  source text in the same cell.
- **Context column** — a column whose cells describe the text in their row,
  such as D. The editor shows the cell as the context of each segment in its
  row, and it is never translated. It cannot be one of the columns to
  translate or a target column. **None**: no context column.
- **Character limit column** — a column whose cell is the most characters the
  translation of its row may have, such as E. A whole number above 0 is the
  limit; any other cell means no limit for that row. The editor shows it as
  **Max length** ([CAT editor](/docs/guides/cat-editor)), and the **Length
  limit** check enforces it ([Quality assurance](/docs/guides/quality-assurance)).
  It is never translated, and it cannot be one of the columns to translate, a
  target column or the context column. **None**: no limit column.

With rules, the upload dialog's column step starts from them, so a workbook of
the same shape needs no choices. With no sheets, no columns, no header row, no
target columns, no context column and no character limit column, the upload
asks which columns to translate. A workbook with
language codes in row 1 is read by its languages and ignores the rules.

With target columns, text already in a language's column is imported as that
language's translation, to review, and each language's translations go back into
that column, on the source text's row. A **Translated file** download of several of
the file's languages, such as from the file's row on the **Files** tab, is one
workbook with each of them in its column; one language alone fills only its
column. Two languages that would share a column, such as French and French
(Canada) when only French has one, cannot be downloaded together: download
them one at a time, or give each its own column. A job in a regional variant,
such as French (Canada), uses the column of its base language when it has
none of its own. A language with no column cannot be exported to the workbook:
the export says so, and the bilingual XLIFF export still works. A file keeps
the columns it was uploaded with, so a language added to the configuration later
applies to files uploaded after the change.

### HTML

- **Attributes to translate** — per element, the attributes whose text is
  translated. The text between tags is always translated. The Default
  translates `alt` and `title` of `img`, `title` of `a` and `abbr`, `alt`,
  `value`, `title` and `placeholder` of `input`, and `abbr` of `td` and `th`.
  Only text attributes can be added: `alt`, `title`, `placeholder`, `abbr`,
  `label`, `summary`, text `aria-*` attributes such as `aria-label`, and
  `value` on an `input`. Others, such as `href`, `src`, `onclick` or
  `data-*`, and every attribute of `meta`, `link`, `base`, `html` and `head`,
  cannot: a translation must not change what a page does or loads.
- **Translate the meta description** — the page summary in
  `<meta name="description">`. On by default.
- **Leave preformatted text as is** — text in `<pre>`, such as code samples,
  is not translated. On by default. When off, its text is translated and its
  spacing is kept.

### XML

Every element with text is translated, except what these lists leave out.
Names are case-sensitive, as in XML.

- **Elements to skip** — not translated, with everything inside them, and kept
  as they are in the translated file.
- **Do-not-translate markers** — `attribute=value` pairs, such as
  `translate=no`, each with a value: an element that has one is not
  translated. The Default has
  `translate=no` and `translatable=false`.
- **Inline elements** — formatting inside a sentence, such as `b` or `em`: a
  tag in the segment instead of a segment of its own.
- **Reference elements** and **Reference attributes** — cross-references
  whose text comes from elsewhere in the file: one tag in the segment, not
  translated. The Default has the `meta-ref` element and the `linkid`
  attribute.
- **Attributes to translate** — per element, the attributes whose text is
  translated, each value as a segment of its own; the translated file gets the
  translation back in the attribute. **Add element** adds a row. The element
  `*` means every element. Write names without a prefix (`title`, not
  `xlink:title`); they keep their case. Identifiers, links, languages, styles
  and scripts cannot be translated: `xmlns`, `id`, `lang`, `space`, `base`,
  `href`, `src`, `class`, `style` and names that are `on` followed by letters,
  such as `onclick`, are refused, in capitals too (`HREF`). The Default
  translates no attribute.
- **Character limit** — **None**, **Attribute** or **Tag**, with the name of
  the attribute or tag, without a namespace prefix. An attribute is read on the
  element that holds the text, or on its nearest parent that has it; a tag is
  read next to the text under the same parent and is never translated. A whole
  number above 0 is the most characters the translation may have; any other
  value means no limit for that element. The editor shows it as **Max length**
  ([CAT editor](/docs/guides/cat-editor)), and the **Length limit** check
  enforces it ([Quality assurance](/docs/guides/quality-assurance)). An element
  with a limit stays one segment, with no sentence split; a translated
  attribute value has no limit. A file read with a
  configuration whose limit it contains is not asked the upload's **Character
  limit** question; an answer you give at upload wins over the configuration.

### InDesign

**Translate text on parent pages** — on by default, and on in the built-in
**Default**. Off, text placed only on a parent (master) page, and frames
anchored in it, is not imported and stays in the source language in the
translated file. Text that is also placed on a document page is always
translated.

### MadCap Flare

The same fields as XML. Write a MadCap name without its prefix: `variable`, not
`MadCap:variable`. The Default:

- skips `script`, `style`, `pre` and code snippets;
- does not translate elements with `translate=no`, nor date variables
  (`Type=DateTime`);
- treats HTML's inline markup and Flare's (variables, conditional text, keywords
  and the like) as inline elements, and `xref` cross-references as reference
  elements;
- translates `Title` of `TocEntry`, `term` of `keyword`, and `alt` and `title` of
  every element.

Whatever the configuration, a system token such as `[%=Custom.Part%]` inside a text or
a translated attribute is a tag. A text or value that holds only system tokens, such as
`[%=System.LinkedTitle%]`, and a paragraph that holds only a cross-reference give no
segment.

### SVG

- **Translate the title and description** — the drawing's `<title>` and
  `<desc>`, which screen readers read and which are not drawn. On by default.
- **Elements to skip** — not translated, with everything inside them, and kept
  as they are in the translated file. Names are case-sensitive. `style`,
  `script`, `metadata` and `foreignObject` are always skipped. The lines and
  links inside a text (`tspan`, `textPath`, `a`) are tags of its segment and
  cannot be skipped: skip the `text` or the group around it.
- **Do-not-translate markers** — `attribute=value` pairs, each with a value:
  an element that has one is not translated, with everything inside it. The
  Default has `translate=no`.
