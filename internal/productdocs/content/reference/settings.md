---
title: "Settings"
summary: "Personal, organization and MCP settings, and where each option lives."
order: 50
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - web/src/components/layout/SharedAccessBanner.tsx
  - web/src/pages/ResetPassword.tsx
  - web/src/pages/AboutPage.tsx
  - web/src/pages/StartTrial.tsx
  - web/src/pages/SettingsPage.tsx
  - web/src/components/auth/ChangeEmailDialog.tsx
  - web/src/pages/ConfirmEmail.tsx
  - internal/auth/email_change*.go
  - web/src/pages/org/**
  - web/src/components/auth/JoinOrgCard.tsx
  - web/src/components/auth/OtherRegionCard.tsx
  - web/src/components/auth/ContactTeam.tsx
  - web/src/pages/CreateOrgPage.tsx
  - web/src/pages/AwaitingApproval.tsx
  - internal/auth/other_region.go
  - web/src/pages/portal/PortalSettingsPage.tsx
  - web/src/pages/portal/PortalSetupsCard.tsx
  - web/src/pages/MCPSettingsPage.tsx
  - web/src/components/SettingsEditor.tsx
  - web/src/components/settings/TMProfilePicker.tsx
  - web/src/components/settings/FileConfigurationsSection.tsx
  - web/src/lib/asset-links.ts
  - web/src/components/settings/AppearanceSection.tsx
  - web/src/components/settings/DateTimeFormatSection.tsx
  - web/src/components/settings/TwoStepSection.tsx
  - web/src/components/org/SignInRules.tsx
  - web/src/components/org/DeleteOrgSection.tsx
  - internal/datetimeformat/**
  - web/src/components/ai/ConnectedAppsList.tsx
  - web/src/components/org/NotificationRules.tsx
  - web/src/components/org/WordCountSettings.tsx
  - web/src/components/org/AnalysisBands.tsx
  - web/src/components/settings/AnalysisBandRow.tsx
  - web/src/components/settings/AnalysisBandsSettings.tsx
  - web/src/components/ai/ProviderKeysPanel.tsx
  - web/src/pages/APIPage.tsx
  - web/src/components/layout/UserMenu.tsx
  - web/src/components/layout/NavRail.tsx
  - web/src/components/extensions/AllowedIntegrationsCard.tsx
  - web/src/pages/IntegrationsStorePage.tsx
  - web/src/components/layout/StoreAccessBanner.tsx
  - internal/appstore/storegate.go
  - internal/appstore/status.go
  - internal/appstore/feature_setting.go
  - internal/appstore/report_features.go
  - internal/featureuse/**
  - internal/appstore/access.go
  - internal/appstore/limits.go
  - internal/appstore/allowance.go
  - web/src/pages/org/OrgUsagePage.tsx
  - web/src/components/ai/ConnectAIToolsSection.tsx
  - web/src/components/ai/vendor-catalog.ts
  - web/src/components/ai/APITokensSection.tsx
  - internal/ai/handler.go
  - internal/auth/handler.go
  - internal/invite/service.go
  - web/src/components/ProjectSettingsTab.tsx
  - web/src/pages/ProjectCreate.tsx
  - web/src/components/project/ProjectCreateWorkflowCard.tsx
  - web/src/components/workflow/WorkflowPicker.tsx
  - web/src/components/workflow/WorkflowModeToggle.tsx
  - web/src/components/workflow/RawMTPane.tsx
  - web/src/components/workflow/WorkflowTab.tsx
  - internal/settings/**
  - internal/filterprofile/**
  - internal/appearance/**
limitations:
  - email-change-no-open-org
related:
  - reference/roles-and-permissions
  - guides/notifications
  - guides/templates
  - guides/translation-memory
  - guides/machine-translation
  - guides/mcp
  - concepts/analysis-bands
screenshots:
  - project-settings.png
---
Settings live in four places, reached from the account menu (click your name in the top right): **Settings** for you, **Organization settings** for the whole organization, **MCP settings** for connecting AI tools, and **Store settings** for which integrations may be added. Your personal access keys are on **API**, last in the left menu. Provider keys live on **Integrations**. Options that decide how a project is translated live on the project itself and on templates; reusable workflows and steps live on the **Workflows** page.

Each section on **Settings** and on the **Organization** page sums up its state next to its title, for example **Portal sign-up · On**.

## Personal Settings

Account menu → **Settings**. Every role has this page. The options apply to you only.

| Section | Option | Notes |
|---|---|---|
| **Profile** | **Name**, **Email** | **Email** is shown as text; **Change sign-in email** in the section header changes it (see below). Notifications are emailed to this address. **Save changes** saves your name. |
| **Email notifications** | **Task assignment**, **Step rejection**, **Workflow completion**, **Deadline approaching**, **Comments** | Untick to stop the email for that event. **Comments** covers a mention in a segment comment and a reply in a comment thread you wrote in. In-app notifications still arrive. See [Notifications](/docs/guides/notifications). |
| **Two-step sign-in** | **Set up**, **Turn off** | Shows **On** or **Off**. **Set up** shows a QR code to scan with an authenticator app (or a key to type in or copy; on a phone, **Open in your authenticator app**); enter the app's code and **Turn on** shows ten backup codes, once, with **Copy codes**. Each backup code signs you in once if you lose your phone. **Turn off** asks for a code (to get new backup codes, turn it off and set it up again), and stays disabled while an organization you are in requires two-step sign-in; while on, the section says how many backup codes are left. With it on, a password sign-in asks for a code from the app or a backup code; Google and Microsoft sign-ins do not. After five wrong codes in a row, codes are refused for a while. If you lose both your phone and your backup codes, ask an owner or admin of your organization to reset it. **Set up** is disabled while an operator is logged in as you, in the demo, and on a server that does not offer two-step sign-in. |
| **Appearance** | **Light**, **Dark**, **System** | The theme. System follows your computer. |
| | **Dark palette**, **Light palette** | The colour set for each theme. Click one to select it. **New palette** creates your own; each palette has a button to duplicate it, and the ones you made also have buttons to edit or delete them. Palettes are saved to your account and follow you across organizations. |
| | **Event themes** | **el Tiemeso** (Oct 19), **Halloween** (Oct 29 – 31) and **New year** (Dec 25 – Jan 2). Each shows in place of your light and dark palettes, in its own mode, with its own logo and header decorations. Click one to pick it. Each switches on by itself on its days; the switch **Turn event themes on automatically on their days** (on by default) stops that. **Turn off** leaves the event theme, as does choosing **Light**, **Dark** or **System** or the sun or moon button in the header. A theme that switched on by itself then stays off until its next year. A theme you picked yourself wins over the one of the day. |
| **Date and time** | **Date**, **Time**, **Time zone** | **Date** is **Browser default**, **Day first: DD/MM/YYYY**, **Month first: MM/DD/YYYY** or **Year first: YYYY-MM-DD**; **Time** is **Browser default**, **24-hour** or **12-hour**; **Time zone** is **Browser's time zone** or a named zone, searchable. Each also offers **Organization default (…)**, which follows your organization's choice. Dates and times in the app follow it, in that time zone, and time pickers list times on the same clock; deadlines show no GMT offset. A deadline picker starts in your time zone and keeps its own zone selector, and its field shows an offset only when the picker's zone differs from yours. A chosen date order writes full dates as numbers and short dates as "15 Sep" or "Sep 15". Emails and exports keep their own format. The choice follows you across organizations. |

A customer has no **Email notifications** section.

### Change your sign-in email

**Change sign-in email** opens a window that lists the organizations the change touches. You prove the new address in one of two ways: a link emailed to it, valid for one hour, or signing in with Google or Microsoft with that address. A server that sends no email offers only the sign-in. The button is disabled while an operator is logged in as you, and in the demo.

After the change:

- The new address applies in every organization you are in, and your work stays with you.
- Your access to each organization is off until an owner or admin there enables it; only an owner can enable an owner. On the **People** tab the row shows a **Disabled** chip, and the member's window shows **Previous email**, **New email** and **Enable**.
- Your other sessions and connected apps end.

You cannot change your email while you are the only admin or the only owner of an organization.

There is no password field here. To set a new password, use **Forgot password?** on the sign-in page (under **Email and password** when the page also offers Google or Microsoft). The new password needs at least 8 characters, with an uppercase letter, a lowercase letter, a number and a special character.

## Organization settings

Account menu → **Organization settings** opens the **Organization** page. It has three tabs: **People**, **Settings** and **Usage**. Only owners and admins see it. Changes apply to every member.

**People** is one page with three lists, top to bottom: **Team**, **Vendors** and **Customers**. Each is a card with a search box and a **Show** filter: the people themselves (**Members**, **Vendors** or **Customers**), **Pending invites** or **Accepted invites**; the **Team** list also offers **Join requests**. A row opens that person, vendor, customer or the email domain in a window over the page, titled with the name; closing it returns to the page.

| List | Section | Option | Notes |
|---|---|---|---|
| **People** → **Team** list | **Team** | Search by name or email; **Role**, **Source** and **Target** filters; 10 members per page, page numbers under the list. Each row shows the member's roles, languages, **Steps** and **Domains** (**Any step** and **Any domain** when they have none; owners and admins show a dash, since they take no tasks). | Members who are not customers. A warning above the list names linguists with no language pairs, who can't take tasks. |
| | A member's window | **Roles**, **Language pairs**, **Steps and domains**, **Two-step sign-in**, **Access** | **Roles** holds one of **Owner**, **Admin** or **Project manager**, **Linguist**, or one of the first three with **Linguist**. Changing someone to Linguist asks for confirmation, because they lose access to every management page. **Steps** (steps from the step library that a person works) and **Domains** (values of the **Domain** label) limit which tasks the member may take. **Two-step sign-in** shows only while the member has it on and you may turn their access off; **Reset two-step sign-in** turns it off for a member who lost both phone and backup codes, and emails them. It refuses a person who is also in another organization. See [Reset two-step sign-in](/docs/guides/customers-and-vendors#reset-someones-two-step-sign-in-owner-or-admin). **Access** holds **Disable access** and **Enable**; see [Disable a member by hand](/docs/guides/customers-and-vendors#disable-a-member-by-hand-owner-or-admin). **Save**, at the bottom of the window, stores the roles, pairs, steps and domains together and closes the window. |
| | **Add member** (button at the top of the list) | A window: **Email**, **Role** (**Admin**, **Project manager** or **Linguist**), **Add** | Project managers add linguists only. Customers are invited in the **Customers** list; an owner or admin adding a customer's email here moves them to the team. |
| **People** → **Vendors** list | **Vendors** | Search by vendor name or admin email; **Source**, **Target** and **Vendor status** filters; 10 per page; the header shows the count | The vendor organizations you invited, with their admins (active ones first, each disabled admin marked **Disabled**), a **Status** column, the languages their people work in, an **Access** column and the date each joined. **Vendor status** offers **Testing**, **Active**, **On hold**, **Disabled**, **Archived** and **All, archived too**; with no choice it shows **Not archived**, so archived vendors stay hidden until you ask. **Access** shows one icon per switch in the vendor's window, in its order (**AI tools over MCP**, **AI assistant**, **Editing segments using AI**, **Online only**, **Comments from linguists**): dark when on, faded when off, named on hover. |
| | A vendor's window | **AI access**, **File access**, **Comments**, **Steps and domains**, **Status** | Under **AI access**, the switches **AI tools over MCP**, **AI assistant** and **Editing segments using AI** control what that vendor's AI can do in your jobs. See [Connect external AI tools](/docs/guides/mcp). Under **File access**, the **Online only** switch (off by default, saved as you change it) keeps the vendor's people in the editor, with no downloads or XLIFF import. Under **Comments**, the **Comments from linguists** switch (off by default, saved as you change it) lets the vendor's linguists share comment threads with you and reply in threads you read; off, only the vendor's admins and project managers can. Under **Sign-in**, **Vendor members** sets how the vendor's people must sign in, with the same choices as the **Sign-in** card on **Settings**. Under **Steps and domains**, **Steps** and **Domains** (**Any step** and **Any domain** by default) limit which tasks the vendor may take. **Status** shows the current status and sets a **New status**: **Testing**, **Active**, **On hold**, **Disabled** or **Archived**, each in its chip's colour, with a line under the choice on what it is for. **On hold** takes an optional **Disable at** date and time, when the vendor is disabled by itself. **On hold** and **Disabled** take an optional **Note**, shown next to the current status. **Save**, at the bottom of the window, stores the steps, the domains and the status together and closes the window; **Disabled** and **Archived** ask for confirmation first, because the vendor's people lose access and its open tasks come back to you unassigned. See [Set a vendor's status](/docs/guides/customers-and-vendors#set-a-vendors-status-owner-or-admin). |
| | **Invite vendor** (mail-icon button at the top of the list) | A window: **Vendor name**, **Admin email**, **Send invite** | Creates a separate vendor organization linked to yours; the person you invite becomes its admin. See [Invite a vendor](/docs/guides/customers-and-vendors#invite-a-vendor-owner-or-admin). |
| **People** → **Customers** list | **Customers** | Search; **Show** filter; the header shows the count | Your customers. When the organization has an email domain, a **Customer defaults** card above them shows the default human translation and Portal sign-up for the domain, with **Change defaults**. **Invite customer** (button at the top of the list) invites by email; only owners and admins invite customers. |
| | A customer's window | **Portal rights**, **Team**, **Two-step sign-in**, **Access** | **Human translation**: **Default**, **Yes** or **No** (**AI translation** is always available). **Save**, at the bottom of the window, saves it. **Move to team** makes the customer a team member with a role, after a confirmation. **Two-step sign-in** works as in a member's window. |
| | The domain's window | **Portal sign-up**, **Default portal rights** | The switch **Anyone at @domain can sign up on the Portal** lets people with your email domain join as customers when they [sign in to the Portal](/docs/guides/translation-portal#sign-in-to-the-portal) (turning it off stops new people joining; customers who joined keep their access); someone with a pending invitation joins with the invited role instead. **Default portal rights**: **Human translation** (**Yes** or **No**) for every customer set to **Default**; **AI translation** is always available. **Save** at the bottom of the window keeps both. See [Set up the portal](/docs/guides/translation-portal#set-up-the-portal). |
| **People** → **Team** list | **Join requests** | The count next to the number of members, and a yellow count in the **Show** filter; each row: the name and address, the day they asked, **Invite**, **Dismiss** | People of your email domain who asked to join the team or, with a **Portal** chip, to use the Portal. **Invite** opens **Add member**, or **Invite customer** for a Portal request. See [Join requests](/docs/guides/customers-and-vendors#join-requests). |
| All three lists | **Pending invites** | **Resend invite**, **Revoke invite** | Each invite shows its expiry date. While one resend is in progress, the other **Resend invite** buttons are disabled and say to wait until it is sent. A vendor invite shows the vendor name and a **Vendor org admin** label instead of a role. See [Resend an invitation](/docs/guides/customers-and-vendors#resend-an-invitation). |
| | **Accepted invites** | Search by email or vendor name; 10 per page | Who accepted, and when, newest first. |
| **Settings** | **Sign-in** | **Everyone**, **Team**, **Customers**: each **Any sign-in**, **Two-step sign-in**, **Google only** or **Microsoft only** | How people must sign in to this organization. A new rule first says how many people it adds and saves when you choose **Require it**; removing a rule saves at once. See [Require how people sign in](/docs/guides/customers-and-vendors#require-how-people-sign-in-owner-or-admin). |
| | **Notification rules** | **Task assignment**, **Step rejection**, **Workflow completion**, **Deadline approaching** | Master switches. Off means no notification of that kind for anyone, in the app or by email. |
| | **Word count** | **Count numbers as words** | On by default: a number on its own counts as one word. Off: it counts as none. Applies to files uploaded after a change. See [How words are counted](/docs/concepts/analysis-bands#how-words-are-counted). |
| | **Analysis bands** | A **Weight** for every band: **Repetitions**, **101%**, **100%**, the fuzzy bands, **New** and **QE approved**. Fuzzy bands have an editable start and can be added (**Add fuzzy band**) or removed. **Save bands** saves the whole list | Where the fuzzy bands of new analyses start, and how much of each band's words count as weighted words (0% is free, 100% is full effort). **QE approved** is saved with the bands; the words QE approved count at their band's weight. Projects and templates follow the bands unless they set their own. See [Analysis bands](/docs/concepts/analysis-bands#the-bands). |
| | **Date and time** | **Date**, **Time**, **Time zone** | The default format and time zone for every member, with the same options as on **Settings** minus **Organization default**. Members can override it in their own **Settings**. |
| | **Delete organization** | **Delete organization**, then **Delete organization?** to confirm | Last on the tab, for owners only: admins, test organizations, vendor organizations and the demo do not see it, nor does an operator viewing the organization. Deletes the organization for every member, with its test organization, its vendor organizations and the integrations uploaded as zip files. People who belong to no other organization lose their accounts too; people who do keep them. You cannot undo it. It works in a read-only organization too. |
| **Usage** | **Usage** | **Month**, **New human words**, **Processed words**, **Storage** | One row per month, newest first; the title line shows **Counted through** a date and the **Plan**, with the end date of a running trial. When the plan has numbers for words or storage, a block above the table shows each one as used of allowed: words since the start of the plan year, storage today. Storage shows **Almost full** from 90% and **Full** at 100%. A new file must fit in the storage: one that does not is refused with a message, and deleting projects frees storage. Everything else goes on. Once the processed words of the plan are used, **Allowance today** shows the words used of the words allowed for the day: machine pre-translation and AI steps run on that allowance, counted in UTC. A run that uses it up keeps what it did, reads **Waiting**, and goes on by itself the next day; work in the editor is not slowed. On a server that is not shared, the numbers are for the whole server: all its organizations count together. A test organization's numbers are its own, per month, and never part of its organization's or the server's. New human words are words with no match that a person confirms. Processed words are every word that goes through OpenLoc. Storage is the size of your projects' files, and of the MadCap Flare project zips uploaded to them. Words are counted once a day, in UTC, so the numbers can be a day behind; before the first day is counted the card says nothing is counted yet. |

### Portal settings

The portal's settings are on the **Settings** tab of the **Portal** page. Only owners and admins see that tab. Its **Setups** card lists what people pick in the portal on the left, with **Default** on the default one. At the end of each row, a filled radio marks the default setup, and an empty radio (**Make default**) makes another setup the default. The trash icon (**Remove**) removes the setup. Click a setup to open it on the right: its name, template and default, **AI**, **Human** or both, its languages and labels, and the template's workflow, read only, with **Edit template**. Only customers allowed human workflows see a setup with a human step. See [Set up the portal](/docs/guides/translation-portal#set-up-the-portal).

### OpenLoc Integration Store

Account menu → **Store settings** (not in a vendor organization's account menu). Owners and admins see **Allowed integrations**: which trust levels of integration may be added from the Store or uploaded as a zip: **Verified** and **Custom**. It covers content connectors and quality estimation and post-editing providers alike. Both are ticked by default; each tick saves at once and decides only what may be added from then on. Providers that come with the deployment are always allowed. See [Control which integrations may be added](/docs/guides/ai-engines-and-prompts#control-which-integrations-may-be-added).

Platform admins, or the owner on a server with no platform admins, also see this server's connection to the Store on the page. Its chip shows the state: **Not connected**, **Trial**, **Connected**, **Expired**, **Revoked** or **Key ran out**. **Since**, **License ends** and **Access ends** show the dates the Store gives, and a trial shows how many days are left. While the state needs the admin's attention, a warning on the card gives one sentence and the Store's reason, and a yellow bar above the header on every page links the server's admins here.

- **Trial**: the Store access works until the trial ends.
- **Expired** and **Revoked**: an ended trial or license, or a revoked connection, stops the Store access. The server still reports once a day, and access returns with the next report after the Store allows it.
- **Key ran out**: the server did not report for 7 days. Its next report connects it again.
- **Not connected** with a warning: the Store does not know this server any more. Connect it again.

**Sync now** sends the daily report at once and shows the Store's answer. A server hosted by OpenLoc has no **Connect** or **Disconnect**.

**Connect to the Store** connects only a Store account with the same email as the OpenLoc login that presses it (case and spaces ignored). Before you connect, the card names the email to sign in with. The Store accepts work emails only, so a login on Gmail or another free email service cannot connect. Finish the connection with the same login: if another login is signed in to OpenLoc when the Store sends you back, nothing is connected and you connect again.

In every state but **Trial**, **Connected** and **Key ran out**, and once **Access ends** has passed, integrations added from the Store stop working. Pre-installed and custom integrations keep working.

**License ends** and **Access ends** are dates in UTC.

**Disconnect** asks you to confirm, then tells the Store, so the server can connect again at once; connect again with the same Store account, at the same server address, to keep the plan. When the Store cannot be reached, the server disconnects all the same and says so; the next connect then asks you to disconnect the old server in the Store first. If another server already uses the connection, connecting says so; disconnect that server in the OpenLoc Integration Store first. When you came here from a **Start** step and the connection comes back **Connected**, the **Start** page opens.

**What this server sends** lists the daily report: the company, admin email, the usage day, the number of organizations, the numbers in total and for that day, and organizations by name with their users. It comes in five groups: **To count new human words** (exact matches, fuzzy matches, repetitions, no match, new human words), **To count processed words** (processed words, machine translation words, AI words), **To check the license** (users, different email domains), **For security** (the OpenLoc version and the added integrations) and **On size, against abuse** (translation memories and entries, projects, files, storage). A platform admin sees the whole report with the first five organizations. An owner sees the server's totals; the added integrations (besides those installed for the whole server) and the organization listed are their own organization's only. The report also carries, for each organization, how often each of 17 features was used that day (opening a page does not count), how many people were active, and how many projects were created, files uploaded, segments confirmed, AI keys added and invites sent, each with the date of the first one. Segments, AI keys and invites are counted from the day the server started counting them; a key or invite removed after the day it was recorded still counts. A server we host and share always sends this. On any other server, an owner or admin turns off **Send feature use** in the **Feature use** card on the same page, for their own organization: OpenLoc then stops counting it, deletes its feature use counts (the segment, AI key and invite counts too) and leaves it out of the report. Other organizations keep sending. While your organization sends, the preview shows its own **Feature use on <day>** (**Active users**, **Uses per feature**) and **First steps** (**Projects created**, **Files uploaded**, **Segments confirmed**, **AI keys added**, **Invites sent**: each first date with the total). A server we host and share also sends each organization's own email domain, shown as **Email domain** in the preview. The report never includes user email addresses, file names or translation content. The same monthly numbers are on **Usage** in **Organization settings**.

A person whose email domain already has an organization cannot create another. The create-organization page shows **Looks like your team’s already on OpenLoc.** and **Request to join**, which tells the organization's owners and admins (**Request sent**; they get an email when an admin approves the request). It is the same whether the organization is waiting for approval, waiting for its trial or active. For an organization that is turned off, the page shows **Your organization is not active** and takes no request. On a server we host, **Contact the OpenLoc team** emails support@openloc.com. When the organization is in our other hosting region and none is active here, the page shows **Looking for your team?** instead, with **Switch to US** or **Switch to EU**, which opens that region's sign-in. The requests appear under [Join requests](/docs/guides/customers-and-vendors#join-requests).

On a server we host and share, the person who creates an organization ticks [the terms](/docs/guides/integrations#accept-the-store-terms) for the whole organization; people invited later do not. The new organization is locked until its owner or admin clicks **Start trial** on **Try OpenLoc free and easy**; that starts the 14-day trial. When the Store cannot be reached, the page says so and **Try again** asks again. Owners and admins see a bar above the header with the days left, rounded to the nearest day, the date and hour the trial ends (in UTC) and a **Usage** link. A company that already had its trial, or that the OpenLoc Integration Store refuses, waits on a page that gives the reason. When the company's organization is in our other hosting region, that page, and the one for an organization that is under review or not active, shows **Looking for your team?** instead. When the trial or the managed hosting ends, the organization is read-only for everyone, and 30 days after a trial ends it is deleted: until then, members can still read, download projects and export QA reports, the owner can delete the organization, an owner or admin can still accept the Store Terms, the bar gives the date the data is deleted, and buying managed hosting and support from support@openloc.com ends it.

An organization that existed before its server was shared keeps what it has until OpenLoc gives it a plan. A trial given this way waits for an owner or admin: when they next open OpenLoc, they get the **Try OpenLoc free and easy** page, and **Start trial** starts it. If the organization has not accepted the terms yet, they tick them on **Accept the terms** first, then get **Try OpenLoc free and easy**. Other members see nothing new. If the Store cannot be reached, the page says so, with **Try again** and **Continue to OpenLoc**; **Continue to OpenLoc** lets them in for now, and the page comes back at their next visit.

A license notice sits at the bottom of the connection card.

### In a vendor organization

A vendor organization's admin sees a smaller Organization page, with the **Team** list only. A member's window offers in **Steps** and **Domains** only what the client allows the vendor, and a warning above the list names each allowed step or domain no enabled member can take. In place of **Disable access** and **Enable**, the window has the same **Status** section as a vendor's window, saved with the window's **Save**; the open tasks of a disabled member go back to the queue, and an admin may also set other admins' status. A member who is in **Testing** or **On hold** has a chip by their role in the list. See [Set a member's status](/docs/guides/customers-and-vendors#set-a-members-status-vendor-admin) and [Run a vendor organization](/docs/guides/customers-and-vendors#run-a-vendor-organization). **Integrations** in a vendor organization's left menu holds the OpenAI, Claude, Microsoft Azure, Google Gemini and Langdock **Assistant** keys that power the built-in assistant, each on its own page: admins change them, project managers read them, linguists do not see the page. It shows a notice when the client has switched the assistant off. **MCP settings** in a vendor organization has the AI tool tiles and **Connections** for every role, and no keys. **API** is there for every role. See [Connect external AI tools](/docs/guides/mcp).

## MCP settings

Account menu → **MCP settings**. Every role can open the page, a customer included. Under **Choose your AI tool** are tiles for **Claude**, **Copilot**, **ChatGPT** and **More**; none is chosen when the page opens. Click a tile to show its numbered steps, and click it again to hide them: copy the **MCP server address** with **Copy**, follow that AI tool's steps, and approve in OpenLoc. Except for **More**, an **Open …** button goes to the page in that tool where you paste the address. The **Copilot** steps are in Copilot Studio. The tool then signs in as you. Below the steps, **Read the docs** opens the MCP guide and **Connect via API** opens **API**. At the Portal's own address the steps use an access key instead: only **Copilot** has an **Open …** button, and there is no **Connect via API** link. See [Customers at the Portal's own address](/docs/guides/mcp#customers-at-the-portals-own-address). **Connections**, a section open by default, lists the AI tools you connected, each with its logo, **Read only** or **Read and write**, when it connected and was last used; the trash button (tooltip **Disconnect**) asks you to confirm, then stops that tool at once. See [Connect external AI tools](/docs/guides/mcp).

## Provider keys

**Integrations**, on a provider's own page. Owners and admins add and remove keys; project managers see them read-only. Keys are stored encrypted and checked when saved. A key the provider refuses later reads [**Rejected**](/docs/guides/integrations#check-that-an-ai-provider-is-connected). Engines on the **AI** page and on the **MT** page each name a key from here. Removing a key is allowed even while engines use it — they are marked **No key** until you point them at another one (see [MT](/docs/guides/machine-translation#add-a-provider-key-owner-or-admin)). Providers this deployment supplies itself have no keys to manage. **Microsoft Azure** also lists the deployments on your resource (see [Connect Microsoft Azure](/docs/guides/integrations#connect-microsoft-azure)).

**Langdock** has no default endpoint: its connection is a **Region** (**EU**, **US**, **Switzerland** or **Global**) you pick, not a typed address. A key cannot be added until the region is saved.

Claude, OpenAI, Microsoft Azure, Google Gemini and Langdock each have a second row, **<Provider> · Assistant**. Its keys serve only the built-in assistant; the provider's other row holds the keys engines use. The built-in assistant needs a key on the Assistant row.

## API

**API**, last in the left menu. Every role has this page, a customer included. A customer's key section has **Read and write** preselected, so their own scripts can send translations to the portal; see [Use the portal from another tool](/docs/guides/translation-portal#use-the-portal-from-another-tool). **Developer docs** under the title opens the developer documentation in a new tab; the account menu's **Developers** item opens the same. In a vendor organization the page has a notice on top saying which AI channels its client switched off. **Your keys** lists your access keys. They are for tools that cannot sign in and for your own scripts, over MCP or the API. Each has a **Name**, an **Expires** value (**30 days** to **1 year**) and an **Access** level (**Read only** or **Read and write**). A **Read only** key can look but not change anything, over MCP or the API. The key acts as you, with your permissions, in this organization only. It is shown once, right after **Create access key**, and only a signed-in person can create one — a key cannot create another key. See [Connect external AI tools](/docs/guides/mcp).

## About

Account menu → **About**. Every role has this page, in every kind of organization. **About OpenLoc** links to the website, to ModelFront, which supports the project, and to the source code. **About this instance** shows:

- **Version**: the release this server runs, such as v0.2.0, with the exact build under it.
- **Integration SDK level**: a whole number for how much of the integration SDK this server has. An integration that needs a higher level does not install or run here.
- **Hosting**: who runs this server, with a link to them, or **Self-hosted**.
- **Support**: **ModelFront** and the issue tracker's address while [issue reports](/docs/guides/report-an-issue) reach ModelFront's support team, else **No tracker connected**.
- **Integrations**: **OpenLoc Integration Store** and the Store's address while this server is connected to the Store, else **No Store connected**. Disconnecting from the Store updates this line.

## Where each project option lives

A project carries its own settings on its **Settings** tab and its workflow steps on its **Workflow** tab. A template has the same two tabs and is a saved copy that new projects can start from. Some things belong to the organization and are only *chosen* on a project. "Managers" means owner, admin and project manager; see [Roles and permissions](/docs/reference/roles-and-permissions) for what project managers cannot delete.

![The Settings tab of a project](assets/project-settings.png)

| Option | Organization | Template | Project | Who can change |
|---|---|---|---|---|
| Source and target languages | — | — | Set at creation | Managers |
| **Customer**, **Deadline**, project status | — | — | Project header | Managers |
| **Complete** the project when every task is done | — | ✓ | ✓ | Managers |
| Apply **translation memory** on start or upload | — | ✓ | ✓ | Managers |
| Fill in **machine translation** on start or upload | — | ✓ | ✓ | Managers |
| **QA profile** (in the **Quality assurance** block) | Defined on the **QA profiles** page | Chosen | Chosen | Managers |
| **Segmentation profile** (in the **File configurations** block): how files uploaded afterwards are split into segments; required, and only profiles that suit the source language are offered. See [Segmentation profiles](/docs/guides/segmentation) | Defined under **File configurations** → **Segmentation profiles** | Chosen | Chosen | Managers |
| **File import settings** (in the **File configurations** block, under **Segmentation profile**): one picker per format (**HTML**, **Excel**, **JSON**, **PO**, **Plain text**, **Markdown**, **MDX**, **XML**, **SVG**, **MadCap Flare**, **InDesign**) that decides how files of that format are read. The list opens from its heading, which names the formats that have a pick. A template made from scratch starts each format at your organization's default, else the built-in **Default**; picking **Default** clears the pick. A project has no pickers: it takes its template's, a duplicate the original project's, and any other project your organization's default, and each file gets its own pick in the upload dialog. **Regex text** has no picker: a file reaches such a configuration only through its extra file endings. A change applies to files uploaded afterwards. See [File configurations](/docs/guides/filter-profiles) | Defined under **File configurations** | Chosen | From the template, picked per file at upload | Managers |
| **Linguists can add terms** (in the **Terminology** block, above the term-base rows): **No**, **Yes, saved as pending** (the default) or **Yes, saved as approved**. Decides whether linguists may add terms from the editor, and the status their terms get. Managers always can, and pick the status themselves. The picker is locked until a term-base row has **Write** ticked. See [Add a term while translating](/docs/guides/terminology#add-a-term-while-translating) | — | ✓ | ✓ | Managers |
| **Translation memory** rows and match scoring (**Fuzzy match threshold**, **Language-variant mismatch penalty**, **Near-exact penalty**, **Reversed TM penalty**, **TM lookup order**; see [Several memories](/docs/concepts/tm-matching#several-memories)) | TMs live on the **Translation memories** page | ✓ | ✓ | Managers |
| **Save to TM includes segments approved by AI** (in the **Translation memory** block; off by default). When on, the **Save to TM** action on a task or file also saves segments an AI step or the assistant approved. Completing a task never saves them. See [Save to TM without completing](/docs/guides/translation-memory#save-to-tm-without-completing) | — | ✓, copied to new projects | ✓ | Managers |
| **TM profile**: a shared TM setup to follow, or **From scratch** for a list this project keeps alone | Profiles are created on the **Translation memories** page | Followed | Followed | Managers |
| **Machine translation**: the **MT router** that picks the engine per target language, or empty for no machine translation | Routers and engines live on the **MT** page | ✓ | ✓ | Managers |
| **Terminology** rows. Terms added from the editor go only to a term base with **Write** ticked | Term bases live on the **Terminology** page | ✓ | ✓ | Managers |
| **Workflow**: the **Workflow** / **Raw MT/AI** toggle on the **Workflow** tab. **Workflow** takes the steps of a library workflow; **Raw MT/AI** is one automated **Pre-translation** step that fills in machine translation and completes itself (a project chooses it in the **New project** form and keeps it). A project needs one of the two; a template may have neither. Which target languages a step runs for is set on a project only; templates and library workflows run every step for all languages. See [Workflows](/docs/guides/workflows-and-tasks) | Workflows and steps are built on the **Workflows** page; **Raw MT/AI** is built in | Copied, optional | Copied, required | Managers |
| **Analysis** (in its own card): **Use the organization's analysis bands** (on by default); while it is on, the card names the organization's bands with their weights; off, the card shows the same full list as the organization's **Analysis bands** (**Repetitions**, **101%**, **100%**, the fuzzy bands with start, weight and remove, **Add fuzzy band**, **New**, **QE approved**), starting from the organization's list. Every weight is editable and saves when you leave the field. The own list replaces the organization's entirely and applies to analyses run afterwards. A template passes its list to new projects. See [Analysis bands](/docs/concepts/analysis-bands#the-bands) | Set under **Analysis bands** | ✓ | ✓ | Managers |
| **Notification rules**, **Word count** | ✓ | — | — | Owners and admins |
| Email notification mute, two-step sign-in, theme, palettes, date and time format, time zone | — | — | — | Each member, for themselves (the organization sets the default date and time format and time zone) |

On a project or template, every asset it uses links to where it lives, in a new tab. A translation memory or term base name in its row is a link. The **TM profile**, **MT router**, **QA profile**, **Segmentation profile**, **Workflow** and, on a template, per-format **File import settings** dropdowns each end with an open icon (hover for "Open QA profile", "Open HTML file configuration" and so on). The MT router link opens the **MT** page with that router's card highlighted. The QA profile link opens that profile's own page. The workflow link opens the **Workflows** page with that workflow's **Edit workflow** dialog open; a built-in workflow has no icon.

On the **New project** form the **Workflow** dropdown starts empty, and **Create project** points at it, framed red, until you pick a workflow or **Raw MT/AI**. **Save as template** works with or without one. The **Translation memory** and **Machine translation** blocks start unanswered: the **TM profile** dropdown and the **MT router** are empty, and each *on start or upload* switch is ticked but locked. Choosing a TM profile or **From scratch** unlocks the translation memory switch and shows the memory list and the match scoring fields; choosing an **MT router** unlocks the machine translation switch. On the form, the project's **Settings** tab and the template editor, a warning icon beside **MT router** lists the target languages the chosen router has no engine for; see [MT](/docs/guides/machine-translation#choose-the-router-for-a-project-or-template). A saved project or template always shows what it has, with both switches editable. Under **Raw MT/AI**, the machine translation switch stays on and locked (“Always on with Raw MT/AI.”), and the project cannot be created until it has an **MT router**. See [Create a project](/docs/guides/projects-and-files#create-a-project).

### How settings move between template and project

Templates and library workflows are **copied** into a project once, so editing them later changes nothing that already copied them. A **TM profile** is the exception: it stays linked, and every follower picks up a change at once. See [Understand what "applied" means](/docs/guides/templates#understand-what-applied-means).

Linguists never open project or template settings; they only see the result in the editor.
