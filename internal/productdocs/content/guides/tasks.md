---
title: "Tasks"
summary: "Follow and assign a project's tasks, hand a step to a vendor, work from the Tasks page, and complete, reopen or send back a step."
order: 20
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - web/src/components/project/SplitTaskDialog.tsx
  - web/src/components/project/BulkSplitButton.tsx
  - web/src/components/project/FilteredViewDialog.tsx
  - web/src/components/project/BulkFilteredViewButton.tsx
  - web/src/components/project/BulkCancelViewButton.tsx
  - web/src/components/project/ViewTaskActionsBar.tsx
  - web/src/components/project/ImportFileAction.tsx
  - internal/pipeline/export_view_task.go
  - internal/file/reimport_view_task.go
  - web/src/components/project/task-matrix/StepViewTasks.tsx
  - web/src/components/project/task-matrix/task-cell-view.tsx
  - web/src/components/editor/CompletePartControl.tsx
  - web/src/pages/TasksPage.tsx
  - web/src/components/task/**
  - web/src/lib/task-filters.ts
  - web/src/lib/task-sort.ts
  - web/src/components/TaskControls.tsx
  - web/src/components/RejectStepDialog.tsx
  - web/src/lib/rollback.ts
  - internal/workflow/service_reject.go
  - web/src/components/CompleteStepDialog.tsx
  - web/src/components/editor/ScopeCompleteDialog.tsx
  - web/src/lib/current-task.ts
  - web/src/lib/task-edit.ts
  - internal/taskedit/**
  - web/src/components/project/AssignConfirmDialog.tsx
  - web/src/components/project/BulkAssignMenu.tsx
  - web/src/components/AssignmentSection.tsx
  - web/src/components/project/BulkJobActionsBar.tsx
  - web/src/components/project/task-matrix/**
  - web/src/components/project/BulkDeadlineButton.tsx
  - web/src/lib/completion-copy.ts
  - web/src/lib/project-logic.ts
  - web/src/lib/deadline.ts
  - web/src/components/ui/deadline-picker.tsx
limitations:
  - filtered-view-groups-long-step
related:
  - guides/workflows-and-tasks
  - guides/cat-editor
  - guides/projects-and-files
  - guides/notifications
  - guides/customers-and-vendors
  - guides/translation-memory
  - reference/segment-statuses
  - reference/roles-and-permissions
screenshots:
  - tasks.png
---

A task is one workflow step of one job (one file in one target language). People find the tasks assigned to them on the **Tasks** page and finish them in the CAT editor with **Complete step**. Managers follow every step of every job on the project's **Tasks** tab.

## Follow a project's tasks

The project's **Tasks** tab lists each job under the workflow step it is at, with who has the task, when it is due, and its state as a colour. **Expand** shows every step of every job in one grid. See [The Tasks tab](/docs/guides/projects-and-files#the-tasks-tab).

## Assign a person to a step

When a file is uploaded, every Human and Hybrid step of each job gets that step's default assignee. To change who does a step, or when it is due:

1. On the project's **Tasks** tab, [select the tasks](/docs/guides/projects-and-files#select-tasks-and-act-on-them). The tab shows each job's current task; to pick a step that has not started yet, click **Expand** and select it there.
2. In the bar that appears, click **Assign** and pick a member. The members come first, then your [vendors](#hand-a-step-to-a-vendor). Members are listed best match first: people who may take the tasks, then the closest language pair (the job's own pair, then the same languages in another locale, then no pairs set, then other pairs), then a person whose own domains include the project's **Domain**, then linguists, then fewer active jobs, then name; people who may not take the tasks come last. Under each name a short line says why, for example *en→de match · 3 active jobs*; an active job is one whose current step is theirs and in progress. Type in the search box at the top of the menu to narrow the list by name (roles and reasons are not searched); **No matches** shows when nothing fits. The first match is highlighted, and Enter picks it unless it is greyed out. A name is greyed out, with the reason under it, when that person or vendor may not take one of the selected tasks. A vendor none of whose people has a task's language pair can still be picked; it shows a note such as *nobody for en→de*.
3. Check the **Confirm assignment** dialog, then click **Assign**. It names who gets the tasks and on which step, and lists each task's language, file and due date (the first five, then how many more). Hover a due date for the exact time. When the tasks are on different steps, each line also names its step. It also says whose tasks it takes over and which tasks are already with that person. **Cancel** changes nothing.
4. Optional: click **Set deadline** to pick a due date, in the same calendar as a step's own date, then click **Done**, or click a quick pick to apply it at once. **Clear** removes the due date instead. Closing the calendar any other way changes nothing.

A step that has not started can get its person and due date ahead of time. The person gets a heads-up right away, keeps the step when the job reaches it, and gets a second [notification](/docs/guides/notifications#know-which-events-create-a-notification) when it is ready to start. The default assignee fills only a step nobody is on.

**Assign** and **Set deadline** act on exactly the steps you selected, including steps that have not started yet. **Assign** skips steps that are already completed. Both skip AI and Pre-translation steps, which take neither a person nor a date. Assigning needs the owner, admin or project manager role.

A person or vendor may take a task only when their [limits](/docs/guides/customers-and-vendors#set-a-members-roles-and-language-pairs-owner-or-admin) allow it:

- **Language pair:** the person has the job's pair. Owners, admins and project managers may take any pair.
- **Steps:** **Any step**, or a list that holds the task's step.
- **Domains:** **Any domain**, or a list that holds the project's **Domain**. A project with no Domain passes only **Any domain**.

If one selected task is not allowed, **Assign** assigns none of them. The limits count only when a task changes hands: a task someone already holds stays with them. A step's default assignee who may not take a job is skipped when the file is uploaded or the job reaches the step, as if the step had no default.

A member whose access is disabled is not in the **Assign** list or in a step's default assignee picker. Neither is a customer: a customer takes no task and is never a step's default. Disabling a member unassigns their open tasks and clears every step default that named them.

## Hand a step to a vendor

A task can go to one of your [vendor organizations](/docs/guides/customers-and-vendors#run-a-vendor-organization) instead of a person. Owners, admins and project managers can do it in two ways:

- **Assign** on the project's **Tasks** tab lists your vendors after the members.
- In **Edit steps**, a step's default assignee picker offers your vendors, marked **Vendor**, next to the members. A step has a person or a vendor as its default, not both. The picker offers vendors on a project's or a template's workflow, not on a workflow in the library.

Setting a vendor as a step's default moves the step's open tasks that it may take to the vendor, and tasks that reach the step later go to the vendor too. A task that is already with a person or a vendor keeps them when the job reaches it.

A vendor you have disabled is not offered in either picker and cannot get tasks. Disabling it returns its open tasks to you with nobody assigned and clears every step default that named it.

A vendor **On hold** takes no new tasks either, and the pickers leave it out. Its open tasks stay with it. A step whose default is a vendor on hold starts with nobody on it, and the default stays for when the vendor is **Testing** or **Active** again. Sending a job back to a step a vendor on hold did reopens the step with nobody on it, not with the vendor.

The matrix, the step chips and the **Tasks** page show the vendor's name where a person's name would be, and the **Assignee** filter lists the vendor. The vendor's admins and project managers pass the task on to their own people; you never see who does it. The vendor organization gets the step's notifications.

A task sent to a vendor waits for the vendor's answer, with no time limit. On the project's **Tasks** tab (matrix and step tables) and on the **Tasks** page, a chip shows until the vendor plainly accepts:

- **Waiting for** the vendor (yellow): no answer yet.
- **Proposed due:** and the date (blue): the vendor asks for another deadline. On the project's **Tasks** tab, in the matrix and the step tables, click the chip: its menu names the vendor's full date and offers **Approve deadline** and **Reject deadline** for that task. To answer several tasks, select them and use the same two buttons in the selection bar. Approving makes it the task's deadline and the vendor starts. Rejecting keeps the deadline and the vendor answers again.
- **Declined by** the vendor (red): hover for the reason. The task is back with you, unassigned, until you assign it again. Completing the previous step does not send it back to the step's default vendor.

Changing the deadline of a task with a proposal asks the vendor again. The project's **History** tab records the vendor's answers under the vendor's name, and your verdict.

The deadline you set stays yours: the vendor sets its own, never later than yours, for its people (see [Work as a vendor](/docs/guides/customers-and-vendors#work-as-a-vendor)), and you never see it. If you move a task's deadline, or the step's deadlines on the **Workflow** tab, earlier than the vendor's date, or approve a proposed deadline earlier than it, the vendor's date moves to the new deadline and the vendor's managers are notified. A later deadline leaves it alone. Taking the task back from the vendor drops the vendor's date.

## Split a task between linguists

Owners, admins and project managers can split one task into parts, so several linguists work on a big file at once. Each step splits on its own: translation can have three parts while review has one person.

1. On the project's **Tasks** tab, select one task and click **Split** in the [selection bar](/docs/guides/projects-and-files#select-tasks-and-act-on-them).
2. In the **Split task** dialog, set the number of parts, from 2 up to the number of segments in the file (at most 50). The dialog cuts the file into parts of about the same number of words. On a task that is already split, the dialog shows its parts. A new number of parts cuts the file again, and each part keeps its linguist and due date. While a part is completed, the number of parts stays the same. To cut the file evenly again without changing the number, click **Split evenly by words**.
3. For each part, check the segment it starts at (numbered as the editor numbers them) and pick a linguist and a due date. The dialog shows each part's segments and words. The parts always cover the whole file.
4. Click **Save**. On a task that is already split, **Save** turns on once you change something.

On the **Tasks** tab and in **Expand**, each part shows as a row under its task, with its segments, words, linguist and due date. On the **Tasks** tab, click a part's row to open the editor at the part's first segment.

Change the parts at any time. **Merge**, in the dialog or next to **Split** on a split task, asks first, then makes the task one task again, with nobody assigned: assign it again as usual. A completed part keeps its segments and linguist until you click **Reopen** next to it in the dialog. A task handed to a [vendor](#hand-a-step-to-a-vendor) cannot be split, and a split task is not assigned as a whole: on one split task, **Assign** opens the **Split task** dialog to pick each part's linguist; with several split tasks selected it is off, and in a mixed selection it skips the split ones.

Each part's linguist sees the job on their **Tasks** page, with the words and due date of their own part. They open the whole file in the editor, which shows their part's due date. Only the segments of their own part can be edited; the rest are read-only. They click **Complete part** instead of **Complete step**, and the last part completed completes the step. A manager's **Complete step** completes every part. [Sending the job back](#send-a-step-back-reject) reopens the parts. While a task is split, only a manager can re-import the file, clear the whole file or run **Apply TM** or **Apply MT**.

## Share segments between linguists by filter (view)

Owners, admins and project managers can pool the segments of several files and share them out by filter, so repeated text and fuzzy matches go to the linguists who suit them.

1. On the project's **Tasks** tab, select the tasks of one workflow step in one target language, from two or more files, and click **Create view**. The button is greyed out, with the reason in its tooltip, for a completed or automated step, a task with a vendor, a split task, or tasks of different steps or languages.
2. The **Create view** dialog opens with one **Repetitions** task (every copy of a repeated segment, in every file). **Start from** fills in a common set of tasks: **Repetitions + Not captured**, or **One task per TM match band** (101, 100, 95–99, 85–94 and 75–84 percent). **Add TM match task** adds a task with a from–to percent range, set to 99–101, up to a limit the button's tooltip names; **Add Repetitions task** puts a removed Repetitions task back, at the top. Drag the two handles of a task's slider to set its range, or use the arrow keys (Page Up and Page Down move by 10); from 50 % up it moves one percent at a time, below 50 % five. A segment that matches several tasks goes to the first: a task whose range overlaps an earlier task's shows a warning naming that task and the shared percents, which go to it. One overlap shows at a time; the next one shows once that one is gone. A task that would hold no segment blocks **Create**; **Remove empty tasks** in the message removes all of them at once.
3. Pick a linguist and a due date for each task. A bar at the top shows the words of the selected tasks: **Repetitions** first, in gold, then the other words at each TM match percent, one shade of blue per percent (50 % and below share one), stronger for a higher match, and **No match** in grey; hover a part for its segments and words. Each task shows its segments and words, and its colour matches what it takes in the bar. A **Not captured** task takes every other segment and shows only when some are left.
4. Click **Create**; the button says how many tasks it creates, such as **Create 3 tasks**.

The selected tasks become read-only and have no linguist of their own: they cannot be split or assigned, and **Complete step** is off in the editor (hover for the reason). They complete by themselves, all together, once every task of the view is completed. Nothing can be added to a view after it is created.

A step that has a view shows **Tasks** and **Views** in its header. On **Tasks**, the joined files of each view sit together under one row: a box that selects all of them (they have no box of their own and no **Assignee**), a **View 1** chip and how many files the view joins (a step's views are numbered in the order they were made, and **Views** heads each view with the same chip), and **Show views**; tasks in no view follow under the **Other tasks** chip. A view's files are picked on their own: ticking them clears other picks, and ticking another file clears them. With a view's files picked, the selection bar offers **Open in editor**, **Cancel view** (see below; with several views picked it names their number, **Cancel 2 views**, for example), **Clear** and **Delete**; deleting a file of a view that is not done cancels the view, and its other files go back in the background. When a segment of the view's files was split or joined after the view began, the delete is refused and nothing is deleted. The view is created in the background: until it is ready its row says **creating…**, and if creating fails it says **failed**; hover it for the reason, and cancel the view to try again.

**Views**, or **Show views**, lists each view of the step (**Show views** scrolls to its own view and rings it until your next click or key press): a line naming its files, then one row per task, like the step's file rows: its words (hover for its segments), linguist, and **Done**, its due date or **No due date**. Click a row to open that task in the editor. A manager ticks tasks, or all of a view's tasks with the box in its header, and the selection bar acts on them:

- **Open in editor**, **Download** and **Update from file** take one task. **Download** offers the bilingual choices of a task's download menu, **Bilingual XLIFF**, **Bilingual SDLXLIFF**, **Review file (Word)** and **Review file (Excel)**, each with only the task's segments: one file per joined file it holds segments of, in a ZIP when there are several. A view task has no translated file or source file to download: it holds only some segments of its files. **Update from file** takes one of those files back after work in another CAT tool, finds its file by the name inside it, and changes only the task's segments; it shows the same preview as a file's **Update from file**.
- **Assign** gives the open tasks to a member (a view's task is not handed to a vendor), after a confirmation; **Set deadline** sets their due date.
- **Complete** completes the open tasks, after asking. **Reopen** reopens the completed ones; it is refused once every file of the task has moved to its next step.
- **Cancel view** shows once every task of a view is ticked.

Ticking a view's tasks clears other picks on the page, and the other way round; switching a step between **Tasks** and **Views** clears every tick. **Cancel view** asks first: every segment of the view's files goes back to how it was when the view began, so the work done in the view is dropped and cannot be brought back; the view's tasks are removed with their linguists and due dates, and the joined tasks are normal tasks again with nobody assigned. Once the view is done, when its files moved on to their next step, **Cancel view** is off and its hint says why, even if a send back reopened them later. It is refused, and the view stays as it is, when a segment of its files was split or joined after the view began. Otherwise cancelling runs in the background: the view's row says **cancelling…**, its tasks take no more work, its files' segments cannot be split or joined, and the view is gone once every segment is back. The **Tasks** tab then updates by itself, and an editor open on the view's files reloads to show the text as it was. On an [archived](/docs/guides/projects-and-files#archive-a-project) project a view cannot be created, cancelled or changed, and its tasks are not on anyone's **Tasks** page: the **Tasks** tab shows no **Create view** or **Cancel view**, the **Views** list has no boxes, and ticking a view's files offers only **Open in editor**. In the **Expand** view, a joined file shows its view's chip with how many of the view's tasks are done, such as **View 1 · 1/3 tasks done**, which opens a menu listing the view's tasks. Picking a joined file's cell there picks all the view's files, as the box on **Tasks** does. [Sending a job back](#send-a-step-back-reject) reopens the view's tasks.

Linguists see their tasks, and get a [notification](/docs/guides/notifications#know-which-events-create-a-notification), once the view is ready. Their **Tasks** page shows one card per task, **View:** with the task's filter and the number of files. A card opens the [multi-file editor](/docs/guides/cat-editor) on that one task: it lists only the segments of that task, in the files that hold one, and nothing of another task. They click **Complete task** instead of **Complete step**, which completes only that task, also for a linguist who holds two tasks of one view. A manager who holds a task of the view completes it the same way. Once every task of the view is completed, all the joined files move to their next step together, and close after their last step, in the background, so it can take a moment; the **Tasks** tab shows them at their next step by itself once they have moved. A linguist who holds none of the view's tasks sees the files read-only. While a view is in progress, only a manager can re-import a file, clear a whole file or run **Apply TM** or **Apply MT** on it.

## Work from the Tasks page

Open **Tasks** in the left menu. Each card is one job where you are the assignee of the current step. Owners and admins see every assigned task in the organization, and each card names the person (or the vendor) after **Assignee:**; everyone else sees only their own. Linguists see only this page and **API** in the menu.

A card shows:

- The file name, and the due date of the step as plain text, for example **Due in 3d · Sep 15, 5:00 PM**. It is red when overdue and amber within 24 hours, grey otherwise; see [Read deadlines](#read-deadlines). A **QE+APE running** or **QE+APE queued** badge beside the name means the task is locked until the run ends; see [Runs that wait in the queue](/docs/guides/workflows-and-tasks#runs-that-wait-in-the-queue).
- **Step:** with the step you are assigned to, and the progress: translated segments out of the total, such as **1,500 / 2,400 segments**, or the word count.

Click a card to open the job in [the CAT editor](/docs/guides/cat-editor) in a new browser tab; the task list stays open in the first one. The file name is a link, so middle-click and Cmd/Ctrl+click work too.

To work through several files in one editor grid, tick the checkbox on each card and click **Open in editor** in the bar that appears. The files must be of one project and one target language, and at most 500 can open together; the button is greyed out with the reason in its tooltip otherwise. **Complete step** in that editor [completes each file's step](#complete-a-step) on its own.

The nearest deadline comes first, and tasks with no deadline come last. To change the order, open **Sort**, after the filters, and pick **Deadline**, **Project**, **Word count**, **Progress** or **Created**. Each starts the natural way round, for example the largest word count first; the arrow button next to **Sort** reverses it. Tasks with no deadline stay last both ways. The page shows 50 tasks at a time; **Load more** shows the next 50.

- The search box finds a file name or a project name.
- **Step** shows only the tasks on one step. Type in the box at the top of its list to find a step by name.
- **Deadline** shows **Overdue**, **Due within 24h**, **Due within 7 days** or **No deadline**.

**Clear filters (N)** removes them all and keeps the order; the number counts the search and each active filter. Tasks of an archived project are not listed, and their steps are not in the **Step** filter. Opening one of them from the project shows an **Archived** chip in the editor with no actions; every edit is refused until the project is unarchived, which brings the tasks back as they were.

The filters and the order are kept in the page address, so a reload keeps them and you can bookmark the view. Your browser also remembers the order you last picked, so the page opens in that order next time; a link with its own order still shows that order.

![The Tasks page listing assigned jobs](assets/tasks.png)

## Complete a step

A chip at the top of the CAT editor names the job's current task and shows its state — see [Open the editor](/docs/guides/cat-editor#open-the-editor-and-find-your-way-around).

1. Finish your work. Confirm each segment with Cmd/Ctrl+Enter.
2. Click **Complete step →** (or **Complete final step ✓** on the last step).
3. A dialog opens. If segments are left unapproved, it counts the drafts, untranslated segments and locked unconfirmed segments (locked segments that a bilingual file brought in without a confirmation; **Approve all and complete** leaves them as they are) and offers **Approve all and complete** next to **Complete step** — see [Complete the step](/docs/guides/cat-editor#complete-the-step). Completing with segments left is a choice, not a block. Text that was typed but never confirmed is handed over as it is, and each of those segments gets an entry in its **History**, under the name of the person who typed it. Those entries are not marked **Approved**, because nobody confirmed them.
4. Optional: write a **Comment for next assignee**. Whoever works the next step sees it in the editor, on a chip beside the toolbar buttons such as **Comment from Translation**, which opens by itself the first time they open the task (see [Read the task controls](/docs/guides/cat-editor#read-the-task-controls)); the project's **History** tab quotes it too, the next assignee's [assignment notification](/docs/guides/notifications#know-which-events-create-a-notification) carries it, and the project's [**Tasks** tab](/docs/guides/projects-and-files#the-tasks-tab) marks the task it was handed to. Completing without a comment leaves the next step with none. The final step has no next assignee, so its dialog has no comment box.
5. Click **Complete step** or **Approve all and complete**.

The job moves to the next step and its assignee gets a notification: the person already put on that step, or else the step's default assignee. If the next step is an AI step, it runs and completes itself, and your comment goes on to the step after it. Completing the final step does more. The dialog lists it:

- Mark the job as completed.
- Save the human-approved segments to the translation memory.

If the segments cannot be saved to a translation memory the project writes to, the final step is marked done but the job stays open. Complete the job again to retry; a segment no memory can ever store is skipped.

An AI or Hybrid step run reports what it sent to the AI and why it left the other segments out. While the task is in progress, a grey chip beside the editor's toolbar buttons shows it: [What a run sent and what it left out](/docs/concepts/quality-estimation#what-a-run-sent-and-what-it-left-out).

The assigned person can complete a step, and so can any owner, admin or project manager. A linguist who is not the assignee cannot complete it, even when nobody is assigned. A customer completes only the task their own edit reopened on their portal project, never a Pre-translation step.

In a vendor organization, a linguist completing a task hands it to their own organization, not to the client, and the comment they write stays there. The comment for the next assignee is the one the vendor's admin or project manager writes when delivering; see [Work as a vendor](/docs/guides/customers-and-vendors#work-as-a-vendor).

You can also complete several jobs at once: on the project's **Tasks** tab, [select their current steps](/docs/guides/projects-and-files#select-tasks-and-act-on-them) and click **Complete step** in the bar.

In an editor grid with several files, **Complete step** lists every open file you can complete, each with how many segments it would leave unapproved. The dialog takes one comment for all the next assignees and, when some file still has drafts, offers **Approve all and complete**. Each file's step is completed on its own. A file that could not be completed stays open, and the dialog lists it with the reason, for example segments that could not be approved.

## Save a task to the translation memory

Owners, admins and project managers can save a task to the translation memory in any workflow step, without completing the step or the task: **Save to TM** in the CAT editor toolbar. See [Save to TM without completing](/docs/guides/translation-memory#save-to-tm-without-completing).

## Reopen a completed task

When a job's workflow is done, the editor opens on its last step, marked **Completed**. Linguists see it with a **Read-only** badge. Owners, admins and project managers see *Edit a segment to reopen this task.*, and so does a customer on a file they sent through the translation portal.

1. Edit a segment. When the change is saved, **Task reopened** appears and the step is in progress again. The job is open again too, and a project that [completes itself](/docs/guides/projects-and-files#project-status) goes back to **In progress**.
2. When you are done, click **Complete final step ✓**, as for any [step](#complete-a-step).

A customer who reopens the task becomes its assignee, so they can complete it. A customer has no **Tasks** page; they reach the task from the file in the editor. While any other task of their project is in progress, a customer's edit is refused with *Your request is still being worked on. You can correct it once it is finished.*

The project's **History** tab records that you reopened the step by editing it.

Splitting or joining a segment does not reopen a completed task. Both need a task that takes edits, so reopen it by editing a segment first.

## Send a step back (reject)

The **← Reject** button sits next to **Complete step** at the right end of the CAT editor's top line. It is not shown when there is no earlier step you can send the job to, nor on a task with an [error](/docs/guides/workflows-and-tasks#recover-from-a-failed-run).

![Completing a step moves the job to the next one. Rejecting sends it back to an earlier step you pick.](assets/workflow-step-lifecycle.svg)

1. Click **← Reject**. The dialog shows the whole workflow, with the state of each step.
2. Pick the step to send the job back to. The nearest earlier Human or Hybrid step is picked for you. The current step, later steps and Pre-translation cannot be picked; point at a greyed-out step to see why.
3. Type a **Rejection reason** (optional but helpful).
4. Click **Send back to** and the step's name.

The step you picked opens again and its assignee gets a notification. The editor shows a red banner headed **Sent back from Review** with your reason. The steps between the two start again, in order, when the job moves forward. Each of them gets back the statuses it ended with on every segment nobody has changed since; a changed segment starts unconfirmed. The same rule applies as for completing: the assigned person or a manager. As when [completing a step](#complete-a-step), text that was typed but never confirmed gets a **History** entry under the name of the person who typed it, not marked **Approved**.

When the step you send the job back to was done by a [vendor](#hand-a-step-to-a-vendor), you reject it the same way. The task then goes to the vendor's admins and project managers, who get the notification with your reason and pass the task on with a comment of their own. The vendor's linguists read only that comment, never your reason. See [Work as a vendor](/docs/guides/customers-and-vendors#work-as-a-vendor).

The reopened step gets back the segment statuses it ended with. A segment whose text changed after that step comes back unconfirmed, without its AI score, and so does a segment an AI step after it scored. A segment you split, or the result of a join, also comes back unconfirmed: a status the earlier text earned is not restored.

### Run the AI again

Sending the job back to an **AI** step runs that step again. On a **Hybrid** step, tick **Run the AI again** to do the same, for example after you changed the engines its AI router picks. Only owners, admins and project managers can run the AI again.

The AI then reviews every translated segment that is not locked, on its current text — text people wrote included. It may rewrite that text, and its verdict replaces their approval. An AI step then completes itself as usual; on a Hybrid step the assignee reviews the result.

## Read deadlines

A project has one deadline. Each step assignment has its own deadline too. Both show as a colored pill, on the project list and the project's **Tasks** tab. The **Tasks** page shows the same wording as plain text, coloured only when overdue (red) or due within 24 hours (amber); every other deadline is grey.

| Pill | Meaning |
|---|---|
| **Overdue 3d** (red) | The deadline has passed. |
| **Due in 5h** (amber) | Less than 24 hours left. |
| **Due in 3d** (blue) | Between one and seven days left. |
| **Due Sep 20** (grey) | More than a week away, or the work is finished. A completed project or job always shows its due date this way, never as **Overdue**. |
| **No due date** | No deadline set. |

Hover a pill to see the exact date and time. Every deadline is written in your time zone, the **Time zone** setting under **Date and time** in [Settings](/docs/reference/settings); the text carries no offset. Deadline pickers open in that zone and have their own zone selector for entering a time in another one. Deadline reminders are sent as notifications, and stop while the project is archived; see [Notifications](/docs/guides/notifications).
