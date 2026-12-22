---
title: "Projects"
summary: "Create projects, upload files, assign and track tasks, run word-count analyses and download translations."
order: 10
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - internal/machineonly/**
  - web/src/lib/vendor-answer.ts
  - internal/projectarchive/**
  - web/src/hooks/useSetProjectArchived.ts
  - web/src/pages/ProjectList.tsx
  - web/src/components/project/ProjectTrashList.tsx
  - internal/project/trash.go
  - web/src/pages/CATEditor.tsx
  - web/src/components/editor/**
  - web/src/lib/editor-link.ts
  - web/src/pages/ProjectCreate.tsx
  - web/src/pages/ProjectDetail.tsx
  - web/src/lib/task-matrix.ts
  - web/src/lib/current-task.ts
  - web/src/lib/file-readiness.ts
  - web/src/hooks/useProjectCreateSettings.ts
  - web/src/hooks/useProjectDraft.ts
  - web/src/components/list/FilterChip.tsx
  - web/src/components/list/CreatedByFilterChip.tsx
  - web/src/components/list/MoreFilters.tsx
  - web/src/hooks/useUploadQueue.ts
  - web/src/lib/xlsx-columns.ts
  - web/src/components/project/**
  - web/src/components/ClearTranslationsDialog.tsx
  - web/src/components/SaveToTMDialog.tsx
  - internal/pipeline/tm_save.go
  - web/src/hooks/useClearTranslations.ts
  - web/src/components/SettingsEditor.tsx
  - web/src/components/settings/TMProfilePicker.tsx
  - web/src/components/workflow/WorkflowTab.tsx
  - web/src/components/workflow/WorkflowDeadlines.tsx
  - web/src/components/workflow/WorkflowPicker.tsx
  - web/src/components/workflow/WorkflowFormDialog.tsx
  - web/src/components/workflow/WorkflowStepChips.tsx
  - web/src/components/ui/deadline-picker.tsx
  - web/src/components/workflow/WorkflowModeToggle.tsx
  - web/src/components/workflow/RawMTPane.tsx
  - web/src/components/ProjectAnalysesTab.tsx
  - web/src/components/AnalysisBreakdown.tsx
  - web/src/components/AnalysisFullTable.tsx
  - web/src/components/AnalysisCountText.tsx
  - web/src/components/AnalysisFullView.tsx
  - web/src/lib/analysis-filters.ts
  - web/src/components/NewAnalysisModal.tsx
  - web/src/components/AnalysisExportMenu.tsx
  - web/src/components/org/AnalysisBands.tsx
  - web/src/pages/org/OrgSettingsPage.tsx
  - internal/analysis/**
  - web/src/components/ProjectSettingsTab.tsx
  - internal/project/**
  - internal/label/**
  - internal/file/**
  - internal/parser/**
  - internal/projectevents/**
  - internal/pipeline/outcome.go
  - internal/pipeline/export_events.go
  - internal/pipeline/handler_download.go
  - internal/flarepkg/**
  - web/src/lib/flare-package.ts
  - web/src/api/flare-packages.ts
  - internal/taskedit/**
  - internal/assignlimit/**
limitations:
  - draft-cleanup
  - flare-project-download-size
related:
  - getting-started/first-project
  - guides/workflows-and-tasks
  - guides/cat-editor
  - guides/templates
  - reference/file-formats
  - reference/roles-and-permissions
  - concepts/analysis-bands
  - reference/settings
screenshots:
  - project-create.png
  - project-files.png
  - project-analysis.png
---

A project holds everything for one translation order: the languages, the files, the translation memories and MT router to use, the workflow steps, and the people. Each uploaded file becomes one job per target language, and each job has one task per workflow step that runs for its language.

## Create a project

1. Open **Projects** in the left menu and click **New project**.
2. Choose **From template** or **From scratch**. The form appears once you have chosen. Starting from a template — or from another project — also puts a line at the top saying where the settings came from. **From template** opens a **Choose a template** dialog; click a template and the form fills with its project name, languages, domain, customer, workflow and settings. The line then reads **Using template …**. Once the form has saved a draft, a red **Discard** button appears at the top right, next to the **Draft** badge. It throws the draft away: it asks you to confirm, then the form empties, any files you had already uploaded into it go with it, and the two options come back so you can pick another template. See [Start a project from a template](/docs/guides/templates#start-a-project-from-a-template).
3. In the first block, fill in the basics:
   - **Project name** (required) and **Deadline (optional)**, side by side. The deadline opens a calendar with a time field and a time zone selector — see [Set deadlines](/docs/guides/workflows-and-tasks#set-deadlines).
   - **Source language** and **Target languages** (required, one or more targets)
   - Under **Labels**: **Customer** and **Domain**, each a pick from the values your organization has defined
   - **Add label** adds one of your organisation's own labels — a name such as "Country" with a fixed list of values, of which a project takes one. Labels classify projects; they change nothing about how the files are translated.
   - **Manage labels**, at the right of the group, opens a dialog to define them. **Add label** there, type a name and click **Add**; then type each allowed value into the label's values field. A label's name is fixed once it is added, and so is each value's. Owners, admins and project managers add labels and values. Deleting needs an owner or an admin: untick a value to delete it, or use the bin icon to delete a whole label.
   - A value marked **In use** can still be deleted: you confirm, and it is removed from the projects and templates that carry it. A label's bin stays greyed out while any of its values is in use. See [Delete a value or a label](/docs/guides/labels#delete-a-value-or-a-label-owner-or-admin).
4. Choose the **Workflow**. A **Workflow** / **Raw MT/AI** toggle heads the card and starts on **Workflow**. The dropdown offers the workflows in your library, each with its steps; type to search. It starts empty. **Create project** asks you to pick one, and frames the field in red until you do. A template or a duplicated project can bring its own workflow; **Save as template** works with or without one. Once picked, the card lists its steps read-only, numbered down a rail, each with its type, its AI router and who picks it up. Pick another and its steps take their place. See [Workflows](/docs/guides/workflows-and-tasks).
   - To build a new one, open the dropdown and choose **New template** at the top. The dialog opens with the steps on screen: type a **Name**, reorder, add or remove steps from the step library, and set who picks each one up by default. **Create and use** adds the workflow to your library and uses it for this project.
   - While machine translation runs on upload and an MT router is chosen, an unnumbered **Pre-translation** row heads the steps. Its router name is a link: it scrolls to the **Machine translation** card and rings it.
   - Choose **Raw MT/AI** for a workflow of one automated **Pre-translation** step: machine translation fills in each file and the job completes itself — see [Pre-translate only, with no linguist](/docs/guides/workflows-and-tasks#pre-translate-only-with-no-linguist). The card then shows the **Pre-translation** row alone, with no dropdown; choose **Workflow** to go back to the workflow chosen before, or to the empty dropdown if there was none.
   - Steps that came in with a template or a duplicated project that followed no workflow are listed under an empty field. They are kept as they are and cannot be edited here; pick a workflow to replace them.
   - Each step's deadline sits at the right of its row; files uploaded to the project inherit them. See [Set deadlines](/docs/guides/workflows-and-tasks#set-deadlines).
   - Who picks a step up and when it is due is then set per task, on the **Tasks** tab — see [Select tasks and act on them](#select-tasks-and-act-on-them).
5. Under the basics sits **Complete the project when every task is done** — on by default. See [Project status](#project-status) below.
6. Set up **Translation memory**, **Machine translation**, **Terminology**, **Quality assurance** and **File configurations**, each its own block. **Translation memory** opens with an empty **TM profile** field: pick a profile to follow, or **From scratch** for a list that belongs to this project alone. The memories and the match scoring appear once you have chosen — see [Assign translation memories to a project or template](/docs/guides/translation-memory#assign-translation-memories-to-a-project-or-template). **Machine translation** asks for an **MT router**. Each of the two blocks starts with a ticked checkbox — **Apply translation memory on start or upload** and **Fill in machine translation on start or upload** — that decides what runs automatically on new files; it is greyed out until that block has its source. With **Raw MT/AI**, the machine translation one stays ticked and locked, and **Create project** asks for an MT router first and takes you to that field. **Terminology** opens with **Linguists can add terms**, above the term bases: it decides whether linguists add terms from the editor and the status their terms get — **No**, **Yes, saved as pending** (the default) or **Yes, saved as approved**. Terms go only into term bases with **Write** ticked, so the field is greyed out until one has it; see [Add a term while translating](/docs/guides/terminology#add-a-term-while-translating). **Quality assurance** holds the **QA profile** — the checks that run on this project; see [QA profiles](/docs/guides/quality-assurance). **File configurations** holds the required **Segmentation profile**, which decides where uploaded files are split into segments; it starts with the one for the source language. See [Segmentation profiles](/docs/guides/segmentation). How each file format is read comes from the template, or else your organization's default; each file gets its own pick when it is uploaded. See [File configurations](/docs/guides/filter-profiles). Each block links to the assets it uses; see [Where each project option lives](/docs/reference/settings#where-each-project-option-lives).
7. Optional: drop files into **Files (optional)**. Each file uploads right away and is listed with its segment count; use the bin icon to remove one. A file whose format has more than one file configuration first asks which **File configuration** to read it with; a format with one uploads straight away. A MadCap Flare file with tracked changes asks first too; see [MadCap Flare files with tracked changes](#madcap-flare-files-with-tracked-changes). Once there are files, the card is titled **Files (N)** with the total, and a long list scrolls inside the card, loading more as you reach the end. An Excel file without language codes in row 1 first asks which columns to translate; see [Choose the columns of an Excel file](#choose-the-columns-of-an-excel-file). Keep **Run analysis on upload** ticked for a word-count analysis as soon as the project is created.
8. Click **Create project**. The required fields are checked — the first one that fails is scrolled to and ringed — the project becomes **In progress**, and its files get their jobs — translation memory and machine translation run on them now, according to the settings above. **History** already shows the creation, from the first time the form saved, in the name of whoever started it, followed by the uploads; if someone else clicks **Create project**, a **published the project** entry names them. **Save as template**, next to it, saves the form as a template instead — see [Templates](/docs/guides/templates#save-a-new-projects-setup-as-a-template).

The form saves itself as a **Draft** project from your first edit: a grey **Draft** badge appears next to the title — the same one the project list shows — with **Saving…** and then **Saved** beside it as each change goes out, or a red **Draft not saved** if one fails. Leaving a field saves at once, so leaving the page loses nothing. The title, the badge, the save state and **Discard** stay in view while you scroll the form. The draft waits in the **Projects** list and reopens in this form where you left it. It stays in the list until you create it or delete it.

![The New project form after choosing From scratch](assets/project-create.png)

## Find and filter projects

The **Projects** page lists projects newest first, 50 at a time. Click **Load more** to see older ones.

- Type in **Search projects...** to search by name.
- The bar always shows the filter chips **Status**, **Deadline**, **Workflow** and **Created by**. The list shows every project that is not [archived](#archive-a-project), the projects customers and your team send through the [translation portal](/docs/guides/translation-portal) included, until you set a filter. **Status** reads **Active** until you pick a status; **Archived** lists the archived projects, whatever their status. Owners and admins also get **Trash**, the [deleted projects](#delete-a-project) they can still restore.
- **Workflow** offers **Raw MT/AI** (every step runs by itself: machine translation or AI steps only), **Human** (at least one human or hybrid step), then each workflow by name.
- **Created by** offers **All**, **Me**, **Team** (projects made by members), **Customers** (projects made by customers), then the people who created projects: the first 50. Typing in the filter narrows the fixed choices and searches the people by name or email.
- **Source language**, **Target language**, **Customer**, **Domain**, your own labels and **Platform** sit behind the filter icon at the end of the bar, in the order the New project form asks for them. **Platform** says where a project was made: **Projects** (this page), **Integration**, **MCP**, **API** or **Portal**. Click the icon, pick a filter, and its options open in the same popup; the arrow at its top goes back to the list of filters. A filter you set shows as a chip before the icon; click its **×** to remove it, or pick **All** in its options.
- A filter whose options come from your data — people, customers, languages, files, steps — has a **Search…** box at the top of its options, here and on every other filter bar. Short fixed lists such as **Status** and **Deadline** have none.
- **Deadline** offers **Overdue**, **Due within 24h**, **Due in 1–7 days**, **Due later** and **No due date**, each as the [colored pill](/docs/guides/tasks#read-deadlines) the rows show. Pick several: the list stays open and a check marks each pick. **All** clears them. A **Completed** project is never overdue or due; it appears only under **No due date**, and only if it has no deadline.
- **Clear filters (N)** empties the search box and resets the chips. The number counts the search and each active chip, and the button only appears once at least one is set. Filters are part of the page address, so you can bookmark or share a view.

Each row shows the status, deadline and customer, and when and by whom the project was created, for example **Created 4h ago by Ana Ruiz**. A grey chip with an icon marks a project made anywhere but this page: **Integration**, **MCP**, **API** or **Portal**. A red **N failed** chip counts the project's jobs that failed, for example when the machine translation engine was unreachable. A row with the **Draft** badge is a New project form still being filled in — an unnamed one reads **Untitled draft** — and clicking it opens that form. A draft with the **Portal** chip holds files waiting on the [translation portal](/docs/guides/translation-portal) for their languages: your own opens the **Portal** page, someone else's opens nothing. A grey **Archived** chip marks an archived project, beside the status it keeps. Up to three icons sit at the right end of each row: **Duplicate** (owners, admins and project managers; a new project with the same name, details and settings, no files, and not offered on a draft — see [The project page](#the-project-page)), **Archive project** or **Unarchive project** (owners, admins and project managers; not offered on a draft — see [Archive a project](#archive-a-project)) and **Delete** (owner and admin only; see [Delete a project](#delete-a-project)).

A [vendor organization](/docs/guides/customers-and-vendors#work-as-a-vendor) sees a different list: the client's projects that sent it tasks, with their own project page.

A customer's **Projects** list holds only their own portal projects, with no **New project** button and no **Workflow**, **Created by**, **Customer**, **Domain**, label or **Platform** filters. Their project page is read-only; see [Your portal projects](/docs/guides/translation-portal#your-portal-projects).

## The project page

The project name is a breadcrumb. Click the pencil next to it to rename the project. Under the name you see the language pair. At the right end of the name row, owners, admins and project managers get a **Processing time** button (a gauge icon) that opens a breakdown of how long the work took, and, just right of it, **Duplicate** (a copy icon; its tooltip reads "New project with the same details and settings (no files)"), the same action as the icon in the **Projects** list: it opens the New project page with this project's name, labels, languages, workflow and settings filled in, and no files. The line at the top reads **Settings copied from project …**, and, once you have changed something, the red **Discard** button at the top right clears it all. Below the language pair are the project's status and who created it, then a card with the project's labels — **Customer**, **Domain** and any others it carries — above a divider, then **Deadline** and **Status**. Managers edit them in place — a deadline change saves when its calendar closes; everyone else sees them read-only.

The page has six tabs:

| Tab | What it holds |
|---|---|
| **Files** | The uploaded files and how far each one is, plus upload, download, [save to the translation memory](#save-a-file-to-the-translation-memory) and delete. |
| **Tasks** | Every job under the workflow step it is at, with every step of every job one click away in **Expand**. Here you assign people, set deadlines and act on jobs. See [The Tasks tab](#the-tasks-tab). |
| **Analyses** | Saved word-count analyses. See [Run a new analysis](#run-a-new-analysis). |
| **Workflow** | Which workflow the project follows and its steps. See [The Workflow tab](#the-workflow-tab) below. |
| **Settings** | Project settings, translation memory, machine translation and terminology — the same as in the wizard. A project made from a template says **Based on template** at the top. |
| **History** | Who did what and when in this project. |

A project opens on **Tasks**. Until it has a file, **Tasks** is greyed out and the project opens on **Files**.

## The Workflow tab

The **Workflow** tab is one card. The **Workflow** dropdown lists the workflows in your library, each with its steps, and shows the one this project follows — with **Edited** beside it once the project's steps differ from it. Under it are the project's steps, numbered in order, each with who picks it up by default and its deadline. An AI or Pre-translation step shows **Automated** instead of a person. While machine translation runs on upload and an MT router is chosen, an unnumbered **Pre-translation** row heads the list; its router name opens the **Settings** tab and rings the **Machine translation** card.

A step that runs for only some target languages shows, for example, "only FR" or "all except DE" after its assignee.

Click **Edit steps** to change the steps, their assignees, their deadlines or the target languages a step runs for; steps that jobs have already reached are locked. See [Change a running project's steps](/docs/guides/workflows-and-tasks#change-a-running-projects-steps). To start over from a library workflow, pick it in the dropdown. A dialog asks **Use workflow "…"?**; click **Use workflow** to replace the steps with a copy of it. Locked steps keep their place there too.

[**Raw MT/AI**](/docs/guides/workflows-and-tasks#pre-translate-only-with-no-linguist) is chosen in the [New project form](#create-a-project). A created project cannot switch to it or away from it, so this tab has no **Workflow** / **Raw MT/AI** toggle and, on a Raw MT/AI project, the dropdown is locked.

Steps with no library workflow behind them — a project that started from a template carrying its own steps — sit under an empty **Choose a workflow…** field. Pick a workflow to replace them.

A project always gets a copy of the workflow's steps. Editing or deleting the library workflow later never changes a project that copied it. Build and change workflows themselves on the **Workflows** page in the left menu; see [Workflows](/docs/guides/workflows-and-tasks).

## Upload files

1. On the **Files** tab click **Upload files**, or drag files anywhere onto the page. You can pick several files at once.
2. A dialog opens: **Upload N files**, listing what you picked. Under **File configuration**, each file whose format has configurations gets a row with its format and a pick, set to the project's configuration for the format (from its template or your organization's default); choose another to read that file with it. A file with an ending that a **Regex text** configuration lists starts with that configuration, since no project picks one. Deadlines are not asked for here — the new jobs take them from the project's workflow, see [Set deadlines](/docs/guides/workflows-and-tasks#set-deadlines). A MadCap Flare file with tracked changes gets a warning and a choice; see [MadCap Flare files with tracked changes](#madcap-flare-files-with-tracked-changes).
3. Keep **Auto-analyze project files** ticked; see [Let uploads analyze the project for you](#let-uploads-analyze-the-project-for-you).
4. Click **Upload**.

Each file is one row, with the segment count it was imported with; a job's own count follows its splits and joins. Its **Status** sits beside a count of the target languages that are done — for example **2 of 3 ready**; hover it to see which languages are in which state.

| Status | Meaning |
|---|---|
| **Processing** | A target language is being parsed, pre-translated or checked by a QE+APE step. |
| **Waiting** | A run on a target language used up the plan's allowance of words for the day. It goes on by itself the next day (UTC), in a test organization the next month (UTC), and people can work in the job meanwhile; see **Usage** in [Organization settings](/docs/reference/settings#organization-settings). |
| **Stopped** | A run on a target language was stopped before it finished. It goes on once someone starts it again — see [Stop a running job](#stop-a-running-job). |
| **In progress** | Translation or review is under way. |
| **No MT** | Pre-translation found no usable MT engine for a target language: the project's MT router has no route or default for it, or the AI engine it points to cannot translate that language pair. People can still translate it by hand; once its workflow is done it reads **Ready**. To machine translate it, fix the router, then choose **Pre-translate** > **Apply MT** — see [MT](/docs/guides/machine-translation#choose-the-router-for-a-project-or-template). On a [Raw MT/AI](/docs/guides/workflows-and-tasks#pre-translate-only-with-no-linguist) project the job waits on its **Pre-translation** step until then. |
| **Ready** | Every target language has finished its workflow. |
| **Failed** | A target language failed to process. |

A task whose step defaults to a vendor organization goes to that vendor's queue, and the vendor is told. A default person or vendor whose limits refuse the job's language pair or the project's **Domain** does not get the task.

A file's words are counted once, at upload, by the organization's rules at that moment; see [How words are counted](/docs/concepts/analysis-bands#how-words-are-counted).

Depending on the project settings, translation memory and machine translation run right after the upload. A file keeps the file configuration it was read with, named in its row after the format; editing the configuration later affects new uploads only. Click a row to open the **Tasks** tab filtered to that file.

Translations already in an XLIFF or PO file are imported only into the project target language the file names; see [Formats](/docs/reference/file-formats#formats). An XLIFF also brings the status of each target; see [Status in a bilingual XLIFF](/docs/reference/file-formats#status-in-a-bilingual-xliff).

A bilingual XLIFF, SDLXLIFF, memoQ or Phrase file also brings what its tool recorded about each target. A confirmed target (in memoQ, also one with the status Proofread) becomes **Approved** but is never sent to the translation memory; an unconfirmed one arrives as **Pretranslated**. A TM match keeps its match percentage and an MT target its machine-translation origin. In an SDLXLIFF, a target a translator changed after the TM or MT fill keeps that fill's percentage or origin, marked as [edited](/docs/reference/segment-statuses#origins-and-other-marks). A target the file locks is locked here too, even when it is not confirmed. Such a **locked unconfirmed** segment is read-only, and the AI step and **Approve all** skip it. The **Complete step** dialog counts them, for example **1 locked unconfirmed segment**.

Comments and notes in the source file — Word, Excel and PowerPoint comments, XLIFF notes — reach the editor as read-only notes: a grey note chip on the segment's row, the text under **Context**, and a note filter (notepad pill). See [Context from the file](/docs/reference/file-formats#context-from-the-file).

A segment in those files that holds only tags and no text is imported too: see [Segments with only tags](/docs/reference/file-formats#segments-with-only-tags).

A file that cannot be read is refused with a message that says what to do. See [Limits](/docs/reference/file-formats#limits) for the cases.

A file is also refused, with a message, when it does not fit in the storage of your plan; see **Usage** in [Organization settings](/docs/reference/settings#organization-settings).

A completed project does not accept new files. Set its status back to **In progress** first. An [archived](#archive-a-project) project takes none either.

Use **Search files…** or the **Status** filter chip to narrow the list. Tick files — or the checkbox in the header, for every file shown — and a bar appears with the number selected, **Download** and, for owners and admins, **Delete**.

![The Files tab: one row per file with its status and Download icon](assets/project-files.png)

### Choose the columns of an Excel file

For an Excel file whose row 1 has no language codes, the upload dialog also asks what to translate; the ⓘ next to the file's name explains the choices. The dialog starts from the rules of the file's Excel file configuration (sheets, header row, column letters, context column, character limit column) when they fit the workbook, so a matching workbook needs no choices. Each sheet that holds text is a row showing its choice, such as **Column B**, **Columns B, D**, **All columns**, **Whole sheet** or **Not translated**; click it to change:

- **Columns to translate** — one or more columns whose cells become segments, each shown with its text in row 1, such as **B (English)**. Only columns that hold text are listed. On a sheet with more than one column, **Select all** at the right end of the label picks every column at once; it then turns into **Clear**, which empties the field. With no column chosen, every text cell of the sheet is translated. The dialog starts with the column that has the most text.
- **Context column** — a column whose cells describe the text in their row. The editor shows each cell as the context of the segments in its row; the column is never translated, so it cannot also be a column to translate. **None** by default.
- **Character limit column** — a column whose cells give the most characters the translation of their row may have. A whole number above 0 is the limit (`30.0` reads as 30); any other cell (empty, 0, negative, a fraction, `1,000`, text) means no limit for that row, and the upload still succeeds. It is never translated, so it cannot also be a column to translate, a target column or the context column. The list offers the columns that hold text; for a column that holds only numbers, type its letter. The limit shows as **Max length** in the editor's [Context section](/docs/guides/cat-editor) and is checked by the **Length limit** check in [Quality assurance](/docs/guides/quality-assurance). The sheet's row reads, for example, **Column B · limit in C**. **None** by default.
- **Row 1 is a header** — its cells are column titles, not text to translate.
- With several sheets, untick a sheet to leave it out.

When the file configuration has [target columns](/docs/guides/filter-profiles#excel-sheets-and-columns), the field is **Source column**, the sheet's row adds the languages, such as **Column B · translations in FR C, DE D**, and the open sheet lists them; keep exactly one source column, or **Upload** waits.

The translated file has each translation in the cell its source came from, or, with target columns, in its language's column. If a workbook could not be read, **Retry** in its block reads it again; **Upload** waits until it has been read.

In a project that is not created yet, files upload as soon as you add them, so the same choices open in an **Excel columns** dialog, with the ⓘ next to its title; **Cancel** skips the file. The columns icon on the file's row in the **Files** card opens it again, and the file is read again with the new choice. Once the project is created the choice is fixed: to translate other columns, upload the file again.

### Choose a character limit for an XML file

Owners, admins and project managers are asked when a generic `.xml` file has a number attribute or tag whose name suggests a limit: one of its words is max, limit, len, length or size, as in `maxLength`, `max-chars` or `char_limit`, and none is min. A **Character limit** dialog offers **None** or one of the file's number attributes or tags, each shown with its kind (**Attribute** or **Tag**), how many values it has and a few sample values; the project page's upload dialog and the New project form's own dialog ask the same. A file with no such name uploads with no extra step, and so does one whose file configuration already names a limit the file has, or one that could not be read for the question. Android string resources are not asked.

- An attribute is read on the element that holds the text, else on its nearest parent that has it. A tag is read next to the text under the same parent, and is never translated.
- A whole number above 0 is the limit, in characters; any other value means no limit for that element, and the upload still succeeds. An attribute or tag that is there but empty or not such a number also means no limit: a parent's limit is not used then. An element with a limit stays one segment, with no sentence split.
- The limit shows as **Max length** in the editor's [Context section](/docs/guides/cat-editor) and is checked by the **Length limit** check in [Quality assurance](/docs/guides/quality-assurance).

In a project that is not created yet, the **Character limit** icon on the file's row in the **Files** card opens the question again, and the file is read again with the new answer. Once the project is created the answer is fixed: upload the file again. The same answer can be saved in an XML [file configuration](/docs/guides/filter-profiles), so no question is asked.

### MadCap Flare files with tracked changes

A MadCap Flare topic or snippet saved with tracked changes still holds them. The upload dialog warns about it and asks, for each such file:

- **Read as accepted** — the text is translated as if you accepted every change in Flare: deleted text is left out, and the translated file has no change marks.
- **Don't upload** — the file is left out. Accept or reject the changes in Flare, then upload it again.

With several such files, an **All N files** row above them gives every file the same answer; change a file's own row afterwards if one needs the other. **Upload** waits until every such file has an answer. If a file could not be checked, its row shows the error and **Retry**, and **Upload** waits for it too. On the **New project** page the same choice opens in the dialog that asks for file configurations.

The [translation portal](/docs/guides/translation-portal) and the content connectors cannot ask: they leave such a file out, with a message to accept or reject the changes in Flare first.

### Upload a whole MadCap Flare project

Owners, admins and project managers can add a whole MadCap Flare project as one zip, and download it back translated, ready to open in Flare.

1. Zip the project folder, or export the project from Flare as a `.flprjzip`. Leave the `Output` folder out: the zip takes up to 500 MB.
2. On the **Files** tab, click **Upload files** and pick the zip, or drag it onto the page. Send it on its own: a zip with other files is refused.
3. The **Add a MadCap Flare project** dialog shows the upload, then **Files to translate** and the **Flare project language**. When files have tracked changes, it names them and the button reads **Read as accepted and add files**; see [MadCap Flare files with tracked changes](#madcap-flare-files-with-tracked-changes).
4. Click **Add files**. The files are added in the background, each named by its path in the Flare project, such as `Content/Install.htm`.

The MadCap Flare files under the project's `Content` and `Project` folders are translated; [File formats](/docs/reference/file-formats#formats) lists them. Images, skins, stylesheets and every other file stay as they are. The zip is refused, with a message that says why, when it holds no `.flprj` project file or more than one, when the Flare project's language is not the project's source language, when it has no file to translate, or when it does not fit in the storage of your plan. It holds at most 50,000 entries and 2 GB unpacked, and at most 5,000 files to translate.

The **MadCap Flare project** card at the top of the **Files** tab names the zip. While files are being added it reads **Adding files: N of M.**; a file that could not be added is listed with the reason, and the download keeps it as uploaded. Once adding is done, **Add again** adds those files again; a file you deleted from the project is not added back. **Download** on the card offers each target language and gives you the whole zip: every entry at its path, each translated file in place, and the target language set in the project file, the topics, the language skins and the targets. The download's name starts with the language, such as `de_Printer.flprjzip`, and **History** records it.

A project holds one MadCap Flare project. For a newer version of it, create a new project.

## Download translated files

Every file row on the **Files** tab has a **Download** icon, beside the row's other icons. It opens a menu, the same one the labelled **Download** button opens in the selection bar on the **Files** and **Tasks** tabs and at the right end of the CAT editor's breadcrumb line. It offers six things:

| Option | What you get |
|---|---|
| **Translated file** | The deliverable, rebuilt in the original format. Available once the job has at least one **Approved** or **Auto-approved** segment. |
| **Bilingual XLIFF** | A two-language XLIFF 1.2 file for other CAT tools, with each segment's status; see [Status in a bilingual XLIFF](/docs/reference/file-formats#status-in-a-bilingual-xliff). Available as soon as the file has segments, even if nothing is translated yet. |
| **Bilingual SDLXLIFF** | For Trados: keeps each segment's status, lock, match and tags; see [Bilingual SDLXLIFF for Trados](/docs/reference/file-formats#bilingual-sdlxliff-for-trados). Available as soon as the file has segments. |
| **Review file (Word)** | A Word document with a table of source, target and a comment column, for a reviewer without a CAT tool. Each row carries the segment number the editor shows, so the piece of a split segment reads **5.1**. A **Match** column shows where each translation came from, as the editor's [Match column](/docs/guides/cat-editor#open-the-editor-and-find-your-way-around) does (a TM percentage, **MT**, **APE** or **File**, with **edited** when the text changed since), so the reviewer can leave exact matches out. The open comment threads of the segments are in the file as Word comments, with a mention as the person's name; resolved threads are left out, and so are a vendor's internal threads when the client downloads the file (see [Work as a vendor](/docs/guides/customers-and-vendors#work-as-a-vendor)). Available as soon as the file has segments. The reviewer edits the targets and comments in Word; [Update a task from an edited file](#update-a-task-from-an-edited-file) brings them back. |
| **Review file (Excel)** | The same review as a workbook, for a reviewer who works in Excel. The first sheet, **Review**, is frozen at the header and has the columns **#**, **Source**, **Target**, **Comment**, **Match** and **Status** as in the Word table, then **Existing comments (read-only)**: the segments' existing comments as "Name: text", never imported. Excel refuses typing in this column and points the reviewer to **Comment**. Tags are red text. Sorting and filtering work, because the sheet is not protected. A locked segment has a grey **Target** and the status **Locked (not imported)**. A second sheet, **How to review**, holds the language pair and the instructions. A segment longer than 32,767 characters stops the export with a message naming it; use the Word file for that task. Offered wherever **Review file (Word)** is, with the same availability. |
| **Source file** | The document exactly as it was uploaded. |

A split or a join of sentences in the editor does not change the structure of the downloaded file. In a **Translated file** the pieces of a split go back into their original segment, and joined sentences are written over the sentences they replaced; in a pre-segmented XLIFF a join merges the sentences of the unit. A **Bilingual XLIFF** writes each piece of a split as its own unit. It marks a segment as signed off only when the segment is locked and confirmed.

A join across paragraphs in a Word file does change it: the first paragraph holds the joined translation and the others are removed. See [File formats](/docs/reference/file-formats#split-and-join-in-the-editor).

If several jobs are in scope the labels count them — **Translated files (3)**, **Bilingual SDLXLIFFs (3)** — and you get one `.zip` file. One download holds up to 100 files and 1 GB; for more, select fewer files at a time. An Excel workbook with [target columns](/docs/guides/filter-profiles#excel-sheets-and-columns) is the exception: its languages come back in one workbook, each in its own column, and count as one translated file. An option that is not available tells you why: **No approved segments yet**, **No segments to export**, or **No file selected**.

When a file cannot be rebuilt — a PDF, or an Excel workbook whose columns do not fit the job's language — **Translated file** stops with a message that says why. With several jobs the message names the file and nothing downloads. Which column fits a job is set out in [What you download](/docs/reference/file-formats#what-you-download).

A client can set a vendor organization to **Online only**. Its people then get no **Download** menu, no **Update from file** and no **Download QA report**, and the server refuses those downloads; the client's own people download as before. See [Keep a vendor's work online only](/docs/guides/customers-and-vendors#keep-a-vendors-work-online-only-owner-or-admin).

## Save a file to the translation memory

Owners, admins and project managers get a **Save to TM** icon (a database) on every file row on the **Files** tab. It completes nothing. When the file has two or more target languages, you pick which ones to save. What it saves and the options are in [Save to TM without completing](/docs/guides/translation-memory#save-to-tm-without-completing).

## The Tasks tab

The tab lists one section per workflow step, all closed at first — when there is only one section, it starts open. Each section holds the jobs whose current task is at that step. Its header counts them — **Show 3 tasks**, or **Hide 3 tasks** while open — and a click opens or closes it. A step with no current tasks reads **No tasks** and does not open. A step's header turns green once every task at that step is completed, and yellow while any of its tasks is in progress. The colours follow the filters: they count the jobs you are looking at. A job's current task is the one in progress, or else the last one completed; a job with nothing started yet sits under the first step that runs for its language, and a job with no workflow steps sits in a last section, **No workflow step**. Each job shows once, as a table row: target language, file, word count, its current task's assignee, and a last column that says where the task stands — while pre-translation runs, **Translating 1,200 / 4,000**, the same count as at the top of the editor (point at it to read which phase it counts: matches found by the TM lookup, or empty segments filled by machine translation); once the task is finished, **Done** with the date; if it failed, a red **Error** (point at it to read the message); otherwise the deadline. Click the row to open the job in a new browser tab. The row's colour is the task's state. An icon at the end of the row marks a task sent back, a QE+APE step running (while it runs, the row does not open), or a speech bubble for a comment the previous step left for the task — see [Complete a step](/docs/guides/tasks#complete-a-step). Point at the icon to read the reviewer's reason, or the comment under **Comment from the previous step**. A row with several of these shows one icon, the first in that order, and its tooltip lists them all. The table always fits the page; in a narrow window the word count drops out. Drag the right edge of the **Lang**, **File** or **Words** header, or of the unnamed column after **Assignee**, to make that column wider or narrower; **Assignee** takes the space left. Double-click the edge to put it back. The widths apply to every step and are kept in this browser.

**Expand** opens the full grid in a window that fills the screen: workflow steps run across it and the jobs run down it, one row per job, with every task of every job. Each cell is a task: one job at one step.

A task sent to a vendor that has not accepted it carries a chip in place of its deadline: yellow **Waiting for <vendor>**, blue **Proposed due:** with the vendor's date, or red **Declined by <vendor>**. Point at a decline to read the reason. Owners, admins and project managers click a proposed date to open a menu that names the vendor's full date and offers **Approve deadline** and **Reject deadline**; the choice covers every task of that cell or row with a proposal. A task the vendor accepted shows no chip. See [Hand a step to a vendor](/docs/guides/tasks#hand-a-step-to-a-vendor).

A task shows who has the task (**Automated** on an AI or Pre-translation step, which has no deadline), where it stands — the same as the tab's last column: **Translating** with the count while pre-translation runs, **Done** and the date once it is completed, a red **Error**, or the deadline — and the job's word count. Its colour is its state: grey **Not started**, yellow **In progress**, green **Completed** or red **Error**. The legend above the tasks counts each state — on the tab, the current tasks; in the expanded view, every task. Click a state there to set the **Status** filter to it, and click it again to clear the filter. On the tab, the legend and the **Status** filter leave out **Not started**; the expanded view has it. In the expanded view, the step that sent a job back reads **Sent back** (hover it for the reason), a task handed a comment — finished or not — reads **Comment** (hover it for the text) unless **Sent back** takes that line, and each step's header counts its completed tasks, for example **3/8**.

- In the expanded view, the **Language** column shows each target language once, across all its rows. The **File** column shows the file name and an **Open** button that opens the job in [the CAT editor](/docs/guides/cat-editor), in a new browser tab, on its current task: the one in progress, or else the last one completed. While the job's QE+APE step runs, the button is greyed out; point at it to see why.
- **Search files, languages, people…** matches file names, language codes and assignees. Searching for a person keeps only their tasks.
- To filter, click the filter icon after the search box and pick a filter: **Status**, **File** (when there is more than one file), **Language**, **Assignee** (which includes **Unassigned**) or **Deadline** (**Overdue**, **Due in 7 days**, **No deadline**). Its options open right away (the arrow at their top goes back to the list of filters); pick one and the filter's chip appears on the bar. To change it, click the chip. To clear it, click its **×** or pick **All** (**Any** on **Deadline**) — the chip goes with it. Once every filter is set, the icon goes away. The expanded view always shows every filter chip, without the filter icon or the **×**; there, pick **All** in a chip to clear it. Both views apply the same filters. On the tab, the filters apply to each job's current task: a job shows if its current task matches. In the expanded view, a cell the filters leave out stays in its row, dimmed, and cannot be selected. Search and filter values are part of the page address, and the search text is shared with the **Files** tab.
- In the expanded view, Esc first clears the selection, then closes the window. The filters and the selection carry over between the tab and the expanded view; on the tab, only the current tasks in the selection count.
- In the expanded view, drag the right edge of a column header other than **#** to make the column wider or narrower. Double-click the edge to put it back. Your widths are kept in this browser.

## Select tasks and act on them

On the tab, click a row to open the job in [the CAT editor](/docs/guides/cat-editor), in a new browser tab, on its current task (not while its QE+APE step runs). Tick a row's box to select its current task, or untick it to drop it; the box in a step's header selects every task in that step. Use **Expand** to select tasks further along the workflow: there, click a task to select it, and Ctrl+click (Cmd+click on a Mac) adds or removes one. Click a row number or row header to select the whole row, or a step header to select that step in every row. Clicking a language selects every row in that language. Esc clears the selection.

A bar appears. It starts with the number of tasks selected and an **✕** that clears the selection, then **Open in editor**, **Download**, **Update from file**, **Pre-translate** (Apply TM or Apply MT; **Apply MT** is greyed out until the project has an MT router), **Complete step**, **Assign**, **Set deadline**, **Split**, **Create view**, **Clear** and **Delete**. **Stop** joins the bar whenever at least one selected job is running — see [Stop a running job](#stop-a-running-job) — and **Re-run** whenever a selected task is in error. For owners, admins and project managers, **Skip AI step** follows **Re-run** whenever a selected Hybrid step task is in error because its AI run failed.

- **Open in editor** opens the selected tasks' jobs in a new browser tab. One task opens [the CAT editor](/docs/guides/cat-editor) as usual; several open together in one grid, file after file. They must share a target language, and at most 500 can open together. Otherwise the button is greyed out; point at it to read why. It ignores which step each task is at.
- **Assign** and **Set deadline** act on exactly the steps you selected, including steps that have not started. **Assign** lists your active members (not disabled ones), best match first, then your vendor organizations under **Vendors**; a vendor takes the tasks into its queue. A search box at the top narrows the list by name. A name that may not take a selected task is greyed out, with the reason under it, for example **no en→de language pair**. A vendor none of whose people works a task's language pair stays open, marked **nobody for en→de**. Picking a name opens **Confirm assignment**, which lists the tasks before you click **Assign** (for the order of the names and the rest, see [Assign a person to a step](/docs/guides/tasks#assign-a-person-to-a-step)). **Assign** skips completed steps. Both skip AI and Pre-translation steps, which run by themselves. **Assign** also skips tasks joined in a view.
- **Create view** joins several selected tasks and shares their segments out as new tasks by filter. It is for owners, admins and project managers. With a view's files picked, the bar shows only **Open in editor**, **Cancel view**, **Clear** and **Delete**. See [Share segments between linguists by filter](/docs/guides/tasks#share-segments-between-linguists-by-filter-view).
- **Split** divides the one selected task into parts, each with its own linguist and due date. It is for owners, admins and project managers. A split task's row shows a chip such as **2 parts · 1 done** in place of a linguist; point at it to see each part's segments, words, linguist and due date. The row's due date is the earliest one among the parts still open. While a task is split, only a manager can [update it from a file](#update-a-task-from-an-edited-file). See [Tasks](/docs/guides/tasks#split-a-task-between-linguists).
- **Approve deadline** and **Reject deadline** join the bar for owners, admins and project managers when a selected task has a vendor's proposed deadline, and act on those tasks only. Approving makes the proposal the task's deadline and the vendor starts; rejecting keeps the deadline and the vendor answers again.
- **Complete step** acts only on tasks that are their job's current step.
- **Download**, **Pre-translate**, **Stop**, **Clear** and **Delete** act on the jobs the selected tasks belong to. **Update from file** needs exactly one selected task. **Delete** removes those whole jobs, with every step.
- **Re-run** runs the failed automation again, once for each job with a selected task in error, and the toast counts the jobs queued — see [Recover from a failed run](/docs/guides/workflows-and-tasks#recover-from-a-failed-run).
- **Skip AI step** clears the AI error once for each of those jobs and leaves the Hybrid step in progress, so the assignee works the machine translation without the AI pass. See [Recover from a failed run](/docs/guides/workflows-and-tasks#recover-from-a-failed-run).
- **Clear** is offered for jobs up to and including the job's first human or hybrid step; automated steps before it (Pre-translation, AI) do not count. In a job with no human or hybrid step, only its first step qualifies. **Pre-translate** is offered on the job's first step only. A job's steps are the ones that run for its language.
- **Pre-translate** queues the work in one go and the toast says how many jobs it queued and how many it skipped and why, for example **Apply TM: 3 job(s) queued — 1 skipped (running or not in first step).**. The jobs then run on their own. When the project lacks what the phase needs — no TM, or no MT engine for the language pair — the job shows a red **Error** on its row; point at it to read what to add. **Pre-translate** and **Clear** leave alone segments someone else has [open in the editor](/docs/guides/cat-editor#when-someone-else-is-editing-a-segment), and **Clear** says how many it skipped.

Tasks that do not fit an action are skipped, and the summary toast says how many. Tasks a filter hides are left out of every action.

Do not confuse the "clears" on this tab: the **✕** in the bar drops your selection, the **✕** inside the search box only empties it, a filter chip's **×** clears that filter, and **Clear** throws away the translations of the selected jobs.

## Stop a running job

To end a pre-translation or AI step early, select any of the job's tasks on the **Tasks** tab and click **Stop** in the selection bar. The button is there only while something in your selection is running, and it acts on those jobs alone — the rest are skipped and listed in the summary toast. There is no confirmation step. Nothing translated is thrown away; see [Stop a running pipeline run](/docs/guides/workflows-and-tasks#stop-a-running-pipeline-run) for how to pick it up again.

## Update a task from an edited file

If someone edited a task's bilingual XLIFF or SDLXLIFF in another CAT tool, or reviewed its **Review file (Word)** in Word or its **Review file (Excel)** in Excel, you can bring the changes back into that task. Every role but a customer can do this; a linguist only on their own tasks. A vendor set to **Online only** by its client cannot.

1. Select one task on the **Tasks** tab and click **Update from file** in the bar, or click **Update from file** next to **Download** in the CAT editor.
2. Pick the file (`.xliff`, `.xlf`, `.sdlxliff`, `.mxliff`, `.mqxliff` or a review file, `.docx` or `.xlsx`). An XLIFF can be version 1.2 or 2.x. Nothing is written yet. The button shows a spinner and a toast such as **Reading guide_fr.xlf…** stays while the file is read. Then a preview opens with a summary line such as **12 segments changed · 3 comments added** and a table of the changed segments, each with its source, its target as tracked changes (removed text struck through, added text underlined) and its status, such as **Draft → Confirmed**.
3. Click **Import**. The preview reads **The file changes nothing.** and **Import** stays disabled when there is nothing to apply. A toast such as **Updating fr from guide_fr.xlf…** stays until the result, and then a toast counts what changed, for example **Import applied: 12 segments updated, 3 more took the file's status, 1 locked, 2 unlocked.** The counts after the first appear only when they are not zero.

Rows the import cannot use are listed in a warning, **N rows not imported**, each with its row number and the reason: a tag is missing, extra or out of order, the row matches no segment, or it repeats a segment. Segments that stay as they are, locked ones and ones someone else has [open in the editor](/docs/guides/cat-editor#when-someone-else-is-editing-a-segment), are counted under **Not changed**; a toast also says how many open ones were skipped.

An XLIFF's segments are matched by their trans-unit ID. An XLIFF that is not an export of this task is refused and nothing is imported: either none of its units is in the task (**None of the segments in the file are in guide.docx…**), or most matched units have a different source text, whitespace ignored (**This file is not an export of guide.docx: 12 of 14 segments have a different source text…**). Use the bilingual XLIFF downloaded from this task. A file downloaded before a segment was split or joined names segments that no longer exist: the preview warns, for example, **2 segments in the file not in this task**, and those units are not applied. Download the file again after splitting or joining. The import reads each segment's status as well as its text — see [Status in a bilingual XLIFF](/docs/reference/file-formats#status-in-a-bilingual-xliff) — and can raise or lower it. New text counts as an edit made outside OpenLoc: the segment becomes **Approved** when the file confirms it and **Draft** when it does not, and it takes the match percentage and origin the file records. A locked segment changes only when the file unlocks it. From a **Bilingual SDLXLIFF** the import reads back text, status, lock and Trados' own match, and a segment with tags keeps OpenLoc's own tags. It also takes a better match a translator applied in Trados, and empties a segment whose text was deleted there ([how](/docs/reference/file-formats#status-in-a-bilingual-xliff)). The import overwrites the **Approved** segments the preview listed without asking again. If someone approves or locks a segment while the preview is open, **Import** changes nothing and shows a new preview instead. When the file unlocks locked segments, the preview offers **Keep locked segments locked**: tick it to import the rest and leave those segments locked.

A review file must come from the task it was exported from; one from another file or language is refused. Its rows are matched by segment ID. If the Word file lost the ID, a row is matched by its number, but only while its source text is unchanged; otherwise it is not imported. An Excel review file is read by its column headers, so columns may move. A row whose source no longer matches its segment is not imported, which catches sorting some columns but not others; sorting the **Target** column on its own cannot be caught, so sort from a single cell and check each changed row against its source in the preview. Excel notes and threaded comments on a row become segment comments under their author; the **Comment** column becomes a comment under the reviewer's name. A workbook that is not a review file is refused with what to pick instead. The import does not read a review file's **Status** column, so the preview asks two more things:

- **Import edited segments as** — **Draft** (a linguist reviews them in the editor) or **Confirmed** (they stay out of the translation memory until a person confirms them in the editor or a manager runs **Save to TM**).
- **Reviewer** — the name the reviewer's comments carry. It starts with the name saved in the Word file when there is one. Each comment in the file's comment column becomes a segment comment under that name.

Locks in the file are applied only when an owner, admin or project manager imports it, since only they can [lock segments](/docs/guides/cat-editor#lock-and-unlock-segments). Anyone who may edit the file can unlock through it. When a linguist imports, the segments still take the file's status, and a warning toast says, for example, **2 locks in the file were not applied: only managers can lock segments.**

The import writes into the task's current step. While that task is in error, or its AI step is running, the import is refused with a message saying why. On a completed task, an owner, admin or project manager puts the task back in progress, and a completed job with it; for a linguist the import is refused.

An import that changes a segment's text clears the QA findings on it — ignored ones included. Segments the file confirms are approved without the checks **Confirm** runs, so use **Run QA** in the editor to check the imported text. See [QA profiles](/docs/guides/quality-assurance).

## Run a new analysis

An analysis is a snapshot. It reads the current translation of every segment in the jobs you pick and sorts them into match bands.

1. Open the project and click the **Analyses** tab.
2. Click **New analysis**.
3. Type a **Name (optional)**. If you leave it empty, the dialog shows the name it will use under **Saved as**, built from the file and language names.
4. Under **Jobs**, tick the jobs to include. All jobs are ticked by default. Use **Select all** or **Clear** to change many at once.
5. Click **Run analysis**. The button shows how many jobs are selected.

The new row appears in the **Saved analyses** list as **Pending…**. An analysis a [vendor organization](/docs/guides/customers-and-vendors#work-as-a-vendor) ran on its files is in the list too, with the vendor's name beside it; you open, download and delete it like your own. The list refreshes on its own. When the row shows a job count, the analysis is complete and you can click it. If something went wrong, the row shows the reason in red under its name.

Every job in the analysis must have finished its pre-translation first. If not, the dialog shows a message that names the jobs that are not ready and asks you to run Apply TM/MT first. See [Select tasks and act on them](#select-tasks-and-act-on-them).

## Let uploads analyze the project for you

The upload dialog has a checkbox, **Auto-analyze project files**, which is on by default. When it is on, OpenLoc runs one analysis of the whole project after the pre-translation of the uploaded files has finished; several files uploaded together produce one analysis. These are named **Auto analysis** followed by the date and time. Untick the box if you only want analyses that you start yourself.

## Read the results

Click a completed row in the **Saved analyses** list, or the arrow at its start. The details open directly under that row; click it again to close them. One analysis is open at a time, so opening another closes the first. A row that is pending, running or failed has a greyed arrow and does not open.

![A project analysis with its breakdown tables](assets/project-analysis.png)

The first line shows the number of jobs and when the analysis was created and completed. The switch on the right changes the unit: **Segments**, **Words** or **Characters**, plus **Weighted words** for an analysis that ran with weights (each band's words times its weight; a **Weight** row under the header shows each band's weight; analyses saved earlier have none). Words is the default because most pricing is per word. To see all three units at once, click **Expand** (see below).

Below, there is one table per target language, headed with its language pair, for example **EN → DE**. Each row is one file, and the columns are the match bands — **Repetitions**, **New**, the fuzzy bands from the lowest up, **100%**, **101%** and a **Total** for the row. Each analysis shows the fuzzy bands it ran with, so a later change of the bands does not alter it. See [The bands](/docs/concepts/analysis-bands#the-bands) for what lands in each and who sets the bands.

A long file name is cut short; hover over it to see it in full. To make the **File** column wider, drag the right edge of its header, and double-click the edge to put it back. The width applies to every language table and is kept in this browser; a table wider than the page scrolls sideways.

A small **auto-approved** number under a value shows how much of that band the quality check approved without human review. The **Total** row sums each language; these tables have no total across languages, and **Expand** adds one. A job deleted after the run keeps its row, marked **(deleted)**.

The AI assistant can report the same numbers and group them the way you need.

### See every count at once

Click **Expand** next to the unit switch. A window fills the screen with one table that has every number of the download:

- One row per file and target language, with the language code beside the file name. Each language's files end with its **Total** row. With two languages or more, the last row, **Total, all languages**, adds them all up.
- Under each band and under **Total**: **Segments**, **Words** and **Characters**, each with its small **auto-approved** number.
- The file names and language codes stay in place while you scroll the counts sideways.
- Under the table, **By AI step (words)** lists each AI or hybrid step of the workflow with the source words it would send to the AI (**Sent to AI**), by the step's scope, as the segments stand when the analysis runs. A step that runs for only some target languages counts only their words. Approved and auto-approved segments count only when the step's scope scores or rewrites them. Locked and empty segments do not count. The numbers add up only the rows you see. An analysis of a workflow with no AI step shows no such table.

To narrow the table, use the row above it:

- **Search files** shows only the files whose name contains what you type.
- **Language** shows only the target languages you tick.
- **Unit** shows only the units you tick under each band, for example only **Words**. An analysis that ran with weights also offers **Weighted words**; while it shows, a **Weight** row at the top gives each band's weight in its weighted words column.
- **Files** set to **In the project** hides the files deleted from the project after the analysis ran; **Deleted** shows only those files. Their rows are marked **(deleted)**.

The **Total** rows add up only the rows you see. Click **Totals** at the right end of the row to hide them and see the files alone; click it again to bring them back. **Clear filters** shows every file again, and closing the window resets the filters and **Totals**.

**Download** in the window gets the same file as **Download** on the row. Press Escape or click the X to close the window; the analysis stays open on the page.

## Download an analysis

1. In the **Saved analyses** list, click **Download** at the end of a completed row.
2. Choose a format:
   - **Excel (XLSX)** — one row per file and target language, with an empty row between target languages, and an **About** sheet with the analysis name, source language and dates.
   - **CSV** — the same table without the empty rows, so it sorts and imports cleanly.

Both files have every unit — segments, words and characters — for each band of the analysis, fuzzy bands lowest first between **New** and **100%**, each with its auto-approved count. An analysis that ran with weights adds **weighted words** and **weighted words auto-approved** for each band, with the band's weight in the weighted words column name, for example `New weighted words (90%)`. The Excel **About** sheet also lists the weights. The file is named after the analysis and the download date.

## Delete an analysis

1. In the **Saved analyses** list, click **Delete** at the end of the row.
2. Confirm in the dialog.

The snapshot is removed for good.

## Set analysis bands and weights

Owners and admins set the bands, each with a weight from 0 to 100%, under **Analysis bands** on the **Settings** tab of the **Organization** page. To open it, choose **Organization settings** in your avatar menu at the top right. An analysis stores the weights it ran with; changing them later does not alter it. See [Analysis weights](/docs/concepts/analysis-bands#analysis-weights).

Every project and template follows the organization's list until a project manager unticks **Use the organization's analysis bands** in the **Analysis** card of the project's settings and sets its own bands; the list then starts from the organization's bands, you add or remove rows, and you change each band's start and weight.

## Delete a file

- The bin icon on a file's row on the **Files** tab removes the file with all its jobs, segments and translations. To remove several files, tick them and click **Delete** in the bar. Owner and admin only; while the project is still a **Draft**, project managers can remove its files in the New project form too.
- To remove one target language of a file, select its tasks on the **Tasks** tab and click **Delete** — see [Select tasks and act on them](#select-tasks-and-act-on-them).
- To delete a whole project, see [Delete a project](#delete-a-project).

### Machine-only projects are deleted after 30 days

On servers OpenLoc hosts, and on any server whose admin turned it on, some projects are deleted on their own: a project whose workflow has no human step, and in which nobody edited, confirmed, locked or commented anything, is deleted with its files 30 days after its last change. It does not go to [Trash](#delete-a-project) and cannot be restored. A project with a human step, or with any human work in it, is never deleted this way. Its numbers leave the dashboards with it. Download what you need before then.

## Archive a project

Owners, admins and project managers archive a project they are done with. Click **Archive project** on its row in the **Projects** list and confirm. A draft cannot be archived, and neither can a project while automation is queued or running on it; wait for it or [stop it](#stop-a-running-job).

An archived project:

- is read-only for everyone, the editor included, where an **Archived** chip shows; its **Files** tab takes no uploads, and **Save to TM** is refused until it is unarchived;
- shows an **Archived** chip and leaves the default project list, the **Tasks** page, attention lists, deadline reminders, vendor work and auto-complete;
- keeps its files, jobs, translations, settings and translation memory entries, and its status as it was.

Reading, downloads, saved analyses, the QA report, spell check, stopping a running job and deleting the project still work. To bring it back, click **Unarchive project** on its row (under **Status: Archived**) or **Unarchive** in the banner at the top of the project page; it returns with the status it had. **History** records "archived the project" and "unarchived the project".

## Delete a project

Owners and admins delete a project with **Delete** on its row in the **Projects** list. A project that is not a draft goes to **Trash** with its files, jobs, translations, settings and assignments, and leaves every list. Machine translation or AI work running on it stops; after a restore, start it again with **Pre-translate** or **Re-run** on the **Tasks** tab. It stays there for 30 days, then it is deleted for good, with the [pending](/docs/concepts/tm-matching#pending-entries) translation memory entries it wrote; confirmed entries stay. A draft is deleted for good at once; project managers throw a draft away with **Discard** in the New project form.

To get a project back, pick **Trash** in the **Status** filter, find the project (search by name works here) and click **Restore**. Each row shows when it was deleted and the day it will be deleted for good. A restored project comes back with everything it had, in the status it had. While a project is in Trash, the translation memories, MT and AI routers, QA profiles, TM profiles and labels it uses count as in use and cannot be deleted. **History** records "moved the project to Trash" and "restored the project from Trash". To delete a project in Trash for good now, click **Delete forever** on its row and confirm; it cannot be restored after that, and what it used can be deleted again.

## Project status

A project is **Draft**, **In progress**, **On hold** or **Completed**. It is a **Draft** while the New project form is being filled in and becomes **In progress** when you click **Create project**; it never goes back to **Draft**. Switch between the other three in the **Status** field on the project page. The **Status** filter on the list covers all four.

When **Complete the project when every task is done** is on (the default), the project marks itself **Completed** once every job in it is done. It also reopens itself to **In progress** whenever a job stops being finished — you delete files, a reviewer sends a step back, or a manager edits a completed job. A project **On hold** is never changed automatically, in either direction. Templates remember this setting, so you can turn it off once for a whole customer.

When a project becomes **Completed** — by itself or because you set the status — the [pending](/docs/concepts/tm-matching#pending-entries) translation memory entries it wrote are deleted: texts people confirmed in it that never reached a completed job. Confirmed entries stay. A reopened project starts with no pending entries, and new confirms write them again.

## The History tab

The **History** tab is a table with **Type**, **Action**, **Changes**, **User** and **Date**, newest first. It records:

- **the project** — creation (and, when someone else finishes a draft, who published it), renames, status and deadline changes, archiving and unarchiving, settings changes, and the automatic completing and reopening described above;
- **resources** — translation memory and terminology assignments, the MT router, applying a template, and saving the project as a template;
- **the workflow** — using a library workflow, who a step was assigned to, sending steps to a vendor and taking them back, a vendor's answer to a task (accepted, declined with its reason, or a proposed deadline), recorded under the vendor's name, whether you approved or rejected a proposed deadline, open tasks that came back, with nobody on them, because a vendor organization was turned off (the entry gives the vendor and the number of tasks), changes to a step's deadline or to the target languages it runs for, and splitting a step into parts, changing or removing the split, and a part completed or reopened, and views created or cancelled and their tasks completed or reopened;
- **files and jobs** — uploads, renames, deletions, updates from an XLIFF, clearing translations, and downloads: the source file, the final file, a bilingual XLIFF, a bilingual SDLXLIFF and an Excel review file;
- **runs** — pre-translation, **Apply TM**, **Apply MT** and AI steps starting, finishing and failing, plus stop requests and the stopped runs that follow them, with the counts they reached, and re-runs after a failure. A TM or MT run names the memories that gave matches and the MT engine it used, or says why it did nothing, for example **TM skipped: no TM for this language** or **no TM matches**. An AI step run, including a manual one and one that sent nothing, says how many segments it sent to the AI and why it left the others out ([What a run sent and what it left out](/docs/concepts/quality-estimation#what-a-run-sent-and-what-it-left-out)), for example "17 sent; skipped 88 approved (File import), 23 empty". A step that scores confirmed segments adds "N scored" to the line;
- **steps** — completions and rejections, including AI and Pre-translation steps that complete themselves, completed tasks a manager reopened by editing them, and a failed AI run a manager skipped on a hybrid step. A completion quotes the comment left for the next assignee. Completing, sending back or skipping the AI step of a task in error records the error it dismissed;
- **analyses** — runs and deletions.

Narrow the table with the **Type** and **User** filter chips; **Clear filters (N)** resets both.

Automatic actions show **System** as the user. Hover a long entry in **Changes** to read it in full, or click the expand button to widen the column.
