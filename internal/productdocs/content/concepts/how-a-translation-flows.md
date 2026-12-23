---
title: "How a translation flows"
summary: "From upload to delivery: segments, jobs, pre-translation, editing, review and export."
order: 10
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - internal/pipeline/**
  - internal/job/**
  - internal/taskedit/**
  - internal/parser/**
  - internal/file/import_status.go
  - internal/translation/**
  - internal/analysis/**
  - internal/inlinetag/**
  - internal/hold/**
  - internal/stepdef/stepdef.go
  - internal/systemworkflow/systemworkflow.go
  - web/src/components/workflow/WorkflowModeToggle.tsx
  - docs/architecture.md
  - web/src/components/project/BulkJobActionsBar.tsx
  - web/src/components/JobPipelineActions.tsx
  - web/src/components/TaskControls.tsx
related:
  - getting-started/first-project
  - concepts/tm-matching
  - concepts/analysis-bands
  - concepts/quality-estimation
  - guides/ai-engines-and-prompts
  - guides/workflows-and-tasks
  - guides/translation-memory
  - reference/segment-statuses
screenshots:
  - project-files.png
  - project-analysis.png
---
## Stage 1: The file becomes segments

On upload, OpenLoc extracts only the translatable text: a Word document's paragraphs, an XLIFF file's translation units, a JSON file's string values, an Excel sheet's text cells. Layout and code stay behind and are put back at the end.

Each string also keeps what the file says about it, such as its key, the developer's notes and the comments in a Word, Excel or PowerPoint file; the editor shows them in the **Context** section of the **Resources** sidebar, and a row that has a note carries a note chip. [Supported file formats](/docs/reference/file-formats#context-from-the-file) lists what each format gives.

For HTML, Excel, JSON, PO/POT, plain text, generic XML, SVG, MadCap Flare and InDesign, a [file configuration](/docs/guides/filter-profiles) sets what counts as translatable. For InDesign it can leave out text placed only on parent pages, which stays in the source language in the translated file. For JSON, PO/POT, plain text, Excel, Markdown, MDX, SVG and Regex text it can also list tag patterns: text that matches, such as `{{ name }}`, becomes a tag chip, stays out of word counts and TM lookups, and the export writes the source's text back in its place.

A UTF-8 text file in a format OpenLoc has no reader for can be read by a **Regex text** file configuration: its patterns, which have named groups `source`, `target` and `key`, pick out the text to translate, and a file reaches the configuration through its extra file endings. See [Regex text](/docs/guides/filter-profiles#regex-text).

A bilingual file (SDLXLIFF, XLIFF 1.2 or 2.x, memoQ or Phrase XLIFF) also brings its targets, and a re-imported XLIFF does too. Each target keeps what the file says about it (in a re-import, the confirmation and lock only when an owner, admin or project manager imports): confirmed targets arrive **Approved**, the rest as **Pretranslated** (as **Draft** after a re-import); the **Match** chip shows the file's TM percentage or MT origin, and for an SDLXLIFF target a translator changed after such a fill, that fill's match marked as edited; a locked target arrives locked. A confirmation that comes from a file never goes to the translation memory, as no one confirmed it in OpenLoc. A target can arrive locked but unconfirmed, such as a Trados pre-translated match. It is read-only, and the AI step and **Approve all** skip it until someone unlocks it.

In these XLIFF files a segment made only of tags is imported too, and the later stages leave it out: see [Segments with only tags](/docs/reference/file-formats#segments-with-only-tags).

Inline formatting (bold, a link, a placeholder) appears in the editor as a tag chip that can be moved but not broken.

## Stage 2: One job per target language

A project has one source language and one or more target languages. Each uploaded file creates one **job** per target language. A file in a project with German, French and Spanish gives three jobs.

![The Files tab with one row per file](assets/project-files.png)

Jobs are independent. Each has its own progress, status, workflow steps, assignees and download, so each language can go to a different person and finish at its own pace.

## Stage 3: Pre-translation

Pre-translation fills segments before a human sees them. It runs in a fixed order:

1. **Translation memory, exact matches.** A true 100% or 101% match is confirmed automatically when the job's current step approves that type (or locks it, which confirms and locks it), because a human already approved that exact sentence; this includes a **Pending** entry from this project (see [Stage 8](#stage-8-confirmed-translations-go-to-memory)). The built-in **Pre-translation** step and the first step of a default workflow approve both types; see [step scope](#stage-7-workflow-steps). A match from another regional variant of the language is filled in but not confirmed.
2. **Translation memory, fuzzy matches.** A similar enough entry is filled in and marked **Pretranslated** so a person checks it. The project's fuzzy threshold (75% by default) decides what counts as similar enough. A match that differs only in [placeables or terms](/docs/concepts/tm-matching#placeables-in-a-match) takes the segment's values.
3. **Machine translation.** Segments still empty go to the engine the project's MT router picks for the target language and come back as **Pretranslated**. Inline tags travel with the text, so the engine places each tag where the target sentence needs it instead of copying the source order. If the engine returns only tags for a segment that has text, the segment stays untranslated.

![Pre-translation runs in three passes: exact memory matches are confirmed for you, fuzzy matches and machine translation are left at Pretranslated for a person to check, and no pass overwrites what an earlier one filled.](assets/pretranslation-order.svg)

With several memories, the **TM lookup order** setting decides whether every memory is searched for exact matches before any fuzzy search, or each memory gets both searches before the next one; see [Several memories](/docs/concepts/tm-matching#several-memories).

Machine translation only fills what memory cannot, and never overwrites an existing translation. No pass writes to a locked segment.

Two checkboxes, **Apply translation memory on start or upload** at the top of the **Translation memory** card and **Fill in machine translation on start or upload** at the top of the **Machine translation** card, decide whether these run. While the job is on its first step (the first one that runs for its language), they can also run later with **Pre-translate** (**Apply TM** or **Apply MT**): a manager from the selection bar on the project's **Tasks** tab, and a manager or the linguist assigned to the job from the editor toolbar, or on just the segments selected in the editor.

From the selection bar, **Apply TM** and **Apply MT** queue one run per selected job and a toast says how many were queued; the jobs then run on their own. As with the editor buttons, a job that is running or past its first step is skipped. **Apply TM** leaves the **Pre-translation** step open, **Apply MT** completes it, and neither starts the AI step. **Apply MT** is greyed out in the selection bar until the project has an MT router. A job whose project has no TM or MT engine for its language pair fails, with the reason on the job's row.

Some runs [wait in the queue](/docs/guides/workflows-and-tasks#runs-that-wait-in-the-queue) first and start by themselves.

A run does not have to finish. While pre-translation is working on a job, a manager or the linguist assigned to the job can click **Stop**. Everything already filled in stays, and running **Apply TM** or **Apply MT** again continues from there, because neither touches a segment that already has a translation. See [Stop a running pipeline run](/docs/guides/workflows-and-tasks#stop-a-running-pipeline-run).

Before the fuzzy search, pre-translation waits for recent memory changes, such as a TMX import, to become searchable, and if the memory cannot be searched the run fails and is retried rather than going on as if there were no match: see [When new entries become searchable](/docs/guides/translation-memory#when-new-entries-become-searchable).

If pre-translation fails, the task takes no edits until it is re-run or the step is completed — see [Recover from a failed run](/docs/guides/workflows-and-tasks#recover-from-a-failed-run).

## Stage 4: Analysis

Now that the segments are filled, an analysis can count them. It sorts the words of a job into **bands** — Repetitions, 101%, 100%, the fuzzy bands (85–99% and 65–84% unless your organization or project sets others) and New — by how much the translation memory helped.

![An analysis with its bands](assets/project-analysis.png)

The analysis also reports how many words in each band were approved automatically. See [Analysis bands](/docs/concepts/analysis-bands) for what each band holds.

A saved analysis also keeps the [analysis band](/docs/concepts/analysis-bands) weights it ran with and shows each band's **Weighted words**.

A saved analysis also records, for each AI or hybrid step of the workflow, the words that step sends to the AI, confirmed segments included when the step scores or rewrites them.

The analysis measures what pre-translation produced, so it cannot run before it. An analysis started too early is refused with a message naming the jobs that are not ready yet.

## Stage 5: Quality estimation and automatic post-editing

A **Hybrid** or **AI** workflow step points at an **AI router**, which picks the QE+APE engine for each job by its target language — from any connected provider that reviews translations. A router with no rule for that language and no default engine leaves the job unchecked; see [AI routers](/docs/guides/ai-engines-and-prompts#send-each-language-to-the-right-engine-with-an-ai-router). When a job reaches that step, the check looks at the segments the step's **In scope** setting takes, by default the **Pretranslated** ones, and either approves it as it is, rewrites it, or leaves it for a human. Good translations, and rewrites the check is confident in, become **Auto-approved**; the rest wait as **Draft**. [Quality estimation](/docs/concepts/quality-estimation#the-four-outcomes) sets out the four outcomes in full.

An AI or Hybrid step skips **Approved** and **Auto-approved** segments unless its scope's [Approved segments](/docs/guides/workflows-and-tasks#set-a-steps-scope) choice scores or rewrites them.

A step whose prompt is **Comment only** works differently: it reads every segment with text, a person's included, and only adds AI comments, changing nothing. See [Choose what the model sends back](/docs/guides/ai-engines-and-prompts#choose-what-the-model-sends-back).

The check sees a segment's inline tags as the same chips the editor shows, so it also judges where each tag sits, and a rewrite arrives with its tags in place. If it returns a tag that does not match the source, the segment gets a comment naming it, so a person can put the tags right.

Why a separate status called **Auto-approved**? A machine's approval and a person's approval are not the same thing. Keeping them apart shows at a glance which segments a human has seen, and keeps machine output out of your translation memory — see [Why auto-approved text never enters the translation memory](/docs/concepts/quality-estimation#why-auto-approved-text-never-enters-the-translation-memory).

Each run reports how many segments it sent to the AI and why it left the others out: see [What a run sent and what it left out](/docs/concepts/quality-estimation#what-a-run-sent-and-what-it-left-out).

While the check works on a step, the task is locked and opens as soon as it finishes; a failed check leaves the task in error — see [When the run fails](/docs/concepts/quality-estimation#when-the-run-fails). **Stop** works here too: the verdicts already written stay, and **Re-run AI step** reviews the rest.

## Stage 6: Human editing

A linguist opens the task and sees every segment with one of five statuses: **Untranslated**, **Pretranslated**, **Draft** (a person typed but has not confirmed), **Auto-approved** and **Approved** (confirmed by a person).

Typing saves the segment as a **Draft** right away. **Ctrl+Enter** (Cmd+Enter on a Mac) confirms it as **Approved**. Editing an **Approved** or **Auto-approved** segment moves it back to **Draft**, because the text no longer matches what was approved. **Unconfirm** takes a confirmation back and changes nothing else ([how](/docs/guides/cat-editor#confirm-a-segment)).

A TM match or MT suggestion inserted from the **Resources** panel is saved as a **Draft** and keeps its origin in **Match**, as after pre-translation, and an exact TM match is then approved; see [Origins and other marks](/docs/reference/segment-statuses#origins-and-other-marks).

When a person changes the text of a segment that has a match, the **Match** chip turns to an outline ([edited matches](/docs/reference/segment-statuses#origins-and-other-marks)).

Selected segments can also be confirmed together from the editor's selection bar; see [Select several segments](/docs/guides/cat-editor#select-several-segments-and-act-on-them) for what it leaves out.

The import segmentation is not final. In the editor, a manager or the linguist assigned to the job can split a segment at the cursor (Alt+Shift+T) or join it with the next (Alt+Shift+J, or **Join** on the selection bar). A join covers the pieces of a split, or the sentences of one paragraph. In a Word or PDF file it can also join neighbour paragraphs, for a sentence a scan broke over several ([which paragraphs join](/docs/guides/cat-editor#split-and-join-segments)). A split or join changes only that job: the file's other target languages keep the import segmentation. Segment numbers stay as imported (a split piece is "3.1"; a join keeps the first number). After a split, the target stays on the first piece, the second starts empty, and both need review. A join puts the targets together in order, with no space added next to a letter of a script written without spaces (Chinese, Japanese, Thai), and the comments and history of the removed rows move to the kept one, labelled "From segment N". An existing analysis is not re-run.

Only confirmed segments count as done and feed the memory. See [Segment statuses](/docs/reference/segment-statuses).

One person edits a segment at a time: a segment someone else has open is read-only for you, and bulk actions skip it ([how it works](/docs/guides/cat-editor#when-someone-else-is-editing-a-segment)).

## Stage 7: Workflow steps

A job moves through the steps defined in the project, for example **Translation** then **Review**. A step can be set to run for only some target languages, so a job's steps can be fewer than the project's, in the same order; see [Workflows and tasks](/docs/guides/workflows-and-tasks). Each step has a type — **Human**, **Hybrid** or **AI** — or is the built-in **Pre-translation** step. A Human or Hybrid step has an optional assignee and an optional deadline; an AI or Pre-translation step runs by itself and has neither. The assignee of the current step sees the job on their **Tasks** page. The assignee can also be a vendor organization: the task waits in the vendor's queue until the vendor accepts it, declines it back to you, or proposes another deadline for you to approve. After it accepts, the vendor gives the task to one of its people, who works it in your editor as a linguist. When that person completes it, the task waits as **Ready to deliver** until the vendor's admins or project managers deliver it to you or send it back. A step's default assignee can be a vendor, so new and advancing tasks of that step go to it. See [Work as a vendor](/docs/guides/customers-and-vendors#work-as-a-vendor). Not everyone may take every task: a linguist works only in their language pairs, and an owner or admin can limit a person or a vendor organization to some steps and domains ([how](/docs/guides/customers-and-vendors)). The **Assign** menu greys out who may not take a task, with the reason, and a default assignee who may not take a job's task is skipped, as if the step had no default.

Each step also has a **Scope**: which segments its AI run takes, and which it approves or locks when it starts ([how](/docs/guides/workflows-and-tasks#set-a-steps-scope)). A first step approves ICE and 100% matches by default, which is why those arrive confirmed after pre-translation.

Choosing **Raw MT/AI**, not **Workflow**, on the **Workflow** card when a project is set up or in a template gives each job that single Pre-translation step, with machine translation always on. Its work is Stage 3: the task takes no edits while pre-translation runs, and when it finishes the step and the job complete themselves, with no person involved — unless the MT router has no engine for the job's language (see [Pre-translate only](/docs/guides/workflows-and-tasks#pre-translate-only-with-no-linguist)).

A step's task can also be split into parts, each a range of the file's segments with its own linguist, who edits only inside their part; the step completes when the last part is completed. The file stays one job, with one export and one shared memory. See [Tasks](/docs/guides/tasks#split-a-task-between-linguists).

A manager can also join the tasks of one target language and one step in a [**view**](/docs/guides/tasks#share-segments-between-linguists-by-filter-view), which shares their segments out into new tasks by filter: repetitions, a TM match range, and the rest. Each new task has its own linguist and due date, and the joined tasks open read-only, cannot be assigned, and complete by themselves, all together, once every new task is completed. A linguist edits only the rows of their own task, in the multi-file editor, and finishes with **Complete task**.

When done, the assignee clicks **Complete step**. If segments are still unconfirmed, a dialog says how many, and counts locked unconfirmed segments separately; the person can go back, approve them all and continue, or continue as they are. OpenLoc warns but does not block, because partial deliveries are sometimes intended. A reviewer can instead click **Reject** with a reason, and the job returns to the previous step with that reason shown in the editor.

A completed job can still be corrected: an owner, admin or project manager who edits one of its segments, or a customer on a file they sent through the [translation portal](/docs/guides/translation-portal#correct-a-file-in-the-editor) once the team has finished it (the editor refuses while someone else works its task), [reopens its last step](/docs/guides/tasks#reopen-a-completed-task), and completing it again repeats the memory write of Stage 8 with the corrected text.

A manager can archive a published project. Its jobs stop where they are: the editor refuses every change, no task moves or completes by itself, and its tasks leave the **Tasks** page and show an **Archived** chip in the editor. Unarchiving gives the project back the status it had.

## Stage 8: Confirmed translations go to memory

A segment a person confirms, in any workflow step, is saved at once to the project's write-mode translation memories as a **Pending** entry. Only that project is offered it: pre-translation, the match panel and concordance use it and mark it **Pending**, and an exact **Pending** match is approved like a confirmed one. Other projects do not see it.

Completing the job makes the text final. Every **Approved** segment of the last step is written to the write memories again as a confirmed entry that every project can match, and the project's **Pending** entry for the same sentence is removed; **Auto-approved** segments, confirmations imported from a file and approvals a step's scope made when it started stay out, and a [segment with only tags](/docs/reference/file-formats#segments-with-only-tags) is never saved, pending or confirmed. If a translation cannot be saved to every write memory, completing the job fails and the job stays open, so completing it again retries the write. A segment no memory can ever store, such as one too long to index, is skipped instead. When the project is completed, any **Pending** entries it still has are deleted.

An owner, admin or project manager can also write to memory without completing anything, with [Save to TM](/docs/guides/translation-memory#save-to-tm-without-completing) on a task or a file.

## Stage 9: Export

**Translated file** rebuilds the original document with the translations in place: same Word layout, same JSON keys, same XLIFF structure — the formatting set aside at Stage 1 comes back exactly as it was. **Bilingual XLIFF** exports every segment with source and target for use in another tool. **Bilingual SDLXLIFF** is the same for Trados, with each segment's status, lock and match ([Bilingual SDLXLIFF for Trados](/docs/reference/file-formats#bilingual-sdlxliff-for-trados)). **Source file** returns the upload unchanged.

A **Bilingual XLIFF** also carries each segment's status, which other tools read without locking **Approved** and **Auto-approved** segments, and the status comes back when the file is uploaded or brought in with **Update from file**; see [Status in a bilingual XLIFF](/docs/reference/file-formats#status-in-a-bilingual-xliff).

**Review file (Word)** exports a bilingual Word table, and **Review file (Excel)** a workbook with the same columns, for a reviewer without a CAT tool. **Update from file** reads the edited review file back, like an XLIFF, in a dry run that shows a preview first ([how](/docs/guides/projects-and-files#update-a-task-from-an-edited-file)). For a review file it asks whether changed segments become **Draft** or **Confirmed**, and for the reviewer's name. Text confirmed from a review file reaches the translation memory when a person confirms it in the editor or a manager runs **Save to TM**, as with any confirmation that comes from a file.

When a file cannot be rebuilt, **Translated file** stops with a message that says what to do instead. A PDF has no translated version, and an Excel workbook whose row 1 has language codes but no column for the job's language cannot be filled in; see [What you download](/docs/reference/file-formats#what-you-download).
