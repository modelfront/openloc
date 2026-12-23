---
title: "CAT editor"
summary: "Translate, confirm and review segments; use the TM and terminology sidebar, tags, find and replace, and spell check."
order: 15
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - web/src/lib/xliff-tag-label.ts
  - web/src/components/comments/**
  - web/src/lib/term-suggest.ts
  - web/src/lib/tiptap-term-suggest.ts
  - internal/editor/scope.go
  - web/src/pages/MultiFileEditor.tsx
  - web/src/components/EditorSidebarFuzzySection.tsx
  - web/src/components/EditorSidebarEmpty.tsx
  - internal/job/resources.go
  - internal/editor/fuzzy.go
  - internal/segmentedit/**
  - web/src/components/SegmentRowAction.tsx
  - web/src/hooks/useSegmentSplitJoin.ts
  - web/src/hooks/useSourceCaret.ts
  - web/src/lib/segment-edit.ts
  - web/src/lib/editor-index.ts
  - web/src/pages/CATEditor.tsx
  - web/src/components/editor/SpecialCharactersMenu.tsx
  - web/src/lib/special-characters.ts
  - web/src/lib/whitespace-markers.ts
  - web/src/components/editor/**
  - web/src/hooks/usePipelineEditorRefresh.ts
  - web/src/components/TaskControls.tsx
  - web/src/components/CompleteStepDialog.tsx
  - internal/job/handler_skip_ai_step.go
  - web/src/lib/current-task.ts
  - web/src/lib/task-edit.ts
  - internal/taskedit/**
  - internal/job/handler_rerun.go
  - web/src/hooks/usePanelResize.ts
  - web/src/components/layout/NavRail.tsx
  - web/src/components/SegmentRow.tsx
  - web/src/components/SegmentRow.shared.tsx
  - web/src/components/SegmentStatusIcon.tsx
  - web/src/components/SegmentEditor.tsx
  - web/src/components/SegmentEditorToolbar.tsx
  - web/src/components/SegmentFilterPanel.tsx
  - web/src/components/editor-toolbar/EditorToolbar.tsx
  - web/src/components/editor-toolbar/parts.tsx
  - web/src/lib/segment-sort.ts
  - web/src/lib/text-direction.ts
  - web/src/components/SegmentSelectionBar.tsx
  - web/src/hooks/useSegmentSelection.ts
  - web/src/lib/segment-selection.ts
  - web/src/lib/segment-bulk.ts
  - web/src/lib/find-replace.ts
  - web/src/lib/bulk-undo.ts
  - web/src/hooks/useBulkUndo.ts
  - internal/segmentbulk/**
  - web/src/components/JobLeverageStatusBar.tsx
  - web/src/lib/completion-copy.ts
  - web/src/components/JobPipelineActions.tsx
  - web/src/components/SaveToTMDialog.tsx
  - internal/pipeline/tm_save.go
  - web/src/hooks/useJobPipelineActions.ts
  - web/src/hooks/useClearTranslations.ts
  - web/src/components/ClearTranslationsDialog.tsx
  - web/src/lib/project-logic.ts
  - web/src/components/project/task-matrix/TaskMatrix.tsx
  - web/src/components/project/task-matrix/TaskStepSections.tsx
  - web/src/components/EditorSidebar.tsx
  - web/src/components/EditorSidebarCustomizer.tsx
  - web/src/components/EditorSidebarSection.tsx
  - web/src/components/EditorSidebarContextSection.tsx
  - web/src/lib/term-status.ts
  - web/src/components/EditorSidebarTMSection.tsx
  - web/src/components/EditorSidebarTMMatchCard.tsx
  - web/src/lib/tm-entry-stamps.ts
  - web/src/lib/datetime-format.ts
  - web/src/components/ui/time-input.tsx
  - internal/translationmemory/tm_matches.go
  - web/src/lib/panel-insert.ts
  - web/src/hooks/useTMMatches.ts
  - internal/translationmemory/handler_concordance.go
  - web/src/lib/tm-diff.ts
  - web/src/lib/text-diff.ts
  - web/src/lib/track-changes.ts
  - web/src/lib/tiptap-track-changes.ts
  - web/src/lib/text-ranges.ts
  - web/src/lib/segment-decorations.tsx
  - web/src/lib/sidebar-sections.ts
  - web/src/components/ConcordanceModal.tsx
  - web/src/hooks/useFindReplace.ts
  - web/src/components/SpellCheckDialog.tsx
  - web/src/components/SpellFixFields.tsx
  - web/src/components/CommentPanel.tsx
  - web/src/components/QAFindingsSection.tsx
  - web/src/components/SegmentHistorySection.tsx
  - web/src/lib/segment-history-group.ts
  - web/src/components/QASummaryDot.tsx
  - web/src/lib/editor-link.ts
  - web/src/lib/segment-columns.ts
  - web/src/hooks/useColumnBorderDrag.ts
  - web/src/components/layout/Breadcrumbs.tsx
  - web/src/components/ConflictBanner.tsx
  - web/src/components/MissingTagsBar.tsx
  - web/src/hooks/useSourceInserts.ts
  - web/src/lib/source-inserts.ts
  - web/src/lib/missing-terms.ts
  - web/src/lib/placeables.ts
  - internal/placeable/**
  - internal/editor/handler.go
  - internal/editor/index.go
  - web/src/components/RichTextCellEditor.tsx
  - web/src/components/RegexSearchHelp.tsx
  - web/src/components/SearchOptions.tsx
  - web/src/lib/regex-help-patterns.ts
  - web/src/lib/segment-status.ts
  - web/src/lib/segment-filters.ts
  - web/src/lib/text-search.ts
  - web/src/lib/qa-findings.ts
  - web/src/lib/qa-block.ts
  - web/src/hooks/use-qa-finding-ignore.ts
  - internal/translation/**
  - internal/segment/**
  - internal/spellcheck/**
  - web/src/lib/spellcheck-scope.ts
  - web/src/lib/spellcheck-language.ts
  - web/src/hooks/useSpellLanguageNote.ts
  - web/src/hooks/useSpellFixes.ts
  - web/src/lib/spellcheck-write.ts
  - web/src/api/spellcheck.ts
  - internal/parser/android_xml_content.go
  - internal/comments/**
  - internal/api/api.go
  - internal/hold/**
  - web/src/hooks/useSegmentHold.ts
  - web/src/hooks/useHoldStream.ts
  - web/src/components/SegmentHoldIndicators.tsx
  - web/src/components/preview/**
  - web/src/pages/DocumentPreviewPage.tsx
  - internal/preview/**
  - internal/job/handler_preview.go
limitations:
  - edited-by-locked-draft
  - multi-file-editor-split-parts
  - tm-diff-splits-words
  - track-changes-formatted-rows
related:
  - reference/keyboard-shortcuts
  - reference/segment-statuses
  - guides/translation-memory
  - guides/terminology
  - guides/quality-assurance
  - guides/workflows-and-tasks
screenshots:
  - cat-editor.png
  - editor-sidebar.png
  - segment-history.png
  - spell-check-dialog.png
---
![The CAT editor with the sidebar open](assets/cat-editor.png)

## Open the editor and find your way around

1. Open a project; it opens on the **Tasks** tab. On the job's current step, click **Show N tasks**; each row is one job (one file in one target language). Click the row. While the job's QE+APE step runs or waits in the queue, the row does not open; point at the icon at its end to see why. You can also click a job in **Tasks** in the left menu. Either way the editor opens in a new browser tab, so the list stays where you left it.
2. The grid has six columns: segment number (with a selection checkbox), **Source**, **Translation**, **Match**, and two columns without a name: the status column and a last column. **Match** shows where the text came from (TM percentage, **MT**, **APE**, **File**, repetition). A translation imported from a bilingual file shows the percentage or **MT** the file records for it, and **File** when it records none. A match someone has since edited shows as an outline chip ([edited matches](/docs/reference/segment-statuses#origins-and-other-marks)). The status column shows an icon: a yellow pencil for **Draft**, a green check in an open circle for **Approved**, and the same check with two sparkles for **Auto-approved**. Point at an icon to read its name. A grey sparkle check means the previous workflow step auto-approved the segment and nobody has changed it in this step yet. Otherwise untranslated and pretranslated rows show no icon. A row never shows more than one icon. The last column holds a grey padlock, the quality estimation score, one QA dot, the number of open comment threads and a grey note chip, when the segment has them. Inactive rows show up to ten lines and end with **…**; click the row to see the rest. A source or a translation in a right-to-left language — Arabic, Hebrew, Persian, Urdu and the like — reads from the right and lines up at the right edge of its column, in the grid and in the open segment, whatever the text begins with.
3. To change a column's width, drag the border between two column headers. **#** and **Match** can be made wider but not narrower than their standard widths. The status column keeps its width: dragging the border on either side of it moves the column, which makes the last column wider and **Translation** narrower, or the other way round. The last column never gets narrower than what it shows. Double-click a border to go back to the standard widths. The widths are not saved: reloading the page restores them.
4. Above the grid: a progress bar and the toolbar with **Pre-translate**, **Concordance**, **Spell check** and **Run QA**, whose arrow opens **Download QA report**. While a run is filling the job, a pulsing badge at the start of the toolbar row reports its progress (for example **Translating 40 / 240**) and the toolbar shows **Stop**. Point at the badge to see what the count measures: during the memory lookup, matches found among the segments looked up; during machine translation, segments done among those still empty. While the run goes, the status counts and the rows on screen reload every few seconds as segments are filled, and once more when it ends. A segment you have unsaved text in keeps it. When an attempt fails and the run waits to try again, the badge turns yellow and names what is retried (for example **Retrying AI step after an error**), and a yellow note under the toolbar repeats it with the last attempt's error; click the note's heading to hide or show the error. Empty translation cells read **Pre-translating…** until the run ends. A bar along the bottom of the page gives the job's size (segments and words) and, in the middle, its leverage: how many words fall in each match band.
5. The breadcrumb at the top names the project and the file (a long name is cut short) and ends with the job's target language and, if the job has a workflow, a chip naming its current task: the step in progress, else the last step completed. The chip is blue while the task is in progress, green once it is completed, red when its automation failed, and grey, naming the first step, before the workflow starts. Point at it for the task's state; while it is in progress that includes who it is assigned to, and on the final step what completing it does. While the task is in progress, a pill after the chip gives its due date for this file and this target language, or **No due date** — see [Read deadlines](/docs/guides/tasks#read-deadlines). A vendor member sees the date they work to: the vendor's own due date, else the client's deadline; for a vendor's admins and project managers the pill's tooltip also names the client's deadline (see [Organization](/docs/guides/customers-and-vendors)). At the right end of the same line is **Download**, and before it what you can do with the task — see [Read the task controls](#read-the-task-controls). A customer has no **Download**, **Update from file**, **Pre-translate** or term **+** here: they download on the Portal page (see [Portal](/docs/guides/translation-portal)).
6. The **Resources** sidebar on the right holds the memory matches, terms and findings for the open segment. If it is closed, click the vertical **Resources** tab.
7. To give the grid more room, click the panel button at the right end of the left menu's top row, which shrinks the menu to a strip of icons — see [The left menu](/docs/getting-started/interface-tour#the-left-menu).

## Open a client's job as a vendor

A member of a [vendor organization](/docs/guides/customers-and-vendors#work-as-a-vendor) who holds a task of a client's job (an admin or project manager of the vendor: any of its open tasks) opens it from their **Tasks** page in the client's CAT editor once the vendor has accepted the task; until then the task shows no editor link. They work there as a linguist of the client: the editor shows a linguist's controls. Saving, confirming, TM matches and **Apply TM**, terms, QA, spell check, comments, **Complete step →** or **← Reject**, **Download**, **Update from file** and the [**Document preview**](#preview-the-document) all work. **Apply MT**, the **MT suggestion**, the toolbar's **Clear** for the whole job and re-running the AI step are not offered; clearing one segment or a selection works. A job you cannot open shows why instead of the editor.

When the client has set your organization to **Online only** (see [Organization](/docs/guides/customers-and-vendors)), the **Download** menu, **Update from file** and **Download QA report** are not shown, and the server refuses them. Everything else works as above, the **Document preview** included.

Comments, segment history and the **Name is editing this segment** notice show people by name. To the client, a vendor's people always appear as the vendor organization: in comments, segment history, the **Edited by** filter, the editing notice, the notice that someone else saved a segment, ignored QA findings, terms they add, the project's history and memory entries. A vendor's people see each other and the client's people by name, never by email.

## Work on several files in one editor

Tick the files on a project's **Tasks** tab (or on **Tasks** in the left menu, see [Work from the Tasks page](/docs/guides/tasks#work-from-the-tasks-page)) and click **Open in editor**. The files must be of one project and one target language, and at most 500 open together; a linguist can open together only files assigned to them. The editor opens with the files one after the other in one grid, and the breadcrumb reads, for example, **3 files**.

1. A header above each file's rows shows its name, its current step, **Read only** when its step cannot be edited right now (point at it for the reason), and how many of its segments are approved, for example **12/40 approved**. Segment numbers start again for each file.
2. A segment repeated in another open file is marked as a repetition, and **Ctrl+Enter** fills the same source in every open file, not only the open one — see [Confirm a segment](#confirm-a-segment). A file you cannot edit keeps its segments, and a message says how many.
3. **Internal matches** in the [Resources sidebar](#use-the-sidebar) draw on every open file; each match names its file. The sidebar follows the file the open segment belongs to.
4. Selecting segments offers **Confirm**, **Lock**, **Unlock**, **Join**, **Run QA**, **Spell check** and **Find & replace** across the files. Segments of a file you cannot edit are left as they are, and a message says so.
5. **Complete step** lists every open file you can complete — see [Complete a step](/docs/guides/tasks#complete-a-step). In a vendor organization its dialog gives the same delivery choice as for one file.

6. **Find & replace** (**Ctrl+H**), **Run QA** and its report, **Spell check** with its fix menu, and split and join work as in a single file, on the rows they apply to. Each sends the work to the file each row belongs to. A file whose step cannot be edited right now is named, and the other files still go ahead. **Join** on the [selection bar](#select-several-segments-and-act-on-them) refuses rows of two files: **Only rows of one file can be joined.**
7. **Track changes** shows when any open file has a finished step; each row is marked against its own file's previous step.

**Pre-translate**, **Clear**, **Jump to segment**, **Update from file** and the leverage bar are in the editor of a single file. Open the file on its own to use them. The leverage bar shows New, the project's fuzzy [bands](/docs/concepts/analysis-bands#the-bands) from the lowest up, 100%, 101% and Repetitions. **Update from file** sits next to **Download** in the header and shows a spinner while it reads the file; the XLIFF or review file must be an export of this task's file. The [**Document preview**](#preview-the-document) is here too: it shows the file of the open row (the first file before a row opens) and switches when you move to a row of another file.

## Move between segments

1. Click a row to open it. A click in the translation puts the cursor where you clicked, and text you drag across in the translation opens selected. To copy from the source, drag across it: the row stays closed.
2. Press **Tab** for the next segment and **Shift+Tab** for the previous one. **Down** on the translation's last line and **Up** on its first line do the same, and put the cursor at the same place across. None of these confirms anything.
3. Press **Ctrl+G** (Cmd+G on Mac) to open **Jump to segment**, type the number the grid shows, such as **12** or **12.1** for a piece of a [split segment](#split-and-join-segments), and press Enter. If the filter hides that segment, a message says so.
4. Press **Escape** to stop editing. This does not undo your text; use **Ctrl+Z** (Cmd+Z) for that.

The page address names the last segment you opened, so reloading the page, going back to it or sharing the link opens that segment again. On a large file, rows you scroll to show a grey line for a moment while their text loads.

## Edit a segment

1. Type in the **Translation** cell. An empty cell reads **Click to translate**.
2. Pause for about three seconds, or move to another segment, and the draft is saved. Changing a filter or searching saves it first too, so a filter that hides the segment never loses your typing.
3. The status becomes **Draft**: safe, but not finished. Editing an **Approved** or **Auto-approved** segment also drops it to **Draft** until you confirm again.
4. To start from the source text, press **Ctrl+Shift+S** (Cmd+Shift+S). The source, with its tags, replaces your translation.
5. To empty the translation, click **🧹 Clear** on the border of the editor, or press **Ctrl+Shift+Backspace** (Cmd+Shift+Backspace). Anyone who can edit the task gets it — managers, and the linguist the job is assigned to — on any open segment that is not locked and that nobody else is editing, up to and including the first human or hybrid step that runs for the job's target language ([what a clear removes and where it works](/docs/reference/segment-statuses#rules-to-remember)). When the segment has a saved translation, a dialog asks first. With nothing saved, the editor is simply emptied. The toolbar's **Clear** does the same for the whole job; it is greyed out while every segment is empty or locked.

6. A segment is one sentence or paragraph: **Enter** does nothing. Press **Shift+Enter** for a line break inside it.

7. **Term suggestions.** When the source has a glossary term, type the first two letters of its approved translation and a small list opens at the cursor, with each source term beside it. **Tab** or **Enter** inserts the highlighted one, **↑** and **↓** pick another, and a click picks too; **Escape** closes the list. A word you start with a capital keeps it. Pending and forbidden terms are never offered. With no list open, **Tab**, **Enter** and **Escape** work as described above. Click the book button (**Term suggestions**) next to **¶** in the filter row to turn the list off or on; the choice is remembered in this browser, and it is on by default.

A linguist works only in the target languages whose job they hold; see [Roles and permissions](/docs/reference/roles-and-permissions).

## Split and join segments

A split or join changes only the job (file and target language) it is made in; the file's other target languages keep the segments the import made. Anyone who can edit the task can do it.

1. To split, open the segment and click in the source text where it should end; the arrow keys move the cursor there, and the source text cannot be changed. Click **✂ Split** on the border of the source, or press **Alt+Shift+T** (Option+Shift+T on Mac). The translation stays on the first piece and the second starts empty; both need review.
2. To join, open the first of two rows that follow each other and press **Alt+Shift+J** (Option+Shift+J on Mac); this is off while the grid is [sorted](#filter-and-sort-segments). To join more, select the rows and click **Join** on the [selection bar](#select-several-segments-and-act-on-them). The joined row's translation is the rows' translations in order, and it needs review.
3. A join works on the pieces of one split, or on sentences of one paragraph in DOCX, HTML, Markdown, MDX, TXT, JSON, generic XML, MadCap Flare, PowerPoint and InDesign files, or on sentences of one text element in SVG files (never across text elements); in a pre-segmented XLIFF such as SDLXLIFF it merges the sentences of one `<mrk>` run. Joining every piece of a split gives back the imported segment. A sentence that was split here joins with its neighbours only together with all its pieces.
   In Word (DOCX) and PDF files, **Join** is offered between any two neighbouring rows, so a sentence a scan or OCR broke over several paragraphs can be put back together. Two paragraphs join when they have the same style and sit in the same place: not a heading with body text, not two table cells, and not across a table. In a Word file, a pair that cannot join gets a message saying why; otherwise the editor asks **Join two paragraphs?** and warns that it joins two paragraphs into one in the translated file; click **Join** to go on or **Cancel**. The rows stay selected until the join is done. The translated Word file keeps the joined text in the first paragraph, followed by any sentences left of the last paragraph, and removes the others. A PDF has no translated file, so the join changes only the Bilingual XLIFF; there the editor asks first, and a pair that cannot join gets its message after **Join**.
4. A piece is numbered after its segment, for example **3.1**. A join keeps the first row's number and drops the others', so later numbers do not shift. **Jump to segment** accepts **3.1**, and a number a join removed opens the row that now holds it.
5. The comments and history of a row a join removes move to the kept row; a comment shows a **From segment N** chip, and the history shows **Split** and **Joined** events.
6. To undo a join, click **Undo** on the message the join shows (for 10 seconds), press **Ctrl+Z** (Cmd+Z) in the joined segment before you type in it, or click **Undo join** on the newest row of its **History**. The rows come back as they were, with their translations and translation statuses, and in a Word file the paragraphs too. Comments and history of the joined rows stay on the first segment, with their old segment number. Undo works while the join is the segment's last change and the task is still in the same step, for 30 days: once the translation changes or the task moves on, it is gone.

A segment cannot be split or joined while it is locked, while someone else has it open, during pre-translation, while its file is in a [view](/docs/guides/tasks#share-segments-between-linguists-by-filter-view) being cancelled, or, for a split, inside a tag pair or a `{…}` placeholder, in a PO plural form, or in an XLIFF segment whose tags hold escaped markup. The download rebuilds the original file's structure from the new segments. Analysis is not recalculated automatically. The new segments' words are counted the way the file was counted at upload, whatever the organization's [word count](/docs/concepts/analysis-bands) setting is now.

## Confirm a segment

1. Press **Ctrl+Enter** (Cmd+Enter). To confirm several segments at once, see [Select several segments](#select-several-segments-and-act-on-them).
2. The status becomes **Approved**, the translation is written to the translation memory as a [pending entry](#use-the-sidebar) (a **TM updated** toast appears), QA re-runs, and the editor moves to the next segment that is not confirmed yet. **Ctrl+Alt+Enter** (Cmd+Option+Enter) confirms the same way and moves to the next segment whatever its status ([details](/docs/reference/keyboard-shortcuts#confirm-clear)).
3. Every segment with exactly the same source text, in this file and this target language — in every open file when [several files are open](#work-on-several-files-in-one-editor) — gets your translation and becomes **Approved** too. The copy replaces whatever was there — including rows that were already approved, but never a locked one — and clears their QA findings. A message says how many rows were updated. The first such row shows **→R**, or its memory percentage with an arrow, such as **98%→**, when its translation came from the memory; the copies show **⇢R**, or their memory percentage with an arrow, such as **⇢98%**, when they were filled from the memory (outlined once their text differs from the match) ([chips](/docs/reference/segment-statuses#origins-and-other-marks)).
4. If the segment breaks a rule that the project's QA profile sets to **Error**, the confirm is refused with **Fix QA error before confirming: …**, or **Fix N QA errors before confirming (e.g. …)** when more than one rule fails. Warnings never block, and neither do findings you have ignored.
5. Ctrl+Enter pressed again while the segment is still saving does nothing. If you have moved to another segment before the save finishes, the editor stays where you are instead of moving on.

To take a confirmation back, click **↩ Unconfirm** on the border of the open **Approved** or **Auto-approved** segment, next to **🧹 Clear**, or press **Alt+Shift+Enter** (Option+Shift+Enter on Mac), or click **Unconfirm** on the [selection bar](#select-several-segments-and-act-on-them). The text, match, AI result, QA findings and translation memory entry all stay. A segment nobody edited in this step shows **Pretranslated** again, an edited one **Draft**. A locked segment is not unconfirmed ([unlock it first](#lock-and-unlock-segments)), and neither is one someone else is editing. Whoever may confirm the segment may unconfirm it, and a manager's unconfirm in a completed task [reopens the task](/docs/guides/tasks#reopen-a-completed-task). With unsaved typing in the open segment, the click or the key saves the draft, which already takes the approval away. **Apply TM** leaves an unconfirmed segment alone until someone edits or confirms it; see [Rules to remember](/docs/reference/segment-statuses#rules-to-remember).

Only confirmed segments feed the translation memory. Drafts and auto-approved machine translation never go there, and neither do translations imported as confirmed from a bilingual file or an XLIFF re-import: they are **Approved**, but reach the memory only if you confirm them yourself. A [segment with only tags](/docs/reference/file-formats#segments-with-only-tags) never goes there. A confirm in any workflow step is pending until the job's last step is completed ([see below](#complete-the-step)).

A segment the [AI assistant](/docs/guides/ai-assistant#segments-the-assistant-confirms) confirmed is **Approved**, but its status icon is the sparkle check, named **Confirmed by assistant** on hover. It is not in the translation memory yet. Press Ctrl+Enter on it to confirm it yourself: the icon becomes the plain check and the translation is written to the memory.

## Use the sidebar

![The Resources sidebar: TM matches, Internal matches, MT suggestion, Terminology, Context, History, QA findings and Comments](assets/editor-sidebar.png)

1. **TM matches** lists up to ten translation memory hits for the open segment, in the order set by the project's [TM lookup order](/docs/concepts/tm-matching#several-memories), each with the percentage the grid's **Match** column uses (100% and 101% green, anything lower yellow) and the TM name. Click a hit to insert it, or press **Ctrl+1** to **Ctrl+5** (Cmd on Mac) for the first five; its tags are matched to your current source. An insert is saved as a **Draft** at once (a confirmed segment drops back to **Draft**), and **Match** shows the hit's percentage, as after pre-translation; later edits keep it, as an outline chip. An exact match (the same source text, with no penalty) is also approved, as **Ctrl+Enter** does, but the segment stays open. A hit that only rounds to 100% is not. A source shorter than three characters is not looked up. Entries from a large TMX import can take a little while to appear — see [When new entries become searchable](/docs/guides/translation-memory#when-new-entries-become-searchable). The expand icon in the header shows hits in full.
   A grey **Pending** chip marks a hit that was confirmed in this project but is not final yet; point at it to read why. Only this project is offered such a hit ([pending entries](/docs/concepts/tm-matching#pending-entries)). Inserting a 100% one approves the segment like any exact match. **Match** shows its percentage without the chip. A grey **Reversed** chip marks a hit from a TM in the reverse language pair, read the other way round; it is never approved on insert ([memories in the reverse language pair](/docs/concepts/tm-matching#memories-in-the-reverse-language-pair)).
   A grey **Placeables updated** chip marks a hit whose target already carries your segment's [placeables or terms](/docs/concepts/tm-matching#placeables-in-a-match). After the insert, **Match** shows the percentage with a wand icon.
   A hit that lost points to a [penalty](/docs/concepts/tm-matching#penalties) shows its text match crossed out before its percentage, for example ~~100%~~ **99%**. Point at the percentages, or move to the card with the keyboard, to see the breakdown: the text match, then one line per deduction, such as **−1% Penalty set on this TM**. A penalty set to 0% is not listed.
   The last line of a hit says when its memory entry last changed and who changed it: the person who last confirmed or edited it in OpenLoc, or the user recorded in an imported TMX file. Owners, admins and project managers also see that person's email. Point at that line, or move to the card with the keyboard, to see when the entry was created too, and by whom for an imported entry. The dates and times follow your [date and time format](/docs/reference/settings#personal-settings).
   When a hit is not a 100% match, what it says that your segment does not is highlighted in yellow, and what your segment says that the hit does not is highlighted the same way in the **Source** column. The **Source** column compares against the best hit; point at another card, or move to it with the keyboard, to compare against that one instead.
2. **Internal matches** lists up to five segments already approved in this file, or in the open files when there are several, whose source is like the open segment's, best first. A match has a percentage coloured like a TM match's, scored the same way and held to the project's fuzzy threshold; identical sources are repetitions and are not listed. Click one to insert its translation, with differences from your source highlighted as in a TM hit. The insert is saved as your own edit and nothing is written to a memory. With no match the section reads **No matches in the open files**.
3. **MT suggestion** shows the machine translation the pipeline already produced for this segment; a segment that has none is translated on demand. Click to insert; it is saved and shown in **Match** as **MT**, like a TM insert.
4. **Terminology** lists glossary terms found in the source as **source → target**, with a status icon and the domain; point at the icon to read the status (approved, pending or forbidden). An applied term shows a check in place of its status icon — see [Terminology while translating](/docs/guides/terminology#terminology-while-translating). Matching words are underlined in the source: red while the approved target term is missing from your translation, green once it is there. Click a term to insert it, or select a word in the editor first to replace only that word. A forbidden term in your translation shows a red warning. When the project's QA profile turns on **Match term domain** for the terminology check, terms from other domains than the project's are listed last with an **Other domain** chip, the one matching the project's domain is marked **Preferred**, and underlining, **F8**, term suggestions and the forbidden-term warning skip the off-domain terms. The **+** in the section's header adds a term — see [Add a term while translating](/docs/guides/terminology#add-a-term-while-translating). Terms match as whole words, also in languages written without spaces.
5. **References** appears when the segment has a cross-reference chip. Click an entry to jump to the segment that defines it.
6. **Context** shows what the file says about the open segment's string, read-only: its **Key** (the string's name in the file), its **Context** (where it sits or what it is for, such as a slide, a PO message context or an Excel context column), its **Max length** (the most characters the file allows the translation, from an XLIFF size limit, an Excel character limit column, or a generic XML file's limit attribute or tag; it reads for example **24 of 30 characters** and counts your translation as you type, with a red **Over by 6** chip when it is longer; the count follows the [Length limit](/docs/guides/quality-assurance#the-checks) check), a **File note** about the whole file, and the **Note** or **Notes** the file carries for the string, such as a developer's note or a comment written in Word, Excel or PowerPoint. These are not [comments](#comment-on-a-segment): they have no author in OpenLoc, take no replies and are not counted by the comment filter. A segment with a note of its own shows a grey note chip at the right of its row (a **File note** alone shows none); point at it to read **Note from the file — open the segment to read it**. Each shows only when the file gives it; [Supported file formats](/docs/reference/file-formats#context-from-the-file) lists what each format gives. With nothing from the file it reads **The file gives no context for this segment**; with no segment open, **Select a segment**. A split or join keeps them on every piece.
7. **QA findings** lists every quality check that fired on the open segment, with the full message next to **Error**, **Warning** or **Info**. The header counts them, for example **2 + 1 ignored**. With no segment open it reads **Select a segment**; on a clean segment, **No issues**.

When the project has no translation memory, term base, MT engine or QA profile for the job's languages, the section says so, for example **The project has no TM.**, instead of **No matches**. Owners, admins and project managers also see **Set up**, which opens the project's settings.

To arrange the sidebar, click **Customize panel** (the sliders icon next to **Resources**). Drag a section by its grip to move it, or untick it to hide it; one section always stays on. **Context** sits after **References** and before **History**; in an arrangement you saved earlier it appears last.

Drag the sidebar's left edge to make it wider or narrower; the grid takes whatever is left. The sidebar stops widening at about 640 pixels; past that the grid is the one that suffers. Drag it all the way to the right and the panel closes, the same as clicking its close button. Clicking the vertical **Resources** tab reopens the panel at the standard width, whatever width you last dragged to; dragging that tab leftwards pulls it back out at the width you drag to. Double-click the edge to go back to the standard width, or put the keyboard focus on it and use the left and right arrow keys. Both the arrangement and the width are saved in this browser and are there the next time you open the editor.

## See a segment's history

**History** in the sidebar lists the recorded changes to the open segment, newest first. A segment nothing has touched yet reads **No recorded changes yet**.

![A segment's history: an approved APE rewrite with its changes marked against the machine translation below it, removed words struck through in red and added words in yellow](assets/segment-history.png)

1. Each row carries a chip for what happened: a memory match shows its percentage, the rest read **MT**, **APE**, **Edit**, **Propagated**, **File**, **Cleared**, **Approved**, **Auto-approved**, **Unapproved**, **Split** or **Joined**. Next to it is the memory, engine or person behind the change, and how long ago it was. An **APE** rewrite the quality check also approved carries an **Auto-approved** chip beside it.
2. Rows that changed the text show that text. The last line of a row says **Approved** when somebody confirmed it, and names the workflow step it happened in. On a change made by **Update from file** it says **Update from XLIFF**, or **Update from review file (Reviewer)** with the reviewer's name when the file was a Word or Excel review file, with **Locked** or **Unlocked** when the import changed the segment's lock. When the import changed only the lock, the row's chip reads **Locked** or **Unlocked** instead of a status.
3. A row's text is compared, word by word, with the older text below it; Japanese and Chinese text is split into words as well. Added words are highlighted in yellow, and removed words stay where they were, struck through and highlighted in red, just before any words that replaced them. A change that is only spacing, such as two spaces made into one, is marked too. Point at a mark to see **Added** or **Removed**. Nothing is marked on the first text the segment got, or on the first text after it was cleared.
4. Confirming a segment without changing a word is recorded as **Approved**. The quality check approving a translation without rewriting it is recorded as **Auto-approved** — see [the four outcomes](/docs/concepts/quality-estimation#the-four-outcomes). Editing a segment that was approved, or taking its confirmation back with **Unconfirm**, is recorded as **Unapproved**, with the person and the time. When **Confirm** in the selection bar, **Approve all** or a lock gives an unconfirmed segment its auto-approval back, that is recorded as **Auto-approved**, with the person who did it.
5. Your typing is not recorded while it is a draft. Completing or rejecting a workflow step records the text of segments somebody typed and never confirmed, credited to the person who typed it. Those rows have no **Approved** on them, which is how you tell them from an edit somebody confirmed.
6. Consecutive changes by one person in one step are one row: it shows their last text, and its time and **Approved** come from their last change. Everything else keeps its own row, and so does every import. A result repeated exactly, such as the same memory match from a second pre-translation run, is shown once, at the time it first appeared. **Unapproved** shows only at the top, until the next change, unless an import or **Unconfirm** set it: that left the text as it was, so no later row explains it. Every **Unconfirm** keeps a row of its own.
7. **Restore** on a row puts that version's text and tags back into the open segment and saves it as a draft at once. A row offers it when it has text, except the row that holds the segment's saved text and tags, rows a join brought in from another segment, and every row older than the newest split or join. A plain-text file restores without tags. A row from a pre-translation memory fill that has no stored tags restores the words only; the **Missing tag:** bar then offers the tags ([Work with tags](#work-with-tags)). There is no **Restore** while the segment cannot be edited: a read-only task, a locked segment, or one someone else has open.

## Track changes since the previous step

Click **Track changes** (the icon next to **¶** in the filter row) to mark, in the **Translation** cells, what changed since the previous workflow step ended. Removed words are struck through and added words are highlighted, as in [History](#see-a-segments-history). The segment you are editing keeps its marks, and they follow your typing; removed words are shown only, never saved. It is a view only: there is nothing to accept or reject. Anyone who can open the task can use it, and the setting is remembered in this browser.

On a first step the button is greyed out: **Track changes: available once a workflow step is finished**. After a reject, the reopened step is compared with the text the rejected step left.

## Work with tags

Inline tags from the file show as chips such as **<1>…</1>** or **{1}**. You can move a chip but not type inside it. Hover to see the original markup; **¶** at the right end of the filter row shows hidden characters and full tag names. Text that a [file configuration's](/docs/guides/filter-profiles) tag pattern protects, such as `{{ user.name }}`, shows as a chip labelled with that code; a longer code is cut to 24 characters, ending in **…**. A MadCap Flare system token, such as `[%=Custom.Part%]`, shows the same way. You place it like any other tag, and confirming never refuses it as a tag the source does not have.

1. When your translation lacks a tag from the source, an amber **Missing tag:** bar appears above the editor with one chip per missing tag, labelled as in the source. Hover a chip to see the source words around its tag, which tells identical tags apart.
2. Click a chip to insert it at the cursor, or press **F8** for the first missing tag, [placeable or term](#insert-placeables).
3. Click **Insert all** to insert all remaining tags, or press **Alt+F8** (Option+F8 on Mac) to insert all missing tags, placeables and terms, in source order.

A line break the file marks with a tag, such as an XML `<br />`, shows as a tag (**{2}**, or **{br}** with **¶** on) on the same line, in the source and in the translation. When the translation lacks it, it is listed in the **Missing tag:** bar, and a click, **F8** or **Alt+F8** puts the tag back without starting a new line. A segment whose only tags are line breaks keeps them when saved. In a segment that has tags, a line break you type with **Shift+Enter** is saved as a new tag: after saving it shows as a tag too, and QA's tag check reports it as an extra tag.

A segment from an XLIFF file can hold only tags and no text. It shows in the grid, and you can edit, confirm and lock it; its target may be its tags alone. See [Segments with only tags](/docs/reference/file-formats#segments-with-only-tags).

## Insert placeables

Placeables are the parts of the source you carry over unchanged: numbers, dates, times, measurements, amounts, web and email addresses, variables such as `{0}`, `%s` or `{{name}}`, and product codes such as **XJ-500B**. The source underlines each one with a blue dotted line; point at it to see what kind it is.

1. Press **F8** to insert the next tag, placeable or term your translation lacks, in source order. A placeable or term the source has twice must be in your translation twice.
2. Press **Alt+F8** (Option+F8 on Mac) to insert all of them at once, with a space beside each placeable or term.
3. Or click a placeable in the open segment's source to insert it at the cursor.

A placeable goes in as plain text, exactly as the source writes it. A number written against a letter of a language without spaces, or against the Japanese long-vowel mark **ー**, is still a placeable.

A term is missing until your translation uses its target terms, any of them, as many times as the source uses the term. F8 inserts its approved target term, or a pending one when none is approved, as plain text. It never inserts a forbidden term or a term your translation already uses, and never replaces text: to replace a word with a term, select the word and click the term.

## Insert symbols and special characters

1. Put the cursor where the character goes in the open segment.
2. Click **Ω** (**Insert symbol**) at the right end of the filter row, and click a character. It goes in at the cursor, and the cursor stays in the segment.

The menu holds the spaces, joiners and hyphens a keyboard cannot type (non-breaking, narrow non-breaking, thin, figure and zero-width spaces, zero-width joiner and non-joiner, word joiner, non-breaking and soft hyphens), dashes, quotation marks and CJK corner brackets, punctuation and signs such as **¿**, **…**, **©** and **→**, numbers and units such as **″**, **½**, **²** and **≤**, currencies such as **€** and **₹**, and the direction marks and isolates for right-to-left text. While the menu is open, type the start of a name, such as **em**, to jump to it. Invisible characters show in the menu by a short name, such as **NBSP**; turn on **¶** to see them in the text, and point at a mark to see its name.

For a non-breaking space, press **Ctrl+Shift+Space** (Cmd+Shift+Space on Mac). The button is greyed out while no segment is open or the open one cannot be edited.

## Format text

The small toolbar on the border of the open segment's editor has **Bold** (Ctrl+B), **Italic** (Ctrl+I), **Superscript** and **Subscript**. HTML files keep this formatting on download; every other format, generic XML included, drops it (the file's own tags still come back as they were). An Android resource string keeps a tag only when its source string has that exact tag, so bold or italic you add to a string that had none comes out as literal text such as `<b>`. Formatting from the file itself appears as tag chips instead. In a JSON, PO, TXT or Excel file whose file configuration treats strings as plain text (the built-in **Plain text strings**, for example), segments have no tags: text such as `<b>` shows and saves exactly as typed, and the formatting buttons save nothing ([File configurations](/docs/guides/filter-profiles)).

## Preview the document

Click the **Document preview** tab under the segment grid to open a pane there that shows the job's file in its own layout, or drag the tab up to open the pane at the height you want. It shows HTML, Markdown, MDX, TXT, Word (DOCX), Excel (XLSX), PowerPoint (PPTX), InDesign (IDML) and SVG files; [File formats](/docs/reference/file-formats#document-preview-in-the-editor) says what each preview includes. For any other format the pane says "Preview is not supported for this file type." and has no pop-out button. Anyone who can open the task can use it. Whether the pane is open, and its height, are remembered in this browser.

1. Open a segment. Its text is highlighted in the preview, and the preview scrolls to it when it is out of view.
2. Type in the segment. The preview shows the draft as you type, and a translation saved since the preview loaded appears in its place. A segment with no translation shows its source text.
3. Click any text in the preview to open that segment in the grid. If the filter hides it, a message says so and offers **Clear filter**; click it to clear the filter and open the segment. Links in the preview do not open.
4. Use the header to change what you see. **Translated** and **Original** switch the text shown; **Original** shows no drafts. For an Excel file with several sheets, a sheet picker chooses the sheet. A sheet shows its first 2,000 rows and 100 columns; when there is more, a note says so. **Close** (✕) shuts the pane. The preview renders the file again by itself shortly after a segment is saved, and when you come back to the editor from another tab or app, so it also shows what others changed meanwhile.
5. Drag the pane's top edge to change its height, or double-click the edge to go back to the standard height. Drag it all the way down and the pane closes, leaving the **Document preview** tab. The pane always leaves a few rows of the grid in view: in a short window it is lower, and it goes back to your height when the window has room.
6. To give the document more room, click **Open preview in a window** (the small-window icon) in the pane's header. The preview opens in a separate window and the pane under the grid closes; resize the window or move it to a second monitor, and it opens at that size next time. In Chrome and Edge the window stays on top of every other window; in other browsers it is a pop-up window that the editor can cover when you click back into it. The window keeps following the editor: the open segment is highlighted, your typing shows, and a click in it opens that segment in the editor. If your browser blocks the window, allow pop-ups for the site and click again.

## Filter and sort segments

1. Click a status pill (**Untranslated**, **Pretranslated**, **Draft**, **Approved**, **Auto-approved**; each shows in brackets how many segments it holds), an origin pill (**TM**, **MT**, **APE**, **File import**), a QA pill (**Errors**, **Warnings**, **Info**, **No issues**, **Ignored**), the speech-bubble pill (tooltip **Show only segments with comments**) or the notepad pill (tooltip **Show only segments with a note from the file**; untranslated segments included). You can pick several pills in a group, and the editor shows segments that match any of them: **Errors** with **Warnings** lists every segment with an error or a warning. Pills from different groups narrow each other. The QA pills treat an ignored finding as no issue, so a segment whose only finding is ignored counts as **No issues** and appears under **Ignored**. **Info** lists segments with an open Info finding, alone or next to an error or a warning; a segment whose only open finding is Info is not under **No issues**.
2. To search for text, use the Find field of [Find and replace](#find-and-replace): it filters the grid like a pill.
3. Click the filter icon after the notepad pill (tooltip **More filters**) to open a panel; a count on the icon says how many of its filters are set. Any combination of its filters narrows the list further:
   - **Repetitions**: a repetition is a segment whose source text appears more than once. **All** shows every segment. **First occurrences** shows only the first copy of each repeated source text, the one whose confirmed translation is copied to the others. **Repetitions only** shows the later copies, without the first. **Unique only** shows the segments whose source text appears once. These three never overlap. **Repeated** shows every copy, the first one included. **All except repeats** hides the later copies, so each source text shows once. For example, with the source texts *Hello*, *Hello*, *Hi*, *Hi*, *Goodbye*, **First occurrences** shows segments 1 and 3, **Repetitions only** 2 and 4, **Unique only** 5, **Repeated** 1 to 4, and **All except repeats** 1, 3 and 5. In a file with no repeated text, **First occurrences**, **Repetitions only** and **Repeated** show no segments.
   - **Locked**: **All**, **Locked** or **Unlocked** (see [Lock and unlock segments](#lock-and-unlock-segments)).
   - **TM match %**: a range from 0 to 101, both ends included. A segment with no memory match falls outside any range you set.
   - **Edited by** and **Edited** (from and to a date and time): the segment's last edit by a person. An unconfirmed draft counts as its author's. Otherwise it is the last person's confirmed edit, or a copy of their confirmation to identical segments, that still holds the current text. A segment whose current text came from the memory, machine translation, automatic post-editing, the file import or **Clear** has no person's edit and never matches. The time field uses your [date and time format](/docs/reference/settings#personal-settings), so you can filter by the times TM matches show. It accepts **5pm**, **5:30 PM** and 24-hour times such as **17:30**.
4. Click a column header to sort. **Source**: **Source A–Z**, **Source Z–A** (following the source language's alphabet), **Shortest first** or **Longest first** (by source text). **Translation**: **Translation A–Z** or **Translation Z–A** (following the target language's alphabet); segments with no translation come last. **Match**: **Highest match first** or **Lowest match first** by TM match percentage; segments with no TM percentage come last either way, APE first, then MT, then imported from the file, then no match. Every header also offers **Document order**. The header shows an up or down arrow while a sort is on. The order is set when you pick a sort: a segment you save stays where it is until you pick the sort again or reload the editor. Segments that tie stay in file order. With [several files open](#work-on-several-files-in-one-editor), each file is sorted on its own and the files keep their order. **Tab**, **Shift+Tab** and selecting a range follow the order shown. **Join with next** is off while a sort is on.
5. A badge shows the match count, for example **12 / 240**. Click **Clear filters** to reset the filters and the search; the sort stays.

## Select several segments and act on them

1. Tick the checkbox in a row's **#** cell; the whole cell is the click target. **Shift+click** a second checkbox to select every row between the two. **Ctrl+click** (Cmd+click) on a row adds or removes it without opening it. The checkbox in the **#** header selects every row the filter shows. A plain click on a row opens it and keeps the selection.
2. A bar appears above the grid with the count, for example **12 segments selected · 3 hidden by filter**. The buttons act only on the selected rows the filter shows; when the filter hides all of them, the buttons are disabled. Click **✕** in the bar, or press **Escape** (not while typing in a segment, a text field or a dialog), to clear the selection.
3. The bar offers:
   - **Confirm**, when the task can be edited. It writes each segment to the translation memory like Ctrl+Enter, but does not copy it to identical segments. It leaves alone locked segments, ones someone else is editing, empty ones, ones already confirmed, auto-approved ones (confirm those one by one) and ones with a QA error, whose findings then show in the editor, and, in JSON, PO, text and Excel files whose strings are HTML, ones with a tag the source does not have (no finding is stored; confirm the segment on its own to see which tag). A toast counts each reason.
   - **Unconfirm**, when the task can be edited and a selected, shown segment is confirmed and not locked (see [Confirm a segment](#confirm-a-segment)). The toast reads, for example, **Unconfirmed 5 segments · 2 not confirmed · 1 locked**.
   - **Lock** when a selected segment is unlocked, for project managers, admins and owners, and **Unlock** when one is locked. A selection with both kinds shows both. See [Lock and unlock segments](#lock-and-unlock-segments).
   - **Run QA**, **Spell check** (the dialog opens on **Selected segments**) and **Find & replace** (the [strip](#find-and-replace) opens with **In selection** ticked).
   - **Pre-translate**, with **Apply TM** and **Apply MT**, on the first workflow step when the task can be edited and no run is in progress. It fills only what the toolbar's **Pre-translate** would fill — see [Pre-translation](/docs/concepts/how-a-translation-flows#stage-3-pre-translation) — and never locked segments. **Apply MT** is unavailable, in the toolbar menu too, until the project has an MT router ([details](/docs/guides/machine-translation)). A run on a selection does not complete a **Pre-translation** step; only a run on the whole job does.
   - **Clear translation**, up to and including the first human or hybrid step that runs for the job's target language. A dialog first says how many of the segments are confirmed and how many locked ones are skipped; empty segments are skipped too.

## Find and replace

1. Click **Find and replace** in the filter row, or press **Ctrl+F** (Cmd+F) for the Find field or **Ctrl+H** (Cmd+H) for the Replace field. A strip opens at the top of the grid with **Find...**, **Replace...**, a padlock button, **Find**, **Find All**, **Replace** and **Replace all**. A dot on the button marks a search that is on while the strip is closed.
2. The Find field is the grid's text search. Press Enter, or leave the field, and the grid shows only the segments that contain the text, across the whole file and not only the rows on screen. Press Enter again on the same text to jump to the next match. The **✕** in the field clears the search. Closing the strip keeps the search on, and turns off the highlight of the matches, **Include locked** and **In selection**; **Clear filters** in the filter row removes the search.
3. Inside the field, the job's two language codes, for example **EN** and **DE**, say where to search: a lit code is searched, both lit searches both, and the last lit one cannot be switched off. **Aa** matches case. **.*** uses a regular expression (a pattern language for text); a **?** cheat sheet shows next to the field while it is on. Patterns use RE2 syntax, so lookahead and backreferences are not supported. An invalid pattern shows **Invalid regular expression** and matches nothing.
4. The padlock is **Include locked**: hover it to see what applies to you. While segments are selected, **In selection (N)** limits **Find**, **Find All**, **Replace** and **Replace all** to them, whatever the grid shows. If the selection is cleared, or the filter hides every selected row, while it is ticked, **Find** and **Replace all** refuse until you untick it; they never widen to the whole job.
5. **Find** jumps to the next match and **Find All** highlights every match in yellow. **Replace** replaces the selected match and moves on; it needs a match selected by **Find** first. **Replace all** replaces every match. These four work on the translations as plain text, so they are off, with a hint on hover, while the search looks only in the source or uses a regular expression.
6. A replacement is saved as a draft, so a replaced **Approved** segment becomes **Draft**. Inline tags stay in place. Locked segments are neither found nor replaced unless **Include locked** is ticked. Then **Find** lists them for everyone, but only owners and admins can replace text in them, and a replace unlocks them; for anyone else they are left as they are. Segments where the match runs across a tag, and segments someone else is editing, are also left as they are. The toast says how many and why, including replacements that would leave a segment empty and ones that could not be saved (try again).
7. Click the **✕** at the right-hand end of the strip, or press **Escape** in it, to close it. The **✕** inside a field only empties that field.
8. After **Replace all**, the toast carries **Undo** for 10 seconds. Afterwards, the strip shows **Undo last Replace all (N segments)** each time you open it. Undo puts back each changed segment's text and tags as a draft. A segment changed since, or locked since, is left as it is, and a segment someone else has open is skipped; the toast counts them. With several files open, a file you cannot edit now is named, and its segments stay in the Undo. Approvals and locks the replace removed do not come back. Only the last **Replace all** can be undone, and a page reload, leaving the editor, the next **Replace all** or using **Undo** removes it.

## Search the TM with concordance

1. Select a phrase in a source cell or in your translation, then press **Ctrl+K** (Cmd+K) or click **Concordance**. The dialog opens with the phrase already searched. Without a selection the box is empty.
2. Switch between **TM matches** and **Terminology**. Your phrase is marked in yellow in each result, on the side you search (see **Search in** below). A **Pending** chip after the TM name marks an entry confirmed in this project but not final yet, and a **Reversed** chip an entry of a TM in the reverse language pair, shown the other way round, as on a [TM match](#use-the-sidebar).
3. Click a result to insert its full target into the open segment, or select part of it first to insert only that part. Tick **Keep open** to keep the dialog open. A concordance insert is an ordinary edit: it is autosaved like typing and adds no percentage to **Match**.
4. Under the search field, **Search in** chooses the side to search: **Both** (the default), **Source** or **Target**. Only the searched side is highlighted. For a **Reversed** entry, **Source** means the project's source language.
5. Tick **Whole words**, next to **Search in**, to match only where your phrase stands as a word of its own, in any case: "chin" no longer finds "watching" or "machine". Only those words are highlighted. It is off by default. Both options apply to both tabs, re-run the current search when you change them, and stay as you set them until you leave the editor.
6. Drag the dialog by its title to push it off the text you are reading. It stays inside the window, and opens in the middle again next time.

## Comment on a segment

A comment starts a thread. The row's comment count and the comment filter count segments with an open thread; a segment whose threads are all resolved has neither.

1. Open a segment and find **Comments** in the sidebar.
2. Type in **Add a comment...** and click **Add**.
3. To comment on certain words, select them in the source or the translation and click **Comment on selection**, then write the comment. The thread quotes the words, and pointing at the thread marks them in the segment. When the words are edited away, the thread shows **Text changed**. The **✕** by the quote makes the next comment about the whole segment instead.
4. Click **Reply** under a thread to answer it.
5. Click **Resolve** when the matter is settled. The thread moves behind **Resolved (N)** at the foot of the list; click it to show them. **Reopen** brings a thread back, and so does a reply to it. Anyone who can open the segment can resolve and reopen.
6. Click the trash icon (**Delete comment**) to delete your own comments or comments written by **AI** (an AI review step can leave notes). When the first comment of a thread is deleted, its replies stay under **Comment deleted**.

To mention someone, type **@** in the comment box and pick a person working on the job, or a [vendor organization](/docs/guides/customers-and-vendors#work-as-a-vendor) that has accepted an open task of the job. They get a [notification and an email](/docs/guides/notifications#know-which-events-create-a-notification) whose link opens the editor at the comment: the **Resources** sidebar opens, scrolls to the comment and rings it.

A thread a member of a vendor organization starts is marked **Internal**: only that vendor's people read it until they share it with the client, with **Share** on the thread or the **Share with** checkbox under the new-comment box. Only the vendor's admins and project managers see those two controls. A linguist's reply in a thread the client reads is marked **Internal** and stays with the vendor, unless the client allows comments from linguists. See [Comment threads stay internal](/docs/guides/customers-and-vendors#comment-threads-stay-internal).

An AI comment shows **AI** as its author and is always written in English, whatever the languages of the job. The comment filter (speech-bubble pill) lists the segments that carry one. A comment is not added when the segment already has a live AI comment with exactly the same wording; after you delete one, the AI can make the same remark again.

## Bring back a reviewed file

**Update from file** in the editor header takes a bilingual XLIFF or a review file: the **Review file (Word)** or **Review file (Excel)** from the **Download** menu, a table that a reviewer without a translation tool edits in Word or Excel. After you pick the file, a preview shows what changes and what is skipped; apply it from there. For a review file you also choose the status the changed segments get. The reviewer's comments land in each segment's **Comments** as **Name (external review)**; point at the name to see who imported it.

## Check spelling

Misspelled words in the open segment get a red wavy underline. Words in the project dictionary are not flagged.

1. Click an underlined word. A **Spell check** panel shows the source, the flagged text, the reason, suggestion chips and an editable **Change to** field.
2. Under **Replace**, click **In this segment**, **In non-locked segments (N)** or **In all segments (N)**. The word is replaced only where it stands as a whole word.
3. Click **Ignore in this project** to add the word to the project dictionary. This needs the project manager, admin or owner role.
4. For a whole job, click **Spell check** in the toolbar. Choose **Non-locked segments** (selected when the dialog opens), **All segments (includes locked)**, **Matches current filter** or **Selected segments**, then **Check spelling**. The dialog walks through **Error 1 of N**. Click **Ignore once**, **Ignore all**, **Change** or **Change all**. **Ignore all** also adds the word to the project dictionary. After a change, the other errors in the same segment follow the corrected text; a fix whose word is no longer where the check found it is refused with the warning that the segment changed since the check. Drag the dialog by its title to uncover the segment behind it.

   ![The spell check dialog part-way through a job: the flagged word in its sentence, a suggestion to accept, and the Ignore once, Ignore all, Change and Change all buttons.](assets/spell-check-dialog.png)
5. A target language with no dictionary of its own is checked with the general language: for Spanish (US), the editor shows **No Spanish (US) dictionary. Spelling is checked with general Spanish.** as quiet text before **Spell check** and at the top of the dialog. A language with no spell check at all shows **Spell check is not available for Turkish.** in the same places, **Spell check** is off with that reason, and a run's done line reads **No segments were checked.** The note appears once the first segment you open has been checked.
6. Corrections are saved as drafts, so a corrected **Approved** segment becomes **Draft**. Locked segments are checked and changed only by **All segments (includes locked)** in the dialog and **In all segments** in the panel, which only owners and admins can choose; a corrected locked segment is unlocked, since a draft is never locked. Every other choice skips them.
7. After **Change all**, or **In non-locked segments** or **In all segments** in the panel, the toast carries **Undo** for 10 seconds. Afterwards, the dialog shows **Undo last Change all (N segments)** each time you open it, on the scope step, under the four buttons during the review, and when the run is done. A task you cannot edit shows no Undo. Undo works as [Undo of Replace all](#find-and-replace). The segment open when you used the panel keeps its fix. Only the last **Change all** can be undone, and the next one takes its place. A single **Change** cannot be undone this way and leaves the remembered **Change all** in place. If a review is in progress, the dialog then checks the segments that came back again and lists their errors, starting at the first.

## Run QA

Click **Run QA** to check the segments in the QA profile's scope (every segment unless the profile leaves some kinds out) for tag, number, placeable, terminology and punctuation problems. A segment with findings gets one dot in the last column, in the colour of its most severe open finding: red for an error, yellow for a warning, blue for information. When every finding on it is ignored, the dot is a hollow grey ring. Hover the dot to read all of the segment's findings, ignored ones included.

Findings from the last check are already there when you open the job, so you see the dots before you run anything. While open errors and warnings remain, the toolbar button reads **QA (3)** with the count; with none left it reads **Run QA**. After a run a toast reports **QA completed: N issue(s) found**, plus the number ignored if there are any and the number of segments the QA scope left out. See [QA profiles](/docs/guides/quality-assurance).

The arrow on the right of **Run QA** opens **Run QA on a custom scope** and **Download QA report** (only the first when your organization works Online only). **Run QA on a custom scope** opens a dialog that starts from the profile's scope: change which segments to check by lock, match origin and status, then click **Run QA**. The choice applies to this run only; the profile keeps its scope. Findings on segments left out are hidden, not deleted, and show again after a run in the profile's scope. Confirming a segment still runs every check, whatever the scope.

**Download QA report** saves the open segment, runs QA on the segments in the QA profile's scope and downloads the findings as one HTML page; in the multi-file editor the page covers every open file. **Run QA** and its arrow are off, with the reason on hover, while the project has no QA profile. What the page contains is described in [Export a QA report](/docs/guides/quality-assurance#export-a-qa-report).

## Ignore a QA finding

1. Open the segment and find the finding in the sidebar's **QA findings** section.
2. Click **Ignore**. The finding stays listed, greyed out, with **Ignored by …** and the date. The row's dot takes the colour of the next most severe open finding, or becomes a hollow grey ring when none is left.
3. An ignored finding does not block confirming the segment, is not counted in **QA (N)**, and counts as no issue for the QA filter pills. The **Ignored** pill lists the segments that carry one.
4. To bring it back, click **Un-ignore** on the same entry.

Anyone who can edit the segment can ignore and un-ignore. For when an ignore survives an edit and when it comes back as a new finding, see [Ignore a false positive](/docs/guides/quality-assurance#ignore-a-false-positive).

## Lock and unlock segments

Locking marks a translation as final. Project managers, admins and owners can lock; anyone who can edit the segment can unlock it. A project manager cannot lock a segment [someone else is editing](#when-someone-else-is-editing-a-segment); owners and admins can.

1. Select one or more translated segments and click **Lock** in the [selection bar](#select-several-segments-and-act-on-them). Each one becomes **Approved** and read-only, and shows a padlock in the last column. The approval counts as a confirm: it is written to the translation memory under your name, as a pending entry like a confirm. An **Auto-approved** segment, or one that was auto-approved in an earlier step or before an **Unconfirm** and that nobody has edited since, stays **Auto-approved**. An empty segment cannot be locked; the selection bar skips it.
2. Nothing changes a locked segment: not typing, pre-translation or copying to repetitions. The exceptions: [find and replace](#find-and-replace) with **Include locked** and [spell check](#check-spelling)'s option to include locked segments, which only owners and admins can use and which unlock the segments they change; and **Update from file** with an XLIFF that gives the segment a status without a lock, unless you keep it locked in the preview: the import unlocks the segment and applies the file's text and status ([how](/docs/reference/file-formats#status-in-a-bilingual-xliff)). A locked segment keeps its status when the job moves to the next workflow step, or back with **Reject**.
3. To change a locked segment, click its padlock. It stays **Approved** until you edit it. If the task is not yours to edit, the padlock only marks the segment as locked.
4. A bilingual file can bring a segment in locked but not confirmed. It is read-only, and the AI step and **Approve all and complete** skip it. Click its padlock to unlock it, then confirm it.

## When someone else is editing a segment

Opening a segment you may edit holds it for you, so nobody else can change it while you work. Anyone else who opens it sees **Name is editing this segment** above the editor and a small person-with-pen icon in the row's **#** cell; point at the icon to read the same text. For them the segment is read-only: they can still read it, its matches and its comments.

1. Your hold moves with you to the next segment. It ends when you close the segment, leave the editor or close the browser tab. After 5 minutes without typing or clicking, the editor closes your segment. If a tab crashes, its segment frees after about 90 seconds and shows as free to others within another 30 seconds.
2. A segment shows as held in every other editor of the job as soon as someone opens it, and as free as soon as they move on. Anyone who has it open then sees the saved text and can edit.
3. Your own hold never blocks you: your other browser tab, the [AI assistant](/docs/guides/ai-assistant), access keys, and any **Apply TM**, **Apply MT** or **Clear** you start act as you.
4. A save the server refuses shows **Name is editing this segment. Try again when they have moved on.**
5. Bulk actions leave such segments alone and say how many. The selection bar's toast reads, for example, **Confirmed 7 segments · 2 being edited by someone else**; find and replace adds **N being edited by someone else**; copying a confirm to identical segments warns **N repetitions were skipped because someone else is editing them.** Spell-check corrections, **Apply TM** and **Apply MT** in the editor, **Clear** on a whole job or project, and **Update from file** each warn **N segments were skipped because someone else is editing them.** **Clear translation** on a selection skips them too, and so does **Lock** for project managers. **Approve all and complete** approves the rest and does not complete the step (see [Complete the step](#complete-the-step)).

## Resolve a conflict with another user

A segment someone else is editing is read-only for you, so a clash is rare. It can still happen when the same person saves from another tab or from outside the editor, or when a hold ran out meanwhile. If somebody else saves the same segment before you, an amber banner appears: **Name saved a different version** (or **Saved from another tab or session** when it was you). It shows **Their translation** and **My edit**. Click **Use theirs (discard mine)** or **Use mine (overwrite theirs)**.

A newer version of the open segment never replaces typing you have not saved. The banner appears when you save.

## Stop a running job

While a pre-translation run (**Apply TM** or **Apply MT**) or an automated quality step is live, **Stop** in the toolbar is the only pipeline action you can click. Everything done so far is kept, a note replaces the badge, and the grid becomes editable again. Project managers, admins, owners and the linguist assigned to the job can stop a run.

For what the note says and how to resume, see [Stop a running pipeline run](/docs/guides/workflows-and-tasks#stop-a-running-pipeline-run).

## Read the task controls

The end of the breadcrumb line, before **Download**, shows the state of the job's current task and what you can do with it. A job without a workflow shows nothing there and is always editable. A workflow step can be limited to some target languages; the job has a task only for the steps that run for its language, and "first step" and "final step" on this page mean the first and last of those.

- **← Reject** and **Complete step →** (or **Complete final step ✓**): the task is in progress. **← Reject** is not shown on the first step. An AI step (quality estimation and automatic post-editing) and a **Pre-translation** step have nobody assigned, carry no due-date pill, and complete themselves. A **Pre-translation** step completes when the file's pre-translation finishes, and nothing can be edited while it runs. If the MT router has no engine for the job's language, the step stays open — see [Pre-translate only](/docs/guides/workflows-and-tasks#pre-translate-only-with-no-linguist).
- **Completed** and **Edit a segment to reopen this task.**: what owners, admins and project managers see once the task is completed, and a customer on a file they sent through the [translation portal](/docs/guides/translation-portal#correct-a-file-in-the-editor). The first change you save reopens it — see [Reopen a completed task](/docs/guides/tasks#reopen-a-completed-task).
- **Completed** and **Read-only**: what everyone else sees.
- A customer whose portal project runs a workflow can edit only once the team has finished it. While someone else works the current task, a save is refused with **Your request is still being worked on. You can correct it once it is finished.**
- **Re-run** and **Complete step →**, with the error message in a row under the toolbar: the job's pre-translation or AI step failed, and nobody can edit until it is re-run or the step is completed — see [Recover from a failed run](/docs/guides/workflows-and-tasks#recover-from-a-failed-run). When the AI check of a **Hybrid** step failed, owners, admins and project managers also see **Skip AI step** in the error row: the error clears and the step stays in progress, so the translation is worked without the AI check.
- **Last AI run**: a grey chip beside the toolbar buttons while an AI or Hybrid step is in progress, once the step has run, for example **17 sent · 112 skipped**. Click it to read why the others were left out. It stays until the next run. The reasons: [What a run sent and what it left out](/docs/concepts/quality-estimation#what-a-run-sent-and-what-it-left-out).
- **Not started**: the workflow has not begun, so nothing can be edited yet.
- **Archived**: the project is archived, so it is read-only for everyone, whatever the task's state, and no task action is shown. Point at the chip to read **Archived — read-only until the project is unarchived**. A save, confirm, comment, QA ignore, **Apply TM** or **Apply MT**, **Find & replace** or any other change is refused with **This project is archived and read-only. Unarchive it to make changes.** Reading, **Download**, the **Document preview**, **Download QA report**, **Spell check** and letting go of a segment you hold still work.

When a later step sent the job back, a red row headed **Sent back from** and the step's name gives the reason. While the task is in progress, a blue chip beside the toolbar buttons, such as **Comment from Translation**, holds the note left when that step was completed — see [Complete a step](/docs/guides/tasks#complete-a-step). It opens by itself the first time you open the task; after that, click it to read the note again. A vendor's linguist whose task was sent back reads in the same red row the comment their admin or project manager passed on, never the client's reason. Click the red row's heading to hide or show its text; it is shown again each time you open the editor.

While the task cannot be edited, nothing in the editor changes text. You cannot type, insert a memory match, the MT suggestion, a term or a concordance result (**Ctrl+1** to **Ctrl+5** included), or correct spelling: the **Spell check** dialog offers only **Ignore once** and **Ignore all**, and the **Find and replace** strip has no **Replace** field and no **Replace** or **Replace all** buttons. **Pre-translate** and **Clear** are hidden. If the task changes while you work, for example someone completes it, your next save is refused with a message saying why, and the controls show the new state.

## Work on your part of a split task

When a manager has split the current task into parts, each with its own linguist, a linguist who holds a part sees the whole file, but only the rows of their open parts take edits. The other rows are read-only and show a lock next to their number; open one and a chip says why: **This segment isn't in your part of the split.** or **You completed your part. A manager can reopen it.** Owners, admins and project managers edit every row. Anyone else who opens the file while its task is split, without a part of it, sees a **Read-only** chip in the header and edits nothing. A manager splits the task: see [Split a task between linguists](/docs/guides/tasks#split-a-task-between-linguists).

1. The header shows a chip such as **Your part: segments 1–20** (**Your parts: …** when you hold several) and **Complete part →**, in place of **Complete step →**. Point at the chip for the reminder.
2. Click **Complete part →** when your segments are done. A dialog asks first and says how many segments of your part are not confirmed yet; click **Complete part** to go ahead. The editor then goes back to your **Tasks** page, and your part is read-only until a manager reopens it. When the last part of the task is completed, the step completes and the job moves on. If every part is completed but the step did not move on, **Finish the step →** tries again.
3. Bulk actions leave the rows outside your parts alone and count them in the message: **Confirm**, **Clear** and **Unlock** on the selection bar, find and replace, and copying a confirm to identical segments. Splitting or joining a segment outside your parts, or across the border of a part, is refused.
4. **Apply TM**, **Apply MT**, **Update from file** and **Clear** for the whole job work on the whole file, so only a manager runs them while the task is split.

## Work on your task of a view

When a manager has made a [view](/docs/guides/tasks#share-segments-between-linguists-by-filter-view), each created task is one row in your **Tasks** list. Click the task's row: the editor is the [multi-file editor](#work-on-several-files-in-one-editor), but it lists only the segments of that task, grouped by file, and only the files that hold one. Counts, filters, find and replace, QA and **Complete task** work on those segments only.

1. The header shows a chip such as **Your task:** followed by the name of the task you opened, and **Complete task →** in place of **Complete step**. A manager who holds a task of the view gets the same. A linguist with no task in the view sees a **Read-only** chip.
2. Click **Complete task →** when your segments are done. A dialog asks first and says how many segments of that task are not confirmed yet; click **Complete task** to go ahead. The editor then goes back to your **Tasks** page, and the task is read-only until a manager reopens it. A toast says that once every task of the view is done, its files move on to their next step, which happens in the background.
3. Opened without a task, the editor lists the segments of all your open tasks of the view. If you hold several, **Complete task →** is off with the hint **Open a task from the Tasks list**.
4. **Apply TM**, **Apply MT**, **Update from file** and **Clear** for the whole file are for a manager.

A joined file opened on its own is read-only for a linguist, with a **Read-only** chip pointing to the **Tasks** list. **Complete step** is off for a manager on it and on the files in the multi-file editor, with the reason on hover.

While a view is being created, is being cancelled, or could not be created, its segments take no edits and say why, such as **The view is being cancelled. Its rows take edits once it is gone.** Once the cancel is done, an editor open on its files reloads and shows the text as it was before the view. On an archived project, **Complete task →** is off.

## Complete the step

1. Click **Complete step →** (or **Complete final step ✓**). A dialog opens.
2. If segments are left unapproved, it says what is left, for example **There are 3 drafts and 2 untranslated segments.** Locked segments that are not confirmed are counted as **locked unconfirmed segments**. Drafts are all segments with a translation that is not approved yet, pretranslated ones included.
3. Optionally write a **Comment for next assignee** (the final step has no comment box). Then choose:
   - **Approve all and complete** confirms every draft like Ctrl+Enter — each goes to the translation memory — and then completes the step. Untranslated segments cannot be approved and stay as they are. If a QA error or a tag the source does not have blocks a segment, or someone else is editing one, the others are approved, the step is not completed, and the dialog lists the segment numbers: the ones to fix, and the ones to try again when they are free.
   - **Complete step** completes the step and leaves the segments as they are.

   The final step marks the job completed and saves human-approved segments to the translation memory as confirmed entries, replacing this project's pending ones. Every project gets them from then on.

   In a vendor organization the **Complete step** dialog differs: a linguist is told that admins and project managers review and deliver the task, and cannot reopen it unless it is sent back; an admin or project manager chooses **Deliver to** the client or **Mark ready to deliver**. The comment box reads **Comment for your organization** on a hand-in, and **Comment for** the client's name on a delivery; the client gets only the comment written there, which starts as the linguist's hand-in comment when the task was handed in. A delivery also offers to share the vendor's open internal comment threads of the job with the client ([Comment on a segment](#comment-on-a-segment)). See [Work as a vendor](/docs/guides/customers-and-vendors#work-as-a-vendor).
4. To send the job back, click **← Reject** and give a reason. The previous assignee sees **Sent back from …** with your reason.

A customer who completes the step returns to the Portal page; see [Correct a file in the editor](/docs/guides/translation-portal#correct-a-file-in-the-editor).

Completing a step makes the next one the current task; after the final step the controls read **Completed** — see [Read the task controls](#read-the-task-controls). While an AI step runs or waits in the queue, a waiting screen replaces the grid; when it finishes, the job moves to the next step on its own and the grid loads again. See [Workflows](/docs/guides/workflows-and-tasks).

## Save to the translation memory without completing

Owners, admins and project managers get **Save to TM** in the toolbar, in any workflow step and on a completed job; it is hidden while a pre-translation run is going. The step stays where it is. What it saves and the options are in [Save to TM without completing](/docs/guides/translation-memory#save-to-tm-without-completing).
