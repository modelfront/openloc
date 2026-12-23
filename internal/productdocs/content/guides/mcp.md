---
title: "MCP settings"
summary: "Connect Claude, ChatGPT, Copilot Studio, Claude Code, Codex or another AI tool that supports MCP: paste one address and approve. Access keys are the fallback."
order: 130
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - internal/auth/readonly.go
  - internal/mcp/register_issues.go
  - web/src/pages/MCPSettingsPage.tsx
  - web/src/pages/SettingsPage.tsx
  - web/src/pages/APIPage.tsx
  - web/src/components/ai/APITokensSection.tsx
  - web/src/components/layout/NavRail.tsx
  - web/src/components/ai/ConnectAIToolsSection.tsx
  - web/src/components/ai/ConnectedAppsList.tsx
  - internal/mcp/**
  - internal/oauthserver/**
  - internal/auth/ratelimit.go
  - internal/auth/vendororg.go
  - internal/taskedit/decide.go
limitations:
  - oauth-app-link-redirects
related:
  - guides/ai-assistant
  - reference/roles-and-permissions
  - reference/settings
  - guides/filter-profiles
---
You can use OpenLoc from an AI tool that supports MCP, such as Claude, Claude Desktop, ChatGPT, Copilot Studio, Claude Code or Codex. The tool connects through MCP (Model Context Protocol), signs in as you, and gets the same actions as the built-in assistant, with your role, in one organization. Members of a [vendor organization](/docs/guides/customers-and-vendors) connect the same way, with a smaller set of actions: see [In a vendor organization](#in-a-vendor-organization). A customer connects too, with a smaller set: see [What a connected tool can do](#what-a-connected-tool-can-do). Where the Portal has an address of its own, a customer connects [with an access key](#customers-at-the-portals-own-address), not by signing in from the tool. The built-in assistant stays closed to customers.

## Connect Claude or ChatGPT

1. Open your avatar menu at the top right and click **MCP settings**. A customer can also use the portal's **From AI chat** tab.
2. Under **Choose your AI tool**, click **Claude** or **ChatGPT**. Its numbered steps start with the **MCP server address**: your OpenLoc address followed by `/mcp`, `{app_url}/mcp`. Click **Copy**.
3. Click **Open Claude connectors** or **Open ChatGPT plugins** and paste the address there:
   - **Claude** (on the web or in Claude Desktop): paste it as the server URL, click **Add**, then **Connect**.
   - **ChatGPT**: click **Add**, then **Add custom MCP server**. Paste the address as the server URL, choose **OAuth**, create and install it.
4. The tool opens OpenLoc. [Approve access](#approve-access).

Then ask something simple, such as "List my tasks in OpenLoc".

On a Claude Team or Enterprise plan, an Owner of your Claude organization adds the connector once, under **Organization settings > Connectors**. Each member then clicks **Connect** under **Customize > Connectors** and signs in as themselves. If ChatGPT does not let you add a custom MCP server, ask your ChatGPT workspace admin.

## Connect Copilot Studio

An agent you build in Copilot Studio can use OpenLoc as a tool, and so can Microsoft 365 Copilot and Teams where that agent is published. Copilot Studio reaches OpenLoc over the internet, so your OpenLoc address must be a public `https` address.

1. On **MCP settings**, click **Copilot** and copy the **MCP server address** with **Copy**, as above.
2. Click **Open Copilot Studio** and open your agent.
3. Open **Tools**, click **Add a tool**, then **New tool**, then **Model Context Protocol**.
4. Paste the address as the **Server URL**. Under authentication, choose **OAuth 2.0**, then **Dynamic discovery**. Leave everything else empty and click **Create**.
5. Create the connection when Copilot Studio asks. It opens OpenLoc: [approve access](#approve-access).

## Connect Claude Code or Codex

Run the commands for your tool in a terminal. Your browser then opens OpenLoc to [approve access](#approve-access).

```bash
claude mcp add --transport http --scope user openloc {app_url}/mcp
claude mcp login openloc
```

```bash
codex mcp add openloc --url {app_url}/mcp
```

Claude Code: `--scope user` makes OpenLoc available in every folder; start a new session to use it, and run `claude mcp list` to check. Codex: if the browser does not open, run `codex mcp login openloc`. The Codex CLI, the Codex IDE extension and the ChatGPT desktop app share this setup.

## Connect another AI tool

Most tools that support MCP with sign-in (OAuth) connect the same way. Look in its settings for a custom MCP server, connector or integration.

1. Add a new one and paste the **MCP server address** from the **More** tile on **MCP settings**: `{app_url}/mcp`. The address field may be called server URL, endpoint or remote URL.
2. If the tool asks how to authenticate, choose OAuth or sign-in. Leave client ID and secret empty: the tool registers itself.
3. [Approve access](#approve-access) in OpenLoc.

If sign-in does not work, or the tool can only send a fixed token, [use an access key instead](#use-an-access-key-instead).

## Approve access

The tool opens an OpenLoc page that reads **… wants access to OpenLoc**. Sign in first if OpenLoc asks.

1. Read the box: **Read-only access** or **Read and write access**. The tool decides which one it asks for.
2. Check where OpenLoc sends the approval: `claude.ai` for Claude, `chatgpt.com` for ChatGPT, `global.consent.azure-apim.net` for Copilot Studio, and `localhost` or `127.0.0.1` with a port for Claude Code and Codex. Only continue if you recognize it.
3. Under **Organization**, pick the organization the tool works in.
4. Click **Approve**.

The tool appears under **Connections** on **MCP settings**. To use another organization, connect again and pick it.

## Use an access key instead

Use an access key only for a tool that cannot sign in, for your own scripts and agents, or as a customer [at the Portal's own address](#customers-at-the-portals-own-address). A key is a secret: anyone who has it acts as you. Do not add one to a Claude connector: on a Team or Enterprise plan, everyone who uses that connector would act as you.

1. Click **API** in the left navigation. The form is under **Your keys**.
2. Enter a **Name**, such as "My script", choose when it **Expires** (**30 days** to **1 year**), and set **Access** to **Read only** or **Read and write**.
3. Click **Create access key**, copy the key from the yellow box, then click **Done**. It is shown only once; if you lose it, revoke it and create a new one.

Give the key to the tool as a bearer token:

```bash
claude mcp add --transport http --scope user openloc {app_url}/mcp --header "Authorization: Bearer <your access key>"
```

```bash
export OPENLOC_KEY="<your access key>"
codex mcp add openloc --url {app_url}/mcp --bearer-token-env-var OPENLOC_KEY
```

If the organization has a sign-in rule, you can create a key only in a session that meets it. Keys and connected tools made before a rule is set keep working.

A key belongs to you and to the organization you created it in. The same key works with the [OpenLoc API](/api-docs).

### Customers at the Portal's own address

When your organization's Portal has [an address of its own](/docs/guides/translation-portal#when-the-portal-has-its-own-address), a customer cannot approve a tool that signs in: the approval page is at the team's address, where customers have no organization. Connect with an access key instead.

1. At the Portal's address, open your avatar menu and click **MCP settings**. The portal's **From AI chat** tab opens the same page.
2. Under **Choose your AI tool**, click your tool. The steps there use an access key: **Claude** connects in Claude Code, **ChatGPT** in Codex, **Copilot** in Copilot Studio, and **More** covers any tool that takes a key.
3. Follow the steps. The first one opens the **API** page, where you create the key.

The address in these steps is the team's, `{app_url}/mcp`. The Portal's own address does not answer AI tools. A tool connected with a key is not listed under **Connections**; to stop it, revoke its key on the **API** page.

## Fix connection problems

| What you see | What to do |
|---|---|
| **You are in the Playground. Leave it to connect an app.** | Leave the Playground, then connect again from the tool. |
| An OpenLoc page that reads **Can't authorize this request** | Close the window and connect again from the tool. |
| The tool reports access denied after you click **Approve** | The organization has a sign-in rule your session does not meet, such as two-step sign-in or sign-in with Google. Sign in the way the organization requires, then connect again. |
| **This action needs write access. Reconnect and approve write access.** | The tool signed in with read-only access. Disconnect it under **Connections** on **MCP settings**, connect again from the tool, and approve **Read and write access**. |
| **writes require user confirmation or a token with write access** | The access key is **Read only**. Create a **Read and write** key and give it to the tool. |
| The tool cannot connect with an access key, or Claude Code shows **Failed to connect** | The key is wrong, expired or revoked. Check its status on the **API** page, and create a new key if needed. |
| The tool shows another organization's work | Disconnect it and connect again, picking the right organization. An access key works only in the organization where you created it. |
| **you can reach this only while you have an open task on it; openloc_list_my_tasks lists yours** | You work in a vendor organization and have no open task on that job. Ask the tool to list your tasks and work from one of them. |
| **the organization you work for allows online work only: open the task in the CAT editor; files can't be downloaded** | The client keeps your vendor organization online only. Work in the CAT editor. |
| **vendor organizations can't use this tool** | You work in a vendor organization, and this action is not available there. See [In a vendor organization](#in-a-vendor-organization). |
| **This organization has no trial or managed hosting, so it is read-only. You can still export or delete your data. Write to support@openloc.com to buy managed hosting and support.** (`org_read_only`) | The organization's trial or managed hosting ended, so every MCP call is refused, reads included, with any key or connection. Reading and exporting in the app still work. |
| **too many requests for this key — slow down and retry** | The tool sent too many requests at once. Wait a few seconds and try again. |
| **The server is busy with other imports. Try again later.** | Other uploads and imports, your organization's own included, leave no room for this one, or your organization already has too many unfinished imports. Nothing started. Ask the tool to import the file again later. |
| **Translation memory search is unavailable. Try again later.** | A tool that reads TM matches, applies the translation memory or pre-translates a project could not search the memory. Try again later. |

## Review and revoke access

**Access keys**

1. Click **API** in the left navigation. With no keys yet, the list reads **No MCP/API access keys created yet.**
2. Each key shows its status (**Active**, **Expired** or **Revoked**), its access level, the first characters of the key, when it was last used, and when it expires.
3. Click the trash icon (**Revoke**) and confirm. The key stops working at once, and this cannot be undone.

**Connected AI tools**

1. Open **MCP settings** and look at **Connections**. With no AI tools yet, it reads **No AI tools connected yet. Once you approve an AI tool in OpenLoc, it appears here.** At the Portal's own address it reads **No AI tools connected by sign-in. The access keys you gave to AI tools are on the API page.**
2. Each AI tool shows its name, its access level, when it connected, and when it was last used.
3. Click the trash icon (**Disconnect**) and confirm. The AI tool's access to this organization stops at once. You can connect it again from the AI tool any time.

Setting a new password with **Forgot password?** disconnects all your connected AI tools, in every organization. Connect each one again from the AI tool. Your access keys keep working.

Changing your sign-in email with **Change sign-in email** in **Settings** → **Profile** also disconnects all your connected AI tools. It also turns your access to every organization off until an owner or admin there enables it, so connect again after that.

## What a connected tool can do

| Role | Read |
|---|---|
| Owner, admin, project manager | **Projects:** projects (with their MT router and the engine each target language goes to), files, jobs and their steps, segments and their history, comments, analyses, progress and project history. **Resources:** memories and their entries and imports, TM search and matches, term bases, terms and concepts, TM profiles. **Setup:** MT engines, MT routers, AI prompts, engines and routers, provider connections, steps, workflows, templates, QA profiles, segmentation profiles, file configurations, labels and customers. **Team and analytics:** members and vendor organizations, with their language pairs (as source→target) and the steps and domains they may take, invites (project managers see only linguist invites), productivity, what needs attention, analytics metrics, dashboards and saved analyses. **Files:** download links for source files, translated files, TMX and term exports. **Reported issues:** your organization's, with their conversations. **You:** your profile, notifications and theme. **Docs pages.** |
| Linguist | Your tasks; a job's details, steps, analysis and TM leverage; segments and their history; comments; TM search and matches; term lookup; QA report; a machine translation preview; segmentation profiles, a preview of how one splits a text, and their SRX export; file configurations; download links for the source and translated file; the issues you reported, with their conversations; your profile, notifications and theme; docs pages. |
| Customer | Docs pages, and **Translate text** (`openloc_translate_text`), which translates a text at once as the portal does and needs write access. Nothing else. |

With write access (an access key with **Read and write**, or a connected AI tool approved with write access), a connected tool makes the same changes as the built-in assistant in write mode, with the same split by role — see [the list](/docs/guides/ai-assistant#let-it-make-changes-write-mode).

Each invite in the list shows its **kind**: an invite into this organization, or an invite to set up a vendor organization, with the vendor's name. A tool can revoke either, but it only invites members. A vendor organization is set up with **Invite vendor** on the **Vendors** list of the **People** tab of the **Organization** page.

An owner or admin's tool with write access disables a member with **Disable member** (`openloc_disable_member`) and enables them with **Enable member** (`openloc_enable_member`), under the rules in [Disable a member by hand](/docs/guides/customers-and-vendors#disable-a-member-by-hand-owner-or-admin). Disabling takes two calls like a delete. **List members** shows a `disabled` flag on each member.

An owner, admin or project manager's tool can send a task to a vendor organization instead of a person. It lists the vendors that take work (status Testing or Active) with **List vendor organizations** (`openloc_list_vendor_orgs`), then passes a vendor's id as `vendor_org_id` instead of `user_id` to **Assign job** (`openloc_assign_job`) or **Assign step** (`openloc_assign_step`), or as `default_vendor_org_id` instead of `default_assignee` on a workflow step. A task with a vendor shows `vendor_org_id` and `vendor_org_name` in the job and step lists; the vendor's people and the vendor's own due date are not shown. They also show where the vendor's answer stands: `vendor_answer` (waiting, proposed, accepted or declined), `vendor_sent_at`, and, for a proposal, `vendor_proposed_deadline`. A declined task is back with you and shows `declined_by_vendor_name` and `vendor_decline_reason`. A project manager's tool with write access approves or rejects a proposed deadline with **Approve or reject a vendor's deadline** (`openloc_answer_vendor_deadline`), passing `job_id`, `step_assignment_id` and `approve`. Approving sets the step's deadline and accepts the task; rejecting keeps the deadline and the vendor answers again. The vendor is notified.

An owner or admin's tool with write access sets a vendor organization's status with **Set vendor status** (`openloc_set_vendor_status`): `vendor_org_id`, `status` (`testing`, `active`, `on_hold`, `disabled` or `archived`) and an optional `note` of up to 500 characters. For `on_hold`, `on_hold_until` is an optional future date and time (RFC 3339) when the vendor is disabled by itself; the vendor keeps its open tasks while on hold. Only Testing and Active vendors take new tasks. Disabled and Archived end the vendor's access and bring its open tasks back with nobody on them. It takes two calls like a delete; the first lists the effects. See [customers and vendors](/docs/guides/customers-and-vendors) for the vendor organization itself.

An owner or admin's tool with write access sets which workflow steps and which **Domain** label values a member or a vendor organization may take: **Set member steps and domains** (`openloc_set_member_limits`, with `user_id`) and **Set vendor steps and domains** (`openloc_set_vendor_limits`, with `vendor_org_id`). Each takes `step_definition_ids` from **List workflow step definitions** and `domain_value_ids` from **List labels**. The tool sends the complete lists, which replace the stored ones; an empty list means any. **List members** and **List vendor organizations** show them as `limits`. **Assign job** and **Assign step** refuse, with the reason, a task the person or vendor may not take: see [Assign a person to a step](/docs/guides/tasks#assign-a-person-to-a-step).

An owner, admin or project manager's tool shares out the work of several files with a [view](/docs/guides/tasks#share-segments-between-linguists-by-filter-view). **List views** (`openloc_list_views`, with `project_id`) shows a project's views, newest first. Each view has a `state`, `creating`, `ready`, `failed` or `cancelling`, and a `failure_reason` when it failed: a view is created in the background, and its tasks are usable once it is `ready`. **Create a view** (`openloc_create_view`, write access) takes `project_id`, `task_ids` (`step_assignment_id` values from **List job steps**) and `tasks`, the tasks to create in order. Each is `repetitions`, or `tm_match` with `min_match` and `max_match` (0 to 101), with an `assigned_to` user id and an optional `deadline` (RFC 3339). `rest` (`assigned_to`, `deadline`) is for the segments no filter takes. **Cancel a view** (`openloc_roll_back_view`, with `view_id`) takes two calls like a delete. It answers at once with the view in state `cancelling`, whose tasks take no more work; in the background every segment of the view's files goes back as it was when the view began, dropping the view's work, and then the view is gone. It is refused at once, and the view stays `ready` with its work, once the view's files have moved on, even after a send back, or when a segment of its files was split or joined since the view began. Deleting a file of a view that is not done cancels the view the same way, and is refused, deleting nothing, after such a split or join. **List my tasks** shows a task a view created with `view_id`, `view_task_id`, `view_kind` and `view_job_ids`, except on an archived project. **Complete a view task** (`openloc_complete_view_task`, with `view_id` and `task_id`) is open to that task's linguist and to a manager, with write access. It answers with `status` `completed`; the joined files move on in the background.

Long lists come in pages. **List project files** (`openloc_list_files`, newest first) and **List members** (`openloc_list_members`, by name) return up to 200 entries (50 by default) and, when there are more, `has_more` set to true and a `next_cursor`. The tool passes it back as `cursor` to get the next page.

Analysis tools read saved analyses; none computes one on the spot. **Get job analysis** (`openloc_get_job_analysis`) returns the job's row in the newest completed saved analysis that counts it, as `breakdown`, or `null` when none does; it shows nothing else of the analysis. **Get project analysis** (`openloc_get_project_analysis`, owner, admin or project manager) returns the project's newest completed saved analysis, which may cover only some jobs or be a vendor's run (`vendor_name`), and fails when there is none. In both cases the tool points to **Save analysis** (`openloc_save_analysis`) to start one. When an analysis ran with [weights](/docs/concepts/analysis-bands), its breakdowns, here and in **List saved analyses** (`openloc_list_saved_analyses`) with an `analysis_id`, also show `weighted_words` for each band, and the analysis shows its `weights`.

A translation memory holds confirmed and pending entries, as described in [Pending entries](/docs/concepts/tm-matching#pending-entries). **Get TM matches** (`openloc_get_tm_matches`) and **Search TM** (`openloc_search_tm`) mark a pending hit with `pending` set to true; they offer it only for the project the tool works in. **List TM entries** (`openloc_list_tm_entries`) takes an optional `status`, `confirmed` or `pending`, and returns both when it is omitted. It also takes an optional `updated_by`: only the entries whose `updated_by` is exactly that value, as each entry shows it. Both combine with the language and text filters. Each entry shows who created it and when (`created_by`, `created_at`), who changed it last and when (`updated_by`, `updated_at`), its `status` and, when a project wrote it, its `project_id`. A user is empty when no person is recorded. The entry counts a tool reports hold confirmed entries only.

When a match's source differs from the segment's only in [placeables or terms](/docs/concepts/tm-matching#placeables-in-a-match), **Get TM matches** returns a `target_text` that already carries the segment's values, and `placeables_replaced` counts them. The match keeps its fuzzy percent.

**Import TMX, XLIFF, Excel or CSV file** (`openloc_import_tmx`) takes an XLIFF's confirmed units by default, or every unit with a translation with `units` set to `all`. Units the file marks `translate="no"` (locked) are left out unless `include_locked` is set. A unit identical to an entry of the memory, or to an earlier unit of the file, is skipped. A unit with the same languages, source and source tags as an entry but another target follows `on_conflict`: `newest` (the default) keeps the newer translation, and a unit without a date (every XLIFF, Excel and CSV unit) replaces the entry's target; `existing` skips the unit; `both` adds it as another entry; `review` holds it for a person, who decides in the app. An Excel or CSV file needs a `mapping`: the `sheet`, the `header_row` and `columns`, each with a `column`, a `field` (`source` or `target`) and a `language`. Without it the tool refuses and points to **Preview Excel or CSV file for a TM** (`openloc_preview_tm_file`, owner, admin or project manager, read only), which returns each sheet's columns with their headings, its first rows and a suggested mapping. The tool shows you the mapping and imports only after you confirm it. Each row gives one entry per filled target cell, and a row with no source is skipped. The import it returns, and **List TM imports** (`openloc_list_tm_imports`), carry the `on_conflict` choice and a `breakdown`: the imported units that met a conflict (`overwritten`, `kept_both`), and the skipped units by reason: `kept_existing`, `held_for_review`, `duplicate_in_tm`, `duplicate_in_file`, `not_confirmed` (with `not_confirmed_statuses`, the statuses the file gives them), `locked`, `no_translation`, `no_source`, `unreadable` and `failed` (with `failed_unit_ids`). `other_language_pairs` warns about imported units in a language pair the memory does not declare. An import can [wait to start](/docs/guides/translation-memory#import-and-export-tmx) while other imports run; **List TM imports** shows it as `pending`.

In analytics, a tool can group a chart by any project label, the built-in **Domain** label or one of your organization's own, and use a label as a dashboard or chart filter control. It names a label as `label:<id>`, with the id from **List labels** (`openloc_list_labels`), in the dimensions and filters of a metrics query or chart and in the controls of the dashboard and chart filter tools.

**List segments** returns each segment's text and, when it has inline tags, `source_rich_text` and `target_rich_text` with the tags in place. `has_target` says whether the segment has a target, so a [segment with only tags](/docs/reference/file-formats#segments-with-only-tags), or a target made only of tags, does not look empty. **Save draft** and **Save drafts batch** take `rich_text` for such a segment, sent with an empty `text`; every other segment needs `text`. Confirming a segment with only tags and no text confirms its tags.

A tool cannot change a segment someone else has [open in the editor](/docs/guides/cat-editor#when-someone-else-is-editing-a-segment). Tools that change many segments skip it and report it as `held`; an XLIFF re-import counts it as `skipped_held` and lists the keys in `skipped_held_keys`. The previews of a clear and of a re-import say these segments are kept.

An XLIFF re-import reads each segment's status from the file, as **Update from file** does in the app — see [Update a task from an edited file](/docs/guides/projects-and-files#update-a-task-from-an-edited-file). An XLIFF that is not an export of this file is refused with the reason, in the preview too: none of its units is in the file, or most matched units have another source text (whitespace ignored). The result counts segments whose text is the same but whose status the file changes as `status_changed`, segments it locks as `locked`, segments it unlocks as `unlocked`, and locks it leaves out as `locks_not_applied` (keys in `locks_not_applied_keys`), because only a project manager, admin or owner can lock. Lowering an approved segment's status, like changing its text, needs `force`, and so does unlocking a locked segment; until then the result counts them in `skipped_approved` and `skipped_unlock` (keys in `skipped_unlock_keys`), and with `force` it counts the approved segments it gave a new text or a lower status in `approved_overwritten`. With `keep_locks`, the segments the file would unlock stay locked, are counted in `skipped_locked` and need no `force`; approved segments the file changes still do.

For a reviewer without a CAT tool, the export tools (**Export job**, **Export file**) take `format` `review_docx`, a Word table, or `review_xlsx`, an Excel workbook with a **Review** sheet: the source, the target and a comment for each segment. The link is the result; `include_content` returns an error naming Word or Excel instead of text. **Re-import XLIFF or review file** (`openloc_reimport_xliff`) accepts the edited `.docx` or `.xlsx` as well as an XLIFF. A review file carries no statuses, so changed segments become Draft, or are confirmed with `confirm_changed`; a confirmation from a file stays out of translation memory until a person confirms it or a manager runs Save to TM. `reviewer` names the person outside OpenLoc, who is kept in the segment history and as the author of their comments. The reviewer's comments become segment comments, counted in `comments`; **List comments** shows the reviewer as `external_author`. A row with a broken tag, or that matches no segment, is not imported: the result counts them in `rejected` and lists each in `rejected_rows` with its `number`, its `key` when it matched a segment, and a `reason` of `tags`, `source_changed`, `unknown_row` or `duplicate`. The preview reports the same counts. When someone approves or locks one of the file's segments between the preview and the confirmation, nothing is written and the result says `stale`: call again without `confirm_token` for a new preview.

For a translator who works in Trados, the export tools take `format` `sdlxliff`: an SDLXLIFF file to translate in Trados. The link is the result; `include_content` returns no text for it. **Re-import XLIFF or review file** imports the translated file back.

When a tool completes a step, it can pass a comment for the next assignee, like **Comment for next assignee** in the editor — see [Complete a step](/docs/guides/tasks#complete-a-step).

Comments on a segment form threads ([Comment on a segment](/docs/guides/cat-editor#comment-on-a-segment)). **List segment comments** (`openloc_list_comments`) gives a reply the `thread_id` of the thread's first comment, and marks that first comment `resolved` (with `resolved_at`) when the thread is resolved. A deleted first comment that still has replies shows `deleted` set to true and no text. `on_source` or `on_target` holds the words of the segment the thread points at. A mention shows as `@Name`. **Add segment comment** (`openloc_add_comment`) takes `reply_to`, the `comment_id` of a comment in the thread, to reply; without it the comment starts a new thread. A reply to a resolved thread reopens it. To mention a member who works on the segment, write `@[user:<id>]` in the text, with the id from **List members**; that person is notified. **Resolve a comment thread** (`openloc_resolve_comment`) resolves a thread, or reopens it with `reopen` set to true. It takes the first comment's id and is open to every role that can write. The notification preferences tool also takes `email_comments`, the **Comments** email setting.

A project a tool creates needs a workflow: the tool picks one from your workflows, or uses a template that brings one. Without either, creating the project fails with **workflow_id is required**, and a draft project cannot be published until it has a workflow. A template can be saved without a workflow; each project made from it then picks one.

A project's workflow step can run for only some target languages (see [Workflows and tasks](/docs/guides/workflows-and-tasks)). **List project workflow steps** shows each step's `language_scope` (`all`, `only` or `except`) and its `scope_languages`. **Set project workflow steps** takes the same two fields per step. A step that leaves them out keeps its current scope, every target language needs at least one step, and every step at least one target language. A draft takes no scope: set it once the project is created.

An owner, admin or project manager's tool with write access archives a published project with **Archive project** (`openloc_archive_project`) and brings it back with **Unarchive project** (`openloc_unarchive_project`). Both take `project_id` and return the project with `archived` set to true or false. The project keeps its status, and unarchiving gives it back. A draft, or a project with automation still running, is refused. **List projects** shows `archived` on each project; it leaves archived projects out unless `status` is `archived`, which lists only them. Every other change aimed at an archived project, whether by its project, file, job, step, view or segment, is refused with **This project is archived and read-only. Unarchive it to make changes.** Reading it works as usual, and so does saving an analysis.

The template tools take and show a `domain`: the template's **Domain** label value, one of the values listed by **List labels** (`openloc_list_labels`). It is matched without regard to case, an unknown value is an error, and an empty one clears it.

The theme tools (**Get appearance**, **Set active color palette** and the ones that create or delete your own palettes) show your event theme as `event_palette` (empty when none) and mark each event theme in the built-in list with `event` set to true. An event theme cannot be the light or the dark palette: the tool refuses it. You choose the event theme, and whether it switches on by itself, in **Appearance** in Settings; saving through a tool leaves those choices as they are.

A connected tool cannot use files attached in OpenLoc's own assistant. To add a document to a project, an owner, admin or project manager's tool sends the file's text instead: plain text, HTML, Markdown, MDX, JSON, XLIFF, PO/POT, Apple strings, XML, SVG or MadCap Flare files, up to 1 MB. It becomes a project file like an upload on the project page, and the tool can name the file configuration to read it with. Upload Word, PDF and Excel files, and anything larger, on the project page. A MadCap Flare file with tracked changes is refused until you agree that the tool reads every change as accepted; see [MadCap Flare files with tracked changes](/docs/guides/projects-and-files#madcap-flare-files-with-tracked-changes). The same way back: a tool can read an exported file's text, for these formats or a bilingual XLIFF, up to 1 MB, in the target languages the user may export.

Every role can also report an issue to the support team, even with read access only. **Report an issue** (`openloc_report_issue`) takes five kinds: bug, enhancement, feature request, question and feedback. A question or feedback has no severity, priority or verification, and its title is optional: without one, the report is titled from the first words of its text. **List issues** and **Update issue** name the same five kinds; a resolved question shows as answered and resolved feedback as read. Like the changes below, it takes two calls: the first shows you the report, the second sends it. With write access, a tool also replies to the issues you can see, confirms a fix and updates an issue, as on the **Reported issues** page: its kind, priority, severity and areas (the reporter, or an owner, admin or project manager; an issue has one or more areas, and the tool sends the whole list, which replaces the current ones), and its title and description (the reporter only; the description is replaced whole, so the tool shows you the new text before saving). A reply or an edit reaches the support team. It cannot delete an issue. See [Report an issue](/docs/guides/report-an-issue).

### Changes that need a second call

A delete, a clear, a confirm, a find and replace, an XLIFF re-import, a chart edit, a change to a project's workflow, an invite to the organization, a vendor status change, and an edit to settings other things use (an engine, router, workflow, step, template, QA profile, TM profile, segmentation profile, file configuration or a member's role) take two calls:

1. The first call changes nothing. It returns a preview of what would happen, with knock-on effects such as how many projects use the thing, and a `confirm_token`.
2. The tool shows you the preview. Only after you approve does it call again with the `confirm_token` and the same arguments. That call makes the change.

A `confirm_token` works only for that tool, those arguments, you and this organization, and it expires after 10 minutes. After that, or if any argument changes, the tool must ask for a fresh preview. Deletes are marked as such, so an AI tool that asks you before risky actions asks here too.

Find and replace leaves locked segments out by default. With `include_locked` set, an owner or admin also replaces in them, which unlocks them; for anyone else they are left as they are. The preview says which applies. Locking a segment through a tool needs a project manager, admin or owner and approves it; anyone who may edit a segment may unlock it.

### Set up AI prompts, engines and workflows

A connected tool can build the AI configuration a project runs on, in the order the app uses: a system prompt, an AI engine that binds it to a provider connection, a router that decides which engine each target language reaches, and then either a workflow step (for a review engine) or a project (for a translation engine). An engine is never used directly — a router always sits in between:

- **To review, post-edit or comment:** the engine goes into an **AI router**, the router goes on a Hybrid or AI workflow step, and the step goes into a workflow.
- **To machine-translate:** the engine goes into an **MT router**, and the project is pointed at that router. That last step is what makes the engine translate; the project follows exactly one router.

Ask for what you want and the tool lists what already exists before creating anything — the built-in prompt templates and the standard **Translation** and **Review** steps are usually enough to build on.

Creating and editing prompts, and creating, editing and deleting AI engines and AI routers, is owner or admin only, matching the [AI](/docs/guides/ai-engines-and-prompts) page. A project manager can build, edit and delete MT engines, MT routers, steps and workflows, but not prompts, AI engines or AI routers, and gets a message saying so.

When a tool creates or previews a prompt, it picks the type: `mt`, `qe`, `ape`, `qe_ape` or `comment`. A `comment` prompt (**Comment only**) leaves a remark for the linguist and never changes a segment. The prompt list filter `qe_ape` returns every review prompt, comment-only ones included. When a tool runs an AI step again (`openloc_rerun_ai_step`), the result counts the segments left with a comment in `commented`, next to `auto_approved` and `needs_review`. When the step is set to score confirmed segments, `scored` counts the confirmed segments it scored without changing them. `total` is the number of segments sent to the AI, and `skipped` lists the segments left out as entries of `reason` (`empty`, `approved`, `already_scored`, `locked`, `out_of_scope` or `reviewed_earlier`), `type` (the segment type, for approved and out-of-scope segments) and `count`; it is left out when the run skipped nothing.

A tool can edit a prompt you already have: its instructions, what each segment carries with it, and the rules for particular languages. It cannot change the prompt's type — engines are built on it — and it cannot touch the built-in templates, which stay read-only. The context and the language rules are replaced rather than added to, so a tool that changes one of them sends the whole set back. The same applies to the document context (none, nearby segments or the whole file), how many nearby segments (1 to 10) and the number of TM matches sent (1 to 5): leave one out when updating and it returns to its default. A prompt preview also shows the document context it would send.

A connected tool never adds a provider connection, because that means handling an API key — add it once on the provider's page under **Integrations**, and the tool picks it from the connections that already exist. A tool only builds engines on engine keys, not on a provider's assistant key. For a Microsoft Azure key, the models a tool can pick are the deployments listed on that key's connection, so add a deployment there before a tool can build an engine on it. Pointing a project at an MT router replaces whatever router the project followed before.

A tool can also set a QA profile's [number format by language](/docs/guides/quality-assurance#number-format-by-language) and what the [**Placeables** and **Whitespace** checks](/docs/guides/quality-assurance#the-checks) compare or report. It sends the whole setting of that check back, because that replaces the stored one.

Every role can list and read file configurations, the named import options for one file format; the tools and their fields call them filter profiles (`filter_profile`). An owner, admin or project manager's tool creates (from options, or as a copy of another one; copy a built-in to change it), renames, edits and deletes the organization's own; the built-in ones are read-only. An edit replaces the configuration's whole options. An SVG configuration takes `skip_elements`, `no_translate` (attribute markers, each with a value) and `title_and_desc`, and tag patterns. An XML configuration's `xml` options take `attributes`: an element name (or `*` for every element) mapped to the attributes whose values are translated, each as its own segment; empty (the default) translates none. Its `limit` (`kind` `attribute` or `tag`, and its `name`) says where the file stores each string's character limit; left empty, there is no limit. The tools that attach an uploaded file take the same choice as `xml_limit` for that file, and it wins over the configuration. A MadCap Flare configuration (format `flare`) takes the same `xml` options, with element names written without their prefix (`variable` for `MadCap:variable`); left out, they are Flare's defaults. An InDesign configuration (format `idml`) takes `idml` options with one setting, `parent_pages`: true (the default) translates text placed only on parent pages, false leaves it in the source language. A JSON configuration (format `json_i18n`) takes `json` options with `exclude_keys`: regular expressions on each string's dotted key path, such as `^@` for the metadata of a Flutter `.arb` file; a matching string is not translated and is exported as it is, and none is left out by default. A Regex text configuration (format `regex`) takes `regex` options with `rules`, 1 to 20 `{name, pattern}` regular expressions that run over the whole UTF-8 file; each needs a group named `source` and may have `target` and `key`. It needs at least one extension, the only way a file reaches it, and `filter_profile_ids` never names it. Templates take `filter_profile_ids`, a map from format (`html`, `xlsx`, `json_i18n`, `po`, `txt`, `markdown`, `xml`, `svg`, `flare`, `idml`) to a configuration's id, where 0 goes back to the format's Default; the older `inline_html` input still works there: true picks each string format's Default, false its **Plain text strings** configuration, and `filter_profile_ids` wins per format. A project takes its choice from its template or the organization's defaults: project settings return it as `filter_profiles` and take no `filter_profile_ids`. The tools that add a file take `filter_profile_id`, the configuration that file is read with. A configuration change reaches only files uploaded afterwards. Deleting a configuration sends the projects that use it back to the format's Default, and a configuration a template uses cannot be deleted.

Running QA from a tool works exactly like the button in the app, ignored findings included — see [AI assistant](/docs/guides/ai-assistant#let-it-make-changes-write-mode).

The three docs tools — **List docs pages** (`openloc_list_docs`), **Search docs** (`openloc_search_docs`) and **Get docs page** (`openloc_get_doc_page`) — are available to every role, so the AI tool can explain OpenLoc to you from the manual.

An owner, admin or project manager's tool with write access can write a job's or a file's segments to the translation memory: **Save job to TM** (`openloc_save_job_to_tm`) and **Save file to TM** (`openloc_save_file_to_tm`). Both return the segments `written`, the ones the memories already held `unchanged`, the ones `skipped` by reason, and the languages that have no memory with Write. By default they write only segments a person approved; `include_unconfirmed` also writes translated segments that are not confirmed. **Save file to TM** writes every target language of the file; `target_languages` limits it to the listed ones, and a language with no job in the file is an error. Segments an AI step or the assistant approved are written only when the project's or template's `tm_save_auto_approved` setting is on, which project and template settings tools read and change.

**Search TM** (`openloc_search_tm`) matches the query anywhere in an entry by default. With `whole_word` set to true, only entries where the query stands as a word of its own match: "chin" does not match "watching". `search_in` (`source`, `target` or `both`; default `both`) limits the search to one side. Both match **Whole words** and **Search in** in the editor's concordance search.

A connected tool cannot reopen a completed task, delete a project or a file, handle keys, reach another organization, or do more than your role allows — the same limits as the built-in assistant, listed under [What the assistant cannot do](/docs/guides/ai-assistant#what-the-assistant-cannot-do). A segment it confirms stays out of the translation memory until a person confirms it (or a manager's Save to TM writes it, see above) — see [why](/docs/guides/ai-assistant#segments-the-assistant-confirms).

## In a vendor organization

Every member of a vendor organization, whatever their role, can connect an AI tool on **MCP settings** or create a key on **API**. The OpenLoc API stays closed to vendor organizations.

The [built-in assistant](/docs/guides/ai-assistant#in-a-vendor-organization) works for every vendor role too, with the same reach.

### What the client allows

The client decides, for your vendor organization, whether you may use AI tools over MCP, the assistant, and changes to its jobs through them; see [Limit a vendor's AI access](/docs/guides/customers-and-vendors#limit-a-vendors-ai-access-owner-or-admin). With MCP off, a call is refused with **vendor_mcp_off**; with changes off, the tool only reads the client's jobs.

The tool and the assistant work on the client's jobs for tasks you hold:

- A vendor linguist reaches the tasks given to them that are not yet handed in. A vendor admin or project manager reaches any open task the vendor holds.
- **List my tasks** (`openloc_list_my_tasks`) lists those tasks.
- Reading and editing segments, comments, files, QA, TM search and term lookup work on those jobs only. A change needs the task to be the job's current step.
- **Advance step** (`openloc_advance_step`) hands the task in for a vendor linguist. A vendor admin or project manager delivers it, or passes `hand_in` set to true to hand it in.
- **Add segment comment** (`openloc_add_comment`) starts a thread that stays internal to your vendor organization, and may mention only your own people, unless `share_with_client` is true, which shares it with the client from the start. Only a vendor admin or project manager may set it; a linguist is refused unless the client allows your linguists with its **Comments from linguists** switch. A reply follows its thread, except that a linguist's reply the client does not allow stays internal to your vendor organization in a thread the client reads. Sharing cannot be undone, and there is no tool to share an existing thread. **List segment comments** marks comments of an internal thread, and such a linguist's reply, with `internal`; the client's tools never list them. With `share_comments` set to true, a delivery with **Advance step** also shares your open internal threads of the job with the client. A delivery passes on only its own `comment`; a linguist's hand-in comment is not forwarded. See [Vendor organizations](/docs/guides/customers-and-vendors).
- Issue reporting is available when your deployment takes issue reports.

A vendor admin or project manager also gets:

- **Queue and projects:** **List vendor tasks** (`openloc_list_vendor_tasks`) shows your own tasks, the tasks waiting for your answer (`answer`), the queue of accepted tasks nobody holds yet, the tasks the client sent back that wait for you to pass them on (`returned`), the tasks your linguists handed in and that wait for delivery, or all. Each task shows its `answer`: waiting, proposed (with `proposed_deadline`, which waits for the client) or accepted. A task the client sent back shows `sent_back_at`, `sent_back_from` (who had it), `sent_back_reason` (why the client sent it back) and `sent_back_note`. **List vendor projects** (`openloc_list_vendor_projects`) and **Get vendor project** (`openloc_get_vendor_project`) show the client's projects you work on.
- **Answering:** **Answer vendor tasks** (`openloc_answer_vendor_tasks`) answers up to 200 tasks the client sent you, all or nothing: `accept`, `decline` with a `reason` (up to 2000 characters; the tasks go back to the client), or `propose_deadline` with a future `deadline` for the client to approve. Nobody works a task until it is accepted; assigning a waiting task accepts it too. The client is notified of a decline or a proposal.
- **Assigning:** **List vendor task candidates** (`openloc_list_vendor_task_candidates`) shows who can take a task, best match first ([the order](/docs/guides/tasks#assign-a-person-to-a-step)), each with `active_jobs` (jobs they work on now for your organization) and `match`, the reason in words. **Assign vendor tasks** (`openloc_assign_vendor_tasks`) gives tasks to a linguist, or puts them back in the queue. For tasks the client sent back, `note` is the comment passed on to the member who takes them (up to 4000 characters): it is all they read about why, and `sent_back_reason` stays with your admins and project managers. The member's job step shows it as `sent_back_note`, and a vendor linguist gets no `rejection_reason`. **Send back vendor tasks** (`openloc_send_back_vendor_tasks`) returns handed-in tasks to the linguist; a task whose linguist lost access goes to the queue instead. Delivery stays with **Advance step**. Rejecting a step (`openloc_reject_step`) back to the client's AI step, or to run its AI again, is refused for every vendor member.
- **Due dates:** your organization sets its own due date for its people on a client task, never later than the client's deadline. **Set vendor task due date** (`openloc_set_vendor_task_due_date`) takes up to 200 `task_ids` and a `due_date` in ISO 8601, or an empty one to clear it. If the date is after the client's deadline on any of the tasks, the call is refused and changes none. **Assign vendor tasks** takes an optional `due_date` too; leave it out to keep the dates. **List vendor tasks** and **Get vendor project** show `vendor_deadline` next to the client's `deadline`. For a vendor linguist, a job's and a step's `deadline` is the date they work to. If the client later sets an earlier deadline, your date moves to it and your managers are told. The client's tools never show your date.
- **Saved analyses:** list, save and delete. You see the client's and other vendors' finished runs, cut down to your jobs, and your own runs. Only your own runs can be deleted.
- **Team:** members, invites, language pairs, changing a role and removing a member, under the vendor organization's rules: there is no owner role, a project manager handles no invites, and removing a member puts their open tasks back in the queue. A vendor admin also uses **Disable member** and **Enable member**, as described above. A vendor admin also sets a member's steps and domains with **Set member steps and domains**, from what the client allows your organization only.
- **Dashboards and metrics:** metric queries, charts and dashboard filters cover only your own people's work in the client's projects, with the measures a vendor organization has and no labels. A shared dashboard belongs to the admins.

If the client keeps your vendor organization [online only](/docs/guides/customers-and-vendors#keep-a-vendors-work-online-only-owner-or-admin), **Export job** (`openloc_export_job`), **Export file** (`openloc_export_file`) and **Download source** (`openloc_download_source`) are refused, with any key or connection. Every other tool works as before, the read tools included.

Applying or previewing machine translation, clearing a whole job, job analysis, re-running AI and every project or configuration tool are not available.

Every tool call is written to an audit trail, including refused ones. The arguments are not stored, so source text is not kept in that log.
