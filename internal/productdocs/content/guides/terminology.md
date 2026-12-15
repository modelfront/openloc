---
title: "Terminology"
summary: "Build term bases, mark terms as preferred or forbidden, import Excel, CSV or TBX, and see terms while translating."
order: 40
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-03
sources:
  - web/src/pages/TerminologyList.tsx
  - internal/placeable/terms.go
  - web/src/components/list/AssetFilterBar.tsx
  - web/src/lib/name-filter.ts
  - web/src/hooks/use-name-match.ts
  - web/src/components/RegexSearchHelp.tsx
  - web/src/pages/TerminologyBrowser.tsx
  - web/src/pages/terminology-browser/**
  - web/src/components/sheet-import/**
  - internal/sheetimport/**
  - web/src/components/CreateTermBaseDialog.tsx
  - web/src/components/EditorSidebar.tsx
  - web/src/lib/missing-terms.ts
  - web/src/components/QuickAddTermDialog.tsx
  - web/src/components/QAFindingsSection.tsx
  - web/src/components/SettingsEditor.tsx
  - web/src/components/term-base-pairs.ts
  - web/src/components/settings/LinguistTermsField.tsx
  - web/src/lib/word-boundary.ts
  - web/src/lib/term-match.ts
  - web/src/lib/term-ranges.ts
  - web/src/lib/term-insert.ts
  - internal/wordseg/**
  - internal/terminology/**
  - internal/tbx/**
limitations:
  - termbase-mode-inert
  - term-inside-longer-word
  - word-segmenter-dictionary
related:
  - guides/quality-assurance
  - guides/cat-editor
  - guides/projects-and-files
  - guides/templates
screenshots:
  - terminology-browser.png
  - editor-terminology.png
  - project-settings.png
---
In OpenLoc a term base is built from *concepts*. A concept is one idea — for example "password" — and it holds one or more terms in each language, such as "password" in English and "Passwort" in German. Each term has a status that says whether translators should use it or avoid it. Assigned term bases show up in the CAT editor while translating and feed the terminology QA checks.

## Create a term base

1. Open **Terminology** in the left menu.
2. Click **New term base**.
3. Enter a **Name** and pick the **Source language**. Target languages are not chosen here; they come from the terms you add or import.
4. Click **Create**. The new term base opens right away.

The list shows each term base with its languages (source first, then the targets), the number of concepts, and who created it. **Search term bases...** narrows the list as you type. It matches any part of the name and ignores case and accents, so "medical" finds "Médical". Click the **.\*** (Regex) button inside the search box to read it as a pattern; point at the button to see a cheat sheet. The pattern must occur in the name, still ignoring case and accents; an invalid pattern shows **Invalid regular expression**, and a pattern that takes more than a second to check (usually one with repeats inside repeats) is stopped and shows **Pattern too slow**; either way the list stays empty. The **Created by** filter shows only one colleague's term bases. The filter icon adds **Source** and **Target**, which show term bases with that source language or with terms in that language. A language filter appears only when the listed term bases hold two or more languages for it, or when it is set. **Clear filters (N)** resets the search, Regex and every filter. They are kept in the page address, so you can share a link to a filtered view. The trash icon deletes a term base with all its concepts. Deleting a term base also removes it from the terminology settings of every project and template.

## Add a concept and its terms

Open a term base and click **New concept**. The **New concept** dialog has:

- **Domain** — an optional subject area such as "software" or "legal".
- **Definition** — an optional short explanation of the concept.
- **Terms** — one card per term. Click **Add term** for more. Each card has a **Language**, the **Term** itself, a **Status**, an optional **Part of speech** and **Notes**.

Click **Save**. Every term needs a language; the dialog reminds you if one is missing. A concept can hold several terms in the same language (synonyms) and terms in as many languages as you need.

### Term status

| Status | Meaning | In the editor |
| --- | --- | --- |
| **Approved** | Use this translation. | Shown as a suggestion you can click to insert. |
| **Forbidden** | Do not use this translation. | Shown with a warning when it appears in your text. |
| **Pending** | Suggested, not yet reviewed. | Shown as a suggestion, but not enforced by QA. |

Terms you add by hand start as **Pending** until someone approves them. Imported terms are different: a CSV or TBX row with no status arrives as **Approved**, and so does every source term in a CSV. An imported term base is therefore enforced by the terminology QA check straight away — look through an import before you assign it to a project.

## Edit terms in the browser

The term base page lists concepts in a table. The first column shows every term grouped by language with its status badge; the other columns are **Definition**, **Domain** and **Info** (created and updated stamps). When a vendor organization's member adds or changes a concept or term, the stamp shows the vendor organization's name, never the person.

- **Change a term.** Click the term text, edit it, and press Enter. Escape cancels.
- **Change a status.** Click the status badge and pick a new one. Forbidden terms are shown struck through.
- **Add a term to a concept.** Click **Add term** under the concept, choose the language, type the term, set the status, and press Enter or the check mark.
- **Edit definition or domain.** Click the text in the column.
- **Open the full concept.** Click the pencil in the **Info** column, or the expand icon next to a term, to open the **Edit concept** dialog. Deleting a term or the whole concept happens here, with a confirmation.

Use **Search concepts...** to find a term in any language. The language filter next to it limits the view to the languages you pick: type to narrow the list, click a language to add or remove it (the list stays open), or click the × on its chip in the field. Chosen languages show as code chips in the field; with none chosen it reads **All languages**, and **All languages** at the top of the list clears the filter. By default the source language is selected. Both the search and the filter are kept in the page address, so you can share a link to a filtered view. Click the term base name in the breadcrumb to rename it, and the description line under it to edit the description.

![The terminology browser](assets/terminology-browser.png)

## Import and export

Both buttons sit at the top right of the term base page. **Import** takes an Excel (.xlsx), CSV or TBX file and picks the right importer from the file extension. **Export** is a dropdown with **CSV** and **TBX**.

### Excel and CSV with your own columns

An Excel file, or a CSV whose header is not the plain one below, opens the **Map the columns** dialog. One row becomes one concept. The file can be up to 10 MB. The assistant can run the same import.

- **Columns.** Each column shows its heading, its first value and a pick of what it holds: **Source term**, **Target term**, **Part of speech**, **Definition**, **Example**, **Domain**, **Notes**, **Status** or **Ignore**. A term column also needs its language; a source term uses the base's source language. Map exactly one source term and at least one target term. Each target language can have its own column, so one row can fill several languages. Only one column can hold each other field. The dialog suggests a mapping from the headings; check it before you import.
- **Sheet.** A workbook with several sheets shows a **Sheet** picker; only the chosen sheet is read.
- **First row is a header.** Ticked, the first row names the columns and is not imported.
- **Split terms by.** For cells that list several terms, such as "car; automobile", enter the separator (up to three characters). Each part becomes its own term. Leave it empty when a cell holds one term.
- **First rows.** A table shows the start of the file so you can check the mapping.

**Import** stays disabled, with the reason, until the mapping is complete. Source terms are **Approved**. The **Status** column sets the status of the target terms; an empty or unrecognised value becomes **Approved**. **Part of speech** applies to every term in the row. **Definition** and **Domain** go on the concept, and **Notes** and **Example** go into the notes of the target terms. Empty rows are ignored; a row with no source term is skipped and counted in the result message. If the file cannot be read part way, the rows before that point are imported and the message says where the import stopped.

### CSV

A CSV whose header names both a source and a target column imports straight away, with no dialog. The first row is a header. Recognised columns are `source_term`, `target_term`, `status`, `domain`, `notes`, and optionally `source_language` and `target_language`. Columns can be in any order, and `source` / `target` work as short names. The first row counts as a header when it names both a source and a target column; a UTF-8 byte order mark in front of it, as Excel adds, is ignored. A CSV without a header opens **Map the columns** with the order source, target, status, notes, domain suggested. Each row of a CSV with the plain header becomes a concept with one source term and one target term. Rows without a source language column use the base's source language. Rows without a target language column use the base's target language when it has exactly one; otherwise the row is skipped, so add a `target_language` column for multilingual bases. Statuses are the same words as in the UI: approved, forbidden or pending.

The CSV export writes every language in the base, and you can import the exported file again. To move a term base between systems with its full structure, use **TBX**.

### TBX

Import accepts both the older TBX version 2 and the current TBX version 3 (TBX-Basic). Subject fields become the domain, and the administrative status becomes the term status: deprecated, superseded and obsolete terms become **Forbidden**, and a status the importer does not recognise becomes **Pending**. Part of speech goes into the term's own **Part of speech** field; definitions, context and remarks are kept in the term's notes. Export always writes TBX-Basic version 3.

One detail: TBX has no "pending" status. Pending terms export as preferred terms and come back as **Approved** if you re-import the file.

After an import a message tells you how many terms were imported and how many were skipped. If nothing was imported — for example because the file's languages do not match the base — the message says so instead of reporting success. Large files can take a minute or two to process after the upload finishes.

## Assign a term base to a project or template

1. Open the project's **Settings** tab (or the template).
2. Scroll to the **Terminology** card.
3. Pick a term base under **Add term base**. It is saved right away. In a project, it is added for each of the project's target languages it covers. A project is offered every term base that holds its source language and one of its target languages, in either direction: an English term base with Italian terms also serves an Italian to English project. Each term base shows how many concepts it holds, both in the **Add term base** list and under its name once added. Choose **Create new term base...** to make one without leaving the page.

Terms added from the editor go only into term bases with **Write** ticked on their row; a new row has it ticked. See [Add a term while translating](#add-a-term-while-translating).

A term base's name in the card is a link that opens the term base in a new tab. You can assign several term bases to the same language pair. Drag rows to set their order; terms from the first term base are listed first in the editor. A project created from a template inherits the template's terminology assignments. The project's domain is its **Domain** label. With the QA Terminology check's **Match term domain** option on, it decides which concept counts when a source term has concepts in several domains; see [Enforce terms with QA](#enforce-terms-with-qa).

![The project settings page](assets/project-settings.png)

## Terminology while translating

![A segment whose source contains a glossary term: the term is underlined in the source, and the sidebar's Terminology section shows the approved target term](assets/editor-terminology.png)

- **Terms are underlined in the source text.** Longer terms win over shorter ones, so "email address" is matched as one term, not as "email" and "address". Only whole words are underlined, by the same rule the terminology QA check uses, so "cat" is not underlined inside "category". Full-width and half-width forms match each other (Ｗｉｎｄｏｗｓ and Windows, ｳｨﾝﾄﾞｳ and ウィンドウ). In Japanese, Chinese, Thai, Lao, Khmer and Burmese, which put no spaces between words, a built-in dictionary decides where words end, in the editor, in QA and in memory matches alike; a term in such text shows no underline or status, and **F8** skips it, for a moment while the dictionary loads. In Korean, a particle may follow a term (윈도우를 matches 윈도우). Glossaries with a Japanese, Chinese or Thai source language find their terms like any other. Terms that contain punctuation, such as "R&D", "Node.js", "C++" or "TCP/IP", are found in the sidebar list too.
- **The Terminology section of the sidebar** lists every matching concept as source term → target term, with notes, a status icon (hover it to see the status) and the domain. The number next to the heading is the count.
- **Hover a term** to select the matching word in your translation. **Click it** to replace that word, as a whole word and never part of a longer one, with the approved term, or to insert the term at the cursor if there is no match. Terms are not inserted automatically; the translator decides. The one exception is a memory match that differs from the segment only in a term: it arrives with that term's approved translation ([Placeables in a match](/docs/concepts/tm-matching#placeables-in-a-match)).
- **Press F8** to insert the next missing term at the cursor, together with missing tags and placeables, in source order. See [Insert placeables](/docs/guides/cat-editor#insert-placeables).
- **Applied terms turn grey, and the status icon becomes a check mark,** once the target term is in your text. Editing the text back makes the term active again.
- **Forbidden terms** cannot be clicked. If the forbidden word is present in your translation, a red warning triangle appears with the hint "Forbidden term is used in the translation — replace it".

The concordance dialog (Cmd/Ctrl+K) also has a **Terminology** tab, so you can search the assigned term bases for any phrase. Term lookups are live: a change in the term base shows the next time a segment is opened, and a term you add from the editor shows at once.

### Add a term while translating

1. In the open segment, select the words in the source. Optionally select their translation in your text too. The source words stay tinted while you select in the translation, until the dialog closes, you click elsewhere in the source, or the segment closes.
2. Press **Alt+Shift+G** (Option+Shift+G on Mac), or click the **+** next to the **Terminology** heading in the sidebar. The **+** is there only when you may add terms on this job; otherwise the shortcut tells you why.
3. The **Add term** dialog opens with both selections filled in. Check the **Source term** and **Target term**, optionally add a **Definition** and a **Note**, and click **Add term**.

The term goes into a term base the project assigns to the job's language pair with **Write** ticked; when there are several, a **Term base** field lets you pick one. If a concept with the same source term already exists, the target term is added to it. Project managers, admins and owners can always add terms and choose the **Status**. For linguists, **Linguists can add terms**, at the top of the **Terminology** card in the project's [settings](/docs/reference/settings#where-each-project-option-lives), decides. It is disabled until a term base in the card has **Write** ticked. The choices are: **Yes, saved as pending** (the default) saves their term as **Pending** until a project manager approves it, **Yes, saved as approved** saves it as **Approved**, and **No** stops them adding terms. The dialog tells the linguist which status their term gets. The term shows in the **Terminology** section at once. A source term of more than four words is saved, but it is not underlined in segments; in text written without spaces the limit is eight words, and the dialog says so when a term is over it.

## Enforce terms with QA

Two QA checks read the assigned term bases. **Terminology** flags a segment where an approved translation of a matched concept is missing from the target. **Forbidden terms** flags a segment that contains a forbidden term. With the severity set to **Error**, a translator cannot confirm the segment until it is fixed or the finding is ignored. See [QA profiles](/docs/guides/quality-assurance) for how to set this up.

**Match term domain** is an option on the **Terminology** check in the QA profile, off by default. When a source term has concepts in several domains, only the concept in the project's **Domain** label is checked; concepts in other domains are ignored by the check. In the editor those concepts are marked **Other domain** and listed last, the matching one is marked **Preferred**, and underlining, F8 and term suggestions skip the other-domain ones.

A term check can be wrong about a single segment — a brand name that stays in English, a term the customer waived just here. Click **Ignore** on that finding in the sidebar's **QA findings** section. Ignoring is per segment, so the term base and the QA profile stay as they are for everyone else. See [Ignore a false positive](/docs/guides/quality-assurance#ignore-a-false-positive).
