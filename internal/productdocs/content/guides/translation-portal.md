---
title: "Portal"
summary: "Translate text or files with your organization's own MT, TMs and term bases, then copy or download the result."
order: 25
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - web/src/pages/portal/**
  - web/src/pages/PortalSignInPage.tsx
  - web/src/lib/portal-host.ts
  - internal/auth/portal_join.go
  - web/src/components/editor/**
  - web/src/lib/current-task.ts
  - web/src/components/layout/PortalRoutes.tsx
  - web/src/pages/org/people/CustomerDomainPage.tsx
  - web/src/pages/org/people/CustomerPage.tsx
  - internal/portal/**
  - internal/auth/customer_projects.go
  - web/src/components/project/files/OpenFileInEditor.tsx
related:
  - guides/machine-translation
  - guides/templates
  - reference/roles-and-permissions
---
The translation portal gives owners, admins, project managers and customers
machine translation with the organization's own engines, translation memories
and term bases. Linguists do not use it. Open it from **Portal** in the left
menu. People with the **Customer** role see the portal, their own portal
projects under **Projects**, **API** for access keys, and the editor on their own files (see
[Your portal projects](#your-portal-projects)). **About** in the account
menu shows what OpenLoc is and this instance's version, hosting, support and
integrations.

## Sign in to the Portal

The Portal has its own sign-in page. Send its address to the people who need
translations: the app's sign-in page does not link to it.

- When your organization's Portal has an address of its own, for example
  `portal.example.com`, sign in there.
- Otherwise the page is your OpenLoc address followed by `/portal/sign-in`.

Signing out brings a customer back to it.

- People who are already in the organization, or invited to it, sign in with the
  role they have. With several organizations, the one used last opens.
- Anyone else with an address at the organization's email domain becomes its
  customer, while Portal sign-up is on (see
  [Customers and the email domain](/docs/guides/customers-and-vendors#customers-and-the-email-domain)).
  Only this page does that. A new person signs in with Google or Microsoft, or,
  on a server we host and share, can also create an account with a password.
- While it is off, a new person of the domain reads **The Portal is off for your
  organization** and can click **Request access**; the page then shows **Request
  sent**. Owners and admins find the request under
  [Join requests](/docs/guides/customers-and-vendors#join-requests).

### When the Portal has its own address

- You sign in to each address separately, with the same account. Signing out of
  one keeps you signed in to the other.
- Customers use the Portal's address only. They connect an AI app with an access
  key, not by signing in from it (see
  [Customers at the Portal's own address](/docs/guides/mcp#customers-at-the-portals-own-address)).
- Owners, admins and project managers keep using **Portal** in the app's left
  menu, with its **Settings** tab for owners and admins. They can also sign in at
  the Portal's address. There they translate and download; projects, the editor
  and the portal's settings are in the app.
- Linguists and people of a vendor organization read **The Portal is not
  available for your role.** there.

## Translate text or files

1. Next to the page title, the setup picker shows the portal setup: its
   name, who translates (the logos of the AI engines it uses, a person's icon
   when a person works on it; see [Portal setups](#portal-setups)) and how
   many languages it takes. Keep it, or pick another; the portal starts on the
   one you used last. While files wait for their languages, you cannot change the setup.
   Remove the waiting files to change it. Some setups translate files only.
   With one of them, you cannot type in the box: add or drop files instead.
2. Pick the source language under **From** and one or more target languages
   under **To**. They start on the setup's own languages and stay
   editable. A portal setup can limit the languages: then only its own
   are offered.
3. On the **Files or text** tab, type or paste the text into the box (up to
   10,000 characters) and press Enter (Shift+Enter starts a new line), or drop
   files on it (you can also paste files, or click **Add files**). There is no
   **Translate** button: files are sent as soon as they are dropped, pasted or
   picked. A PDF cannot be translated here, because the portal
   gives every file back in its own format. An Excel file that already has one column
   per language needs a column headed with each target language you pick.

The other two tabs lead out of the page. **From AI chat** has a tile for
ChatGPT, Claude, Copilot and **More AI apps**; each opens **MCP settings** on
how to connect that app. At the Portal's own address, the steps there use an
access key. **API** has one tile, **API**, that opens the API
page. All of them open in a new tab, so the Portal page stays open.

A text comes back at once, one translation per language, with **Copy** to
put it on your clipboard. The portal does not keep texts: the
result shows until you translate the next one or leave the page.

Files you send become a project, named after its files ("a.docx, b.docx + 2
more"). A name you give it stays when more files join. While
the project just sent is open and the workflow and languages stay the same,
new files join it instead of making a new project. A project holds up to 100
files; files past that are left out with a warning. Files sent before the
target languages are picked wait as a draft that survives a reload; they are
sent once the targets are set. **Remove all files**, the round-arrow button
below the box, removes the waiting files.

A project has one line, here and in Recent projects: its name, its words
over every target language (each file's words times its languages), "2 files
× 3 languages", its state, **Download** and the **⋯** menu. The newest result is
outlined and pointed at. Once done, the project also shows the share filled
from translation memory ("40% from translation memory"). Here the state reads
**Completed** and **Download** (**Download all** for more than one file or
language) is an outlined button.

Click the line to show its languages, then each file, closed. A file reads
**Completed** once every language is done. Click a file to show one line per
language, with two icons: the arrow, **Download**, in the file's original
format, and the pencil, **Open in editor** (point at an icon to see its name).
Both show from the start and stay disabled while the language runs or has
failed. **Download all** waits the same way: it stays disabled until every
language is done, and while one has failed. Downloads are named with the
language first ("de report.docx"), for one file and inside the zip that
**Download all** gives for every file and language.
Before anything starts, every file is checked: if the portal cannot take one,
nothing is sent and the message names it. A file that fails later is left out
and named; the others go on. The **⋯** menu has
**Open project** (in a new tab), **Rename** and **Delete**; **Delete** asks you to confirm, and the project's
files and their translations go with it.

**Recent projects**, under the form, lists your last 10 projects from the
portal. Its lines look the same, with two differences: a finished project shows
how long ago you sent it instead of **Completed**, and **Download** is an icon
(**Download all** for more than one file or language). A project that is not
finished reads **In progress**, **Failed** or **Editing**. There is no
time limit: a project stays in the list until 10 newer ones push it out or you
delete it. All your portal projects, older ones too, stay under **Projects**:
**All projects**, after the list, opens them in a new tab (see
[Your portal projects](#your-portal-projects)).

A language that fails says why, for example when the portal setup's engine
does not translate into it; try another portal setup.

Machine translation is never written to a translation memory.

The portal refuses a file that does not fit in the storage of the
organization's plan, with a message that says so (see **Usage** in
[Organization settings](/docs/reference/settings#organization-settings)).

## Correct a file in the editor

A customer corrects a project only after the team has finished it. On a
finished language of a file, **Open in editor** (the pencil) opens the file in
the [CAT editor](/docs/guides/cat-editor) in a new tab, so the Portal page
keeps the result. Edit a segment: the language reads
**Editing**, and **Download** on the Portal page gives the file with your
edits so far. Confirm
each segment you correct, then click **Complete final step ✓**. The language
reads **Completed** again, and the segments you confirmed go to the portal
setup's translation memories, like any translator's work. Segments you did not touch
stay out of them.

**Comments** in the editor's **Resources** sidebar work for you as for anyone on
the file: comment on a segment, reply, resolve or reopen a thread, and mention
people (see [Comment on a segment](/docs/guides/cat-editor#comment-on-a-segment)).

## Your portal projects

Each portal project holds every file you sent together. A customer finds their own under
**Projects** in the left menu, and nobody else's. A project opens on its
**Files** tab: each file, how ready its languages are, **Download**, and
**Open**, which opens a language in the editor (a menu of its languages when
there are several). Next to it, read-only:

- **Analyses**: the saved word-count analyses, to open and export.
- **Workflow**: the steps a file goes through and who picks each one up.
- **Settings**: the translation memories, term bases, MT router, QA profile
  and file settings the project uses.
- **History**: what happened to the project, and who did it.

These tabs name people by their name only, never by email. A customer cannot
upload files, run or delete an analysis, or change the project. Text you
translate on the spot makes no project.

Owners, admins and project managers can archive a portal project like any
other published project; a customer cannot. An archived project is read-only:
adding files, sending, renaming and deleting it are refused, and its tasks show
an **Archived** chip in the editor, until a manager unarchives it.

A portal project whose workflow has no human step may be deleted 30 days after its last change; see [Machine-only projects are deleted after 30 days](/docs/guides/projects-and-files#machine-only-projects-are-deleted-after-30-days).

## Portal setups

A portal setup decides which MT engine translates each target language, and which
translation memories and term bases are used, and can limit the languages.
Your organization publishes its portal setups and marks one as the
default. If you need another portal setup, ask your admin.

Each setup has a template, and the template's workflow decides who works on
a project. When a person works on one of its steps, the project stays
**In progress** until that person finishes. Pasted text works only with a
setup whose workflow has one step, Pre-translation. Every other setup
translates files only. Owners, admins and project managers use every setup. A
customer sees a setup with a human step only when they have the right to human
workflows. An owner or admin sets it for one customer in the customer's
window, or as the default for every customer set to **Default** under
**Default portal rights** in the domain's window. A customer's own setting
comes before the default. Both windows open from the Customers list on the
**People** tab.

## Use the portal from another tool

Everyone who uses the portal can translate texts and send files over the API
with an access key, created on the **API** page in the left menu. A customer's
keys there are preselected as **Read and write**, and the page links **How to
use the portal API** and **Developer docs**. Everyone who uses the portal can also translate a text from an AI app
connected to OpenLoc (see the **From AI chat** tab); owners, admins and
project managers can ask the built-in assistant too.

## Set up the portal

The portal is always on for the owners, admins, project managers and customers
of the organization; **Portal sign-up** is only about new people.
Owners and admins see two tabs on the Portal page: **Translate** and
**Settings**. They set the portal up on the **Settings** tab. The portal
translates once it has a setup. Until then, the Portal page says so, and gives
owners and admins a **Set up the portal** link to that tab.

The **Setups** card lists the setups that customers, owners, admins and
project managers can pick in the portal. Each setup has a name and a template,
and one setup is the default. Add one setup for each team or kind of content,
for example Marketing or Legal. Two setups may use the same workflow with
different templates, for example with other engines or another customer.

Each setup has one row: its name, **Default** on the default one, its
template, who translates it, and its languages. Who translates shows the logos
of the engines its steps may use (its machine translation and its AI steps)
when a step runs on its own, and **Human** when a person works on a step; a
setup not saved yet shows **AI** until its engines are known. Two icons end the row: a radio button and a trash icon.
The radio is filled and disabled on the default setup; on the others it is empty,
and clicking it makes that setup the default. The trash icon, **Remove**, asks you
to confirm and leaves the template as it is.

Click a row to open the setup in a window. There you set **Name shown to
people** and the **Template**, and see who translates with which engines, the
template's labels (for example **Customer**, **Domain** and your organization's
own labels) and its workflow, with the MT router, as the template's
**Workflow** tab shows it. The workflow can't be changed here: **Edit
template** opens the template in a new tab. Changes there apply to every setup
and project that uses that template. At the bottom, **Remove** and
**Make default** work as the row's icons do (the default setup shows
**Default** instead); **Done** closes the window.

Changes save on their own: a moment after you stop typing, or at once when you
pick something. **Saved ✓** shows when they are kept. While a setup is not
finished, such as one with no name, nothing is saved: the window says what is
missing (for example **Not saved yet: enter a name**), and the setup's row is
marked **Check** until you fix it. A new setup closed with nothing picked or
typed is dropped.

**New template** at the bottom of the template picker opens the template form
in a new tab. **Add setup** takes any template with workflow steps, with or
without a human step. A template with a Pre-translation step also needs an MT
router. A template listed here cannot be deleted until you take it off the
list.

The languages come from each template: a template with a source language,
target languages or both offers only those; a template without them offers
every language. Set them on the template; see
[Templates](/docs/guides/templates).

Owners and admins invite customers from the Customers list on the **People**
tab. The **Portal sign-up** switch for the email domain, and the default portal
rights, are in the window that **Change defaults** opens, on the **Customer
defaults** card above that list.

The project list shows portal projects with the
other projects; its **Platform** filter set to **Portal** shows them alone. The analytics measure **Portal words requested**
counts the words people sent as files, by person and language pair. Text
translated on the spot makes no project; **Portal text words** counts it.
Both count words as everywhere else; see
[How words are counted](/docs/concepts/analysis-bands#how-words-are-counted).
