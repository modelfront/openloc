---
title: "Roles and permissions"
summary: "The five roles — owner, admin, project manager, linguist, customer — and what each one can see and do."
order: 10
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - internal/joinrequest/**
  - internal/auth/portal_join.go
  - internal/storeterms/handler.go
  - web/src/components/org/SignInRules.tsx
  - web/src/components/settings/TwoStepSection.tsx
  - internal/auth/roles.go
  - internal/auth/vendorwork.go
  - internal/vendorwork/grant.go
  - internal/auth/ownership.go
  - internal/auth/vendororg.go
  - internal/auth/readonly.go
  - internal/auth/customer.go
  - internal/auth/member_enable.go
  - internal/auth/member_status.go
  - internal/auth/email_change.go
  - internal/auth/twostep_reset.go
  - internal/tracker/handler.go
  - internal/translation/find_replace.go
  - internal/invite/service.go
  - internal/taskedit/decide.go
  - internal/editor/scope.go
  - internal/scopecomplete/scopecomplete.go
  - internal/job/handler_rerun.go
  - internal/job/handler_skip_ai_step.go
  - web/src/lib/roles.ts
  - web/src/App.tsx
  - web/src/components/project/files/ProjectFilesTab.tsx
  - web/src/components/project/files/file-columns.tsx
  - web/src/components/layout/NavRail.tsx
  - web/src/pages/org/**
  - web/src/components/org/WordCountSettings.tsx
  - web/src/pages/MCPSettingsPage.tsx
  - web/src/pages/vendor-org/VendorIntegrationsPage.tsx
  - web/src/components/layout/VendorOrgRoutes.tsx
  - web/src/pages/APIPage.tsx
  - web/src/components/layout/UserMenu.tsx
  - web/src/pages/AboutPage.tsx
  - web/src/components/ai/ProviderKeysPanel.tsx
  - internal/api/api.go
  - internal/publicapi/register.go
  - internal/segmentationapi/handler.go
  - internal/filterprofile/handler.go
  - internal/segmentedit/service.go
  - internal/job/service_save_tm.go
  - web/src/components/JobPipelineActions.tsx
related:
  - guides/customers-and-vendors
  - guides/workflows-and-tasks
  - guides/projects-and-files
  - reference/settings
  - getting-started/interface-tour
  - guides/filter-profiles
---

Every member of an organization has one main role: **Owner**, **Admin**, **Project manager**, **Linguist** or **Customer**. The main role decides which pages appear in the left menu and which actions the server accepts. An owner, admin or project manager can also have **Linguist**: it is the only extra role. It shows on the **People** lists with the person's languages, steps and domains, and gives no permission. Owners and admins change roles in a team member's window, opened from the **Team** list on the **People** tab of the **Organization** page (open the account menu at the top right, then **Organization settings**). The **Roles** field holds all of a member's roles. Nobody changes their own main role, but an owner or admin may add or remove **Linguist** in their own window.

## The five roles

| Role | In short |
|---|---|
| **Owner** | Everything. The only role that can delete a customer, and the only role that can remove another owner. |
| **Admin** | Full day-to-day control: projects, resources, members, organization settings, AI providers. Cannot do the owner-only deletes. |
| **Project manager** | Runs projects: creates them, uploads files, assigns people, manages translation memories, terminology, templates, workflows, engines and QA profiles. Cannot delete memories or term bases, cannot delete a project or its files once the project is no longer a **Draft**, and cannot manage members or organization settings. |
| **Linguist** | Works only on the jobs assigned to them. Sees the **Tasks** page, the CAT editor and the Docs pages. |
| **Customer** | Uses the [translation portal](/docs/guides/translation-portal) and nothing else: their own portal projects and the portal setups, those projects under **Projects** (Files, and read-only Analyses, Workflow, Settings and History), the CAT editor on their own files, adding files to a project they sent, a saved draft, their access keys on the **API** page, **MCP settings** (connecting an AI tool, which gets the portal's translate-text tool and the docs tools, not the built-in assistant), the Docs pages, the **About** page and issue reports. Only owners and admins invite customers. AI workflows are always open to them; human workflows need a right an owner or admin gives, per customer or as the default for every customer. A customer can correct a project only after the team has finished it. While someone else works on its task, the correction is refused. |

Owner, admin and project manager are called **managers** in this documentation. Everything a manager can do, a linguist cannot, unless the table below says otherwise. The table leaves customers out; see [Your portal projects](/docs/guides/translation-portal#your-portal-projects). The **Customer** role is a person who sends files and texts through the portal; the customer a project is for is a label, covered in [Organization](/docs/guides/customers-and-vendors).

The API follows the same table: a request made with your access key may do only what your role may do on screen, and a **Read only** key can only read.

On a server that OpenLoc hosts and shares between organizations, an organization whose trial or managed hosting ended is read-only for every role, owners included. Its people can still read everything, download projects and export QA reports, and the owner can delete the organization; an owner or admin can still accept the Store Terms (see below); every other change is refused with a message to write to support to buy managed hosting and support. Its vendor organizations are read-only with it. A banner shows the trial and its end.

## What each role can do

✓ = allowed, — = not allowed.

### Navigation and viewing

| Capability | Owner | Admin | Project manager | Linguist |
|---|---|---|---|---|
| See **Projects**, **Translation memories**, **Terminology**, **Labels**, **Templates**, **Workflows**, **MT**, **AI**, **Integrations**, **QA profiles**, **File configurations**, **Dashboards** | ✓ | ✓ | ✓ | — |
| Use the [translation portal](/docs/guides/translation-portal) (**Portal**), with every portal setup, human ones included | ✓ | ✓ | ✓ | — |
| Open the **Organization** page (account menu → **Organization settings**) | ✓ | ✓ | — | — |
| See the **Usage** tab of the **Organization** page: new human words, processed words and storage per month | ✓ | ✓ | — | — |
| Open the **Organization** page of a vendor organization (its team under **People** only), and a member's window there | — | ✓ | — | — |
| See **Tasks** in the left menu | ✓ (all tasks in the organization) | ✓ (all tasks in the organization) | ✓ (own tasks) | ✓ (own tasks) |
| Open a job in the CAT editor | ✓ any job | ✓ any job | ✓ any job | ✓ only jobs assigned to them |
| Open several jobs of one project and one target language together in the CAT editor (up to 500) | ✓ | ✓ | ✓ | ✓ only when every job is assigned to them; otherwise the whole set is refused |
| See the **Start** page and the bar on other pages (always under **Start** in the account menu) with the first-setup steps | ✓ all steps (**Connect to the Store** only for whoever may connect this server to the Store, as in the Store row below) | ✓ all steps (same) | ✓ only **Connect MCP** and **Create your first project** | — |
| Look at a project manager's **Start** steps | ✓ | ✓ | — | — |
| **Skip for now** a **Start** step or the key for translation in **Set up AI** (never **Set up AI** itself or the assistant's key) | ✓ (**Connect MCP** for themselves alone) | ✓ (same) | ✓ only **Connect MCP**, for themselves alone | — |
| See **Learn** (guided tours, in the account menu, when the Playground is on) | ✓ | ✓ | ✓ | ✓ |
| See **Docs** (in-app documentation) | ✓ | ✓ | ✓ | ✓ |
| See **Developers** (API guides and endpoint list, in the account menu) | ✓ | ✓ | ✓ | ✓ |
| See **About** (OpenLoc's website and source code, and this instance's version, integration SDK level, hosting, support and integrations; in the account menu, also for customers and vendor organizations) | ✓ | ✓ | ✓ | ✓ |
| See **API** (your own access keys; last item in the left menu, for customers and vendor organizations too) | ✓ | ✓ | ✓ | ✓ |
| Personal **Settings** (including **Two-step sign-in** for your own account) and **MCP settings** (connecting your own AI tools), in the account menu | ✓ | ✓ | ✓ | ✓ |

### Projects and files

| Capability | Owner | Admin | Project manager | Linguist |
|---|---|---|---|---|
| Create, rename, edit a project; change status, customer, deadline, workflow, settings | ✓ | ✓ | ✓ | — |
| Create project labels, add values to them (**Manage labels**), and choose a project's labels | ✓ | ✓ | ✓ | — |
| Delete a label's value, or a whole label | ✓ | ✓ | — | — |
| Upload files, run pre-translation, run an analysis | ✓ | ✓ | ✓ | — |
| **Stop** a pre-translation or AI step that is running on a job | ✓ | ✓ | ✓ | ✓ for own jobs |
| **Re-run** a task that shows an error | ✓ | ✓ | ✓ | ✓ for own jobs, when pre-translation failed |
| **Skip AI step** on a Hybrid step whose AI run failed | ✓ | ✓ | ✓ | — |
| Assign jobs, set step deadlines, delete jobs | ✓ | ✓ | ✓ | — |
| Assign a task to a vendor organization, set a step's default to a vendor | ✓ | ✓ | ✓ | — |
| Approve or reject a deadline a vendor proposed | ✓ | ✓ | ✓ | — |
| Clear translations in the CAT editor (a segment, a selection or the whole job), up to the first human or hybrid step | ✓ | ✓ | ✓ | ✓ for own jobs |
| **Save to TM** on a job or a file, in any workflow step, without completing it | ✓ | ✓ | ✓ | — even on their own task |
| Complete or reject a workflow step | ✓ when assigned* | ✓ when assigned* | ✓ when assigned* | ✓ when assigned* |
| Split a task into parts, each with its own linguist; change or remove the parts; reopen a completed part | ✓ | ✓ | ✓ | — |
| Complete a part of a split task | ✓ | ✓ | ✓ | ✓ their own part |
| Create a view from tasks, cancel it, change the linguist or due date of a task it created, reopen a created task | ✓ | ✓ | ✓ | — |
| Complete a task a view created | ✓ | ✓ | ✓ | ✓ their own task |
| Edit a segment of a completed task, which reopens the task | ✓ | ✓ | ✓ | — |
| Run QA on a segment, export the QA report, and **Ignore** or **Un-ignore** a QA finding | ✓ | ✓ | ✓ | ✓ for own jobs |
| Confirm a segment (which copies it to identical segments), unconfirm a confirmed one, and use find and replace across a job | ✓ | ✓ | ✓ | ✓ for own jobs |
| Split and join segments, while the task takes edits (a completed task does not) | ✓ | ✓ | ✓ | ✓ for own jobs |
| Add a word to the project's spell-check dictionary (**Ignore in this project**) | ✓ | ✓ | ✓ | — |
| Remove a word from the project's spell-check dictionary | ✓ | ✓ | — | — |
| Comment on a segment, reply, **Resolve** or reopen a thread, and mention people ([Comment on a segment](/docs/guides/cat-editor#comment-on-a-segment)) | ✓ | ✓ | ✓ | ✓ for own jobs |
| Delete a comment | Own comments, and AI comments | Own comments, and AI comments | Own comments, and AI comments | Own comments, and AI comments |
| Download translated files, bilingual XLIFF and source files | ✓ | ✓ | ✓ | ✓ for own jobs |
| Update a task from an edited XLIFF or a Word or Excel review file (**Update from file**) | ✓ | ✓ | ✓ | ✓ for own jobs |
| Delete a file | ✓ | ✓ | ✓ only while the project is a **Draft** | — |
| Delete a project | ✓ | ✓ | ✓ only while it is a **Draft** | — |
| Find a deleted project in **Trash**, restore it or delete it forever ([Delete a project](/docs/guides/projects-and-files#delete-a-project)) | ✓ | ✓ | — | — |
| Archive a published project (the **Archive project** icon on its row on **Projects**, with a confirmation) and unarchive it (the row, or the banner on the project page) | ✓ | ✓ | ✓ | — |
| Lock a segment, which approves it | ✓ | ✓ | ✓ | — |
| Unlock a segment | ✓ | ✓ | ✓ | ✓ for own jobs |
| Lock a segment while someone else is editing it | ✓ | ✓ | — | — |
| Replace text in locked segments with find and replace (**Include locked**), which unlocks them | ✓ | ✓ | — | — |
| Change a locked segment with spell check (**All segments (includes locked)**, **In all segments**), which unlocks them | ✓ | ✓ | — | — |

\* A step is completed or rejected by the person assigned to it. Owners, admins and project managers can also complete or send back any step, assigned or not. A linguist who is not the assignee cannot. In an editor with several files open, editing and completing apply this rule to each file separately: a file whose step you may not edit or complete keeps its segments and is reported, and the others go ahead.

While a task is split into parts, a linguist holding a part opens the whole job but edits only inside their own open parts; a segment elsewhere is refused. Managers edit everywhere. Re-importing a file, clearing the whole file and **Apply TM** or **Apply MT** are a manager's until the split is removed. Anyone with access to the job can see its parts. See [Tasks](/docs/guides/tasks#split-a-task-between-linguists).

A task a **view** created opens only for its linguist or a manager; another linguist's task is refused. The linguist's editor lists only the segments of that task, and whole-file changes are a manager's. A linguist who holds a task the view joined opens it read-only and cannot complete it. See [Views](/docs/guides/tasks#share-segments-between-linguists-by-filter-view).

A linguist's access is per target language. When a file has jobs in several languages, a linguist reaches only the languages whose job is assigned to them: translations, comments, QA, history, propagation and the translated-file and bilingual XLIFF downloads of another language's job are refused. The file's source text and the source download stay open to any linguist who has a job in that file.

A task goes only to someone whose limits allow it: a linguist needs the job's language pair (owners, admins and project managers do not), and the **Steps** and **Domains** of the person or vendor organization must allow the step and the project's **Domain**. See [Organization](/docs/guides/customers-and-vendors).

A task that shows an error takes no edits from any role until it is re-run, its AI step is skipped, or it is completed. See [Recover from a failed run](/docs/guides/workflows-and-tasks#recover-from-a-failed-run).

An archived project is read-only for every role, owners included, and the server refuses a change with the code `project_archived`. The CAT editor shows an **Archived** chip and uploads are disabled; **Save to TM** is refused until the project is unarchived. Reading, downloads, saved analyses, the QA report download, spell check, stopping a running job and deleting the project (owner or admin) stay open. A draft cannot be archived, nor can a project while automation runs on it. Archiving leaves the project's status unchanged, so unarchiving gives it back.

### Resources

| Capability | Owner | Admin | Project manager | Linguist |
|---|---|---|---|---|
| Create and edit translation memories, TM profiles and term bases; import and export; decide the import conflicts held for a person (**Review conflicts**) | ✓ | ✓ | ✓ | — |
| Delete a translation memory, TM profile or term base | ✓ | ✓ | — | — |
| Add a term to the project's term base from the CAT editor, and choose its status ([Add a term while translating](/docs/guides/terminology#add-a-term-while-translating)) | ✓ | ✓ | ✓ | ✓ for own jobs, unless the project's **Linguists can add terms** setting is **No**; the setting decides whether the term is saved as **Pending** or **Approved** |
| Create, edit and delete templates, MT routers, MT engines and QA profiles | ✓ | ✓ | ✓ | — |
| Create, edit and delete workflows and steps in the workflow library (**Workflows** page) | ✓ | ✓ | ✓ | — |
| Create, duplicate, edit and delete segmentation profiles, import SRX (**File configurations** → **Segmentation profiles**) | ✓ | ✓ | ✓ | — |
| Read segmentation profiles, preview them and download them as SRX (a linguist through the API or an AI tool; **File configurations** is not shown to linguists) | ✓ | ✓ | ✓ | ✓ |
| Create, edit and delete file configurations, and set the organization's default per format (**File configurations** → **File import settings**) | ✓ | ✓ | ✓ | — |
| Read file configurations (a linguist through the API or an AI tool; **File configurations** is not shown to linguists) | ✓ | ✓ | ✓ | ✓ |
| View AI routers, AI engines and prompts (**AI** page) | ✓ | ✓ | ✓ | — |
| Create, edit and delete AI routers, AI engines and prompts | ✓ | ✓ | — | — |
| Add, edit and remove the organization's AI provider keys, including a provider's **Assistant** keys for the chat (on the provider's page under **Integrations**) | ✓ | ✓ | — | — |
| Turn the **Trial AI credit** on or off: the assistant's credit on the **Start** page (**Set up AI**) or on the Assistant's page under **Integrations**, the AI translation credit on the **Start** page only (offered only during a trial on a server OpenLoc hosts and shares) | ✓ | ✓ | — | — |
| See the **Trial AI credit** for the assistant and what is left of it (**Integrations**, read-only) | ✓ | ✓ | ✓ | — |
| See the providers and key names (**Integrations**, read-only) | ✓ | ✓ | ✓ | — |
| See content connectors, their repos or sources, the items and the sync history (**Integrations** page), and press **Sync now** or **Sync all files again** | ✓ | ✓ | ✓ | — |
| Add, update and remove an integration, from the Store or as a custom zip file (the upload dialog checks the zip first); edit the name, description and logo of an integration uploaded by hand (**Edit details**); add, edit and remove a content connector's repo or source, which holds an access token or a sign-in, and sign in again when it is lost (the providers OpenLoc comes with cannot be removed by anyone) | ✓ | ✓ | — | — |
| Accept the OpenLoc Integration Store Terms, once for the organization: by the tick, whose name links to the Store's Terms page, that the person making the organization gives (setup page, sign-up), or on the page that holds an organization made with no one to tick; on a server OpenLoc hosts and shares, one tick also accepts the Hosted Terms and the Data Processing Agreement, given at sign-up by the creator or later by an owner or admin (a platform operator signed in as the organization cannot); when the Store publishes a new version of an accepted paper, owners and admins see a banner with **Accept**, and other members see nothing and are never blocked | ✓ | ✓ | — | — |
| Start the organization's trial: on a server OpenLoc hosts and shares, a new organization is locked until its owner or admin clicks **Start trial** on **Try OpenLoc free and easy** (a platform operator signed in as the organization cannot) | ✓ | ✓ | — | — |
| See whether the organization accepted the Store Terms | ✓ | ✓ | ✓ | ✓ |
| Choose which trust levels of integration may be added (**Allowed integrations** under **Store settings**, in the account menu) | ✓ | ✓ | — | — |
| See the Store's integrations in the list on the **Integrations** page | ✓ | ✓ | ✓ | — |
| Connect this server to the Store and see the connection's state, the warning bar and what it reports (**Store settings**, in the account menu): a platform admin; on a server with no platform admins, an owner | ✓ only when the server has no platform admins | — | — | — |
| View dashboards and analytics | ✓ | ✓ | ✓ | — |
| Create, edit and delete your own dashboards and their charts (**My dashboards**) | ✓ | ✓ | ✓ | — |
| Edit or delete an organization dashboard or its charts | ✓ | ✓ | — | — |
| Copy an organization dashboard or chart into **My dashboards** | ✓ | ✓ | ✓ | — |
| Pin a dashboard to your own **Pinned** tab, and rename or reorder what you pinned (pinning an organization dashboard needs no edit rights, and pins are visible only to you) | ✓ | ✓ | ✓ | — |
| Create or stop a share link for a chart (anyone who can change the chart) | ✓ | ✓ | ✓ | — |
| Open a chart from a share link, and download it | ✓ | ✓ | ✓ | ✓ |

An organization that has not accepted is held until its first owner or admin accepts: one made with no one to tick (from the command line, or a vendor organization made when its admin accepts an invitation), where only an owner or admin can accept and every other member is told to ask them; and on a server OpenLoc hosts and shares any customer organization that never ticked the hosted papers, whatever its plan (vendor organizations never tick them). A test organization follows its organization, and the shared demo organization is never held. Every member, through the app, the API and a connected AI tool, gets a refusal (`store_terms_required` over the API) apart from signing out.

### Customers, vendors and members

| Capability | Owner | Admin | Project manager | Linguist |
|---|---|---|---|---|
| Create and edit customers | ✓ | ✓ | ✓ | — |
| Delete a customer | ✓ | — | — | — |
| Invite a vendor organization (**Invite vendor**) | ✓ | ✓ | — | — |
| Switch a vendor organization's **AI access** (**AI tools over MCP**, **AI assistant**, **Editing segments using AI**) | ✓ | ✓ | — | — |
| Switch a vendor organization's **Online only** (its members lose downloads, XLIFF import and QA report download on your tasks; a vendor organization cannot set it) | ✓ | ✓ | — | — |
| Switch a vendor organization's **Comments from linguists** (its linguists may share comment threads with you and reply in threads you read; off by default; a vendor organization cannot set it) | ✓ | ✓ | — | — |
| Invite an admin, project manager or customer | ✓ | ✓ | — | — |
| See, **Resend** or **Revoke** a pending invitation | ✓ | ✓ except an invitation to join as owner | ✓ only linguist invitations | — |
| See the **Join requests** of people who asked to join the organization or to use its Portal (**Show** filter on the **Team** list), **Invite** them or **Dismiss** a request | ✓ | ✓ | — | — |
| Change a member's role or remove a member | ✓ | ✓ | — | — |
| Remove another owner | ✓ | — | — | — |
| **Disable access** or **Enable** a member of your organization (the member's window; a vendor organization sets statuses instead, below), only for a role below yours | ✓ admins, project managers, linguists, customers | ✓ project managers, linguists, customers | — | — |
| **Enable** a member disabled after they changed their own sign-in email (the member's window shows the previous and new email) | ✓ any member | ✓ any member except an owner | — | — |
| **Reset two-step sign-in** for a member who lost both their phone and their backup codes (the member's window), only for a role below yours, never for yourself, and refused while the person is also in another organization (a platform admin does it then); in a vendor organization its admins, for anyone up to admin. See [Reset two-step sign-in](/docs/guides/customers-and-vendors#reset-someones-two-step-sign-in-owner-or-admin) | ✓ admins, project managers, linguists, customers | ✓ project managers, linguists, customers | — | — |
| Set the **Status** of one of your vendor organizations: **Testing**, **Active**, **On hold**, **Disabled** or **Archived** (the vendor's window, from the **Vendors** list on the **People** tab) | ✓ | ✓ | — | — |
| **Enable** an admin of one of your vendor organizations whose access was disabled for 90 days without use (not one the vendor disabled itself, and not one disabled after their own email change) | ✓ | ✓ | — | — |
| Edit a member's language pairs, **Steps** and **Domains** | ✓ | ✓ | — | — |
| Set the **Steps and domains** a vendor organization may take (the vendor's window) | ✓ | ✓ | — | — |
| Set a customer's portal rights: human workflows for that customer, or the default (the customer's window, from the **Customers** list on the **People** tab) | ✓ | ✓ | — | — |
| Move a customer to the team as admin, project manager or linguist (**Move to team** on the customer's window) | ✓ | ✓ | — | — |
| Turn **Portal sign-up** for the email domain on or off and set the default portal rights for every customer (the domain's window, from the **Customers** list on the **People** tab) | ✓ | ✓ | — | — |
| Set **Sign-in** rules: how everyone, the team or the customers must sign in (**Two-step sign-in**, **Google only** or **Microsoft only**), on the **Settings** tab of the **Organization** page; and the rule for one vendor organization's members, in the vendor's window. A rule that covers you is saved only when your own session already meets it; a vendor organization sets none and its members follow its client's | ✓ | ✓ | — | — |
| **Settings** tab of the **Organization** page: notification rules, word count (**Count numbers as words**), analysis bands with their weights (a project or template with its own bands, weights included, is a manager's to edit), the organization's default date and time format and time zone | ✓ | ✓ | — | — |
| **Delete organization** (last section of the **Settings** tab): deletes the organization for every member, with its test organization, its vendor organizations and its uploaded integration zips; people who belong to no other organization lose their accounts too. Not shown in a vendor, test or demo organization, nor while a platform operator views it | ✓ | — | — | — |

### Reported issues

The issue tracker applies these rules on its pages and for the AI tools.

| Capability | Owner | Admin | Project manager | Linguist |
|---|---|---|---|---|
| Report an issue, and see and delete your own | ✓ | ✓ | ✓ | ✓ |
| See every report of the organization | ✓ | ✓ | ✓ | — |
| Change the **Kind**, **Severity**, **Areas** and **Priority** of a report you can see | ✓ | ✓ | ✓ | ✓ own reports |
| Edit the title and description of a report | ✓ own reports | ✓ own reports | ✓ own reports | ✓ own reports |
| Delete another member's report | ✓ any | ✓ a project manager's or linguist's | ✓ a linguist's | — |

## What a linguist sees

A linguist's left menu has two entries: **Tasks** and **API** (their own access keys). Every management page redirects to **Tasks**. The account menu at the top right offers **Settings** (profile, notifications, appearance, date and time), **MCP settings** (connecting their own AI tools), **Learn**, **Docs**, **Developers**, **About** and **Sign out**. **Docs** is not restricted: it shows every documentation page, and search covers all of them, so a linguist can read how the parts they do not administer actually work.

From **Tasks** a linguist opens a job in the CAT editor. There they can translate, confirm segments, apply translation memory or machine translation, clear translations, stop a run that is still going with **Stop**, re-run a pre-translation that failed with **Re-run**, run QA and spell check, ignore a QA finding that does not apply, search the concordance, add a term to the term base (when the project allows it), download their own files and complete or reject their step. They cannot edit a completed task, open a project page, browse a translation memory or see other people's jobs.

## Vendor organizations

A **vendor** is not a fifth role. It is its own organization, linked to the one client organization that invited it. Owners and admins of the client invite it from the **Vendors** list on the **People** tab → **Invite vendor** with the vendor's name and its admin's email. The invitee becomes the vendor organization's **Admin** and does not become a member of the client. See [Organization](/docs/guides/customers-and-vendors).

A vendor organization has no owner. Its people have one of three roles, and nobody there creates projects, translation memories, term bases or other resources. It has no API access, and it works only while its client organization is active. Every member, whatever the role, can connect an AI tool on **MCP settings** and make their own keys on **API** in the left menu. Admins add the organization's own AI keys on **Integrations** in the left menu: OpenAI, Claude, Microsoft Azure, Google Gemini and Langdock; project managers see them read-only; linguists cannot open **Integrations** and land on **Tasks**. The in-app assistant runs on those keys. The client decides whether its vendors get AI tools and the assistant; see [In a vendor organization](/docs/guides/mcp#in-a-vendor-organization).

| Role in a vendor organization | Sees | Can do |
|---|---|---|
| **Admin** | **Projects**, **Tasks**, **Dashboards**, **Integrations**, **API**, and the **Team** list on the **Organization** page | See the client's projects that sent them tasks (name, languages, their own tasks), see the client's and other vendors' analyses of their files, run and delete their own (the client sees these too), see all tasks, accept or decline a task the client sent or propose another deadline, open any accepted task in the client's CAT editor, assign a task to a member, set or clear the organization's own due date on a task (**Set due date**, never later than the client's deadline), deliver handed-in tasks to the client or send them back (**Tasks** → **Ready to deliver**), read the reason the client gave for sending a task back and pass the task on (**Tasks** → **Sent back by client**), browse dashboards, edit the organization's shared dashboards and their own, invite project managers and linguists, change roles, set language pairs, set steps and domains (only those the client allows the organization), remove members, set a member's **Status** (not their own, and not for a role above theirs) |
| **Project manager** | **Projects**, **Tasks**, **Dashboards**, **Integrations** (read-only) and **API** | See the client's projects that sent them tasks (name, languages, their own tasks), see the client's and other vendors' analyses of their files, run and delete their own (the client sees these too), see all tasks, accept or decline a task the client sent or propose another deadline, open any accepted task in the client's CAT editor, assign a task to a member, set or clear the organization's own due date on a task (**Set due date**, never later than the client's deadline), deliver handed-in tasks to the client or send them back (**Tasks** → **Ready to deliver**), read the reason the client gave for sending a task back and pass the task on (**Tasks** → **Sent back by client**), browse dashboards and edit their own |
| **Linguist** | **Tasks** and **API** | Work on their own tasks to the due date shown (the organization's own date, else the client's deadline) and hand them in when done (a handed-in task cannot be opened unless it is sent back), open a chart from a share link |

When a vendor admin or project manager completes a task in the editor, they choose to deliver it to the client or mark it ready to deliver. See [Organization](/docs/guides/customers-and-vendors).

Dashboards in a vendor organization cover only the organization's own work in its client's projects, and name its own people. A share link opens only for members of the same vendor organization.

Nobody at a vendor, managers included, opens a task in the editor until a vendor admin or project manager accepts it. A vendor member who holds an accepted task opens it in the client's CAT editor and works it as a linguist of the client, whatever their role in the vendor organization; a vendor admin or project manager opens any of the vendor's accepted open tasks this way. There is no machine translation, no clearing of the whole job, no AI step re-run and no manager action. A vendor member can comment, reply and resolve threads on a segment of an open task. A thread a vendor member starts is internal: only that vendor's people read it, until a vendor admin or project manager shares it with the client. Only they reply to the client in a thread the client reads; a vendor linguist's reply there stays internal to the vendor, unless the client switched **Comments from linguists** on for the vendor organization, which also lets its linguists share a thread. The client's people and other vendors on the job neither read nor act on an internal thread. A vendor linguist reads only the comment a vendor admin or project manager passes on, not the client's reason for a send-back. A mention of a vendor organization reaches the organization, never its people, and only organizations holding an open task on the job can be mentioned. When the client switches **Online only** on for the vendor organization, none of its members, whatever their role, can download files, import XLIFF or download the QA report on the client's tasks, in the editor or through an AI tool; see [Organization](/docs/guides/customers-and-vendors).

A connected AI tool works the same jobs with the same reach; see [In a vendor organization](/docs/guides/mcp#in-a-vendor-organization). The client sees the vendor organization's name wherever a vendor member did something (comments, holds, history, QA ignores, terms), never the person or their email. They reach the job only while the task is open, and can change segments only while it is the current step.
Access to a vendor organization ends after 90 days without use; see [Organization](/docs/guides/customers-and-vendors). The client sets a whole vendor organization's **Status** (**Testing**, **Active**, **On hold**, **Disabled** or **Archived**) in its window from the **Vendors** list, and a vendor admin sets one member's **Status** in the member's window; project managers and linguists cannot. **Disabled** and **Archived** end access; nothing is deleted, and the open tasks go back to the client or to the vendor's queue. Only **Testing** and **Active** vendors and members can be given tasks. Only client organizations set vendor statuses; a member of an ordinary organization has no status, only **Disable access** and **Enable**. The 90-day rule applies to vendor organizations only.

In-house translators of a client are **Linguists** added with **Add member**.

## Inviting and changing roles

- Owners and admins invite team members from the **Team** list on the **People** tab (**Add member**) and choose **Admin**, **Project manager** or **Linguist**, and customers from the **Customers** list. Nobody can invite an owner; ownership is given by changing an existing member's role. The first owner of a new server is the person who completes the setup page shown until the server's first organization is created, signing in with a password, Google or Microsoft.
- A person who signs in to the app with no organization, and whose email domain an organization already uses, can ask to join it. On the Portal's sign-in page, while **Portal sign-up** is off, a new person of the domain can ask for access to the Portal. Owners and admins decide both: see [Join requests](/docs/guides/customers-and-vendors#join-requests).
- Owners and admins invite vendor organizations from the **Vendors** list on the **People** tab (**Invite vendor**).
- People join through the email domain only on the [Portal's sign-in page](/docs/guides/translation-portal#sign-in-to-the-portal), always as **Customer**, and appear in the **Customers** list; the domain's window there turns sign-up on or off and holds the default portal rights for every customer.
- Project managers can invite only linguists, through the API or a connected AI tool.
- An admin of a vendor organization invites project managers and linguists; an admin there is made by changing a member's role.
- Roles are changed in the member's window: click their row on the **Team** list. Changing someone to **Linguist** asks for confirmation, because they lose access to every management page.
- The last active owner or admin cannot be removed.
- Any member, whatever the role, can change their own sign-in email. Every organization they belong to then disables them, and an owner or admin there enables them again; only an owner enables an owner, and in a vendor organization any admin enables anyone up to admin. The change is refused while the person is an organization's only admin, or for an owner its only owner, because nobody could enable them.
- **Disable access** in the member's window shuts a member of an ordinary organization out without removing them; see [Disable a member by hand](/docs/guides/customers-and-vendors#disable-a-member-by-hand-owner-or-admin).
