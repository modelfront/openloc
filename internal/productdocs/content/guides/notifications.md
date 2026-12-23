---
title: "Notifications"
summary: "The bell, real-time updates, email notifications and how to mute what you do not need."
order: 110
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - web/src/components/NotificationBell.tsx
  - web/src/components/notifications/**
  - web/src/pages/NotificationsPage.tsx
  - internal/workflow/events.go
  - web/src/hooks/useNotificationStream.ts
  - web/src/pages/SettingsPage.tsx
  - web/src/components/org/NotificationRules.tsx
  - web/src/pages/org/**
  - internal/notification/**
  - internal/portal/notice.go
  - internal/workflow/service.go
  - internal/workflow/assign_tasks.go
  - internal/vendorwork/assign.go
  - web/src/components/project/BulkJobActionsBar.tsx
  - web/src/components/project/task-matrix/**
  - internal/tracker/sync.go
  - internal/api/vendor_admin_notice.go
  - internal/comments/notify.go
  - internal/appstore/shared_email.go
  - internal/joinrequest/joinrequest.go
related:
  - guides/workflows-and-tasks
  - reference/settings
  - reference/roles-and-permissions
  - getting-started/interface-tour
  - guides/report-an-issue
---
Workflow events create a notification in the app and, by default, an email. Failures appear only in the app.

## Read your notifications

1. Look at the bell in the top right of any page. A red badge shows how many notifications you have not read yet. Above 99 it shows **99+**.
2. Click the bell. A panel named **Notifications** opens with ten notifications: unread ones first, then read ones, newest first in each group. Unread ones have a light background, bold text and a dot on the right.
3. Each item shows a short title, one or two lines of detail (for example the project name or the reason for a rejection) and how long ago it happened. Detail cut off after two lines shows in full when you point at it.
4. Click an item to mark it as read. The panel closes. It also closes when you press Escape or click outside it.
5. Click **Mark all read** at the top of the panel to clear the badge in one step.
6. Click **See all** at the bottom of the panel to open the **Notifications** page. It lists all your notifications, newest first, 50 at a time; **Load more** shows the next 50. **Show: Unread** keeps only the unread ones. Click one to open it, as in the panel. **Mark all read** sits at the top of the page while you have unread ones.

New notifications appear without a page reload. If you have several browser tabs open, the badge updates in all of them at the same time. The bell covers the organization you are working in. If you belong to several, notifications for the others show up after you switch to them.

## Know which events create a notification

| Event | When it happens | Who receives it |
|---|---|---|
| **Task assignment** | A manager assigns you a step that is in progress, or a part of a step that is split between several linguists. | The person assigned. |
| **Step coming up** | A manager assigns you a step that waits for an earlier one, for example Review while Translation is in progress. It names the due date and the step it waits for. | The person assigned. |
| **Ready to start** | A step is completed and the job moves to the next step. | Whoever holds that next step: the person a manager already assigned to it, otherwise its default assignee if they may take the task. When the step is split into parts, each linguist with an open part. When the tasks of a view start, each linguist of its open tasks, once the last joined task has started. |
| **Step rejection** | A reviewer rejects a step and sends the job back. The reason, if given, is included. | The person who did the rejected step. For a step a vendor organization did, see below. |
| **Workflow completion** | The last step of a job is completed. | The person who completed it. |
| **Deadline approaching** | The deadline of a job's current step is less than 24 hours away. | The person assigned to that step. |

- Deadline reminders come from a check that runs every hour. A job is reminded once, not every hour: a second reminder for the same step can follow 20 hours later at the earliest.
- Reminders stop once the deadline has passed. The reminder is about a deadline that is still ahead, so an overdue step is not reminded again — the red **Overdue** pill on the job is what tells you.
- On a task a client gave to a vendor, the person doing it is reminded about the date they work to: the vendor's own due date, or else the client's deadline.
- Only step deadlines trigger a reminder. A project deadline does not. If a step has no deadline, nobody is reminded.
- No reminder is sent for the tasks of an archived project, including the vendor **Due soon** notice below. Unarchive the project and reminders resume for deadlines still ahead.
- The notification names the workflow step, the file, the target language and the project, so you can find the work from the **Tasks** page. Assignment notifications also give the due date, when the step has one.
- When a manager assigns you several tasks of one project at once, you get one notification for all of them, with how many can start now. Clicking it opens your **Tasks** page. Each task that waits for an earlier step still sends **Ready to start** when it begins.
- A linguist given tasks of a view gets one notice, "You've been assigned N tasks in a view of <project>", counting the tasks created for them, not the joined files. It arrives when the view is ready, not when the manager clicks **Create view**. A manager who changes a task's linguist later notifies the new linguist, for 1 task.
- You are not notified about a task you assign to yourself, or one that was already yours. A linguist who already holds a part of a split task is not notified again when given another part of it.
- **Task assignment**, **Step coming up**, **Ready to start** and the grouped notification all follow the **Task assignment** rule and your **Task assignment** email setting.
- A task assignment carries the comment the previous step left for you, if any (see [Complete a step](/docs/guides/tasks#complete-a-step)). The bell ends its detail with "Comment: …". The email quotes it under **Comment**, with the line breaks kept.

A customer who sends files through the [Portal](/docs/guides/translation-portal) gets one notification per request instead: when every language of every file is done or failed. It says how many translations are ready and how many failed, and opens the request. It follows the **Workflow completion** rule and the customer's **Workflow completion** email setting. The customer gets no **Workflow completion**, **Machine translation failed** or **Job failed** notification for the jobs of that request.

Two failures also create a notification. They appear only under the bell: no email is sent, and neither **Notification rules** nor your own Settings can switch them off.

| Notification | When it happens | Who receives it |
|---|---|---|
| **Machine translation failed** | The machine translation step of a job's run fails. | The person who started the run and the project's creator, once each. For a run that starts on upload, the person who started it is the uploader. |
| **Job failed** | Any other part of a job's run fails. | Same as above. |

The detail line says what went wrong, for example "Machine translation failed: OpenAI is having a problem right now. Try again in a few minutes." A failure the app retries on its own (a rate limit, a timeout, a provider that is unreachable or having a problem) notifies only when the last attempt fails. A rejected API key or a provider account with no credit left is not retried: the notification arrives at once.

When the support team replies to or changes the status of an issue you reported, you get an **Issue updates** notification and an email. Clicking it opens the issue. An image placed in a reply shows as "[image: name]" in the bell and email preview. See [Report an issue](/docs/guides/report-an-issue).

When the support team resolves an issue, the organization's owners, admins and project managers also get an **Issue resolved** notification, with the issue title. A disabled member does not get it. It appears only under the bell: no email is sent, and neither **Notification rules** nor your own Settings can switch it off. The person who reported the issue gets the **Issue updates** notification and email instead, not both.

When one of your vendor organizations makes someone an admin, your owners and admins get a notification with the vendor's name and the new admin's name and email. Clicking it opens the **Vendors** list on the **People** tab. Like **Issue resolved**, it appears only under the bell and cannot be switched off.

When one of your organization's AI keys reaches 80% of its monthly token limit, your owners and admins get a notification, and another when calls with it stop at the limit. Clicking it opens the key's page under **Integrations**. Like **Issue resolved**, it appears only under the bell and cannot be switched off. See [Limit what an AI key uses](/docs/guides/integrations#limit-what-an-ai-key-uses).

When someone whose email domain belongs to your organization clicks **Request to join** on the create-organization page, your enabled owners and admins get a notification, "<person> asks to join your organization", and an email. Clicking the notification opens the [Join requests](/docs/guides/customers-and-vendors#join-requests) in the **Team** list. **Request access** on the [Portal's sign-in page](/docs/guides/translation-portal#sign-in-to-the-portal) notifies them the same way, as "<person> asks to use your translation portal". If the same person asks for the same thing (the team or the Portal) again within 24 hours, nobody is notified again. Neither **Notification rules** nor your own Settings can switch it off.

A vendor organization's admins and project managers get a notification and an email when tasks enter its queue: a task assigned to the vendor, a project sent to it, or an upload or step change that starts a task whose step defaults to it. One write gives one notice with the count, for example "<Client> sent you 3 tasks in <Project>". The notice says the tasks wait for an answer. Clicking it opens **Tasks** on **To answer**, and the email's **Open tasks** button opens the **Tasks** page. A member who is given several tasks of one project at once gets the same notice for that project; one task gives the usual **Task assignment**, or **Step coming up** when it waits for an earlier step. It has no organization rule, and the email follows the **Task assignment** box in each person's Settings.

When a vendor declines tasks, or proposes another deadline for them, the client gets a notice, once per project for tasks answered together. It goes to the person who sent the tasks to the vendor, or to the project's creator when a step's default sent them or the sender has left your organization or been disabled; when neither is an enabled member, it goes to your owners and admins. A decline includes the vendor's reason, and the email follows the **Step rejection** box. A proposed deadline names the date, clicking it opens the project, and the email follows the **Deadline approaching** box. When the client approves or rejects the proposed deadline, the vendor's admins and project managers get a notice, once per project for tasks answered together, and the email follows the **Deadline approaching** box. Accepting a task notifies nobody. None of these has an organization rule. See [Work as a vendor](/docs/guides/customers-and-vendors#work-as-a-vendor).

When a vendor's member completes a task the vendor holds, the task waits for delivery. The vendor's admins and project managers, except whoever handed it in, get a **Ready to deliver** notification and an email naming the task, who completed it and their comment. Clicking it in the bell opens **Tasks** on **Ready to deliver**. It has no organization rule, and the email follows the **Workflow completion** box in each person's Settings. If a manager sends the task back, the person who had it gets the usual **Step rejection** notification; if that person has been disabled, the task goes back to the queue and nobody gets it. See [Work as a vendor](/docs/guides/customers-and-vendors#work-as-a-vendor).

When a client sends a job back to a step a vendor organization did, the **Step rejection** notification, with the client's reason, goes to the vendor's admins and project managers, not to the linguist who had the task. Clicking it opens **Tasks** on **Sent back by client**. When a manager passes the task on, the linguist's assignment notification quotes the manager's comment, not the client's reason. A rejection by the vendor's own reviewer still tells its linguist, with the reason. See [Work as a vendor](/docs/guides/customers-and-vendors#work-as-a-vendor).

A disabled member gets no notifications from that organization, in the bell or by email, until they are enabled. Disabling a member, or a vendor organization, sends no notification. Neither does any change of a vendor's or a vendor member's status (Testing, Active, On hold, Disabled, Archived), whether set in the vendor's window on the **Vendors** list or in a vendor member's window. Tasks that return to the queue (in a client organization, to unassigned) because of it send none either, so managers get no notice. Someone who is On hold gets no email asking them to sign in before the 90 days without use run out (see [Access after 90 days without use](/docs/guides/customers-and-vendors#access-after-90-days-without-use)).

A vendor organization's admins and project managers get two more notices about deadlines, in the bell and by email. Each opens the vendor's view of the project. Neither has an organization rule, and the email follows the **Deadline approaching** box in each person's Settings.

- **Deadline moved:** the client set a deadline earlier than the vendor's own due date on some tasks, so those due dates now match it. One write gives one notice per project, with the count.
- **Due soon:** the client's deadline on some of the vendor's open tasks, queued and ready-to-deliver ones included, is less than 24 hours away. One notice per project, and not again within 20 hours.

Two comment events notify you in the app and by email: a **Mention** when someone mentions you in a segment comment, and a **Reply** when someone answers in a comment thread you wrote in. Each person is told once, and a mention wins over a reply. The bell and the email show who wrote it, the file, the language, the project and the comment text. Clicking the notice, or the email's **Open comment** button, opens the editor at that segment and comment. A mention of a vendor organization reaches the vendor's people who hold an open task on the job, in the vendor organization's bell. A comment in a vendor's internal thread can mention only that vendor organization, so nobody at the client is notified about a thread they cannot read. A vendor linguist's reply in a thread the client reads stays internal to the vendor: it notifies the vendor's admins, project managers and members holding an open task on the job, whether or not they wrote in the thread, so a manager can pass the answer on. Nobody at the client and no other vendor is told, and the reply can mention only the linguist's own vendor organization. These have no organization rule, and the email follows the **Comments** box in each person's Settings. See [Comment on a segment](/docs/guides/cat-editor#comment-on-a-segment).

A vendor's member sees their own task notifications (assignment, step change, rejection, deadline) under the vendor organization's bell. The client's notifications about that work name the vendor organization, not the member.

## Get notifications by email

Every workflow event above is also sent as an email to the address shown in your personal Settings, unless you or your organization switched it off (see the next two sections). The email subject is the project name, for example "[OpenLoc] Spring catalog", so all emails about one project stay in one conversation in your inbox. The file, the language and what happened are in the email itself. Emails about an issue, to you as the reporter or to the support team, all use the subject "Issue #<id>: <title>", so your mail app keeps one issue's emails in one conversation. The bell keeps its own wording, such as "Workflow completed: brochure.docx (de)" or "Update on your issue: …".

The email lists the project, file and language. Its button opens the job in the editor: **Open task** for an assignment, **Review task** for a task ready to deliver, **Open job** for the other events. The **Notification settings** link at the bottom goes to your personal Settings.

In-app notifications always arrive, even when the email for that event is muted.

When someone changes their own sign-in email (**Change sign-in email** in **Settings** under **Profile**), three account emails go out: a confirmation link to the new address, a notice to the old address, and a notice to each owner and admin who may enable that person again, with the previous and new email. They are not notification-rule emails, so neither **Notification rules** nor your own Settings can switch them off. The **Team** list on the **People** tab shows the member as disabled until an owner or admin enables them. Only an owner can enable an owner.

On a server that OpenLoc hosts and shares, an organization on a trial gets emails about it. Its owners and admins get one 7 days and one 2 days before the trial ends, and one when it ends and the organization becomes read-only. If the trial ends with no purchase, they get another 7 days before the organization and its data are deleted. With a license, they get one 3 months, 2 months, 1 month and 7 days before it ends, and one when it ends and the organization becomes read-only. Each email has a **See your usage** button that opens the **Usage** tab of **Organization settings**, except the deletion one. No rule or personal setting switches these emails off.

## Mute emails you do not want

You can stop emails for each event, one by one. This only affects your own emails. Notifications still appear under the bell.

1. Click your name in the top right and choose **Settings**.
2. Scroll to **Email notifications**.
3. Untick the events you do not want an email for: **Task assignment**, **Step rejection**, **Workflow completion**, **Deadline approaching**, **Issue updates** or **Comments**.
4. Each change is saved right away. You see the message "Notification preferences saved".

## Switch off an event for the whole organization

Owners and admins can turn off a notification type for everyone. This is a master switch: when it is off, nobody gets an in-app notification or an email for that event, whatever their personal settings say.

1. Click your name in the top right and choose **Organization settings**.
2. Open the **Settings** tab and scroll to **Notification rules**.
3. Untick the event you want to silence: **Task assignment**, **Step rejection**, **Workflow completion** or **Deadline approaching**.
4. The change is saved right away and applies to every member. If the current rules cannot be loaded, the card shows **Retry** instead of the checkboxes.

Members can still mute their own emails for the events you leave on. They cannot turn on an event you switched off here. **Issue updates** are not on this list: they concern each member's own reports.

A vendor organization has no **Settings** tab, so it has no notification rules: all its events are always on, and each member mutes their own emails in their personal Settings.

## Stop deadline reminders for one job

Reminders follow the step deadline. A project manager, admin or owner can stop them for a single job:

1. Open the project and go to the **Tasks** tab, then open the section of the step the job is on.
2. Tick the box at the start of the job's row. Clicking the row itself opens the job in the editor.
3. Click **Set deadline** in the bar that appears, and clear the date (or move it further away). See [Select tasks and act on them](/docs/guides/projects-and-files#select-tasks-and-act-on-them).

Without a deadline in the next 24 hours, no reminder is sent.

## Troubleshooting

| Problem | What to check |
|---|---|
| The badge does not update. | The app also refreshes the count every minute. Reload the page if it still looks wrong. |
| No email arrives. | Check **Email notifications** in your Settings, then ask an admin whether the event is on under **Notification rules**. Also check the email address in your profile. |
| A reminder came for a job I finished. | The reminder went to the person assigned to the current step when the check ran. If the step is done, the next check finds nothing. |
| I was not told about a new assignment. | Assignment notifications are sent when the previous step is completed and your step becomes current. They go to whoever holds the step at that moment: the person assigned to it (for a split step, each linguist with an open part), or else its default assignee, set in the [workflow](/docs/guides/workflows-and-tasks). A default assignee whose language pairs, steps or domains do not allow the task is skipped: the step starts with nobody on it, and nobody is notified. |
