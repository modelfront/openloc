---
title: "QA profiles"
summary: "Set up QA profiles, understand each check, run QA on a job and read the results."
order: 85
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-10
sources:
  - web/src/pages/qa-profiles/**
  - web/src/components/qa/**
  - web/src/lib/qa-checks.ts
  - web/src/components/QANumberFormatLanguages.tsx
  - web/src/lib/qa-number-format.ts
  - web/src/components/QARegexRules.tsx
  - web/src/components/QARegexRuleDialog.tsx
  - web/src/components/QARuleSeverityToggle.tsx
  - web/src/lib/qa-regex.ts
  - internal/placeable/*.go
  - web/src/components/SegmentRow.tsx
  - web/src/components/SegmentFilterPanel.tsx
  - web/src/components/editor-toolbar/EditorToolbar.tsx
  - web/src/components/editor/EditorToolButtons.tsx
  - web/src/components/editor/useQAReportExport.ts
  - web/src/components/SegmentSelectionBar.tsx
  - web/src/components/SettingsEditor.tsx
  - web/src/components/QASummaryDot.tsx
  - web/src/components/QAFindingsSection.tsx
  - web/src/hooks/use-qa-finding-ignore.ts
  - web/src/lib/qa-block.ts
  - web/src/lib/qa-findings.ts
  - internal/qa/**
  - internal/translation/handler_qa.go
  - internal/translation/source_tags.go
limitations:
  - numeric-recognition-scope
  - length-limit-shared
  - length-limit-xliff2-placeholder
related:
  - guides/terminology
  - guides/cat-editor
  - guides/projects-and-files
  - reference/segment-statuses
  - concepts/quality-estimation
screenshots:
  - qa-profile-rules.png
  - qa-finding-tooltip.png
  - cat-editor.png
---
QA checks do not judge whether the translation reads well — that is what [quality estimation](/docs/concepts/quality-estimation) is for. A *QA profile* decides which checks run on a project and how serious each finding is.

## Create a QA profile

1. Open **QA profiles** in the left menu.
2. Click **New QA profile**.
3. Enter a **Name** (for example "Strict QA") and an optional **Description**, then click **Create**.
4. The profile opens on its own page. A **Scope** card comes first, then the checks in collapsible groups: **Completeness**, **Tags & placeables**, **Numbers & locale**, **Terminology**, **Consistency**, **Length**, **Typography** and **Custom**.

For each check, click a severity badge to turn it on at that level:

| Severity | Effect |
| --- | --- |
| **Error** | Shown as a red dot. A segment with an error cannot be confirmed. |
| **Warning** | Shown as a yellow dot. The segment can still be confirmed. |
| **Info** | Shown as a blue dot. For information only. |
| **Disabled** | The check does not run. |

Clicking the active severity again disables the check. Every change saves at once. While **Number format** is on, its row also shows the format the target must use.

Each group header has an **All** severity control. It turns every check of the group on at one severity, or off, in one save: either all of them change or none.

To open a profile, click its row on the **QA profiles** page. On the profile page, click the name to rename it. **Duplicate** creates a copy named "<name> (copy)" and opens it. On the list, the trash icon on a row deletes the profile; a profile that is still assigned to a project **or a template** cannot be deleted, so remove it from those first.

![A QA profile page: the Scope card with its Status, Origin and Locked segments checkboxes, then the checks in groups, each with Error, Warning, Info and Disabled to choose from.](assets/qa-profile-rules.png)

## Choose which segments Run QA checks

The **Scope** card on the profile page sets which segments **Run QA** checks. Every box is ticked at first, so every segment is checked. Untick a kind to leave it out:

- **Status**: **Untranslated**, **Draft** and **Confirmed**.
- **Origin**: **ICE match**, **100% TM match**, **Fuzzy TM match**, **MT**, **Human** (typed by a person, or a machine or TM text a person edited) and **File import**.
- **Locked segments**: **Check locked segments**.

At least one origin and one status stay ticked. Changes save at once and apply to every project that uses the profile.

- Segments left out are not checked, but **Consistency** still compares the checked segments with them.
- Their findings, ignores included, are kept and hidden until the scope includes those segments again. They do not show in the dots, the **QA findings** section, the **QA (N)** count or the report.
- Confirming a segment always runs every check, in scope or not, so an error still blocks a confirm.

To use a different scope for one run, see [Run QA on a job](#run-qa-on-a-job).

## The checks

| Check | What it finds |
| --- | --- |
| **Empty target** | The target is empty or contains only spaces. The other checks are then skipped for that segment — except **Consistency**, which still compares the empty target with the other translations of the same source text, so an empty segment can carry both findings. |
| **Tag checks** | Tag problems between source and target. Four sub-checks can be switched on or off with checkboxes: **Missing tags** (a source tag is not in the target), **Extra tags** (the target has a tag the source does not), **Unclosed tags** (an opening tag without its closing tag) and **Unopened tags** (a closing tag without its opening tag). |
| **Number consistency** | A number in the source is missing from the target. Numbers are compared by value, each read the way its own language writes numbers (or, while **Number format** is on, the way [the profile sets for that language](#number-format-by-language)): "1,234.5" in an English source matches "1.234,5" in a German target, while "25.16" and "2516" are different numbers. A number written in words on one side matches the same number in digits on the other, in both directions: "twelve" or "doce" against "12", "einundzwanzig" against "21", and ordinals such as "twelfth" too. The words read are 0 to 100, the hundreds up to 1,000 and the thousands up to 10,000. A number in words never raises a finding on its own. A number copied unchanged always matches. While **Dates**, **Times** or **Units** is on, the numbers of a date, time or measurement are compared by that check instead. |
| **Extra number in the target** (part of **Number consistency**, not a separate row in the profile) | A number that is in the target but not in the source. It arrives as its own finding, always a **warning** whatever severity you set for Number consistency, because it is often correct, for example a number the translator added for clarity. You can ignore it on its own. |
| **Number format** | A target number written with a decimal or thousands separator its language does not use. Under the row, choose **Source or target format** to accept the separators of the source number or of the target language, or **Target format only** to accept only the target language's: in German, "25,16" and "1.000". A number without a thousands separator is always fine. |
| **Dates** | A date with a different day, month or year in the target. Dates are read in the usual forms — "14.03.2026", "03/14/2026", "2026-03-14", "March 14, 2026", "14 mars 2026", "2026年3月14日" — with the day and month order of each side's language. A date copied unchanged matches, and so does "March 14" against "14/03". A year the source has and the target drops is a change. |
| **Times** | A time that is different in the target. "3:30 PM" and "15:30" are the same time, "13:30" is not. "15 h", "15 Uhr" and "午後3時" are read as times too. |
| **Units** | A measurement converted between imperial and metric units that does not match, or a unit changed without converting the number ("5 miles" → "5 km"). Rounding is fine: "5 miles" → "8 km" and "70 °F" → "21 °C" match. Covers length, weight, volume, temperature, area and speed. |
| **Placeables** | A web or email address, a software variable such as `{0}`, `%s`, `{{name}}` or `${x}`, or a product code such as "XJ-500B" that is in the source but missing from the target. Each is counted, so a variable the source has twice must be in the target twice. It also reports an address or variable that the target has and the source does not, which is usually one that was changed. Under the row, **URLs and emails**, **Alphanumerics** and **Variables** choose what it checks; all three are on by default. Numbers, dates, times, measurements and amounts are left to the checks above; for anything else, add a [custom regex rule](#custom-regex-rules). |
| **Terminology** | The source contains a term from an assigned term base, but none of its approved translations is in the target — or it is used fewer times than the source term appears. Any approved synonym satisfies the check. Pending terms are not enforced. While the check is on, **Match term domain** (off by default) limits it to the project's domain, the **Domain** label of the project. When a term has translations in several domains and one matches the project's domain, the ones with a different domain are not checked, **Forbidden terms** included. A translation with no domain is always checked, and nothing is left out when the project has no domain or no translation matches. When the target uses an approved term of a concept from another domain, the finding names it, e.g. `Term(s) not used: "bank" (found "Ufer" from the domain "Geography"; this project's domain is "Finance": use "Bank")`. |
| **Forbidden terms** | The target contains a term marked **Forbidden** in an assigned term base. Both term checks match whole words, as the editor does ([how terms match](/docs/guides/terminology#terminology-while-translating)). All the forbidden terms found in one segment are listed in a single finding, so ignoring that finding ignores all of them. |
| **Consistency** | The same source sentence has a different translation elsewhere in the same file and language. |
| **Length limit** | The target has more characters than the limit of its segment, for example "Target has 36 characters; the limit is 30". A segment's limit comes from its file: an XLIFF `maxwidth` in characters, an Excel character limit column, or the limit attribute or tag of a generic XML file ([Projects](/docs/guides/projects-and-files), [File configurations](/docs/guides/filter-profiles)). While the check is on, **Fixed limit** (in characters) sets a limit for the segments whose file gives none; a limit from the file always wins, and empty means only segments with a limit from the file are checked. A segment with no limit is not checked. Characters are counted as written: formatting tags count 0, a variable such as `{name}` counts its 6 characters, also inside an XLIFF 1.2 placeholder, a line break counts 1. When one string is several segments, each segment is checked against the limit on its own. |
| **Punctuation** | The sentence-ending punctuation differs between source and target — the check looks at `.` `!` `?` `:` `;` and `…` — or the target is missing a leading `•`, `–`, `—`, `-`, `¿` or `¡`. It also reports ending punctuation the target adds and the source does not have. A mark matches its full-width or other-script form, so a Japanese `。` matches an English `.`, and `…` matches `...`. In Greek a final `;` is a question mark, an Armenian `։`, a Burmese `။` or a Japanese `。` also ends a question or exclamation, and a Thai or Lao side may leave out a final `.` `!` or `?`. To require a language's own form, add a [custom regex rule](#custom-regex-rules). |
| **Whitespace** | Misplaced spaces in the target. Three sub-checks can be switched on or off with checkboxes, all on by default: **Multiple spaces** (two or more spaces in a row anywhere in the target, at its start and end too, reported even when the source has them too), **Leading and trailing spaces** (the target starts or ends with a space and the source does not, or the other way round) and **Space before punctuation** (a space before `,` `.` `)` `]` or `}`). `;` `:` `!` and `?` are not checked, because French puts a space there, and a mark followed by a letter or digit, as in ".NET" or ".5", is not punctuation. A space is a regular, no-break or narrow no-break space; tabs and line breaks are not spaces. A tag between two spaces keeps them apart, and the text a placeholder tag shows, such as `{{ name }}`, is not checked. All the problems of one segment arrive in a single finding, such as `Multiple spaces after "mide"` or `Space before "," after "101"`, so ignoring it ignores all of them. |
| **Target identical to source** | The target text is the same as the source. This usually means the segment was confirmed without being translated. |

A segment whose source is only inline tags, with no text, gets just two checks. **Empty target** reports it only when the target has no tags either, and **Tag checks** compare the tags. No other check runs on it, **Consistency** and custom regex rules included.

When a segment has several dates, times or measurements and the check cannot tell which target one stands for which source one, **Number consistency** reports the changed numbers instead.

### Number format by language

While **Number format** is on, **Number format by language** under its row lists the languages that write numbers their own way. Pick one or more languages and one of eight formats — 1,234.56, 1.234,56, 1 234,56, 1 234.56, 1'234.56, 1'234,56, 1234.56 or 1234,56 — and click **Add language** (with two picked it reads **Add 2 languages**, and so on); each language you picked gets that format. Change a listed language's format or remove it from its row.

The number checks then read that language's numbers and measurements with those separators, in the source and in the target, and **Target format only** expects the format you picked. While **Number format** is off, the list is hidden and not used, but it is kept for when you turn the check back on. A language without a region, such as Spanish, covers all its regional variants; Spanish (Mexico) covers only itself and wins over Spanish. A language not listed keeps its usual format. A profile holds up to 100 languages, and they are part of the profile's export.

The **Terminology** and **Forbidden terms** checks need a term base assigned to the project's language pair. See [Terminology](/docs/guides/terminology).

## Custom regex rules

A regex rule is a check you write yourself: a pattern, where to look for it, and the message its findings show. A profile can hold up to 50 of them. Their findings behave like those of the built-in checks: they block a confirm at **Error**, show in the dots and the **QA findings** section, and can be ignored.

1. In the profile's **Custom** group, click **Add regex rule**.
2. Fill in the rule and click **Save**.

| Field | What it does |
| --- | --- |
| **Name** | How the rule is listed in the profile. |
| **Mode** | **Target must not match** flags a target that contains the pattern. **Target must match** flags a target that does not. **Source matches, target does not** adds a **Source pattern** field and flags the segment when the source contains the source pattern and the target does not contain the target pattern. **Source must not match** checks the source only. |
| **Pattern (target)** | Called **Pattern (source)** in **Source must not match** mode. A regular expression in [RE2 syntax](https://github.com/google/re2/wiki/Syntax), at most 1,000 characters. It has no lookahead and no backreferences. The pattern sees the segment as the editor shows it: each tag is its label, such as `<1>`, `</1>` or `{1}`, and a placeholder tag is the text it stands for. So `\d <1>kg</1>` finds a number followed by a tagged unit. **NBSP** and **NNBSP** insert a non-breaking space and a narrow non-breaking space; the line under the field shows where they are. The help icon next to the field lists example patterns. |
| **Ignore case** | Matches upper and lower case alike. |
| **Message** | The text every finding of this rule shows. |
| **Target languages** | The languages the rule runs on; empty means all. A language without a region, such as French, covers all its regional variants; French (Canada) covers only itself. |
| **Severity** | As for the built-in checks. |

For example, French puts a non-breaking space between a number and its unit. A rule in **Target must not match** mode with the pattern `\d (kg|cm|%)`, the message "Use a non-breaking space before the unit." and the target language French flags "5 kg" typed with a regular space, and leaves it alone when the space is non-breaking.

Chinese and Japanese write full-width punctuation, and the **Punctuation** check counts `.` and `。` as the same mark. To require the full-width form, add a rule in **Target must not match** mode with the pattern `[\p{Han}\p{Hiragana}\p{Katakana}ー][.,!?:;]`, the message "Use full-width punctuation." and the target languages Chinese and Japanese. It flags "保存しました." and "你确定吗?", and leaves "保存しました。" alone. A mark between Latin letters or digits, as in "Node.js" or "2.0", is not flagged.

A pattern is checked when you save it. A syntax error, a pattern that matches empty text, or a pattern too slow on a long test text is refused, and the reason shows under the field. A target left empty is reported only by **Empty target**, so the target modes skip it.

## Export and import a profile

**Export** on a profile page downloads the profile, its scope and all its rules as a JSON file. The text is kept exactly, special spaces included.

- **Import** at the top of the **QA profiles** page creates a new profile from such a file. If the name is taken, a number is added, as in "Strict QA (2)".
- **Import rules** on a profile page replaces all of its rules, custom regex rules included, and its scope with those from the file. A file without a scope sets the default scope, every segment. The profile's name and description stay.

A file with an invalid rule is refused as a whole, and nothing changes.

## Assign a profile to a project or template

1. Open the project's **Settings** tab, or open the template.
2. In the **Quality assurance** block, find **QA profile**.
3. Pick a profile, or **None** to run no checks.

The **Open QA profile** icon at the end of the line opens the picked profile's page.

A project created from a template starts with the template's QA profile. Changing the profile on the **QA profiles** page changes every project that uses it, because projects follow the profile live. A project with no QA profile runs no checks and never blocks a confirm.

## Run QA on a job

1. Open a job in the CAT editor.
2. Click **Run QA** in the toolbar. Any unsaved edit in the active segment is saved first.
3. When the run finishes, a message reports the number of issues found — and how many findings are ignored, if any. The button label changes to **QA (N)**, where N is the count of open errors and warnings, and reads **Run QA** again when nothing is open.

The findings of the last run load together with the editor, so the dots and the **QA (N)** count are there before anyone clicks the button. Every toolbar run checks again every segment in the profile's [scope](#choose-which-segments-run-qa-checks) and keeps the findings you ignored.

To check a different set of segments once, click the arrow on the right of **Run QA** and choose **Run QA on a custom scope**. The dialog starts from the profile's scope; tick the kinds to check and click **Run QA**. Anyone who can run QA on the job can do this, linguists included, so a reviewer can leave out segments they are not responsible for. The profile keeps its scope. Findings on the segments left out are kept and hidden until the next plain **Run QA**. The run message and the report show the findings in the scope of the last run. The button is disabled while the job has no segments. Running QA needs a QA profile on the project; without one **Run QA** is dimmed, in the toolbar and in the selection bar, and hovering it says why.

To check only some segments, select them with the checkboxes in the grid's first column and click **Run QA** in the selection bar. Only the selected segments that are in scope are checked and only their findings are replaced; the rest of the job keeps what it has. The message reads, for example, "QA on 3 segments: 2 issue(s) found", counting open errors and warnings on those segments. When the scope leaves some selected segments out, it counts only the checked ones and ends with, for example, "; 2 segments left out by the QA scope".

In the [editor with several files open](/docs/guides/cat-editor#work-on-several-files-in-one-editor), **Run QA** checks every open file and the **QA (N)** count covers all of them; each row shows its own dot. Selected rows across files are checked by **Run QA** in the selection bar. If QA could not check a file, a warning names it and asks you to run it again.

### Read the results

- **One dot on each segment.** A segment with findings shows one dot in the grid's last column, in the colour of its most severe open finding: red for an error, yellow for a warning, blue for info. When every finding is ignored, the dot is a hollow grey ring. Hover the dot to list all the segment's findings, with ignored ones marked.

  ![Hovering a QA dot lists each of the segment's findings with its severity and message.](assets/qa-finding-tooltip.png)
- **The QA findings section.** In the editor sidebar, the **QA findings** section lists every finding of the segment you are on, with the full message and an **Ignore** button on each. The section header counts the open findings and the ignored ones apart, for example "2 + 1 ignored".
- **Filter by result.** The filter row above the grid has **Errors**, **Warnings**, **Info**, **No issues** and **Ignored** buttons, next to the status and origin buttons, so you can step through only the segments that need attention. Pick several to list the segments that match any of them. **Info** lists segments with at least one open Info finding, alone or next to an error or warning. An ignored finding does not count as an issue, so a segment whose only finding is ignored is listed under **No issues** as well as under **Ignored**. A segment whose only open finding is Info is not under **No issues**. If the findings cannot be loaded, the buttons are greyed out rather than matching every row.
- **Results stay up to date while you edit.** After every save and every confirm, QA runs again for that one segment and its dots are refreshed. You do not need to click **Run QA** again to see whether a fix worked.

The results live in the editor next to the segments. To hand them to someone who has no access, [export a QA report](#export-a-qa-report).

![The CAT editor](assets/cat-editor.png)

## Export a QA report

Click the arrow on the right of **Run QA** in the toolbar and choose **Download QA report**. It checks the segments in the QA profile's [scope](#choose-which-segments-run-qa-checks) and downloads the findings as one HTML page. The page works offline and names nobody: not who ignored a finding, not who exported.

The page shows the project, the file, the languages, the QA profile, the scope and the time of the check. The scope reads "All segments", "All segments except" followed by what is left out, or "Differs by file". It also shows the number of errors, warnings and info findings (open ones only) and of ignored findings, and "N segments checked, M excluded by scope, K with no open issues" (the excluded count appears only when the scope leaves some out). Below that, each segment with findings is listed with its number, source and target. Each finding shows its severity, its message and an **Active** or **Ignored** label.

In the [editor with several files open](/docs/guides/cat-editor#work-on-several-files-in-one-editor), one page covers every open file, with a section per file. If QA could not check a file, the export stops and a message names it.

The export is refused when the project has no QA profile, or when the profile has no check turned on. Without a profile, **Run QA** and its arrow are dimmed and hovering them says why. Managers and the linguist assigned to the job can export, the same people who can **Run QA**. People of a vendor set to **Online only** have no **Download QA report** item; see [Organization](/docs/guides/customers-and-vendors).

## Ignore a false positive

Some findings are a correct rule on the wrong text: a brand name the terminology check wants translated, a punctuation convention this language writes differently. Instead of weakening a profile that other projects share, ignore that one finding.

1. Click the segment and open the **QA findings** section in the sidebar.
2. Click **Ignore** on the finding.

The finding stays in the list, drawn as a hollow grey ring with greyed-out text and a line saying who ignored it and when. The segment's dot takes the colour of its most severe finding that is still open. It stops counting in the **QA (N)** toolbar count and in the run message, and it stops blocking a confirm. **Un-ignore** on the same finding brings it back.

Anyone who can open the segment can ignore a finding: a manager on any job, a linguist on a job assigned to them. When a vendor's member ignores a finding, the client's users see the vendor's name on the "ignored by" line, never the person.

An ignore belongs to one finding on one segment — not to the check, the file or the project. It lasts as long as the finding says the same thing:

- Edit the target so the same check reports something else (a different missing tag, another missing number) and the finding comes back as new, not ignored.
- Fix the text so the check passes and the finding disappears. If the same problem appears again later, it is a new finding.
- Replace the target outside a QA run — **Clear**, pre-translation from translation memory or machine translation, an AI post-editing step, propagation to identical segments, re-importing a bilingual file — and the segment's findings go with the text they described, ignores included.
- Split a segment or join segments in the editor and the findings of the rows that change are cleared, ignores included, because they were found on the old source. QA runs again on the next save of each row.
- Turn the check off in the QA profile and the next run drops the finding together with its ignore. Turning the check back on reports it again, not ignored.

Changing a profile does not re-check anything by itself. The findings already on the segments stay as they are until the next **Run QA**, or until somebody saves that segment — so after editing a profile, run QA on the job to see the new picture.

## Why "Confirm" can be refused

When a translator confirms a segment (Cmd/Ctrl+Enter), the server runs the enabled checks on the new text. If any check at **Error** severity fails, the confirm is refused and a message appears, for example "Fix QA error before confirming: Missing number(s) in target: 2026". With several errors the message shows the count and one example. The segment stays editable and nothing is lost.

In JSON, PO, plain text and Excel files whose strings are HTML (the **Strings contain HTML** option of the file's [file configuration](/docs/guides/filter-profiles); the built-in "Plain text strings" configurations turn it off), a confirm is also refused when the translation has a tag the source does not have, for example "Fix QA error before confirming: Tag <b> is not in the source". Tags are compared as a browser reads them, so attribute order and quoting do not matter. This check runs with or without a QA profile and cannot be ignored; remove the tag to confirm. A file imported with the option off has no tag check.

Only an open **Error** blocks a confirm. **Warning** and **Info** findings are shown but never stop the translator, and an ignored error does not stop them either. Drafts saved while typing are never blocked — only the confirm is.

What to do:

1. Read the message and fix the text. For a missing tag, use the missing-tags bar above the editor or press F8 to insert the next tag; for a missing placeable, press F8 or click it in the source. For a terminology error, click the approved term in the sidebar, or press F8 to insert it.
2. Confirm again. The check runs on the corrected text.
3. If the finding is wrong for this segment, click **Ignore** on it in the sidebar's **QA findings** section and confirm again.
4. If a check is too strict for the whole project, a project manager can change its severity to **Warning** in the QA profile, or assign a different profile. The change applies immediately.

A rule that changes while someone is editing is applied on their next confirm.

**Confirm** in the selection bar runs the same check on every selected segment. A segment with an open error is skipped and stays as it is; its findings are stored, so its dot shows why. A segment with a tag the source does not have is skipped too, without a dot: the message says "with a tag the source does not have", and confirming that segment on its own names the tag. The other selected segments are confirmed, apart from the ones the [selection bar always leaves alone](/docs/guides/cat-editor#select-several-segments-and-act-on-them), such as segments someone else is editing.
