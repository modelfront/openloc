---
title: "Translation memories"
summary: "Create translation memories, group them in TM profiles, assign them to projects, import TMX, XLIFF, Excel or CSV, and export TMX."
order: 30
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - web/src/components/sheet-import/SheetMappingDialog.tsx
  - web/src/pages/TMList.tsx
  - web/src/components/list/AssetFilterBar.tsx
  - web/src/lib/name-filter.ts
  - web/src/hooks/use-name-match.ts
  - web/src/pages/TMBrowser.tsx
  - web/src/hooks/useTMEntrySearch.ts
  - web/src/components/SearchOptions.tsx
  - web/src/components/RegexSearchHelp.tsx
  - web/src/pages/TMProfileDetail.tsx
  - web/src/components/tm/**
  - web/src/components/settings/TMProfilePicker.tsx
  - web/src/components/settings/TMScoringFields.tsx
  - web/src/components/CreateTMDialog.tsx
  - web/src/components/TMBulkFindReplaceModal.tsx
  - web/src/components/TMEntryHistoryDialog.tsx
  - web/src/components/SaveToTMDialog.tsx
  - web/src/components/project/TMAssignmentSection.tsx
  - web/src/components/project/TMAssignmentParts.tsx
  - web/src/components/SettingsEditor.tsx
  - internal/translationmemory/**
  - internal/tmsearch/**
  - internal/tmprofile/**
  - internal/tmx/**
related:
  - concepts/tm-matching
  - guides/projects-and-files
  - guides/templates
  - guides/cat-editor
screenshots:
  - tm-list.png
  - tm-browser.png
  - tm-assignments.png
---
For the theory behind match scores, see [How TM matching works](/docs/concepts/tm-matching).

## Create a translation memory

1. Open **Translation memories** in the left menu. The **Memories** tab is selected.
2. Click **New TM**.
3. In the **Create translation memory** dialog, enter a **Name**, the **Source language**, one or more **Target languages**, and optionally a **Customer** so the TM is easy to find later.
4. Click **Create**.

The new TM appears in the list with its languages, customer, entry count, and who created it. Type in **Search translation memories...** to narrow the list to TMs whose name contains your text, in any case and with or without accents ("medical" finds "Médical"). Click the **.\*** (Regex) button inside the search box to search with a regular expression (a pattern language for text) instead: it matches anywhere in the name and ignores case and accents. Point at the button to see a cheat sheet. An invalid pattern shows "Invalid regular expression", and a pattern that takes more than a second to check (usually one with repeats inside repeats) is stopped and shows "Pattern too slow"; either way no TMs show. The **Created by** filter shows only one colleague's TMs. The filter icon opens **Customer**, **Source** and **Target**, which list the customers and languages of the TMs on the page. **Source** and **Target** appear when the TMs hold two or more languages for it, **Customer** when some TM has a customer; a filter that is set always shows, so you can clear it. **Clear filters (N)** resets the search, **Regex** and the filters. All of them are kept in the page address, so a reload keeps them. The trash icon deletes a TM with all its entries; only owners and admins can do this.

![The translation memories list](assets/tm-list.png)

## Browse and edit entries

Click a TM in the list to open the TM browser.

- **Rename** the TM by clicking its name in the breadcrumb.
- **Filter by language** with the target-language choice above the table. **All** shows every entry.
- **Filter by status** with the **All**, **Confirmed** and **Pending** choice next to it. See [What gets written to a TM](#what-gets-written-to-a-tm).
- **Filter by editor** with the searchable **Edited by** dropdown next to it. It lists the people who appear in the **Last changed** column and shows only the entries last changed by the one you pick. Clear it to see all editors. It combines with the language and status choices and the search.
- **Search** with the **Search entries...** box. It finds entries that contain your text, in any case, and tints the hits yellow. The options sit next to the box: **Search in** Both, Source or Target (Both by default), **Whole words** (your search only as a word of its own: "need" finds "need", not "needs"), **Exact** (the whole text equals your search), **Case sensitive**, and **Regex** (regular expressions, a pattern language for text). The **?** icon opens a cheat sheet. An invalid pattern, or a search that takes too long, shows a message and no entries.
- **Edit an entry.** Click a source or target cell, change the text or only its tags, and press Enter to save or Escape to cancel. Clicking away also saves. Saving is immediate and has no undo. If a colleague saved a different version of the same cell in the meantime, a banner shows both versions and lets you pick one.
- **Tags.** If the target is missing tags from the source, a bar above the table lists them, line breaks included. Click a tag to insert it, or press F8 for the next one.
- **View edit history.** The clock icon opens the **Edit history** dialog: the current text, then every past edit, newest first, with who made it.
- **Delete an entry.** The trash icon asks for confirmation first.

The table also shows each entry's source language (SL) and target language (TL). **Created** shows who created the entry and when, and **Last changed** who changed it last and when: the name over the date, with the full name and time when you point at it. An entry a project writes (a confirm in the editor, job completion or **Save to TM**) is created by the person who first wrote it. Completing the job keeps that person as creator, and the entry is dated when the job is completed. An entry with no person recorded shows the date alone, for example one the editor wrote before OpenLoc recorded who confirmed it. The **Project** column names the project that wrote the entry last, as a link to it, with the **Pending** chip while the entry is still pending; an imported entry shows a dash. A TM's entry count, in the list and in the project's **Translation memory** card, holds confirmed entries only. Long source and target text wraps up to 10 lines and ends with "…"; the entry you are editing shows its full text.

The **Edit history** and **Find & replace** dialogs can be moved: drag one by its title to see the entries behind it. It stays inside the window, and opens in the middle again next time.

![The TM browser with entries](assets/tm-browser.png)

### Replace text in many entries at once

1. In the TM browser, click **Find & replace**.
2. Type the text to find and the replacement. Leave **Replace with** empty to delete the found text.
3. Choose **Case sensitive** if needed, and pick **Both**, **Source** or **Target**. An active language filter limits the search to those entries.
4. Click **Find**. A preview says how many occurrences in how many entries will change; nothing is changed yet.
5. Click **Replace all** and confirm.

All changes are applied together and recorded in each entry's edit history. There is no undo, so check the preview first.

## Import and export TMX

A TM can also be filled from bilingual XLIFF files, such as work exported from another translation tool.

**Import.** Open the TM in the browser, click **Import**, then **Import a file…**, and pick a `.tmx` file or an XLIFF file (`.xliff`, `.xlf`, `.sdlxliff`, `.mxliff` or `.mqxliff`, up to 50 MB). For an XLIFF file, choose which units go in: **Confirmed only** (the default: units the file marks translated, reviewed, proofread, final, signed off or approved, but not segments OpenLoc approved automatically or through the AI assistant) or **All with a translation**. Units without a translation are always skipped. When the file holds units locked with translate="no", the dialog counts them and offers **Include locked units**, off by default. The entries take the source and target language named in the file and keep its inline tags; a file that names no languages, or different languages in different parts, is rejected. A TMX entry keeps the creator and creation date, and the last editor and change date, that its unit gives. A unit that names nobody is created and changed by you; a unit that names only its last editor has no creator; a unit with only a change date was created then too, and a unit with no dates is dated at the import. An XLIFF entry is created by you, dated at the import. A progress bar shows the upload, then the import runs in the background with a banner counting the units done, imported and skipped. Regional variants of the file's declared source language (for example "en-US" in a file declared as "en") are imported too. Characters written as entities in the file (such as `&amp;`) are imported as the characters themselves. A file that is not XML or has no entries is rejected at once. A file whose XML breaks further on shows as a failed import with a message naming the entry where it breaks; nothing from that file is imported, so you can fix it and upload it again. If the import stops before it finishes, for example because the server restarts, it is marked failed within about 45 minutes, with a message. The entries imported so far stay in the TM.

**Excel and CSV.** An Excel (`.xlsx`) or CSV file, up to 50 MB, opens **Map the columns**, the same dialog as the [term base import](/docs/guides/terminology#excel-and-csv-with-your-own-columns): a **Sheet** picker for a workbook with several visible sheets, **First row is a header**, and a table of the first rows. Set each column to **Source**, **Target** or **Ignore**. Source and each target need a language; the source starts as the TM's source language, any language pair is allowed, and a target in the source language is refused. Several target columns fill several languages. The dialog suggests a mapping from the headings. Each filled target cell becomes one confirmed entry under your name, dated at the import. A row with no source is skipped as **No source**, counted per target column; an empty target cell is **No translation**; a CSV row that cannot be read is **Unreadable row**. The text is imported as plain text, without tags. The import then runs in the background like a TMX import, with the same banner and **Import history**. A file the server refuses leaves the dialog open with your choices.

**Waiting.** The server runs only a few imports at once, for your organization and in all. An import over the limit shows **Waiting** in **Import history** and starts by itself. One that waits 24 hours fails with nothing imported; upload the file again. An upload is refused with "The server is busy with other imports. Try again later." when other uploads and imports, your organization's own included, leave no room for it, or when your organization already has too many unfinished imports.

**Duplicates.** A unit identical to an entry of the TM, or to an earlier unit of the same file, is skipped: same languages, source, target and inline tags. A tag is the same tag whether the file writes it as XLIFF or as TMX, so a TM exported as TMX and imported again adds nothing.

**Conflicts.** A unit with the languages, source and source tags of a confirmed entry (or of an earlier unit of the same file) but another target is a conflict. Every import dialog asks **When the TM has another translation**:

| Choice | What happens to the unit |
| --- | --- |
| **Keep newest** (default) | A newer, same-second or undated unit replaces the target of the newest such entry; the old target stays in the entry's edit history. XLIFF, Excel and CSV units carry no date, so the file wins. A future date counts as no date. An older unit is skipped as kept existing. |
| **Keep existing** | The unit is skipped. |
| **Keep both** | The unit is added as another entry. |
| **Review each** | The unit waits until a person decides. |

The **Import history** entry shows the choice on its **Conflicts** line, and counts the units that replaced a translation, were added beside an entry, were skipped as **Conflict: kept the existing entry** or are **Conflict: held for review**. The skipped ones are in the downloadable report. The entry's edit history shows **Replaced by an import**.

**Review conflicts.** Held units never expire. Owners, admins and project managers decide them: **Import**, then **Review conflicts** (shown while some wait), the warning banner on the TM page, or **Review** beside the held count in **Import history**. For one row or for all of them, choose **Keep existing**, **Take incoming** (the entry gets the imported translation, and its old target goes to its edit history as **Replaced in conflict review**) or **Keep both**. The review closes when no conflict waits any more. The list downloads as CSV or TMX. The review is available in the app only.

**Import history.** When an import ends, the **Import history** dialog opens on it. **Import**, then **Import history**, reopens it; the menu names the latest import. It lists the last 10 imports of the TM, newest first. Each one shows the units in the file, how many were imported, and how many were skipped, with a count per reason: **Conflict: kept the existing entry**, **Conflict: held for review**, **Duplicate of a TM entry**, **Duplicate within the file**, **Not confirmed** (with the statuses the file gives those units), **Locked (translate="no")**, **No translation**, **No source**, **Unreadable row** and **Failed** (with the unit ids). A reason that did not occur is not listed. Beside **Download skipped units**, click **TMX** or **CSV** to save the skipped units in that format. **TMX** holds the units with their languages and inline tags, and the reason on each unit, so you can correct them in a CAT tool and import the file again; a unit without a translation has an empty target to fill in. **CSV** is a table of the same units with their position, unit id, reason, status, source and target. A very large report holds only the first part, and the dialog says so. Units imported in a language pair the TM does not declare are kept, with a warning: no project looks them up, because the TM is not used for those languages.

**Export.** Click **Export TMX** and choose what goes into the file: **All entries**, **Confirmed only** (pending entries left out) or **Pending only**, which is greyed out while the TM has no pending entries. Inline tags are kept as TMX codes, and each unit carries its entry's creator, creation date, last editor and change date. When the choice holds no entries, a message says so and nothing is downloaded.

## Assign translation memories to a project or template

TMs are attached in the **Translation memory** card of the project's **Settings** tab, of a template, or in the **New project** wizard.

![The Translation memory card: TM profile picker, then the match scoring fields and the numbered TM rows in one section](assets/tm-assignments.png)

Under the **TM profile** dropdown, one section holds the match scoring and the memories. The dropdown says where they come from: **From scratch** means this project keeps its own list (see the next section).

1. The match scoring — four percentages:
   - **Fuzzy match threshold** — matches below this score are not offered. Set 100% for exact matches only.
   - **Language-variant mismatch penalty** — points taken off when only the region differs, for example an "en" entry on an "en-US" project.
   - **Near-exact penalty** — points taken off when only punctuation, capitalisation or spacing differs.
   - **Reversed TM penalty** — points taken off every match from a TM used in the reverse language pair (5% by default).
2. **Translation memories** — the TMs to look up, in order.
3. **TM lookup order** — shown once there are two or more TMs. It decides which memory fills a segment when several have a match. **By match percentage** (the default) takes an exact match from any TM before a fuzzy one. **By TM order** gives each TM its exact and fuzzy search before the next TM is asked, so a fuzzy match from the first TM is kept over an exact one further down. The editor's matches list follows the same setting. See [Several memories](/docs/concepts/tm-matching#several-memories).

In the **New project** wizard the dropdown starts empty. The match scoring and the memories table appear once you pick a profile or **From scratch**, and **Apply translation memory on start or upload** stays on but cannot be changed until then.

To add a TM, pick it in the **Add translation memory** field at the top right of **Translation memories**, or choose **Create new TM...**. The TMs offered are those whose source language matches the project, and those in the reverse language pair, marked **Reversed**: an English→Italian TM on an Italian→English project. A reversed TM is read only: **Write** stays off, and **Read** cannot be turned off once on. It is checked after every TM in the project's own pair, so the list keeps it under them: you can drag it only among the other reversed TMs, and it is **Master** only when no TM in the project's own pair is assigned. Its matches are never approved automatically. See [Memories in the reverse language pair](/docs/concepts/tm-matching#memories-in-the-reverse-language-pair). Each TM shows how many entries it holds, both in that field's list and under its name once added. A TM's name opens that TM in a new tab. Each row has:

| Column | Meaning |
| --- | --- |
| Sequence | Rows are numbered in the order they are checked. The first is marked **Master**: it is checked first, and ties in score go to the earlier TM. A reversed TM is numbered after every TM in the project's own pair. Drag the grip to reorder (keyboard: Space, arrows, Space). |
| Read | Look up matches in this TM. |
| Write | Save confirmed translations from this project into this TM. |
| Penalty | Points subtracted from every match out of this TM, for a memory you trust less. Any penalty means its matches are filled in for review instead of being approved. |

Changes save as you make them. A project created from a template starts with the template's TM setup.

## Share a setup with TM profiles

A TM profile bundles a TM list — with read/write modes, order and penalties — together with the match scoring. Projects and templates *follow* a profile live: add a TM to the profile once and every project that follows it gets it at the same time.

### Create a profile

1. Open **Translation memories** and switch to the **TM profiles** tab.
2. Click **New TM profile**, give it a name and an optional description, and click **Create**.
3. On the profile page, set the match scoring and add TMs in **Translation memories**, exactly like in project settings.

The profile page says how many projects or templates follow it; the tab lists each profile's TM count, threshold and usage. **Search TM profiles...** narrows the list by profile name, the same way as on the **Memories** tab, with the same **Regex** option.

### Follow a profile from a project

In the **Translation memory** card, pick the profile in the **TM profile** dropdown. The project's own TM list is cleared and the profile's values apply. The icon after the dropdown opens the profile's page in a new tab. Its scoring and TM rows sit behind a **Show profile settings** toggle with a one-line summary, collapsed by default.

**When the rows are editable.** While nothing else follows the profile, you can still edit the scoring and TM rows right here; the edits go to the profile. Once a second project or template follows it, the block becomes read-only and you edit the profile on its own page. If someone starts following it while you edit, your change is refused with a message.

### Stop following: Detach and customise

Click **Detach and customise** next to the **Show profile settings** toggle (or pick **From scratch** in the dropdown) and confirm. The profile's TMs and scoring are copied into the project, then the link is removed. The project keeps translating the same way, but later profile changes do not reach it.

### Turn a project's setup into a profile: Save as TM profile

While **From scratch** is selected, a **Save as TM profile…** link sits beside the dropdown. Click it, name the profile, and use the checkbox **Switch this project to follow the new profile** to choose between following it and keeping the project's own copy.

### Delete a profile

Only owners and admins can delete a profile, from the **TM profiles** tab. The delete is refused while any project or template still follows it.

## What gets written to a TM

A confirm by a person in the editor (one, many at once, or a lock), in any workflow step, writes a **Pending** entry to the project's **Write** TMs (a **Confirmed** one once the job is completed): only that project is offered it, marked with a grey **Pending** chip ([pending entries](/docs/concepts/tm-matching#pending-entries)). Completing the job writes the **Confirmed** entry, which every project can use, for each approved segment of the last step. Completing the project deletes the pending entries that remain. Segments an AI step auto-approved are never saved this way — see [why](/docs/concepts/quality-estimation#why-auto-approved-text-never-enters-the-translation-memory); Save to TM, below, is the one exception. If the project has no Write TM for the language pair, the completion message warns you and nothing is saved.

When a segment is split or joined in the editor (see [CAT editor](/docs/guides/cat-editor#split-and-join-segments)), each piece and each joined row looks up its own matches and becomes its own entry when confirmed. The split or join itself writes nothing to the TM.

For the full rule, including what happens to exact matches that pre-translation confirmed on its own, see [What is written back, and when](/docs/concepts/tm-matching#what-is-written-back-and-when).

### Save to TM without completing

Owners, admins and project managers can write to the TMs at any time, in any workflow step, without completing anything.

- **A task:** click **Save to TM** in the CAT editor toolbar.
- **A file:** click the database icon (**Save to TM**) in the file's row on the project's **Files** tab. When the file has two or more target languages, the dialog lists them under **Target languages**, all ticked, with **Select all** and **Clear**. Only the ticked languages are saved. While none is ticked, **Save to TM** stays disabled; point at it to see why. A file with one target language shows no list.

The dialog saves to every TM with **Write**, as **Confirmed** entries that replace the project's pending entries for the same sources. It saves:

- Segments a person approved, including ones confirmed in an imported bilingual file or approved by a step's scope. Always.
- Segments an AI step or the assistant approved, only when **Save to TM includes segments approved by AI** is ticked in the project's **Translation memory** card. It is off by default.
- Segments nobody confirmed, only when you tick **Also save unconfirmed segments**. A warning reminds you that every project using these TMs gets them as matches.

Before you run it, the dialog says whether the project lets AI-approved segments in. A summary then shows the target languages you picked, how many segments were saved, how many the TMs already held unchanged, and how many were skipped, with the reason: not confirmed, approved by an AI step or the assistant, empty, or no TM with Write for the language pair, naming those languages with a link to the project settings. Completing a job works as described above and never saves AI-approved segments. The entry's edit history shows **Saved to TM** as the reason.

## Use TM matches while translating

In the CAT editor, the **TM matches** section of the sidebar lists matches for the active segment with their scores, plus the project's own pending entries; a match from a TM used in the reverse language pair is marked **Reversed**; click one (or press Ctrl/Cmd+1 to 5) to insert it. The insert is saved as a **Draft** and **Match** shows the card's percentage, as after pre-translation; an exact match is then approved. Press Cmd/Ctrl+K (or click **Concordance**) to search the project's TMs for a selected phrase; choose **Search in** Both, Source or Target, and tick **Whole words** to skip hits where the phrase sits inside a longer word. See [Search the TM with concordance](/docs/guides/cat-editor#search-the-tm-with-concordance).

A match that differs from the segment only in placeables or terms comes with the segment's values; see [Placeables in a match](/docs/concepts/tm-matching#placeables-in-a-match).

## When new entries become searchable

Fuzzy matches come from a search copy of the TM that follows every change within seconds: a TMX import, an edit or delete in the TM browser, find and replace, and confirmed segments written to the TM. The TM matches section and pre-translation bring the copy up to date before they search, so an entry saved a moment ago is found. A large TMX import takes longer: the TM matches section shows its entries as they become searchable, and a pre-translation waits up to 60 seconds for the whole import. Exact matches in pre-translation, the TM browser, find and replace and concordance read the TM directly.

If the search is down, pre-translation fails with "Translation memory search is unavailable. Try again later." and is retried, and the TM matches section shows the same message. Importing and editing entries keep working meanwhile.
