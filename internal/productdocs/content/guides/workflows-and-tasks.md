---
title: "Workflows"
summary: "Build steps and workflows in the library, give a project its workflow and step deadlines, and run, stop or recover Hybrid and AI steps."
order: 60
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - internal/autostep/**
  - web/src/pages/workflows/**
  - web/src/components/WorkflowStepsEditor.tsx
  - web/src/components/workflow/**
  - web/src/components/project/project-event-render-workflow.tsx
  - web/src/components/project/ProjectWorkflowTab.tsx
  - web/src/components/project/ProjectCreateWorkflowCard.tsx
  - web/src/components/JobPipelineActions.tsx
  - web/src/lib/deadline.ts
  - web/src/components/ui/deadline-picker.tsx
  - web/src/components/ui/date-picker.tsx
  - web/src/components/ui/time-input.tsx
  - web/src/lib/time-zone.ts
  - web/src/components/project/BulkJobActionsBar.tsx
  - web/src/components/project/UploadConfirmDialog.tsx
  - web/src/hooks/useJobPipelineActions.ts
  - internal/workflow/**
  - internal/job/**
  - internal/worker/tenant_limit.go
  - internal/stepdef/**
  - internal/workflowlib/**
  - internal/settings/workflow_steps.go
  - internal/settings/step_deadlines.go
  - internal/settings/step_languages.go
limitations:
  - deadline-zone-outside-picker
  - workflow-draft-lost-on-navigation
related:
  - guides/tasks
  - guides/projects-and-files
  - guides/templates
  - guides/ai-engines-and-prompts
  - concepts/quality-estimation
  - concepts/how-a-translation-flows
  - reference/roles-and-permissions
  - reference/segment-statuses
screenshots:
  - workflow-steps.png
  - workflow-step-dialog.png
---

A workflow is the list of steps a job goes through, for example Translation → Review → Proofread. Every job (one file in one target language) walks through the steps in order. Steps are defined once in a **step library**, and workflows are built from them in a **workflow library**; both live on the **Workflows** page. A project and a template take their steps from a workflow in that library. Each step is **Human**, **Hybrid** (an AI engine checks the translations first, then a person reviews) or **AI** (the AI engine checks them and the step completes by itself). The people on the steps work through their [tasks](/docs/guides/tasks).

## Define steps in the step library

Open **Workflows** in the left menu and click **Steps**. Every organization starts with two Human steps, **Translation** and **Review**. They are ordinary steps: rename them, change their type or delete them like any other. The Workflows page is for owners, admins and project managers.

1. Click **New step**.
2. Pick the step type:
   - **Human** — a linguist works and completes the step.
   - **Hybrid** — AI runs first, a human reviews and completes.
   - **AI** — AI runs and completes the step itself.
3. Type a **Name**, for example Review.
4. For a Hybrid or AI step, choose the **AI router**. The router picks the QE+APE engine for each job by its target language; see [AI routers](/docs/guides/ai-engines-and-prompts#send-each-language-to-the-right-engine-with-an-ai-router) for how to set one up. **New AI router** at the bottom of the list opens the AI page in a new browser tab.
5. Click **Create step**.

![The New step dialog: the three step types with a short description each, the step's name, the AI router picker that a Hybrid or AI step needs, the Scope table, and the Approved segments choice.](assets/workflow-step-dialog.png)

Use the pencil on a row to change a step's name, type or AI router. Projects and templates that already use the step keep their own copy, so the change does not reach them. A step can be deleted only when no library workflow uses it.

### Set a step's scope

The step dialog has a **Scope** table with one row per segment type: **MT**, **Fuzzy TM**, **100% TM**, **ICE (101%)**, **File import** and **Human**. Hover a name or a column with a dotted underline to read what it covers.

- **In scope** (Hybrid and AI steps only): the segments the step's AI run takes. A new AI or Hybrid step leaves out Human text. The AI takes only segments waiting for review, so a type this step approves is not sent. At least one type stays in scope.
- **Approve**: segments of that type become **Approved** when the step starts. They are not written to the translation memory until a person confirms them.
- **Lock**: segments of that type get the normal segment lock when the step starts. Anyone who may edit the segment can unlock it.

A Hybrid or AI step also has an **Approved segments** choice under the table, for **Approved** and **Auto-approved** segments of a type in scope:

- **Skip** (the default): they are not sent to the AI.
- **Score and comment**: the AI scores and comments them. Any text it suggests appears in the comment as "Suggested: …". The text, status and translation memory never change.
- **Allow rewrite**: they are reviewed like segments waiting for review. New text from the AI replaces the translation; a rejection without new text sends the segment back to **Needs review**.

Locked segments are never sent. A step's task sends an approved segment once; a later AI step sends it again.

The scope is edited only here. In the list, a step that approves, locks or leaves out a type, or sends approved segments, shows a grey chip, with the details on hover. A step with **Score and comment** or **Allow rewrite** shows **Score approved** or **Rewrite approved**. A project or template step copies the scope when the step is added. Pre-translation follows the job's current step ([how](/docs/concepts/tm-matching#scope-of-a-step)).

## Create a workflow

Open **Workflows** in the left menu. Every organization starts with one workflow, **Default**, built from those two steps. It is an ordinary workflow — rename it, reshape it or delete it like any other.

1. Click **New template**. The **New workflow** dialog opens with Translation → Review filled in. It is the same dialog the **New project** form opens.
2. Type a **Name**.
3. In each row, pick a step from the library. The row shows a **Default assignee** picker; leave **No default** to assign per job later. Someone whose allowed steps leave this step out is listed last, greyed out and marked **Unavailable**. An AI step shows **Automated** instead.
4. Click **Add step** for more rows, drag the handle on the left to reorder, and use the trash icon to remove a row. A workflow can have up to 9 steps.
5. Click **Create**.

Click a workflow's row, or press Enter on it, to open the same dialog on the saved workflow, with **Save** instead. The trash icon deletes it after you confirm. Projects and templates that use a workflow get a copy of its steps, so editing or deleting the workflow does not change them.

## Choose a project's workflow

Open the project and go to the **Workflow** tab. The **Workflow** dropdown lists the library workflows, each with its steps. The same card sits on a template's **Workflow** tab. When a library workflow is chosen, an icon at the end of the dropdown's line opens the **Workflows** page in a new browser tab with that workflow's **Edit workflow** dialog open; hover it to read **Open workflow**. A workflow that is not in the library, such as Raw MT/AI's **Pre-translation**, has no icon.

Pick a workflow and confirm with **Use workflow**. The project gets a copy of the steps and lists them under the dropdown, numbered, each with who picks it up — **Automated** on an AI step — and when it is due. When machine translation fills in files on upload and the project has an MT router, an unnumbered **Pre-translation** row heads the list; the router's name there takes you to the **Machine translation** card, where the router is chosen, and highlights it. The copy belongs to the project. On a running project, steps that jobs have reached keep their place: a workflow that swaps or drops one is refused with a message naming the step.

![A project's Workflow tab: the workflow picker over the project's steps, each with who picks it up and when it is due](assets/workflow-steps.png)

In the **New project** form the same card applies your choice straight away, because nothing is running yet. A fresh form has no workflow chosen, and a project cannot be created without one: **Create project** points at the empty dropdown and frames it red. Its dropdown also has **New template** at the top, which builds a workflow on the spot: type a **Name**, edit the steps (they start as the ones on screen, if any) and click **Create and use** — the workflow is added to your library and used for this project. Steps that arrive with a [template](/docs/guides/templates) or a duplicated project are listed under an empty field until you pick a workflow to replace them.

## Change a running project's steps

On a project's **Workflow** tab the steps are listed with who picks each one up and when it is due. Click **Edit steps** to change them: pick another step from the library, drag a row by its grip to move it, remove it with the trash icon, click **Add step** (up to 9 steps), or change a step's default assignee or deadline.

Steps that jobs have already reached are locked. A lock takes the place of the grip; hover it to see how many jobs reached the step. A locked step can't be swapped, moved or removed, and nothing goes in front of it, but its default assignee and its deadline still change. A step stays reached when a rejection or a clear sends the job back past it.

A project with two or more target languages shows a **Runs for** button on each step. It reads **All languages**, or names the limit, for example *Only DE*. Click it to choose **All languages**, **Only** or **All except**, and tick the languages. A job (one file in one target language) gets a task only for the steps that run for its language, so the first step, the last step and the point up to which **Clear** is allowed are the job's own. Every target language must keep at least one step, and every step at least one language: **Only** needs one ticked, and **All except** needs one left unticked. A locked step's languages still change. The step list names a limited step's languages after it, for example *· only FR*. **Show steps for** above the step list shows one language's workflow: only the steps that run for it, numbered in its own order, each with that language's deadline. **All steps** shows every step again. With seven or more target languages, the languages are in a list you can search. In **Edit steps**, **Edit steps for** works the same way: a language's view lists only its steps, a date set there is that language's own, removing a step takes it off that language only, and a step added there runs only for it. Under the list, **Steps FR skips** has a button for each step that language skips; click one to run that step for it too. The language you pick stays picked when you open or close **Edit steps**. A [template](/docs/guides/templates) or library workflow has no such line: its steps run for all languages. **Duplicate** does not copy it either: the steps of the new project run for all languages.

Nothing is saved until you say so: **Save changes** and **Discard** sit under the list while you edit, and the **Workflow** dropdown stays shut until you use one of them. **Discard** puts the steps back as they were. Changes you have not saved are lost when you go to another tab or page; your browser asks first only when you reload or close it. **Save changes** first says what the save does — how many steps it adds, changes or removes, how many jobs are in progress, and which jobs start a step at once. A job that had finished every step starts the first added step right away, and an added AI step then runs, which may cost money. When a step's languages change, it also says what happens to jobs in progress: a job that has not got to the step follows the change, a job that already reached it keeps its task, and a job already past it does not go back. A job whose task for the step is in a [view](/docs/guides/tasks#share-segments-between-linguists-by-filter-view) keeps that task too, and the preview says so. Click **Save** to apply it. If a job reaches a step while you edit, the save is refused with a message naming the step, and the locks update.

After the save, every job that is not completed follows the new steps when it gets to them, with each step's default assignee. A new default assignee also goes to the jobs sitting on that step, except the jobs they [may not take](/docs/guides/tasks#assign-a-person-to-a-step). Once a save adds, changes, removes or moves a step, the dropdown shows **Edited** beside the workflow's name; a change to assignees or deadlines alone does not. Choosing a workflow there replaces the steps with its copy and clears the mark.

## Pre-translate only, with no linguist

For files that need machine translation and nothing else, switch the **Workflow** card to **Raw MT/AI**; the other choice is **Workflow**. The toggle heads the card in the **New project** form and on a template's **Workflow** tab, where you confirm with **Use Raw MT/AI**. A project gets it when it is set up: once created, a project cannot switch to it or away from it. The steps become one **Pre-translation** step. Each uploaded file is pre-translated (translation memory as the project sets it, then machine translation), and the step then completes by itself, which completes the job. Nobody is assigned to the step and it has no due date. When the MT router has no engine for a job's target language, the step stays open and the file reads [**No MT**](/docs/guides/projects-and-files#upload-files) instead of completing with empty targets; once the router covers the language, **Pre-translate** > **Apply MT** completes it. **Apply MT** is off, in the job menu and in the selection bar, until the project has an MT router; its hint names the router once one is set.

Under Raw MT/AI the card shows the **Pre-translation** row alone, with no dropdown. The row names the project's MT router (**No MT router yet** until one is chosen); click it to go to the **Machine translation** card, where the router is chosen. **Fill in machine translation on start or upload** stays on. The project needs an **MT router**: it cannot be created, or clear its router, without one. A draft or a template may leave it empty until then. Switching back to **Workflow** applies the workflow you had chosen before. With none, the **New project** form and the **New template** page leave the field empty for you to pick one, and a saved template's **Workflow** tab takes the first one in the library. The workflow is built in, so it is not listed on the **Workflows** page.

Nobody can edit the file while it is being pre-translated. After that, an owner, admin or project manager can still [reopen the task by editing a segment](/docs/guides/tasks#reopen-a-completed-task), and so can a customer on a file they sent through the [translation portal](/docs/guides/translation-portal#correct-a-file-in-the-editor). If pre-translation fails, a successful [**Re-run**](#recover-from-a-failed-run) completes the step.

## Set deadlines

Each step carries its own deadline, shown as a pill at the right-hand end of the step's row — on the project's **Workflow** tab and in the **New project** form alike. An **AI** or **Pre-translation** step runs by itself, so its row has no date. On a project, click **Edit steps** first; until then a pill with a number on it has that many languages with a date of their own, and clicking it lists them.

1. Click the pill beside a step. A step with no date yet reads **Set due date**. Pick a day in the calendar and a time below it — choose from the list in 15-minute steps, or type any time such as 17:40, 5:30 PM, 5pm or 530p (a new date starts at 17:00), then click **Done** or anywhere outside. Or click a quick pick on the left — **1 day**, **2 days** or **1 week** from now, at 17:00 — which sets the date and closes the calendar. **Clear** removes the date. The date counts for every target language.
2. For a language due on a different date, click the globe beside the pill. Pick the languages and a date, and use the button under them to add another set. On a project, only the languages the step runs for are offered. A language with no override of its own uses the step's date. The globe is highlighted while a step has any, so a closed row still shows there are some.
3. On a project, the dates are saved with your other changes when you click **Save changes**. In the **New project** form they are kept with the rest of the form.

Deadlines show in your time zone, with the date order and clock (24-hour or 12-hour) you chose; the time list and the pills follow the same clock. The zone is the **Time zone** setting under **Date and time**. See [Settings](/docs/reference/settings). Hover a pill, or look at the project's **Deadline** field, for the exact date and time, for example *Sep 30, 2026, 5:00 PM*. To enter a time given in another zone, such as 17:00 New York, pick that zone in the list under the calendar before you close it. The field then adds the offset to the time. The date is saved as that moment; the zone is not kept, so the next time you open it, it shows in your own zone.

A step nobody has dated falls back to the project's own deadline, so one date on the project gives every task a date. Most specific wins: a language's override, then the step's date, then the project's.

Files uploaded later inherit these dates — the upload itself asks nothing about them. On a project that is already running, saving also re-dates the jobs sitting on a step: a step still waiting or in progress gets the new date, a step someone already finished keeps the date it had, and a date set on a single job with **Set deadline** is replaced.

The dates belong to the project: a library workflow and a [template](/docs/guides/templates) carry none. Picking a different workflow replaces the steps, and the dates on them with it.

## Hybrid and AI steps

When a job reaches a Hybrid or AI step, the step's [AI router](/docs/guides/ai-engines-and-prompts#send-each-language-to-the-right-engine-with-an-ai-router) picks the QE+APE engine (quality estimation and automatic post-editing) for the job's target language and runs it. The engine checks every machine-translated segment and approves the good ones automatically. A target language the router has no rule and no default engine for is not checked: on a Hybrid step the assignee reviews everything, and an AI step completes itself with nothing approved. **Re-run AI step** on such a job says the router has no engine for the job's target language.

- On a **Hybrid** step, the rest go to the assignee for review. While the AI runs, the task is locked: its card on the **Tasks** page shows a **QE+APE running** badge, and the job's own badge counts the batches, for example **AI step (QE+APE): 30 / 880**. It unlocks by itself when the check is done — no need to reload.
- On an **AI** step, nobody is assigned. The step's tasks on the project's **Tasks** tab and the step list show **Automated**, and in the CAT editor the current-step chip's tooltip says the step completes itself. When the check is done, the step completes itself and the job moves on to the next step. The next step starts with every segment unconfirmed; the ones the AI approved show a grey check with sparkles in the status column, as the [segment statuses](/docs/reference/segment-statuses) page describes. An AI step can also be the last step; the job is then completed.

An engine that uses a **Comment only** prompt (see [AI](/docs/guides/ai-engines-and-prompts)) can run on either step type, but it works differently. It only adds AI comments and approves nothing, so a Hybrid step still sends everything to the assignee, and an AI step completes itself with nothing approved.

Managers can run the check again with **Re-run AI step** in the CAT editor toolbar, or halt a run that is still going with **Stop**. When the run ends, the toast reads **AI step complete** with what the run did, for example *17 sent, 112 skipped*. A run that sent nothing says why instead, for example *Nothing sent: 88 approved (File import), 23 empty*.

Every run, started by itself or by hand, also writes this summary to the project's **History** tab and to a grey chip beside the toolbar buttons on the task in the editor: [What a run sent and what it left out](/docs/concepts/quality-estimation#what-a-run-sent-and-what-it-left-out). In **History**, a run that scored confirmed segments adds the count, for example *9 scored*.

## Runs that wait in the queue

A server can limit how many pre-translations and AI step runs one organization has going at once; servers hosted by OpenLoc do. A run over the limit stays queued and starts by itself when a place is free. Its job's badge reads **Queued for pre-translation** or **Queued for AI step**, and a task waiting for its AI run stays locked, as during the run.

## Stop a running pipeline run

While a job is being pre-translated (**Apply TM** or **Apply MT**) or its QE+APE step is running, a **Stop** button sits with the other job actions in the CAT editor toolbar. It is also in the [selection bar](/docs/guides/projects-and-files#select-tasks-and-act-on-them) on the project's **Tasks** tab while a selected job is running — handy for a run that started by itself after an upload.

Click **Stop**. The run first finishes the chunk of segments it is working on, so the button reads **Stopping…** and the job's badge turns amber with the same word. A run that is still queued for a place under the server's limit stops within about 40 seconds. When the chunk is done:

- Every segment translated (or checked by the AI) before the stop is kept.
- The job ends its run and the CAT editor header shows an amber note. After pre-translation it reads *Stopped — 1230 / 22857 segments translated; run Pre-translate again to resume*. After a QE+APE step it reads *Stopped — 1230 / 880 segments reviewed; use Re-run AI step to resume*.
- To carry on, run **Pre-translate** again (or **Re-run AI step**). It picks up where the stopped run left off; finished segments are not done a second time.

The assigned person can stop a run, and so can any owner, admin or project manager. If nothing is running any more, or a stop is already on its way, you get a message saying so. Both the stop request and the end of the run are recorded in the project's **History** tab.

## Recover from a failed run

When pre-translation or an AI step fails, the task the job is on shows **Error**: red on the project's **Tasks** tab and in the CAT editor's step chip, with the error message in a row under the editor's toolbar. While the system waits to retry the run by itself, the job shows as running with a yellow badge, "Retrying … after an error". Hover the badge on the **Tasks** tab to read the last attempt's error; in the CAT editor a yellow note under the toolbar shows the same label and error. **Error** appears once the last attempt fails. An AI step is tried at most three times. Rate limits, timeouts, an unreachable provider and provider server errors are retried. An error that no retry can fix fails on the first attempt and appears at once, such as a provider that rejects the API key, a provider account with no credit left, or a machine translation engine that does not translate the job's language pair. The failure notification goes out at once too.

Nobody can edit a task with an error. The grid is read-only, **Pre-translate**, **Re-run AI step** and **← Reject** are hidden, and the end of the editor's breadcrumb line offers two buttons:

- **Re-run** runs the failed automation again, and **Re-run queued** confirms it. A failed pre-translation runs TM and MT again, skipping segments that already have a translation; like **Pre-translate**, it is offered only while the job is in its first step. Owners, admins and project managers can re-run either kind; the linguist assigned to the job can re-run a pre-translation.
- **Complete step →** (or **Complete final step ✓**) accepts the error: the step is completed as it is and the job moves on without the error. The project's **History** tab notes the error that was dismissed. The usual rule applies for [who may complete](/docs/guides/tasks#complete-a-step).

When the AI run of a **Hybrid** step fails, owners, admins and project managers also see **Skip AI step** in the error row. It clears the error and leaves the step in progress, so the assignee works the machine translation without the AI check. The project's **History** tab records the skip and the error it cleared.

To re-run several jobs, or skip the AI step on several Hybrid jobs, select their tasks in error on the project's **Tasks** tab and click **Re-run** or **Skip AI step** in the [selection bar](/docs/guides/projects-and-files#select-tasks-and-act-on-them).
