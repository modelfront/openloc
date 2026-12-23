---
title: "Organization"
summary: "Invite and manage your team, vendors and customers: roles, language pairs, statuses and access."
order: 105
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-23
sources:
  - web/src/pages/org/**
  - web/src/pages/AcceptInvite.tsx
  - web/src/components/org/**
  - web/src/components/userpair/**
  - internal/invite/**
  - internal/auth/join_invite.go
  - internal/api/vendor_admin_notice.go
  - internal/joinrequest/**
  - web/src/components/auth/JoinOrgCard.tsx
  - web/src/components/auth/AskAdmins.tsx
  - internal/auth/portal_join.go
  - internal/vendoridle/**
  - internal/auth/member_enable.go
  - internal/auth/member_disable.go
  - internal/auth/email_change.go
  - internal/vendoraccess/**
  - web/src/pages/OrgPicker.tsx
  - web/src/components/OrgSwitcher.tsx
  - web/src/pages/AwaitingApproval.tsx
  - internal/vendorwork/**
  - internal/assignlimit/**
  - web/src/pages/vendor-org/**
  - web/src/components/vendor-org/**
  - web/src/components/list/NameCell.tsx
  - web/src/components/list/FilterChip.tsx
  - web/src/components/ai/VendorAIAccessNotice.tsx
  - web/src/components/project/BulkAssignMenu.tsx
  - internal/analysis/manage.go
  - internal/comments/**
  - web/src/components/CommentPanel.tsx
  - web/src/components/comments/**
  - internal/auth/vendor_linguist_comments.go
  - internal/auth/signin_rules.go
  - internal/auth/signin_rules_handler.go
  - web/src/pages/SignInRequired.tsx
  - internal/auth/twostep_reset.go
  - web/src/components/auth/ResetTwoStepButton.tsx
related:
  - reference/roles-and-permissions
  - guides/projects-and-files
  - guides/workflows-and-tasks
  - guides/analytics
  - guides/translation-memory
  - guides/labels
---
## Who can do what

| Action | Owner | Admin | Project manager |
| --- | --- | --- | --- |
| Invite a vendor, and resend or revoke that invitation | ✓ | ✓ | — |
| Invite your own admins, project managers and linguists, and resend or revoke those invitations | ✓ | ✓ | Linguists only, through the API or a connected AI tool |
| Invite customers, set a customer's portal rights, and set up the email domain | ✓ | ✓ | — |
| Edit a member's roles, language pairs, steps and domains, and a vendor's steps and domains | ✓ | ✓ | — |
| Disable or enable a member of your organization | ✓ | ✓ | — |
| Set a vendor's status | ✓ | ✓ | — |
| Require two-step sign-in or one provider | ✓ | ✓ | — |
| Reset a member's or customer's two-step sign-in | ✓ | ✓ | — |
| Delete the organization | ✓ | — | — |

Linguists see none of these pages. See [Roles and permissions](/docs/reference/roles-and-permissions).

## Invite a vendor (owner or admin)

A vendor is a translation company with an organization of its own, linked to yours. Its people, roles and settings are separate from yours.

1. Open **Organization settings** from the account menu, then **People**. The page stacks three lists: **Team**, **Vendors** and **Customers**.
2. Click **Invite vendor** at the top of the list. In the window, type the company's name in **Vendor name** (up to 120 characters) and the address of the person who will run it in **Admin email**. Click **Send invite**.

The invitation is emailed with a link that stays valid for seven days. It asks the person to set up the vendor with you as its client, and to be its admin. Accepting creates the vendor organization; it does not make the person a member of yours.

The list shows each vendor with its admins, its **Status**, the languages its people work in, the date it joined and, under **Access**, one icon per switch in its window (AI tools over MCP, AI assistant, Editing segments using AI, Online only, Comments from linguists): dark when on, faded when off. Point at an icon to read its name and state. Click a row to open the vendor in a window. Search the list by vendor name or admin email, or filter it by **Source** and **Target** language to find a vendor for a language pair, or by **Vendor status**. Archived vendors stay out of the list until **Vendor status** is set to **Archived** or **All, archived too**. It shows 10 vendors per page. The **Show** filter swaps the vendors for the invitations: **Pending invites** or **Accepted invites**, each with a **Vendor org admin** label and the vendor name. An address can have only one pending invitation at a time, and someone who is already a member cannot be invited again.

## Invite a member

**Add member**, at the top of the **Team** list, opens a window with **Email** and a **Role**: **Admin**, **Project manager** or **Linguist**; **Add** sends someone new an invitation. A linguist you add here is an in-house linguist: they join your organization and see only their own tasks. Their invitation appears under **Pending invites** in the **Show** filter, with that role. When the email belongs to a customer of your organization, an owner or admin who clicks **Add** moves them to the team with that role at once, with no email, as **Move to team** does. Customers are invited from the **Customers** list, see [Customers and the email domain](#customers-and-the-email-domain).

### Join requests

Someone with an address on your organization's email domain who has no organization yet and signs in to the app sees "There is already a {domain} organization on OpenLoc." with **Request to join**, then **Request sent**. While [Portal sign-up](#customers-and-the-email-domain) is off, someone new who signs in on the [Portal's sign-in page](/docs/guides/translation-portal#sign-in-to-the-portal) can click **Request access** there instead. Either way, they get an email when an admin approves the request.

Owners and admins see both kinds in the **Team** list: the count of open requests shows next to the number of members and opens them, and the **Show** filter offers **Join requests**, with the count in a chip. Each row shows the name and address and the day they asked, newest first; the search box narrows them. A request for the Portal has a **Portal** chip. **Invite** fills in the address and opens **Invite customer** for a Portal request, or **Add member**, with no role picked, for any other. The request leaves the list once the person has joined. **Dismiss** removes it without telling them.

After a day, the person can ask again: the request comes back and owners and admins are notified again. The day is counted separately for the team and the Portal, and a person who asked for both has one row, for the latest. A vendor organization has no join requests.

## Resend an invitation

The invitation link is sent only by email. If the email does not arrive, choose **Pending invites** in the **Show** filter of the list the person was invited from, and click the send icon (**Resend invite**) on the invitation's row. A new link is emailed, valid for seven days, and the link in any earlier email stops working. While one invitation is being sent, the other send icons are unavailable; hovering one says **Wait until the other invite is sent.**

An invitation needs the server to send email. On a server with no email set up, sending or resending an invitation is refused with "This server can't send email yet, so nobody can be invited", and nothing is saved; whoever runs the server sets email up. Moving a customer to the team needs no email. When email is set up but the send fails, the invitation is saved and the message says "Invite saved, but the email to (address) was not sent. Check the server's email settings, then resend." Resend it once the settings are fixed.

If you send a lot of invitation emails in a short time, new invitations and resends together, the app asks you to wait a minute before you send more.

## Revoke an invitation

Under **Pending invites**, click the trash icon (**Revoke invite**) on the invitation's row. The link stops working at once. You can invite the same address again later.

**Accepted invites** lists the invitations people took, newest first, with the date each was accepted.

## What the invitee sees

A member invitation arrives with the subject **Invite to** your organization's name **on OpenLoc**. It names who sent it (name and email), the organization ("the … team") and the role in words, such as "a project manager".

The link opens a **Join organization** page. The invitee either signs in with Google or Microsoft, or, if they have no account yet, enters a **Name** and sets a **Password**: at least 8 characters, with an uppercase letter, a lowercase letter, a number and a special character. Someone who already has an account signs in with the invited address. A person with two-step sign-in on enters a code from their authenticator app after the password.

Someone already signed in with the invited address joins at once, with no second sign-in. Signed in with another address, they see a warning, "You're signed in as X. This invitation is for Y.", with a link to sign in as Y. A link that is used, revoked or expired says **Already joined? Open the app**.

An in-house linguist is then listed in the **Team** list with the **Linguist** role. Their left menu holds **Tasks** and **API**; **Docs** is in the account menu. They open jobs assigned to them in the CAT editor, translate, run QA and complete their step. They cannot open project pages, browse memories or see other people's jobs.

## Customers and the email domain

The **Customer** role is for people who use the [translation portal](/docs/guides/translation-portal) and nothing else. Owners and admins find them in the **Customers** list on the **People** tab. When the organization has an email domain, a **Customer defaults** card above the list shows **Human translation in the portal** for every customer set to Default, and, under **Portal sign-up for @domain**, whether it is **On** and how many joined through the domain; **Change defaults** opens the domain's window. The list itself holds only people: each customer with their **Human translation** and how they joined (**Invitation** or **Email domain**) and when. Search by name or email; the **Show** filter swaps the customers for **Pending invites** or **Accepted invites**.

- **Invite customer** emails a link, like any invitation.
- **Human translation** says **Yes** (a person) or **No** (sparkles); a customer set to **Default** is marked **Default**. AI translation is always available; human translation is the extra right. Which workflows are which is under [Portal setups](/docs/guides/translation-portal#portal-setups).
- A customer's window shows how they joined, **Portal rights**, **Team** and **Access** (disable and enable work as for a team member). **AI translation** is always available. For **Human translation**, pick **Default** (the **Default portal rights** setting, shown under it), **Yes** or **No**; without an email domain, only **Yes** or **No**. **Save**, at the bottom of the window, stores it and goes back to the list.
- **Move to team**, on the **Team** card, makes the customer a team member as **Admin**, **Project manager** or **Linguist**, after you confirm. They leave the Customers list, their window opens under **Team**, their own human translation setting is cleared, and their past portal projects stay theirs. To make them an owner, change their role on the Team window afterwards.
- The domain's window (**Change defaults** on the **Customer defaults** card) has the **Portal sign-up** switch, **Anyone at @domain can sign up on the Portal**; **Default portal rights**, where **Human translation** (**Yes** or **No**) applies to every customer set to **Default**, whatever their address; and the customers who joined through the domain. **Save** at the bottom of the window keeps both settings. With the switch on, a new person of the domain joins as a customer when they sign in on the [Portal's sign-in page](/docs/guides/translation-portal#sign-in-to-the-portal), not on the app's; someone with an invitation joins with its role instead. With it off, new people can only [request access](#join-requests); customers who already joined keep their access.

## Require how people sign in (owner or admin)

On the **Settings** tab of **Organization settings**, the **Sign-in** card sets who must sign in how. It has one picker per group: **Everyone**, **Team** and **Customers**. Each offers **Two-step sign-in**, **Google only** and **Microsoft only**, or **Any sign-in** to remove the rule. A provider is offered only when the server has it. A new rule first says how many people it adds (people another rule covers already do not count) and how many of them sign in with a password and have two-step sign-in off, and saves when you choose **Require it**; removing a rule saves at once.

- **Two-step sign-in** is met by a code from an authenticator app, or by signing in with Google or Microsoft. A provider rule is met only by that provider.
- When several rules cover a person, all of them apply. **Everyone** also covers the members of your vendors.
- The change is refused when it covers you and your own sign-in does not meet it, or when **Everyone** needs one provider and another group needs the other.
- A person who does not meet a rule sees **Sign-in required** in place of the organization. They enter a code, set up two-step sign-in or sign in with the provider there, and go on. They can also open another organization or sign out. Access keys and AI-tool connections made earlier keep working; making a new one needs a session that meets the rule.

A vendor has its own **Sign-in** card in its window (**People**, **Vendors** list), with one picker, **Vendor members**. A vendor organization sets no rules itself; its members follow the client's.

## Reset someone's two-step sign-in (owner or admin)

For a person who lost both their phone and their backup codes. Open their window from **Team** or **Customers**; while their two-step sign-in is on, a **Two-step sign-in** card shows **On** and **Reset two-step sign-in**. Confirm it.

- **Who:** the same rank rule as [Disable a member by hand](#disable-a-member-by-hand-owner-or-admin): only a person whose role is below yours, never yourself. In a vendor organization, its admins reset their own members, other admins included.
- **The person:** signs in with their password alone and gets an email saying so. Where a [sign-in rule](#require-how-people-sign-in-owner-or-admin) requires two-step sign-in, they are asked to set it up again. Sessions already open stay open.
- **Refused** when the person is also in another organization: the server administrator resets it from **Organizations**, **Log in as**, by picking the person.

## Delete the organization (owner)

**Delete organization**, last on the **Settings** tab, deletes the organization with its vendor organizations. A vendor's people who belong to no other organization lose their accounts too. What else goes with it: [Organization settings](/docs/reference/settings#organization-settings).

## Run a vendor organization

A **Vendor** chip next to the organization's name, in the header and in the organization picker, marks a vendor organization. The vendor's admin opens **Organization settings** in the vendor organization. The page is titled **Organization** with **Vendor for** and your organization's name under it, and it shows only the **Team** list, with no tabs. For its roles and what each one sees, see [Vendor organizations](/docs/reference/roles-and-permissions#vendor-organizations).

- **Add member** offers **Project manager** and **Linguist**. To make someone an admin, change their role in the member's window. When someone becomes an admin, the client's owners and admins get a notification in their bell; clicking it opens their **Vendors** list.
- In the member's window, **Steps** and **Domains** offer only what the client allows your organization, and a member takes a task only when both allow it. When no enabled member can take an allowed step or domain, the **Team** list shows a warning with a line such as **Nobody can take step “Review”.** or **Nobody can work on domain “Technology”.** The client never sees your members' steps and domains.
- The vendor organization works only while your organization is active.
- In a member's window, **Status** sets their status, as [described below](#set-a-members-status-vendor-admin).

## Send work to a vendor (owner, admin or project manager)

A task goes to a vendor's queue instead of a person in two ways:

- **Assign tasks:** on the project's **Tasks** tab, tick the tasks and click **Assign**. The menu lists your vendors under **Vendors**, below your people, who come best match first ([the order](/docs/guides/tasks#assign-a-person-to-a-step)); type in the menu's search box to filter by name. Picking one opens **Confirm assignment**, and **Assign** there hands the tasks over. Only vendors with status **Testing** or **Active** are listed; the same holds for a step's default and the vendor's own **Assign** window. A vendor whose steps or domains do not allow a ticked task is greyed out, with the reason under its name. A vendor's language pairs do not limit it: when none of its people has a task's pair, it stays open and is marked, for example, **nobody for en→de**. To take tasks back, assign them to someone else.
- **Set a step's default:** choose a vendor as the default for a workflow step; new and advancing tasks of that step go to its queue. See [Workflows](/docs/guides/workflows-and-tasks).

You see the vendor's name, never its people: on its tasks, in the project's history, in memory entries, and in the editor's comments, segment history, **is editing this segment** notices, ignored QA findings and terms the vendor's people add.

A comment thread a vendor's people start reaches you only when the vendor shares it; their replies in a thread you started arrive at once, unless they come from a linguist and you have not allowed the vendor's linguists to comment. See [Comment threads stay internal](#comment-threads-stay-internal). When you send a job back to a step a vendor did, your reason goes to the vendor's admins and project managers, who pass the task on to their linguist; see [When the client sends a job back](#when-the-client-sends-a-job-back).

## Work as a vendor

A vendor's admins and project managers see the client's projects that sent them tasks on **Projects**, each with its name and the languages of your tasks. A project's page shows the same, with two tabs:

- **Tasks:** your tasks in the project, one section per step, the way the client sees its own (**Expand** shows the whole grid). Only your tasks are listed, and every person named is one of yours. Tick tasks and click **Assign** to give them to someone.
- **Analyses:** the finished analyses of your files that the client or another vendor ran, showing only your files and languages, with no weights or weighted words, and the analyses you run yourself with **New analysis**. You can download any of them and delete your own. The client sees your analyses on its own **Analyses** tab, with your organization's name.

When the client archives a project, it leaves your **Projects** and **Tasks** lists and their counts, and you cannot answer, deliver or send back its tasks. If the client unarchives it, everything returns as it was.

**Tasks** has **To answer**, **My tasks**, **Unassigned** (accepted tasks nobody holds yet), **Sent back by client**, **Ready to deliver** and **All open**. Admins and project managers click **Assign** on a task nobody has yet, choose a person in **Assign to**, and click **Assign**; **Back to the queue** undoes it. A task someone has shows their name instead; to give it to someone else, tick it and click **Assign** in the bar above the list. The list shows your enabled members whose status is **Testing** or **Active**, best match first, in the same order and with the same line under each name as the client's **Assign** menu ([the order](/docs/guides/tasks#assign-a-person-to-a-step)); active jobs count only the jobs they work on for your organization. Someone who may not take the task, because of their language pairs or the steps and domains your client or you allow, comes last, greyed out with the reason under their name. Admins and project managers may take any pair; one without the task's pair still ranks lower and can be chosen. The person is notified and sees the task on their own **Tasks** page.

To give several tasks to one person, tick them and click **Assign** in the bar that appears. **Assign to** then greys out anyone who cannot take every ticked task. **Assign** takes up to 200 tasks at once; **Accept**, **Decline**, **Propose deadline** and **Set due date** handle larger selections in parts.

### Set your own due date

Admins and project managers can give your people their own due date on a client task, never later than the client's deadline. Set it in the **Assign** window, in **Due date** (assigning without touching the field keeps the date), or tick tasks on **Tasks** or the project page and click **Set due date** (not on **To answer**: there **Assign** sets the date with the person). In that window **Save** stores the date and **Use the client's deadline** clears yours.

Both windows say **Latest allowed: (date).** or **Any date is allowed.** when the client set no deadline; **Set due date** also says **Only your people see it.** A date after the client's deadline is refused: the field says **After the client's deadline (…). Pick that date or an earlier one.** With several tasks ticked, one task past its deadline refuses the whole change. A task with no client deadline accepts any date.

Linguists see only the date they work to: yours, else the client's. Admins and project managers also see the client's: **Client due** next to the step on **Tasks**, and in the editor's deadline tooltip. The project page shows the date your people work to. The client never sees your date.

When the client sets an earlier deadline than your date, your date moves to it and your admins and project managers are notified. A later client deadline leaves your date alone. A task the client takes back loses it.

The person on a task is reminded 24 hours before the date they work to. Your admins and project managers are reminded 24 hours before the client's deadline, once per project.

The member who holds a task opens it in the client's editor as a linguist, without machine translation or AI step re-runs. Admins and project managers open any accepted task of their organization the same way, whether it waits in the **Unassigned** queue or a member holds it, from **Tasks** or the project page. A linguist opens only their own tasks. Access ends when the step is complete or the client takes the work back.

Every member of the vendor organization can also connect an AI tool to work these same tasks, with the same reach as in the editor. Vendor admins and project managers can also run the queue, assign and send back tasks, deliver, run analyses, manage members and read dashboards from it. The client's configuration, machine translation and AI step re-runs stay closed, and the API is not available. See [Connect external AI tools](/docs/guides/mcp).

The [built-in assistant](/docs/guides/ai-assistant#in-a-vendor-organization) is there for every role too, on the vendor organization's own AI key, with the same reach. Admins and project managers see those keys on **Integrations** in the left menu, which sits between **Tasks** and **Dashboards**; admins add and change them, project managers read them. Linguists have no **Integrations**.

### Limit a vendor's AI access (owner or admin)

Open **Organization settings**, then **People**, and click the vendor's row in the **Vendors** list. In its window, **AI access** has three switches, all on by default, each with the icon the **Access** column of the list shows for it:

- **AI tools over MCP:** off, and the vendor organization cannot connect AI tools. A request is refused with `vendor_mcp_off`.
- **AI assistant:** off, and the vendor organization has no assistant. A request is refused with `vendor_assistant_off`.
- **Editing segments using AI:** off, and MCP and the assistant only read your jobs: no segment edits, comments, QA, or completing or rejecting steps. The vendor's people still edit in the CAT editor, and its own queue and assignment work goes on. With the first two both off, it switches off and is locked; turn one of them on to use it again.

The vendor's people see what is off in a notice at the top of their **MCP settings**, **API** and **Integrations** pages.

### Keep a vendor's work online only (owner or admin)

In the same window, **File access** has one switch, **Online only** (with its own icon), off by default and saved as you change it. It applies to everyone in that vendor organization, admins and project managers included, and to that vendor only.

With it on, the vendor's people work your tasks in the CAT editor and cannot take files out of it:

- The editor has no **Download** menu (translated file, bilingual XLIFF, bilingual SDLXLIFF, review file, original file), no **Update from file** and no **Download QA report**.
- An AI tool or the assistant cannot export or download files; a request is refused with `vendor_online_only`.

Reading and copying text stay open. Whether AI tools can read text is set by the **AI tools over MCP** and **AI assistant** switches above. Your own people download as usual; a vendor that needs a file outside the app asks you.

### Allow a vendor's linguists to comment (owner or admin)

In the same vendor window, **Comments** has one switch, **Comments from linguists** (with its own icon), off by default and saved as you change it. Off, only the vendor's admins and project managers share comment threads with you or reply to you. On, its linguists do too. Threads and replies already written keep who reads them.

### Choose a vendor's steps and domains (owner or admin)

In the same window, **Steps and domains** has a **Steps** and a **Domains** field, set to **Any step** and **Any domain** until you pick values; **Save**, at the bottom of the window, stores them. The vendor takes only tasks of those steps, in projects whose **Domain** is one of those values; the rule is under [Assign a person to a step](/docs/guides/tasks#assign-a-person-to-a-step). Its admins give their people only what you allow here.

### Answer a task from the client

Each task the client sends waits under **To answer**; the tab and the **Tasks** menu item show how many. Nobody at the vendor opens or works a task until it is accepted. Your admins and project managers choose one of three answers:

- **Accept:** the task moves to **Unassigned**, ready to assign. **Assign** on a waiting task accepts it too; its window is titled **Accept and assign task**.
- **Decline:** asks for a reason in a one-line field; Enter declines once a reason is typed. The task goes back to the client unassigned, marked **Declined by** your organization's name, and the client sends it again, to you or to someone else.
- **Propose deadline:** suggests another deadline. The client approves or rejects it on its project's **Tasks** tab. The task cannot be assigned until the client approves, and then it is accepted.

A task does not time out: it waits until it is answered.

### Hand in and deliver

When a linguist of your organization completes a task, it is handed in, not sent to the client. It waits as **Ready to deliver** on your **Tasks** page, under the **Ready to deliver** tab; the tab and the **Tasks** menu item show how many wait. The linguist can no longer open the task. The client sees nothing new: its task stays in progress until you deliver it.

Your admins and project managers are notified, and each ready task offers two actions:

- **Deliver:** completes the step for the client, who sees it completed. A window opens with one comment box per task, filled with that task's hand-in comment as a draft; edit or clear it. The client gets only what is in the box, never the linguist's hand-in comment by itself. A task on its job's last step has no box.
- **Send back:** returns the task to the linguist, who is notified and works it again. If that person can no longer use the organization, the task goes to the queue instead.

When an admin or project manager clicks **Complete step** in the editor, they choose **Deliver to** the client's name (the default) or **Mark ready to deliver**. The comment box there is labelled **Comment for** the client's name on a delivery and **Comment for your organization** on a hand-in, which the client never sees. On the project page, a task handed in and not yet delivered is green **Completed**, and a delivered task is blue **Delivered**.

A vendor's admins and project managers also have **Dashboards**, with a **Productivity** dashboard from the start. They cover your own work in the client's projects, with your own people named. The client still sees your organization as one name. See [Dashboards](/docs/guides/analytics).

### When the client sends a job back

When the client sends a job back to a step your organization did, the task leaves your linguist and waits on **Sent back by client** (the tab and the **Tasks** menu item show how many). Your admins and project managers are notified with the client's reason. Click **Pass on**: the person who had the task is picked, and a comment box starts from the comment the task already has, else from the client's reason; edit or clear it. The linguist reads only that comment, in the editor's **Sent back** banner, on **Tasks** and in their notification, never the client's reason. When your own reviewer sends a task back, it goes straight to its linguist with the reason, which the client does not read.

### Comment threads stay internal

A segment comment thread one of your people starts is internal: only your organization reads it, marked **Internal**. The client and other vendors on the job do not see or count it. A reply from your admins and project managers in a thread the client started is read by the client at once. An internal thread can mention only your own organization. Comments from a Word or Excel review file that one of your people imports are internal threads too.

To share an internal thread with the client, click **Share** on it and confirm; sharing cannot be undone. You can also tick **Share with** the client's name when starting a thread, or tick the share box in the **Deliver** window or the editor's delivery, which shares all open internal threads of the delivered jobs (resolved ones stay internal).

Only your admins and project managers share threads with the client or reply to it, unless the client allows your linguists (see [Allow a vendor's linguists to comment](#allow-a-vendors-linguists-to-comment-owner-or-admin)). A linguist has no **Share** and no share box. Their reply in a thread the client reads is marked **Internal** and stays in your organization; the admins and project managers on the job are notified, and answer the client in their own words.

### Access after 90 days without use

Someone who has not used the vendor organization for 90 days loses access to it. Seven days before, they get an email asking them to sign in; using the organization at any time starts the 90 days again. Only their access to that vendor organization ends: their account and any other organizations stay open. Their open tasks go back to the vendor's queue. Members and vendor organizations **On hold** are left out: taking them off hold starts the 90 days again.

They then see **Your access to** and the vendor's name **is disabled** when they open it, and the organization picker marks it **Disabled**. In the vendor's **Team** list they have a **Disabled** chip. Open their row: the **Access** card in their window says **Access disabled**, and **Status** gives the access back (set **Testing** or **Active**).

- The vendor's admins enable any member: an admin, a project manager or a linguist. Project managers and linguists cannot enable anyone.
- In your **Vendors** list, every admin of a vendor is listed under its name, the active ones first, and each disabled admin has a **Disabled** chip. Open the vendor's row and **Enable** the disabled ones you choose. Your owners and admins can enable an admin who was disabled for not signing in at any time, for example when all of them are disabled. An admin the vendor disabled by hand shows **Disabled by the vendor**; only the vendor enables them.

### Access after a member changes their email

When someone changes the email they sign in with, their access to every organization they belong to turns off, vendor organizations included, until someone there enables it. In the organization picker they see the organization marked **Disabled**, with the text **Ask an owner or admin to enable your access.** In the **Team** list they have a **Disabled** chip, and the **Access** card in their window shows the **Previous email** and **New email** so you can tell whether the new address is theirs. See [Change your sign-in email](/docs/reference/settings#change-your-sign-in-email).

- In a vendor organization, any of its admins enables them, whatever their role. Project managers and linguists cannot.
- Your owners and admins cannot enable a vendor admin who changed their email, or one a vendor admin archived, as they can one who was disabled for not signing in; only the vendor's admins can.
- The only admin of a vendor organization cannot change their email until another member is an admin there.

## Disable a member by hand (owner or admin)

In a vendor organization, **Status** does this: see [Set a member's status](#set-a-members-status-vendor-admin). In your own organization, open a member's row in the **Team** list (or a customer's in **Customers**), click **Disable access** in the **Access** card and confirm. They lose access to the organization at once, in the app, the API and AI tools. Their account, other organizations and past work stay.

- **Who:** only a member whose role is below yours. Owners disable admins and every role below; admins disable project managers and every role below. In a vendor organization, admins also disable other admins. Nobody disables themselves.
- **Their tasks:** open tasks become unassigned, and no workflow step keeps them as default assignee. In a vendor organization, tasks go back to the vendor's queue, and a task already handed in still waits under **Ready to deliver**.
- **While disabled:** they are not offered as an assignee or for a language pair, and get no notifications from the organization.

Their row gets a **Disabled** chip. **Enable**, in their window, gives the access back under the same rule; their earlier tasks do not come back. Their role, too, can be changed only by someone whose role is above both the old and the new one.

## Set a vendor's status (owner or admin)

Open **Organization settings**, **People**, click the vendor's row in the **Vendors** list, and use **Status** in its window: pick a **New status** (a line under it says what the status is for), add a **Note (optional)** if you like (for **On hold** and **Disabled**), and click **Save** at the bottom of the window, which then closes. The note shows next to the status in the same window.

| Status | What it means |
| --- | --- |
| **Testing** | The vendor is being qualified. It takes tasks like an **Active** one. |
| **Active** | The vendor takes tasks. |
| **On hold** | The vendor keeps access and the tasks it has, but gets no new tasks, and step defaults skip it. **Disable at (optional)** is a date and time in the future; then the vendor is disabled by itself, within about five minutes. Without it, the vendor stays on hold until you change the status. |
| **Disabled** | Access ends. |
| **Archived** | The relationship ended. Access ends like **Disabled**. The vendor leaves the **Vendors** list unless **Vendor status** asks for it. |

Disabling or archiving, by hand or at a hold's **Disable at** time, does the following (by hand, you confirm first):

- Everyone at the vendor loses access at once. They see a blocked screen titled with the vendor's name and **is not available**.
- Its open tasks, whether queued, assigned or handed in, come back to your organization with nobody assigned. Each project's **History** records it.
- No workflow step defaults to the vendor any more, and a job sent back to a step the vendor did comes back to you with nobody assigned.
- Nothing is deleted. The vendor keeps its row, and its past work keeps its name.

Setting **Testing** or **Active** on a disabled or archived vendor gives its people access back. The tasks and step defaults that left stay where they are; assign them again. When you take a vendor off hold, the 90 days without use start again for its people.

## Set a member's status (vendor admin)

In a vendor organization, an admin opens a member's row in the **Team** list, uses **Status** in the member's window and clicks the window's **Save**. The statuses, the note and **Disable at** work as for a vendor, with three differences:

- **Disabled** and **Archived**, by hand or at the **Disable at** time, send the member's open tasks back to the vendor's queue.
- A member **On hold** keeps their tasks and is not offered when assigning.
- An admin whose **Disable at** time comes while no other admin is enabled stays on hold, so the organization always keeps an admin. They are disabled once another admin is enabled.

Setting **Testing** or **Active** on a disabled member gives their access back; tasks that left do not return. Nobody sets their own status, and the role rules of [Disable a member by hand](#disable-a-member-by-hand-owner-or-admin) apply. Members **Testing** or **On hold** show a chip by their role.

## Set a member's roles and language pairs (owner or admin)

A linguist takes only tasks in their pairs; owners, admins and project managers may take any pair. A warning at the top of the **Team** list names the linguists who have no pairs and so can't take tasks. **Steps** and **Domains** narrow further which tasks a person may take; the rule is under [Assign a person to a step](/docs/guides/tasks#assign-a-person-to-a-step). Each organization sets its own pairs for a person: someone who is also in a vendor organization, or in another organization, can have different pairs there, and they never change yours.

1. Open **Organization settings** from the account menu; **People** shows the **Team** list first.
2. Click the person's row. Their window has **Roles**, **Language pairs**, **Steps and domains** and **Access**. The list shows owners first, then admins, project managers and linguists, 10 per page. To find someone, search by name or email, or narrow it with the **Role**, **Source** and **Target** filters. Each filter lists only the values that still find someone, given the other filters.
3. To change the roles, pick them in **Roles**. A person has one of **Owner**, **Admin** or **Project manager**, and **Linguist** can be added to any of them, so they take translation and review tasks as well; the list then shows both roles. Picking another of the first three replaces the one picked, and the last role can't be removed. Leaving someone with **Linguist** alone asks you to confirm, because they lose project-manager access.
4. In each language-pair row, pick one or more **Sources** and one or more **Targets**. Every source is paired with every target in that row. Click **Add languages** for another row.
5. Under the pairs, **Steps** offers the Human and Hybrid steps of the step library and **Domains** the values of the **Domain** label. Both start at **Any step** and **Any domain**; picking a value replaces **Any**, and picking **Any** clears the list.
6. Check the pair count under the rows and click **Save** at the bottom of the window. **Save** stays unavailable until something changes, and one click stores the roles, the pairs, the steps and the domains together, then returns to the list.

An owner or admin without **Linguist** takes no tasks: their window has no **Language pairs** or **Steps and domains**, and the list shows no languages for them and **—** for steps and domains. In a vendor organization the admins take its tasks, so they keep both.

Pairs appear as small chips next to the member's name. A member may have up to 100 pairs. Saving with no pairs asks you to confirm **Remove all**.
