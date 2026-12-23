---
title: "Interface tour"
summary: "The left menu, the top bar, notifications, themes and the account menu."
order: 30
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-23
sources:
  - web/src/App.tsx
  - web/src/components/layout/ServerAddressBanner.tsx
  - web/src/components/layout/StoreAccessBanner.tsx
  - web/src/components/layout/SharedAccessBanner.tsx
  - web/src/components/layout/TestOrgBanner.tsx
  - web/src/components/layout/AssistantKeyBanner.tsx
  - web/src/pages/org/OrgUsagePage.tsx
  - web/src/components/layout/NavRail.tsx
  - web/src/components/layout/UserMenu.tsx
  - web/src/components/layout/VendorOrgRoutes.tsx
  - web/src/pages/vendor-org/VendorIntegrationsPage.tsx
  - web/src/pages/AboutPage.tsx
  - web/src/pages/OrgPicker.tsx
  - web/src/components/NotificationBell.tsx
  - web/src/components/OrgSwitcher.tsx
  - web/src/hooks/useTestOrg.ts
  - web/src/components/layout/ThemeToggle.tsx
  - web/src/components/demo/DemoBanner.tsx
  - web/src/components/guide/**
  - web/src/pages/SettingsPage.tsx
  - web/src/pages/MCPSettingsPage.tsx
  - web/src/pages/APIPage.tsx
  - web/src/components/settings/AppearanceSection.tsx
  - web/src/pages/docs/DocsPage.tsx
  - web/src/pages/docs/DocsSidebar.tsx
  - web/src/pages/docs/DocsSearch.tsx
  - web/src/pages/docs/DocsArticle.tsx
  - web/src/pages/api-docs/ApiDocsPage.tsx
  - web/src/components/chat/ChatPanel.tsx
  - web/src/components/ui/input.tsx
  - web/src/components/ui/textarea.tsx
related:
  - getting-started/welcome
  - getting-started/first-project
  - getting-started/demo-and-tours
  - guides/notifications
  - guides/ai-assistant
  - reference/settings
  - reference/roles-and-permissions
screenshots:
  - projects-list.png
---
![The Projects page, with the left menu and the top bar](assets/projects-list.png)

## The left menu

At the top of the left menu is the name **OpenLoc**; click it to return to your home page. As a manager (owner, admin or project manager) you see these entries, in this order:

| Entry | What it opens |
|---|---|
| **Projects** | All projects of the organization. This is your home page. |
| **Tasks** | Workflow steps assigned to people. Owners and admins see every task in the organization; project managers and linguists see their own. |
| **Portal** | Self-service machine translation for your organization; see [Portal](/docs/guides/translation-portal). Owners and admins also see its **Settings** tab, where they set up the portal. |
| **Translation memories** | Your translation memories and TM profiles. |
| **Terminology** | Term bases and their terms. |
| **Labels** | How projects are classified: Customer, Domain, and any label your organization adds. |
| **Templates** | Saved project settings for reuse. |
| **Workflows** | Reusable workflows and the step library they are built from. The page has two tabs, **Templates** and **Steps**. |
| **MT** | Machine translation: routers, engines and prompts. |
| **AI** | Quality estimation and post-editing setup, in three tabs: **Routers** (which AI engine reviews each target language), **Engines** and **Prompts**. |
| **Integrations** | One list of everything OpenLoc works with: content systems, machine translation providers and AI providers. A row ends with **Added** or **Add**, and a filter row narrows the list by name, added or not, and type. A row opens the integration's own page, with its keys or, for a content connector, its repos. Claude, OpenAI and Microsoft Azure each have a second row, "<Provider> · Assistant" (type **Assistant**), whose keys serve the built-in AI assistant; engine keys never do. Owners and admins add integrations and add or remove keys, project managers see them read-only. |
| **QA profiles** | Rule sets for automatic quality checks. |
| **File configurations** | How uploaded files are handled, in two tabs. **Segmentation profiles** decides where files are split into segments; see [Segmentation profiles](/docs/guides/segmentation). **File import settings** holds the file configurations, named import options per file format; see [File configurations](/docs/guides/filter-profiles). Each project and template picks a segmentation profile, a template picks one file configuration per format, and each file gets its own when it is uploaded. |
| **Dashboards** | Live charts you build with **New chart** or the AI assistant. Three tabs: **Organization dashboards**, **My dashboards** and **Pinned**. |
| **API** | Your personal access keys, for scripts and systems that cannot sign in, under **Your keys**, and a **Developer docs** link. Every role has it, and it is always the last entry. |

If you are a linguist, your menu holds two entries: **Tasks** and **API**. Every other address sends you back to **Tasks**, and you have no **Portal**. A customer (a person who sends files and texts to translate through the portal) has three entries: **Portal**, first, **Projects**, which lists their own portal projects read-only, and **API**. In a vendor organization (one a client invited you to as a vendor) the menu is shorter still: **Projects** for admins and project managers (the client's projects that sent your vendor work), **Tasks** (admins and project managers see a count next to it: tasks waiting for your answer, tasks ready to deliver and tasks the client sent back that wait to be passed on), **Integrations** for admins and project managers (only the three **Assistant** integrations, each opening its own page with the keys its built-in AI assistant answers with: admins change them, project managers see them read-only), **Dashboards** for admins and project managers, and **API** for everyone. A linguist there opens a chart someone shares with them from its link. The [Roles and permissions](/docs/reference/roles-and-permissions) page lists exactly what each role can do.

To give the page more width, click the panel button at the right end of the menu's top row, next to the name. The whole menu shrinks to a strip of icons: the name disappears, and every entry keeps only its icon — hover one to read its name. The top of the strip then holds only the same button; click it to bring the full menu back. This works on every page, and your choice is remembered in this browser. On a phone the menu always starts as the strip of icons. Opened, it lies over the page and closes again when you pick a page or tap beside it.

## The Store notice

A yellow strip above the page appears for the server's admins (platform admins; on a server with none, an organization owner) while this server's connection to the Store needs attention. It gives one sentence and an **OpenLoc Integration Store** link; the states are in [OpenLoc Integration Store](/docs/reference/settings#openloc-integration-store). Nobody else sees it.

## The server address notice

Owners and admins see a strip above the page when the address in the browser is not the server's own address (its `BASE_URL` setting). It names both addresses and warns that email links, the Store connection and some other things may not work. **Fix BASE_URL** opens the self-host guide. Nobody else sees it, and the Playground and the Portal's own address never show it.

## The trial notice

The notices span the full window width, over the left menu. A test organization's banner sits right under the trial notice.

On a server hosted and shared by OpenLoc, a strip above the page shows the state of your organization's trial. During the trial, owners and admins see the days left, rounded to the nearest day, the date and hour the trial ends (in UTC) and a **Usage** link that opens the **Usage** tab. After the trial or the managed hosting ends, everyone sees that the organization is read-only, with the deletion date when there is one; [Settings](/docs/reference/settings) says what still works.

## The top bar

### The organization switcher

The left end of the bar shows the name of the organization you are working in, with a small down arrow. Hover over it and a small menu opens with the organizations you belong to. The current one has a check mark. Click another one to switch — the app reloads and shows that organization's projects and settings. When you belong to several, a sign-in opens the organization you used last; the first time, and when your access there is off, the **Select an organization** page appears instead. A link that points to a specific page skips it, and opens that page, when you are already in an organization or belong to only one. The page lists a vendor organization with "Vendor for" and its client's name under it. It also shows your email address with **Switch account**, and an organization where your access is off is greyed out with the reason. Below a line, the menu also offers **Playground**: a shared organization with sample data, where you can look around freely. A banner on every page there offers the way back to your organization. See [Playground and guided tours](/docs/getting-started/demo-and-tours).

An organization of your own (not a vendor organization) has a test organization, switched in the [account menu](#the-account-menu), not here. Inside it, the name reads "<organization> test" and the menu checks the organization it belongs to.

A test organization is there to try OpenLoc, not for real work: the first switch makes it, with the same people and roles as its organization and the same access to the OpenLoc Integration Store. People and roles are changed in the organization, not in the test one. A banner on every page in it reads "You're on <organization> test. It's completely separate from prod.", where prod is its organization. The banner has **Limits** (hover or tap it to read the limits) and a link back, **Back to <organization> prod**. Each month a test organization has 100,000 processed words, of them up to 10,000 new human words, and 1 GB of storage, on every plan and server. Past a word limit, a new file is refused and machine pre-translation and AI steps read **Waiting** until the next month (UTC); a file that does not fit in 1 GB is refused. Its words do not count toward its organization's plan, and its organization is never stopped by it. Its projects and files are deleted 60 days after their last change; workflows, settings and integrations stay. Support promises cover the organization, not its test organization.

### The notification bell

The bell shows a pale red badge with the number of unread notifications. Click it to open a small panel named **Notifications**; press Esc or click anywhere outside it to close the panel. Unread items have a dot on the right and a light background. Click an item to open what it is about; a mention or a reply in a comment thread opens the editor at that comment. **Mark all read** clears the badge. The badge updates live, so you do not need to reload the page when someone assigns you a step. [Notifications](/docs/guides/notifications) explains which events create a notification and how to mute emails.

### The theme toggle

Next to the bell is a small sun, moon or monitor icon. Click it to cycle through the three themes: **Light**, then **Dark**, then **System**. System follows the setting of your computer. Hover over the icon to see the current theme, for example "Theme: Dark". While an event theme (**el Tiemeso**, **New year** or **Halloween**) is on, the header shows its own logo and decorations, and a click turns the event theme off instead, back to the light or dark palette; the tooltip reads "Turn off the <name> theme". You can also pick a theme, and choose colour palettes and event themes, in your personal Settings under **Appearance**. Each event theme switches on by itself on its days unless you turn off **Turn event themes on automatically on their days** there.

### The account menu

The last control shows your name. Click it to open the account menu. The top of the menu shows your name and your email address. Under them, a pick-one list holds your organization and its test organization (for example "Example Org" and "Example Org test"); a tick marks the one you are in, and picking the other switches to it. Every member sees the list in an organization of their own that is not disabled; in a vendor organization, a disabled one or the Playground, the menu shows just the organization's name. Below that:

- **Settings** — your profile, **Two-step sign-in** (an authenticator app, with backup codes), email notifications and appearance. **Change sign-in email** in the Profile header changes the address you sign in with, in every organization you are in; see [Change your sign-in email](/docs/reference/settings#change-your-sign-in-email).
- **Organization settings** — the **Organization** page, in three tabs: **People** (the tab it opens on), **Settings** (sign-in rules, notification rules, word count and analysis bands with their weights) and **Usage** (new human words, processed words and storage per month; not shown in a vendor organization). **People** is one page with three lists, **Team**, **Vendors** and **Customers**, and each person, vendor, customer or email domain opens in a window over it. Only owners and admins see it. In a vendor organization it shows only the team, with "Vendor for" and the client's name under the title.
- **MCP settings** — tiles for **Claude**, **Copilot**, **ChatGPT** and **More** (none chosen when the page opens; click the chosen one again to hide its steps) show that AI tool's numbered steps, starting with the MCP server address and a **Copy** button (all but **More** also an **Open …** button), followed by links **Read the docs** and **Connect via API** (to the **API** page); **Connections** lists the AI tools you approved, each with a trash button (tooltip **Disconnect**) that asks you to confirm (every role, customers included). At the Portal's own address the steps use an access key, with fewer buttons and links: see [Customers at the Portal's own address](/docs/guides/mcp#customers-at-the-portals-own-address).
- **Store settings** — the **Allowed integrations** setting, which trust levels of integration may be added (owners and admins), and this server's connection to the OpenLoc Integration Store (the server's platform admins; on a server with none, an organization owner). Owners, admins and the platform admins see the item, except in a vendor organization.
- **Logs** — the requests your organization's integrations sent to external services: machine translation, AI, content connectors and others; see [AI](/docs/guides/ai-engines-and-prompts). Owners, admins and project managers see it, and only when your server keeps a log.
- **Start** — opens the first-setup page; see [Start](/docs/getting-started/get-started). Owners, admins and project managers see it, also when setup is finished.
- **Learn** — the guided tours your role can take. It shows only when the Playground is on, and never in a vendor organization. See [Playground and guided tours](/docs/getting-started/demo-and-tours).
- **Docs** — these documentation pages. Every role sees the same pages.
- **Developers** — documentation for connecting your own systems to OpenLoc with an access key. One sidebar holds the guides and every endpoint, and one search covers both. Every role sees it.
- **About** — what OpenLoc is, with links to the website and the source code, and "Supported by" ModelFront. **About this instance** shows the version, the integration SDK level, who hosts the server, and whether support and integrations are connected (see [About](/docs/reference/settings#about)). Every role sees it, customers and vendor organizations included.
- **Sign out**.

The [Settings](/docs/reference/settings) reference describes every option on the three settings pages.

## Text fields

When a single-line field holds text, a small **✕** appears at its right-hand end. Click it to empty that field. It clears only the field it sits in — on a search box the results return to the full list, while any filters you set stay on. Password boxes, number boxes and boxes for longer text, such as a comment or a prompt, have no **✕**.

## The Docs section

Open the account menu at the top right and click **Docs**. The docs open in a new tab, without the app's left menu; the button at the top right, **Back to app** or **Open app**, returns to the app. You land on an overview of all sections. The docs pages have their own smaller sidebar on the left with one group per section: Getting started, Guides, Reference and Concepts. Every signed-in user sees the same pages, whatever their role — a linguist can read how projects are set up, and a manager can read the editor guide. To start a guided tour, see [Playground and guided tours](/docs/getting-started/demo-and-tours).

1. Click **Search docs** at the top of the docs sidebar, or press Ctrl+K (Cmd+K on Mac) — the same keys close the search box again. The shortcut works only while you are in Docs. Type at least two characters. Each result shows the page title, its section and a short snippet. Click a result or press Enter to open it.
2. Open any page. Under the title you see a one-line summary and **Updated** with the date of the last change. On the right, **On this page** lists the headings, so you can jump to one part of a long page.
3. At the bottom of a page, **Related** lists pages that go well with the one you are reading.

Docs works the same on every device. On a narrow screen the docs sidebar is hidden, and with it the **Search docs** button — press Ctrl+K (Cmd+K) to search, or widen the window.

## The AI assistant

The round button at the bottom right of any app page opens the built-in AI assistant. It can answer questions about your projects, jobs and deadlines, and it can search these docs for you. Click the button to open the chat; click **Minimize** to hide it; the conversation is still there when you open it again, and **New chat** starts a fresh one. It needs an assistant key, added under **Integrations**; with none, the chat and its model menu say so and link to the provider's key page, and a bar at the top of every page says so too: an owner or admin gets a link to add a key or set the assistant up, everyone else is told to ask one. A vendor organization has it too, running on the vendor's own assistant key, added under **Integrations**. The [AI assistant](/docs/guides/ai-assistant) guide explains what it can and cannot do.
