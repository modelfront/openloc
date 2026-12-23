---
title: "AI assistant"
summary: "Ask the built-in assistant about your projects, get charts, and let it act for you in write mode."
order: 120
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-23
sources:
  - web/src/components/layout/AssistantKeyBanner.tsx
  - web/src/pages/vendor-org/VendorIntegrationsPage.tsx
  - internal/mcp/register_issues.go
  - web/src/api/chat.ts
  - web/src/components/chat/**
  - web/src/components/charts/**
  - web/src/pages/MCPSettingsPage.tsx
  - web/src/lib/integrations.ts
  - web/src/pages/integrations/IntegrationPage.tsx
  - web/src/components/ai/vendor-catalog.ts
  - web/src/lib/screenshot.ts
  - web/src/lib/watch-recording.ts
  - internal/chat/**
  - internal/trialcredit/**
  - web/src/components/ai/TrialAICreditCard.tsx
  - internal/mcp/**
  - internal/taskedit/**
  - internal/ai/catalog.go
limitations:
  - trial-credit-extended-last-day
related:
  - guides/analytics
  - guides/mcp
  - getting-started/demo-and-tours
  - reference/roles-and-permissions
  - reference/settings
---
The AI assistant is a chat panel that is available on every page. You ask questions in plain language, and it answers by looking up your real data: projects, jobs, deadlines, segments, translation memories, terminology, QA reports and analytics. It only sees what your role may see. By default it can only read. When you allow it, it can also make changes for you: translate and confirm segments, set up and run projects, fill memories and term bases, and edit settings. A delete, a confirm or an edit to shared settings waits for your click, and segments it confirms stay out of the translation memory until a person confirms them (or a manager's [Save to TM](/docs/guides/translation-memory#save-to-tm-without-completing) writes them, on a project that allows it).

## Open the assistant

1. Click the round button at the bottom right of any page. It shows the logo of the AI provider that answers you, or three blue stars while the assistant has no key.
2. Type your question in the box at the bottom and press Enter. Shift+Enter adds a new line. On a phone or tablet, Enter adds a new line and the **Send** button sends. Web addresses in your message become clickable links.
3. While the assistant works, a **Working…** line shows what it is doing. Click the square **Stop** button to cancel an answer.

The title bar, **AI assistant**, has these buttons:

- **Chat history** lists your earlier conversations, newest first, under **Give feedback** (see [Ask the support team or send feedback](#ask-the-support-team-or-send-feedback)). Pick one to reopen it, or click the trash icon beside it to delete it for good.
- **New chat** starts an empty conversation.
- **Expand** makes the panel twice its default size, as far as the window allows. Click it again (**Restore size**) to go back to the default size.
- **Minimize** hides the panel. The conversation stays: click the round button to continue it. To start over, click **New chat**.

Drag the top-left corner to resize the panel. The assistant is available to every role, including linguists. In the Playground the panel shows an example conversation instead of answering.

An empty conversation offers one example question; click it to send it. A linguist sees **What are my open tasks?**. Owners, admins and project managers see **Help me create my first project** while the organization has no projects, and **What needs my attention today?** after that. When the assistant guides you, it can point at a part of the screen with a short card. Some answers end with quick replies: buttons with a likely next answer, on the card or above the message box. Click one to send it, or type your own.

## Attach files

1. Click the paperclip next to the message box, **Attach a file (TMX, terms, a document to translate)**, and pick one or more files, or drop them on the assistant panel. Each file uploads at once, up to 50 MB. A message takes up to 100 files, 500 MB in all.
2. Each file shows as a chip above the message box. Click the **✕** next to one to remove it.
3. Say what to do with them, for example "Import this into the Marketing memory" or "Add these documents to the Helix project". You can also send the files without typing anything.

A MadCap Flare file with tracked changes is left out of a project until you agree that every change is read as accepted; the assistant asks, then adds that file on its own. See [MadCap Flare files with tracked changes](/docs/guides/projects-and-files#madcap-flare-files-with-tracked-changes).

When you send several documents for a project, the assistant adds them in the background, one at a time, so you can keep working. Ask the assistant how far it got: it tells you which files were added, and which ones it could not add and why.

Owners, admins and project managers can import a TMX, XLIFF, Excel (.xlsx) or CSV file into a translation memory, import a CSV, TBX or Excel (.xlsx) file into a term base, or add a document to a project, just like an upload on the project page. An attached file is kept for 24 hours.

A translation memory import can wait to start while other imports run, your organization's own included; ask the assistant how far it got. When the server is too busy with other imports to take the file, the assistant says so: ask again later.

In an XLIFF import, units the file marks as locked (translate="no") are left out unless you ask the assistant to include them. A unit identical to an entry already in the memory, or to an earlier unit of the same file, is skipped. The assistant reports how many units were skipped and why, for the import it just started and for earlier imports of the memory.

A unit with the source of an existing entry and a different translation is a conflict. The assistant asks which policy you want when you have not said: **Keep newest** (the default), **Keep existing**, **Keep both** or **Review each**. The report counts the conflicts and says which policy applied. Units held by **Review each** are decided in the app only, in **Review conflicts** on the memory; the assistant cannot decide them.

An Excel file, or a CSV whose columns are not the plain ones, needs a column mapping. The assistant reads the start of the file, suggests what each column holds, and shows you what each column will become. It imports only after you confirm. Reading a file to suggest a mapping is open to owners, admins and project managers, and nothing is stored until you confirm. This works the same for translation memories and term bases. Such a file may be up to 50 MB for a translation memory and 10 MB for a term base. See [Import and export TMX](/docs/guides/translation-memory#import-and-export-tmx) and [Import and export](/docs/guides/terminology#import-and-export) for the formats.

Every role can also ask the assistant to read an attached file, for example "Summarize this style guide". An owner or admin can say "Write an AI prompt from this style guide". The assistant reads every format a project accepts, up to 1 MB of text per file.

## Choose a model

The model picker sits under the message box. It lists the models the assistant's own keys can reach (and the [trial AI credit](#use-the-trial-ai-credit) while it is on), so what you see follows those keys rather than a fixed list. The assistant has its own keys: **Claude · Assistant**, **OpenAI · Assistant**, **Microsoft Azure · Assistant**, **Google Gemini · Assistant** and **Langdock · Assistant** on **Integrations** (type chip **Assistant**). It never uses the keys your engines run with. The chat, its dashboard suggestions and its voice (**OpenAI · Assistant**) all use only these keys. For Claude, OpenAI and Google Gemini, the list shows the newest models, up to eight per provider. For Microsoft Azure, it shows the deployments listed on the resource of the Azure assistant key, each shown as the deployment name with the model it runs in brackets. For Langdock, it shows every text model of your Langdock workspace (OpenAI, Claude, Gemini, Mistral, Llama and others) as Langdock models, separate from the same-named models of an OpenAI or Claude key. The list updates as soon as a key is added, changed or removed. A model you pick is remembered in your browser; until you pick one, you get the default. The default model is the newest Sonnet your organization's Claude assistant key lists, or Sonnet 5 when the list has none.

A provider whose Assistant integration has no key lists no models, and neither does an Azure resource with no deployments listed. Under the models, each provider without a key has a row of its own. An owner or admin sees **Add a key** on it, which opens that provider's Assistant integration page under **Integrations**. Everyone else sees the row greyed with **No key**. When no model is listed and a key exists, the list says which case you are in: **Loading models…** while it is still fetching, **Couldn't load models** if the fetch failed, or **No models**.

With no key at all, the panel says so as soon as it opens. It names the provider whose key you used last in this browser; if you never used one, it names no provider. An owner or admin reads "You haven't added a Claude key." (with that provider's name, or "an AI key") and an **Add a key** button to the provider's Assistant integration page (Claude's when no provider is named). Everyone else reads "Your organization has no Claude key." (or "no AI key") and "Ask an owner or admin to add one."

While the assistant has no key and no trial AI credit to run on, a bar at the top of every page says so. An owner or admin sees a link, **Add a key** (to **Integrations**, filtered to the Assistant rows), or **Set up the assistant** (to **Integrations** → **Claude · Assistant**) while the trial AI credit is offered and off. Everyone else reads "The AI assistant is off because your organization has no valid key for an AI provider yet. Ask an owner or admin to add one." The bar goes away once the organization has an assistant key or the credit is on. It does not show in the demo organization, to customers, in a vendor organization whose client switched the assistant off, or in an organization that is read-only because its trial or managed hosting ended.

## Use the trial AI credit

On a server OpenLoc hosts and shares, an organization in its 14-day trial can run the assistant and AI translation with no key of its own. The credit is two budgets, one for the assistant and one for AI translation. Each has its own limit, set for your organization (US$10 each by default), and each is turned on and used up on its own. An owner or admin turns the assistant's budget on with **Accept** on the **Start** page (under **$10 free credit** beside the assistant's key in **Set up AI**), or with the **Trial AI credit** switch on any provider's Assistant page under **Integrations**. That block shows **US$x of US$y left** for the assistant. Switch it off there at any time. The translation budget is turned on with **Accept** under the **$10 free credit** beside the translation key in **Set up AI**; turning on the assistant's budget does not turn it on. If the organization has no AI engine yet, turning on the translation budget also makes the engines, MT router, workflow and template for AI translation at once (see [Start](/docs/getting-started/get-started#your-first-project)).

- While the credit is offered and off and there is no assistant key, the chat says "Turn on the US$10 trial AI credit, or add your own key." (with your organization's limit), and an owner or admin gets a **Set up the assistant** button to **Integrations** → **Claude · Assistant**. Everyone else is told to ask an owner or admin to turn on the trial AI credit or add a key.
- The assistant runs on one Claude model at Amazon Web Services (in the European Union for a server there, in the United States for a server there), listed in the model picker as **Claude · trial AI credit**. What the assistant reads goes to that model, and so do the files it translates.
- A used-up translation budget does not stop the assistant, and the other way round. AI translation uses its budget only through engines shown as **Claude · trial AI credit** in the engine lists: the ones OpenLoc makes for you, and ones an owner or admin creates or edits to use **Claude · trial AI credit** as the **Provider**. That choice is offered while the translation budget is on and not used up and the organization has no language model key of its own. When the budget is used up, has ended or is off, a step on these engines fails with "The trial AI credit for translation is used up." (or "has ended", "is off"). Chart suggestions do not use the credit.
- With an assistant key of your own and the credit on, the model picker lists your key's models and **Claude · trial AI credit**. Your key's models stay the default. Each person switches in the picker, and only messages sent on **Claude · trial AI credit** use the credit; the assistant never switches to it by itself. When it is used up or the trial ends, it leaves the picker and your key keeps working.
- Without a key, the chat says when the credit is used up or the trial ends. An owner or admin gets an **Add your own key** button to the selected provider's Assistant integration page; everyone else is told to ask an owner or admin. An answer that uses up the credit stops there. The bar at the top of every page tells an owner or admin the same: "The trial AI credit is used up." or "The trial AI credit has ended.", then "Add your own key to keep using the AI assistant."

## Ask about your work

- "Which jobs are overdue?"
- "When is the review step due on this project?"
- "How much of job 42 comes from the translation memory?"
- "Show the QA issues for this job."
- "How was 'release notes' translated before in this project?"
- "Which entries in the Marketing memory were last edited by Anna Smith?" The assistant matches the person exactly as the memory's **Last changed** column names them.
- "Which vendors translate English into Spanish, and who is busy right now?"
- "Which MT engines do my projects use?"
- "Show the AI requests for job 42." Owners, admins and project managers can ask for the requests the organization's integrations sent recently, with prompt, response, status and timing, as the **Logs** page shows them. The log keeps only each organization's most recent calls, so an old job may have none left.

Word counts per match band come from the newest completed saved [analysis](/docs/concepts/analysis-bands#running-an-analysis), not from a live count. When no analysis exists yet, the assistant says so and offers to start one (in write mode). If the analysis ran with weights, the answer also shows the weighted words and the weights.

When it reads a QA report, it lists findings someone marked as ignored as ignored, and counts them apart from the errors, warnings and information.

A translation memory match, or an entry in a memory, can be [pending](/docs/concepts/tm-matching#pending-entries). The assistant marks such matches as pending and can list a memory's entries as confirmed only, pending only, or both, each with its status and project. The entry counts it reports hold confirmed entries only. When a match differs from the segment only in [placeables](/docs/concepts/tm-matching#placeables-in-a-match) or terms, its target already carries the segment's values, and the assistant says how many it replaced; the match keeps its percent.

Asked for a segment's comments, it lists them as threads, with each thread's resolved state and the words of the segment it points at.

Small chips above the answer show which lookups the assistant made, so you can see where a number comes from. If a lookup returns nothing, it says so rather than guessing.

| Role | The assistant can look up |
|---|---|
| Owner, admin, project manager | All projects, jobs, files, members and vendor organizations with their language pairs and the steps and domains they may take, customers, TM matches, terms, QA reports, organization-wide analytics, a project's MT router with the engine each target language goes to, and a project's workflow steps with their default assignee, due dates and the target languages each step runs for |
| Linguist | Your own tasks, a job's details, segments, TM leverage and QA report, TM and term lookups, and the segmentation profiles with a preview of how they split a text. Not the project, customer or member lists. |

See [Roles and permissions](/docs/reference/roles-and-permissions) for the full model.

## Ask how OpenLoc works

The assistant can read these docs. Three tools are available to every role: **List docs pages**, **Search docs** and **Get docs page**. So "How do I import a TMX file?" or "What does a 101% match mean?" gets an answer taken from the manual, in the words the app uses.

## Use it on the current page

The assistant knows which page you are on. On a project page, "this project" means that project; in the CAT editor, "this job" means the open job. It can also open pages for you: ask "Open the tasks page" or "Take me to the dashboard", and it navigates there and says what it opened. It only opens pages inside OpenLoc, never outside links.

## Report a problem to the support team

Tell the assistant something in OpenLoc is broken, or ask to report a problem or a change, and it asks what it needs, checks, and writes a short report for the support team. Every role can do this, in read-only mode too, where your OpenLoc takes reports. The assistant checks the problem by looking: it reads the data behind the page you are on. It may ask you for a screenshot or to repeat the steps while your browser records them, and you review and send the report yourself; see [Report an issue](/docs/guides/report-an-issue#report-it-with-the-assistant).

For a problem or a change, it may first offer a smarter model for the report, and asks for the priority with buttons; see [Report it with the assistant](/docs/guides/report-an-issue#report-it-with-the-assistant).

### Ask the support team or send feedback

When it finds no answer, when you say its answer did not help, when you give an opinion about OpenLoc, or when you want something OpenLoc does not do or something does not work as you expect, the assistant offers reply buttons: **Ask the support team**, **Send feedback** or both, and **No, thanks**. It never sends anything by itself. You can also ask it yourself, or click **Give feedback**, under the example question of an empty conversation or at the top of **Chat history** during a conversation, which puts "My feedback for the support team: " in the message box and sends nothing. **Chat history** keeps what you already typed, after those words. **Give feedback** shows wherever **Report an issue** does: not in the Playground, and not when your OpenLoc takes no reports.

When you accept, the assistant drafts a short text at once. It asks nothing, except one question when your words are too unclear to write from, and it offers no smarter model. A card shows the whole text and the line "The page you are on and your recent actions go with it.", with a **What's sent** link to [the full list](/docs/guides/report-an-issue#what-goes-with-your-report). Click **Send** to send it at once, **Edit** to open the [report form](/docs/guides/report-an-issue#report-it-with-the-assistant) filled in, or **Cancel**. You can also tell the assistant what to change; it writes a new draft and the older card is cancelled. The support team answers a question under **Reported issues**; feedback is read, not answered.

The assistant also lists and reads the reports you can see on the **Reported issues** page, in either mode.

## Get a chart

Managers can ask for organization-wide numbers and see them as a chart in the chat.

1. Ask, for example: "Show me the post-editing volume per month for the last six months, by target language."
2. The assistant queries the analytics and draws a line, bar, area or pie chart inside its answer. It can group or filter any measure by a project label, the built-in **Domain** label or your own, as well as by language, customer, project or user.
3. To keep the chart, ask it to save the chart to a dashboard. This is a change, so switch to **Allow write** first (see below).

Charts drawn in the chat are not stored; when you start a new conversation, they are gone. Saved charts live on the **Dashboards** page and stay live. See [Dashboards](/docs/guides/analytics).

## Let it make changes: write mode

Next to the model picker is the mode picker:

- **Read-only** — the default. Answers questions; never changes data.
- **Allow write** — the assistant may make changes in this conversation. Deletes ask you first.

When write mode is on, the mode picker under the message box turns amber and reads **Allow write**, so you always know. The setting is remembered until you change it back. In read-only mode, if you ask for a change, the assistant tells you to switch the mode and ask again. The one exception is reporting an issue to the support team: the assistant does it in either mode, and asks you to confirm the report first. See [Report an issue](/docs/guides/report-an-issue#report-it-with-the-assistant).

| Who | Changes the assistant can make |
|---|---|
| Every role | **Segments:** save drafts, one or many at once; confirm; clear; unlock; find and replace across a job; fill untranslated segments with **Apply TM** or **Apply MT**; clear a job's translations; import an edited XLIFF or a Word or Excel review file. **Work:** add and delete comments, reply in a [comment thread](/docs/guides/cat-editor#comment-on-a-segment), mention a member who works on the segment (they are notified), resolve or reopen a thread; run QA on a job or one segment; ignore or un-ignore a QA finding; complete the current workflow step, with an optional comment of up to 4,000 characters for whoever works the next step ([Complete a step](/docs/guides/tasks#complete-a-step)), or send the job back; complete a task a view created for you (a manager may complete anyone's). **Reported issues:** reply to the issues you can see, which reaches the support team and reopens a closed one; answer the questions the team asks with answers to pick from; confirm a fix; change an issue's kind, priority, severity or areas (one or more, the list you give replaces the current ones); edit the title and description of an issue you reported. **You:** mark notifications as read, change your notification settings, your color theme and your palettes. A linguist does this only on jobs assigned to them. |
| Owner, admin, project manager | Also: **Segments:** lock one, which approves it; the assistant's approval waits for a person before it reaches the memory. **Projects:** create one (it needs a workflow, either picked or brought by a template; it asks which when unsure), publish a draft (which also needs a workflow), edit it (name, description, status, deadline, project manager), archive or unarchive it, add an attached document, pre-translate it, clear its translations, run its AI step again (it reports how many segments the run sent, how many confirmed segments it scored without changing them, and why it left others out), assign people to steps, set the target languages a step runs for (all, only some, or all except some; a step you leave out keeps its languages), or send a task or a step's default to a vendor organization's queue (its own admins pick the person, whom you do not see), set due dates, list, create and cancel its views (it joins tasks of one step and one target language, and shares their segments out as new tasks by Repetitions and TM match range), and choose its memories, term bases, MT router, labels and settings. It assigns a task only to someone [the task is open to](/docs/guides/tasks#assign-a-person-to-a-step). **Resources:** create customers, labels, memories, term bases and TM profiles; edit TM profiles; rename memories and term bases; import a TMX, XLIFF or term file; edit a memory entry; add, edit and delete terms and concepts. **Setup:** create, edit and delete MT engines, MT routers, steps, workflows, QA profiles and segmentation profiles; create, copy and edit templates (a template's Domain must be one of your Domain label values, matched without regard to case). **Team:** invite people and withdraw an invite; a project manager does both only for linguists. **Dashboards:** save a chart, edit or delete charts, set filters, save analyses. |
| Owner, admin | Also: create and edit AI prompts, and create, edit and delete AI engines and AI routers; delete a memory, TM profile, term base, label or label value; change a member's role, language pairs, or the workflow steps and domains (values of the Domain label) they may take, and remove a member; set the steps and domains a vendor organization may take; set a vendor organization's status (**Testing**, **Active**, **On hold**, **Disabled** or **Archived**; see [Organization](/docs/guides/customers-and-vendors)). A vendor organization's admin picks its members' steps and domains only from what the client allows. It can also disable and enable a member, under the same rules as the member's window; see [Disable a member by hand](/docs/guides/customers-and-vendors#disable-a-member-by-hand-owner-or-admin). |

### Changes that wait for your click

A delete, a clear, a confirm, a find and replace, an XLIFF re-import, a chart edit, a change to a project's workflow, cancelling a view, and an edit to settings other things use (an engine, router, workflow, step, template, QA profile, TM profile, segmentation profile or a member's role) disabling a member or setting a vendor organization's status never run from your message alone. The assistant shows a card, **Needs your confirmation**, with one line on what will happen. Click **Review** to read the full change, including knock-on effects such as how many projects use the thing, then click **Confirm**, or **Delete** for a delete or a clear. **Cancel** drops it. The card then reads **Done** or **Failed**.

A find and replace leaves locked segments out unless you ask it to include them. When you do, an owner or admin has the text replaced in locked segments too, which unlocks them; for anyone else they are left as they are. The card says which of the two will happen. See [Find and replace](/docs/guides/cat-editor#find-and-replace).

An XLIFF re-import takes the segment statuses in the file as well as the text, and the full change counts the segments whose status changes. A lock in the file is applied only when an owner, admin or project manager runs the import; the full change counts the locks that are not applied. A file can also unlock a segment, for anyone who may edit it. A change that would take an **Approved** segment back down, or unlock a locked one, is skipped until you agree; you can also ask it to keep the locked segments locked and import the rest. The assistant refuses a file that is not an export of this file, with the reason, in the preview too: none of its units is in the file, or most matched units have another source text. See [Update a task from an edited file](/docs/guides/projects-and-files#update-a-task-from-an-edited-file).

The assistant can also export a job or a file as a Word or Excel review file for a reviewer without a CAT tool: a table of source, target, comment and match. It gives you the download link; the file is not shown in the chat. The same re-import takes the edited Word or Excel file back. A row whose source text changed in an Excel file is not imported. Changed segments become **Draft**, or are confirmed when you ask, and a confirmed segment stays out of the translation memory until a person confirms it (or a manager's [Save to TM](/docs/guides/translation-memory#save-to-tm-without-completing) writes it). A reviewer's comments become segment comments under the reviewer's name, and you can give that name when you import. A row whose tags are missing or out of order, or that matches no segment, is not imported; the full change counts those rows and the comments to add.

It can also export an SDLXLIFF to translate in Trados. It gives you the download link only; when you ask for the file's text, it gets none. The same re-import takes the edited SDLXLIFF back.

### Segments the assistant confirms

A segment the assistant confirms is **Approved**: it counts as done for export and for completing a step. The editor marks it **Confirmed by assistant**, and it is not written to the translation memory, because no person decided that text. The one exception is a manager's [Save to TM](/docs/guides/translation-memory#save-to-tm-without-completing) on a project that allows AI-approved segments. When a person confirms it with Ctrl+Enter, the mark goes away and the translation is saved to the memory like any other.

Ask it to run QA and it runs every enabled check on the segments in the QA profile's [scope](/docs/guides/quality-assurance#choose-which-segments-run-qa-checks) and reports the new counts. Findings someone ignored stay ignored as long as the same problem is found again. If the project has no QA profile, it says so and asks you to assign one in the project settings first.

Ask it to ignore a finding and it marks that one finding on that one segment as ignored, under your name. The finding stays visible as **Ignored** in the editor and in the report, stops counting toward the totals, and no longer blocks confirming the segment. Ask it to un-ignore and the finding counts again. Keep this for false positives — a real error belongs in the text, not in an ignore.

Ask it to move a due date and it sets the step's date for every target language, or a date for one language only if you name one. Steps you do not mention keep theirs, and jobs already on a step are re-dated unless that step is finished. See [Workflows](/docs/guides/tasks#read-deadlines).

The assistant cannot change a segment a colleague has [open in the editor](/docs/guides/cat-editor#when-someone-else-is-editing-a-segment); a change across many segments skips those and says how many, and the confirmation card for a clear or a re-import says they are kept.

An archived project is read-only. The assistant lists it only when you ask for archived projects, and marks it as archived. It can still read it and save an analysis on it, but refuses any other change with "This project is archived and read-only. Unarchive it to make changes." Ask it to unarchive the project first. A draft, or a project with automation still running, cannot be archived. Unarchiving brings the project back with the status it had.

Before it creates something, the assistant asks for the details it is missing and restates what it is about to do. Before it saves a draft over existing text, it re-reads the segment, so it does not overwrite a colleague's edit by accident. It changes a job's text only while the job's current step is in progress and no AI step is running. On a completed step, a step whose automation failed, or a job whose steps have not started, it refuses and tells you why. Clearing translations works up to and including the workflow's first human or hybrid step, and **Apply TM** and **Apply MT** only on its first step; see [Select several segments and act on them](/docs/guides/cat-editor#select-several-segments-and-act-on-them). The assistant sees the inline tags of a segment's source and target, and whether it has a target, so a [segment with only tags](/docs/reference/file-formats#segments-with-only-tags) does not look empty to it. It can save a target made only of tags on such a segment; every other segment needs text. Every change is recorded in the audit log with your name. When an answer that made a change ends, the page you are on reloads its data, so new comments, segment edits and other changes show without a page refresh.

## What the assistant cannot do

- **Do more than your role allows.** Write mode does not change your permissions.
- **Skip your confirmation.** A change behind a **Needs your confirmation** card runs only when you click.
- **Reopen a completed step**, whatever your role. A manager reopens one by [editing a segment in the editor](/docs/guides/tasks#reopen-a-completed-task).
- **Delete a project or a file.**
- **Pick an event theme.** It lists event themes among the built-in palettes and reports the one you chose, but cannot set one as your light or dark palette. Changing your palettes leaves your event theme settings as they are.
- **Handle keys.** It cannot add or change an AI provider key, an access key or any other secret. An owner or admin adds provider keys on **Integrations**; you create access keys on the **API** page in the left menu.
- **Invite a vendor organization.** It can invite a person as a member and list pending invites, each marked as a member invite or as a vendor organization's setup invite with that organization's name. A vendor organization is set up only with **Invite vendor** at the top of the **Vendors** list, under **People** on the **Organization** page.
- **Reach another organization.** It only works inside the organization you are signed in to.

## In a vendor organization

Every role in a vendor organization has the assistant. It runs on the vendor organization's own AI key, which its admins add under **Integrations** in the left menu, on the page of **OpenAI · Assistant**, **Claude · Assistant**, **Microsoft Azure · Assistant**, **Google Gemini · Assistant** or **Langdock · Assistant**. Project managers see the page read-only; linguists do not have it. When the client has switched the assistant off, the page says so. It reaches the same tools as the vendor's [AI tools over MCP](/docs/guides/mcp#in-a-vendor-organization), opens the vendor's pages, and attaches screenshots only. Its only playbook is reporting an issue. Asked who can take a task, it lists the vendor's members best match first ([the order](/docs/guides/tasks#assign-a-person-to-a-step)), each with a short reason and the number of jobs they work on now. Who may share a comment thread with the client is the same as for AI tools ([details](/docs/guides/mcp#in-a-vendor-organization)). The client can switch the assistant off for a vendor, or limit it to reading the client's jobs ([Limit a vendor's AI access](/docs/guides/customers-and-vendors#limit-a-vendors-ai-access-owner-or-admin)). When the client sets a vendor to **Online only**, the assistant still reads segments but refuses to export or download the client's files for that vendor's members.

## If something goes wrong

| Message | What to do |
|---|---|
| **You haven't added a Claude key.** or **an AI key** (or **Your organization has no Claude key.**, or **No Claude assistant key is configured**) | An owner or admin adds a key with **Add a key**, or under **Integrations** on the Assistant row of the provider you picked. |
| **The trial AI credit is not available right now.** | Ask again later, or add your own key under **Integrations** → **Claude · Assistant**. If you have a key, pick one of its models. |
| **The trial AI credit is used up. Pick another model.** (or **has ended**, or **is off**) | Pick a model of your own key in the model picker. |
| Your assistant key was rejected | Remove the key under **Integrations**, on the same Assistant row, where it reads [**Rejected**](/docs/guides/integrations#check-that-an-ai-provider-is-connected), and add a new one. |
| **Voice needs an OpenAI assistant key** | Add one under **Integrations** → **OpenAI · Assistant**. |
| The provider is limiting requests for your key | Wait a minute and ask again. If it stays, check the plan and billing with the provider, or [pick another model](#choose-a-model). |
| Your account has no credit or quota left for this model | Check the plan and billing with the provider, or [pick another model](#choose-a-model). |
| **Translation memory search is unavailable. Try again later.** | A TM lookup or **Apply TM** could not run. Ask again later. |
| Stopped: too many tool calls, the answer got too long, or it took too long | Press **Continue**. The assistant goes on from where it stopped. |
| The connection went quiet and was closed, or the connection to the assistant was interrupted | Press **Try again**. The assistant answers the same question again. In **Allow write** mode the button does not show once the assistant has started an action: check what changed before you ask again. |

The message of a failed answer stays in the conversation, so you still see it when you reopen the chat.

To use OpenLoc from Claude Desktop, Claude Code or ChatGPT instead, see [MCP settings](/docs/guides/mcp).
