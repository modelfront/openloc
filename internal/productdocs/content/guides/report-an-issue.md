---
title: "Report an issue"
summary: "Send a bug, an enhancement, a feature request, a question or feedback to the support team, and follow the answer."
order: 125
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-16
sources:
  - web/src/components/issues/**
  - web/src/pages/issues/**
  - web/src/lib/issue-context.ts
  - web/src/lib/issue-labels.ts
  - web/src/lib/tracker-embed.ts
  - internal/tracker/**
  - internal/mcp/register_issues.go
  - internal/mcp/backend_direct_issue_access.go
  - internal/mcp/backend_direct_issues.go
  - internal/chat/playbooks/report-an-issue.md
  - web/src/components/chat/ConfirmAction.tsx
  - web/src/components/chat/ChatEmptyState.tsx
  - internal/chat/light_report.go
  - web/src/components/chat/ChatScreenshotRequest.tsx
  - web/src/components/chat/ChatRepeatRequest.tsx
  - web/src/lib/action-trail.ts
  - web/src/lib/watch-recording.ts
  - web/src/lib/screenshot.ts
related:
  - guides/notifications
  - guides/ai-assistant
---
Anyone in your organization can report a bug or ask for an improvement. The report goes to the OpenLoc support team's issue tracker, and you follow the answer in the app: **Reported issues** shows the tracker's pages inside OpenLoc.

## Send a report

1. Click your name in the top right and choose **Report an issue**.
2. Pick the kind of report:
   - **Bug**: something does not work as it should.
   - **Enhancement**: something works, but could work better.
   - **Feature request**: something OpenLoc does not do yet.
   - **Question**: something about OpenLoc you could not find out. The support team answers it.
   - **Feedback**: what you think of OpenLoc. The support team reads every feedback; no reply is promised.

   A question or feedback has no severity, no priority and no title: skip to the area, the text and the files. The server titles it from the first words of the text.
3. For a bug, pick the **Severity**:
   - **Minor**: a small problem; your work goes on.
   - **Major**: a real problem, but there is a way around it. This is the default.
   - **Critical**: an important part does not work, and the way around it is hard.
   - **Blocker**: you cannot continue your work.
4. Pick the **Priority**, for a bug, an enhancement or a feature request. Nothing is picked for you, and the form does not send without one:
   - **Low**: it can wait.
   - **Medium**: it matters, but your work goes on.
   - **High**: it blocks your work.
5. Pick the **Area** of OpenLoc it is about, such as **Editor**, **Translation memory**, **Workflow**, **Projects and templates**, **Tasks**, **Vendor management**, **AI assistant (chat)** or **MCP server**. You can pick several. Leave it empty, or pick **Other**, when none fits; **Other** next to other areas stays as you picked it.
6. Give it a **Title** and describe **What happened?** For a bug, say what you did, what you expected and what happened instead. A question shows **Your question** instead, and feedback **Your feedback**, with no title.
7. To add files, click **Attach files**, or paste or drop an image into the description. An image goes into the text where your cursor is and shows there; other files stay in the list below. Any type of file is accepted: screenshots, logs, the document you were working on. You can attach up to 10 files of 25 MB each.
8. Click **Send report**; for a question the button reads **Send question**, for feedback **Send feedback**. The thanks that follows says what happens next: a question is answered and you get a notification, feedback is read.

The support team may change the kind, the severity or the area after reading your report. When a report becomes a bug, its severity starts at **Major**; when a bug becomes any other kind, it loses its severity.

## Edit a report

Open the report to fix what you sent.

- **Kind, severity, areas and priority:** pick another value under **Classification**, and add or remove areas in the same box; it saves at once. The reporter and a manager who sees the report can do this. A priority can be changed, not removed. A report that becomes a bug starts at **Major**, and a bug that becomes something else loses its severity. **Severity** shows for bugs only. The conversation records "changed the kind to …"; nobody in your organization is notified.
- **Title:** click the pencil next to the title in the breadcrumb.
- **Description:** click the pencil next to it. The form holds the whole text and replaces it; press Ctrl+Enter (Cmd+Enter on macOS) to save or Escape to cancel. It takes no new files; attach them to a reply.

Only the reporter and the support team edit the title and the description, so a manager who did not send the report cannot. Each edit is an entry in the conversation, "edited the title", "edited the description" or "edited the title and description", that everyone who sees the report can read. Click **Show changes** to open it: the title before and after, and the changed lines of the description, with removed words struck through and added words marked. Unchanged lines are folded until you click **Show full text**. An edited description shows **Edited** and the time under it. An edit notifies nobody in your organization. If an earlier version held something that must go, such as a password, ask the support team in a reply: they can remove an edit's old text, and the entry then says so.

## Report it with the assistant

When your organization has the assistant set up, the **Report an issue** form offers **Ask the assistant**. It opens the assistant. When your organization's AI vendor has a smarter model than the chat's, the assistant first shows buttons for up to two smarter models, the first marked **(recommended)**, and **Keep** followed by the current model. It never offers the vendor's most expensive models, such as Claude Fable; with Claude, it recommends Opus. The model you click becomes the model of this chat and stays. Then describe the problem in your own words. The assistant asks for what it still needs, such as the priority, or the severity of a bug; it offers them as buttons (**Low**, **Medium**, **High**, and **Minor**, **Major**, **Critical**, **Blocker**) that have no **Skip**. It reads the page you are on and the data behind it, so it rarely asks you anything else about a bug. For a change or a new feature, it asks about each choice a developer would otherwise have to guess, such as who may use it, up to five questions. Each other question offers the assistant's own guess to pick and a **Skip** button; when you skip, the guess goes into the report under **Assumed**, where you can correct it before you send. Then it shows the report in a card, with a short description under headings such as **Steps**, **Expected** and **Actual**. This works in read-only mode too.

To see the problem, the assistant may ask for a screenshot or for you to repeat the steps. Nothing is captured until you click, and you can **Skip** either. Each request takes one screenshot; for more, the assistant asks again. Only its newest request takes an answer.

- **Add screenshot** takes a picture of the page you are on, without the assistant panel. The chat shows it before you decide: **Send** gives it to the assistant, **Skip** drops it. If the assistant does not answer, the button reads **Send again**. An assistant whose model cannot view images says so, and the screenshot still goes with the report.
- **Start recording** hides the assistant panel; the conversation stays. A banner stays on top of the page, "Do it again — I’ll record it for the team. 🎬", with the time left and **Done**. Repeat the steps, then click **Done**. The recording also stops by itself after 3 minutes. Either way the panel comes back and the assistant carries on.

A recording holds the same things every time: what you do while it runs, what you type (never in a password, card or one-time-code field), the start of the answer to each failed request, and one screenshot at the first error. The steps go with the report to the support team only, and the screenshot is a file on the report like any other. The assistant only hears that a recording is attached.

Click **Review and send** on the card. The **Report an issue** form opens, filled in by the assistant. Up to 3 of the screenshots you sent the assistant, and the one from the recording, are among the files, where you can remove them; a screenshot that has expired is left out. To leave out the steps you recorded, click the **×** next to them. Check the form, change what you like, attach files or paste a screenshot, and click **Send report**. The report goes with the same details as any other, plus **Sent through: AI assistant**. Nothing is sent until you click **Send report**.

A question or feedback goes a lighter way: the assistant drafts a short text at once, with no check and no request for a screenshot or a recording, and its card has **Send**, **Edit** and **Cancel** instead of **Review and send**. **Send** sends it at once, with the page and your recent actions and with no files; **Edit** opens this form filled in. See [Ask the support team or send feedback](/docs/guides/ai-assistant#ask-the-support-team-or-send-feedback).

You can also just ask the assistant, or an AI tool connected to OpenLoc, to report an issue at any time. It can also list and read the reports you can see, and in write mode reply to them, answer the team's questions, confirm a fix, reopen a report in **QA** and change their kind, priority, severity, areas, title or description.

If a page fails to load and shows an error panel, click **Report this issue** on that panel. The title is filled in from the error message.

## What goes with your report

Under **We’ll include**, the form shows what is sent along with your text:

| Item | Example |
|---|---|
| **Page** | `/projects/12/jobs/34/edit` |
| **Project**, **File**, **Job** | The ids in the page's address, when there are any. |
| **Browser** and **Operating system** | Chrome 131, macOS |
| **Window size** | 1440x900 |
| **App version** | The version of OpenLoc you are using. |
| **Role** | Your role in this organization. |
| **Your recent actions** | The last 50: the pages you opened, the buttons and links you clicked, the messages OpenLoc showed, and the errors and failed requests that happened. This list does not hold what you type in a field, but a button or a message may show a name, such as a project or file name. Click it to read the list. |
| **The steps you recorded** | Only on a report the assistant wrote after you recorded the steps: what happened in order, including what you typed and the start of each failed answer. |

Your name, email and organization name are sent too, though the form does not list them: the tracker keeps them with your report and each time you open **Reported issues**.

The parts of an address after a question mark are never sent, and neither are the codes in share, invitation and password-reset links.

Your recent actions and the steps you recorded reach the support team only, and no AI reads them. A bug the assistant writes may also carry its own check, **Verified**, **Not reproduced** or **Unverified**, with one line of what it saw. Only the support team sees it; the form does not show it.

## Follow your reports

Click your name in the top right and choose **Reported issues**.

- Owners, admins and project managers see every report of the organization, with who sent it.
- Linguists see the reports they sent.

The list shows the reports that still need work, the newest first. Click a column heading to sort by it, click it again to reverse the order, and a third time to go back to the newest first. Shift+click another heading to sort by it next, up to three columns; a number on each heading shows its place. The **Issue** column sorts by kind, bugs first, then by severity, the worst first. The **Area** column shows one chip per area and sorts by the first area, A to Z by name. The list remembers the order you chose last, in this browser, and uses it the next time you open it. Search by a word in the title or the description, and filter with the chips next to the search box. Each chip says its filter and value, such as **Status: Active**. **Status** and **Kind** are always there; the filter icon adds **Severity** or **Area**, whose chip has an **×** that removes it. On a phone only **Status** stays, and the others are behind the icon. A chip turns blue while it narrows the list. Every filter takes several values: tick them in its list (with **Area**, a report shows when it has any of the areas you tick), which stays open until you click away or press Escape.

**Status** starts at **Active**: open, in progress, needs info and QA. Its list also offers **Closed** and **All statuses**, then each status. The search works within the filters, so pick **Closed** or **All statuses** to find a closed report. **Clear filters** shows how many filters you set, the search included, and goes back to the default. At the end of the row, the list shows how many reports match. When none do, it offers **Include closed issues**, while **Status** is **Active**, and **Clear filters**.

Each report shows its number, then an icon for its kind, then its title; point at the icon to see the name. A bug's severity is at the end of the title.

Under each status, a chip shows who has to act next, **Support team** or **Your organization**. It is yellow when the turn is your organization's, and closed reports show none. The report page reads it as **Waiting on**.

| Status | Meaning |
|---|---|
| **Open** | Waiting for the support team, or for you when the team has replied and left the report open. |
| **In progress** | The team is working on it. |
| **Needs info** | The team needs more details from you. |
| **QA** | The team has fixed it and waits for the fix to be tested. |
| **Resolved** | Fixed or answered. |
| **Won't fix** | The team decided not to change this. |
| **Duplicate** | The team tracks the problem in another report. The page always shows the original's number and status, and its title and a link only when you may open it. If that report is deleted, yours goes back to **Open**, without a notification. |

Click a report to read the conversation; Cmd+click (Ctrl+click on Windows and Linux) or a middle click opens it in a new tab. Each reply, status change, assignment and fix confirmation appears in order, oldest first. The conversation reads like a chat: your own messages are on the right, everyone else's on the left, each with the sender's name, and status changes and edits are short grey lines between them. Descriptions and replies take Markdown: bold, lists, links and code work, every line break is kept, and HTML shows as plain text. Formatted text you paste, from a chat answer, a web page or a document, keeps its bold, lists, links, tables and code as Markdown. Images pasted into a reply show in the text; click one to see it full size, with **Download**, and close it to go back to the report. Web addresses in a report or a reply are links that open in a new tab. Click any other file to download it. Once someone on the support team takes the report, the page reads **Assigned to** and their name.

## Answer the team or add details

Open the report, write in the box under the conversation, attach files if they help (an image pasted or dropped goes in the text where your cursor is), and click **Send**. Anyone who sees a report can reply to it, so a manager can answer for a colleague.

To answer one message, point at it and click the **Reply** arrow next to it. Your reply quotes that message, and clicking the quote takes you back to it. Click **×** on the quote to send a plain reply instead.

The team may also ask questions that come with answers to pick from. They show in the conversation as a form: for each question, pick one answer, or pick **Other** and write your own. **Extra (optional)** takes a note for the whole set. Click **Send answers** when every question has an answer. The answers are sent once and cannot be changed afterwards, so add a correction as a reply. Anyone who can reply can answer, and a plain reply does not fill in the form.

A reply, or a set of answers, puts a **Needs info** report back to **Open**. A reply to a **Resolved**, **Won't fix** or **Duplicate** report reopens it. A reply to a **QA** report leaves it in **QA**; to reopen it, click **Reopen** (see below).

## Confirm a fix

A **QA** or **Resolved** report asks **Is it fixed for you?**

- **Confirmed fixed** records that you checked the fix. The question goes away and the report shows a **Fix confirmed** chip. A **QA** report becomes **Resolved**.
- On a **QA** report, **Reopen** puts it back to **Open**, with the team member who fixed it. Add a reply to say what is still wrong.
- On a **Resolved** report, **Still broken** takes you to the reply box. Say what is still wrong and send it: the reply reopens the report.

Anyone who sees the report can answer.

## Delete a report

Point at a report in the list and click the trash icon at the end of its row, or open it and click the trash icon at the top right, then confirm. The report leaves the list, for you and for the support team.

- Everyone can delete the reports they sent.
- Owners can delete every report of the organization.
- Admins can also delete the reports of project managers and linguists, and project managers those of linguists.
- A report whose sender has left the organization can be deleted by any owner, admin or project manager.

The trash icon shows only on the reports you can delete.

## Get told about answers

When the support team replies or changes the status, you get a notification (not when a report goes to **QA**; you hear about the fix once it is **Resolved**) under the bell and an email. The emails about one report share the subject "Issue #<id>: <title>", with the title the report was sent with, and stay in one thread; renaming the report does not change it. Click the notification to open the report. To stop the emails, untick **Issue updates** in your personal Settings; see [Notifications](/docs/guides/notifications#mute-emails-you-do-not-want).

Owners, admins and project managers also get a bell notification when the support team resolves any report of the organization. A disabled member gets none. See [Notifications](/docs/guides/notifications#know-which-events-create-a-notification).

**Report an issue** is not offered inside the Playground. It needs your OpenLoc's connection to the Store, and some installations turn reporting off. When the menu has no **Report an issue** item, or **Reported issues** says it is not available on this server right now, ask whoever runs your OpenLoc. When the page says it could not load, click **Retry**.
