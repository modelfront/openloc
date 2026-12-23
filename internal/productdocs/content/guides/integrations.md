---
title: "Integrations"
summary: "One list of everything OpenLoc works with: content systems, machine translation and AI providers. Add one, then manage its keys or repos on its own page."
order: 80
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-23
sources:
  - web/src/components/ai/TrialAICreditCard.tsx
  - internal/extension/sdklevel.go
  - web/src/pages/IntegrationsPage.tsx
  - web/src/pages/integrations/**
  - web/src/pages/vendor-org/VendorIntegrationsPage.tsx
  - internal/cms/handler.go
  - internal/cms/deliver.go
  - internal/cms/sync.go
  - web/src/lib/cms-connectors.ts
  - web/src/lib/integrations.ts
  - web/src/pages/IntegrationsStorePage.tsx
  - web/src/components/ai/ProviderKeysPanel.tsx
  - web/src/components/ai/KeyUsageSection.tsx
  - web/src/components/ai/KeyLimit.tsx
  - web/src/components/ai/ConnectionKeys.tsx
  - internal/ai/keyusage.go
  - web/src/components/ai/vendor-catalog.ts
  - web/src/components/ai/ConnectionDeployments.tsx
  - internal/appstore/storegate.go
  - web/src/components/layout/StoreTermsBanner.tsx
  - internal/extension/server_update.go
  - internal/extension/details.go
  - internal/extension/handler_details.go
limitations:
  - cms-connector-gaps
related:
  - guides/mcp
  - guides/machine-translation
  - concepts/quality-estimation
---
Owners, admins and project managers see **Integrations** in the left menu. Linguists do not.

## Find an integration

Each row shows the integration's logo, its name, and its type chips: **MT**, **QE**, **APE**, **Assistant** or **Content**. OpenAI, Claude, Microsoft Azure, Google Gemini and Langdock show **MT**, **QE** and **APE**: a language model can translate, score and post-edit. On a second line, under the name, a custom integration shows **Custom**, and one your server installs for every organization shows **Pre-installed**. An added integration shows its status there too.

A row ends with **Added** when your organization has the integration. An integration in the Store that you do not have ends with **Add** and has no status.

| Status | Meaning |
|---|---|
| **2 keys**, **No keys** | How many keys a provider has |
| **1 key rejected** (red) | The provider refused a key; see [Check that an AI provider is connected](#check-that-an-ai-provider-is-connected) |
| **3 repos**, **No repos** | How many repos or sources a content connector has |
| **Sync failed** | The last sync of one of its repos failed |
| **Update available** | The Store has a newer version |
| **Stopped** (red) | An integration added from the Store that does not run, because this server's Store access stopped (for example, a trial ended). Hover it for the reason; its page says it too and adds no new repo. Pre-installed and custom integrations keep working. |

| Filter | Choices |
|---|---|
| **Show** | **Added**, **Not added** |
| **Type** | **MT** (machine translation), **QE** (quality estimation), **APE** (post-editing), **Assistant**, **Content** (content connectors) |

Filters combine. **Clear filters** removes them all. The page address keeps the filters, so you can share or bookmark a filtered list.

OpenAI, Claude, Microsoft Azure, Google Gemini, Langdock, DeepL and Google Translate are always listed. Each of OpenAI, Claude, Microsoft Azure, Google Gemini and Langdock is followed by its **<Provider> · Assistant** integration, whose own keys serve the [AI assistant](/docs/guides/ai-assistant). Engine keys never serve the assistant, and Assistant keys never run an engine. Where your organization is offered the trial AI credit, each provider's Assistant page also shows a **Trial AI credit** block with a switch (owners and admins; others read it) and what is left of the assistant's credit. AI translation has a credit of its own, turned on from the Start page; see the [AI assistant](/docs/guides/ai-assistant). Integrations from the Store follow. Under the list, **See more integrations in the Store** opens the Store in a new tab. The Store also lists the integrations we have not built yet, marked **Requested** or **In progress**; on one of these, **Get notified about launch** asks us to tell you when it launches.

Click a row to open the integration's own page. Keys, repos and everything else an integration holds are managed there, not in the list.

At the top of the page, after the type chips:

- A Store or zip file integration shows its [trust level](/docs/guides/ai-engines-and-prompts#control-which-integrations-may-be-added), **Verified** or **Custom**. A Store integration can also show **Source reviewed**; an added one shows it while its version is the one the Store lists.
- An integration your server installs for every organization shows **Pre-installed**, with **Verified** when the Store reviewed it, and **Source reviewed** while your server is connected to the Store and runs the version the Store lists.
- An **Assistant** integration shows **Verified**, **Source reviewed** and **Built in**: it is part of OpenLoc, and we review its source code when we build OpenLoc.

A **Version** chip shows the version you have, right before the status chip. Below these chips, an **About** card gives the short description, who made the integration and where it sends data. When the Store lists the integration, the card has an **Open in the Store** link to its public Store page, which holds the full description.

## Add an integration

Owners and admins add, update and remove integrations, and everything on an integration's page. Project managers see it all read-only.

- **A provider OpenLoc comes with** (OpenAI, DeepL and the others above) is always **Added**. Open its page and add a key under **Keys**; until then its status reads **No keys**.
- **An integration from the Store** that you do not have: click **Add** at the end of its row, or open its page and click **Add integration** at the top right. Once it is added, **Added** shows in that place. The page shows its developer and its pricing note. It goes through the checks in [Control which integrations may be added](/docs/guides/ai-engines-and-prompts#control-which-integrations-may-be-added). Then add a key, or for a content connector a repo, on the same page.
- **An integration that is not in the list**, a zip file you received or built: click **New integration** at the top of the page. Its **How to build one** link opens the developer guide to building an integration. The dialog offers two ways:
  - **For your organization only**: click **Upload zip file**. OpenLoc checks the zip, then shows a step with **Name**, **Description** and **Logo** (a square PNG of at most 64 KB) filled in from the zip. **Name** is required when the zip names nothing. Click **Add integration** (**Update integration** when you already have it); **Back** returns to the choice. The integration shows as **Custom** and you land on its page. Its type and version come from the zip. When the Store signed the zip, its listing supplies the name, description and logo, and the step shows them without letting you change them. You upload it at your own risk and on your own responsibility; ModelFront is not responsible for it. An integration only for your own use needs no Store.
  - **For every OpenLoc user**: publish it in the Store. **Open the developer platform** opens the Store's developer platform in a new tab; you upload the integration there and we review it. After that, any organization can add it from the list. On a server with no Store set up, the dialog says so.

The trust levels are explained in [Control which integrations may be added](/docs/guides/ai-engines-and-prompts#control-which-integrations-may-be-added).

When your server is not connected to the Store, or the Store has ended its access (expired or revoked), a notice at the top of the page says so. The list then holds no Store integrations, and the integrations you added from the Store stop working until the access returns. **Pre-installed** and **Custom** integrations keep working, and uploading a zip file works as before. On a server shared by several organizations, your organization's own trial or managed hosting decides this instead, and when it ends the whole organization becomes [read-only](/docs/reference/settings#openloc-integration-store). A platform admin also gets a link to the Store settings, where the [connection state](/docs/reference/settings#openloc-integration-store) is shown.

Each integration version needs a minimum OpenLoc. When the Store's version needs a newer OpenLoc than your server is, the integration's row is grey and ends with a **Needs newer OpenLoc** chip instead of **Add**; hover it to see the level it needs and the level your server has. Its page shows the same chip instead of **Add integration**, and says "Version X needs a newer OpenLoc." under the description. A line above the list says to upgrade OpenLoc to install or update such integrations. One you already added keeps **Added** and keeps running its installed version; no update is offered until you upgrade OpenLoc. A job whose engine uses an integration that needs a newer OpenLoc fails with a reason asking your server administrator to upgrade.

When the status reads **Update available**, the Store has a newer version: click **Update** on the integration's page. Your server updates **Pre-installed** integrations from the Store by itself, unless the new version would send data to a new address or do something new; that version waits for the next server update. To update a custom integration, upload its new zip the same way; it replaces the one you have and keeps the name, description and logo you saved. To change only those, click **Edit details** on the page of an integration you uploaded by hand (owners and admins); no new zip is needed. A Store or pre-installed integration takes them from the Store's listing and has no **Edit details**. An integration signed by its developer is replaced only by a zip signed with the same key; otherwise remove it first.

To remove an integration, click the trash icon at the end of its row in the list (**Remove**), or on its page (**Remove integration**), then confirm. The providers OpenLoc comes with have no trash icon. Removing a provider deletes its keys, and engines that use them stop until you choose a new key for them. Removing a content connector keeps its repos, with their settings and history, but they read **Integration removed** and stop syncing and sending translations until you add it again.

## Accept the Store Terms

Each organization accepts the OpenLoc Integration Store Terms once, with one tick. The tick's name links to the Terms page of the Store, which opens in a new tab. Adding a key for a provider OpenLoc comes with, or installing from the Store, asks nothing more.

- **When the organization is made:** the person who creates it ticks the box on the setup page or at sign-up.
- **An organization made with no one to tick** (created from the command line, or a vendor organization made when its admin accepts an invitation): nobody gets in until its first owner or admin ticks on the page that opens at sign-in. Other members see that an owner or admin must accept, and can sign out.

These steps apply on a self-hosted server and on one hosted for a single customer.

### On a server OpenLoc hosts and shares

One tick accepts, for the organization, the Store Terms, the Hosted Terms and the Data Processing Agreement, and confirms that you have read the Store Privacy Policy and the Hosted Privacy Notice. Each of the five names links to its paper. At sign-up, the person who creates the organization ticks the box.

Every customer organization ticks, whatever its plan. An organization that never ticked is held at its next sign-in: its members wait, and an owner or admin sees **Accept the terms** and ticks once, then everyone gets in. Its test organization follows it. The tick starts no trial: an owner or admin starts it after the tick, with **Start trial** ([Settings](/docs/reference/settings)).

An operator signed in as your organization cannot accept for it.

### When the Store publishes a new version

When the Store publishes a new version of a paper your organization accepted (on a shared server, also the Hosted Terms and the Data Processing Agreement), owners and admins see a banner at the top of the app. The paper's name links to the new text, which opens in a new tab. **Accept** accepts it for the whole organization and records who accepted it, when, and which version. Nothing is blocked while the banner shows, other members see nothing, and the demo organization never shows it.

A server learns of a new version from the Store after its next report, the daily one or **Sync now**. A server that never connects to the Store never shows the banner.

## Connect a content system

A content connector pulls files in for translation and sends finished translations back. GitHub, Zendesk, Contentful, Figma, HubSpot and Salesforce Knowledge have connectors in the Store; the systems we have not built a connector for yet are listed in the Store, not here. What a connector syncs is called a **repo** for GitHub, an **account** for Zendesk and HubSpot, a **space** for Contentful, a **Salesforce org** for Salesforce Knowledge and a **source** for other systems. Owners and admins add and edit them; project managers see them read-only and can press **Sync now** or **Sync all files again**.

1. Open the connector's page from the list, for example **GitHub**, and add the integration if it is not added yet.
2. Under **Repos**, click **Add repo**.
3. Fill in the **Access** card: a name, the access token, and the settings the connector asks for. The card lists the hosts the connector sends data to. For GitHub these are the repository (`owner/name`), the branch, the source file patterns, the translated file path and, for GitHub Enterprise Server, the API address.
4. In the **Projects** card pick the **Template**, the **Source language**, the **Target languages** and the **Sync** schedule: every 15 minutes, hour, 6 hours or day, or **Only when I press Sync now**.
5. Click **Add repo**. OpenLoc checks the token and the settings before it saves.

For Zendesk and Salesforce Knowledge, **Setup guide** in the **Access** card opens the steps below.

Some connectors also offer **Sign in** under **Connect with**, where the server has it set up. You then paste no token: pick the account type under **Sign in to** when there is more than one, fill in the rest of the form and click the sign-in button. The content system asks you to allow access, then sends you back to the new connection. If you do not finish within 10 minutes, start again.

The saved token is never shown again; the field shows only its last four characters. Leave it empty on edit to keep it.

A connector that is licensed adds a **License key** field to the card. It is write-only too: once saved it reads "Saved — leave blank to keep it".

### Connect Zendesk

Zendesk takes in Help Center articles, sections and categories, and dynamic content. Add **Zendesk** from the list, then:

1. In Zendesk Admin Center, open **Apps and integrations** → **APIs** → **OAuth clients** and add a client of kind **Confidential**, owned by an admin or by an agent who manages the Help Center. Copy its identifier and secret.
2. On the **Zendesk** page, click **Add account** and fill in the **Access** card:
   - **OAuth client secret** and **OAuth client identifier**: OpenLoc trades them for an access token itself.
   - **Zendesk address**, such as `https://acme.zendesk.com`, never a custom Help Center domain.
   - **Articles**, **Sections** and **Categories** (on) and **Dynamic content** (off; needs Zendesk Professional or above): what to translate.
   - **New article translations**: **Save as draft** or **Publish**. A translation that already exists keeps its state unless you choose **Publish**.
   - **Language codes**: only where Zendesk differs from OpenLoc, one per line, such as `en = en-us`. Other codes are sent in lowercase.
3. Fill in the **Projects** card as for any connector.

A sync takes in Help Center content written in the source language, articles only once they are published, and dynamic content that has a variant in the source language. Each finished language is saved as Zendesk translations (articles, sections, categories) or as dynamic content variants.

### Connect Salesforce Knowledge

A Salesforce admin does steps 1 to 3 in Salesforce **Setup**. To open a page there, type its name in **Quick Find**.

1. **Turn on Knowledge and its languages.** In **Knowledge Settings**, check that Lightning Knowledge is on, choose **Multiple Languages** and add your source language and every language you translate into, each one active. Salesforce cannot turn Lightning Knowledge off again.
2. **Pick the user OpenLoc works as.** The user needs API access, **Knowledge User** ticked on their user record, and a permission set with **Allow View Knowledge**, **View Draft Articles**, **Manage Articles**, **Publish Articles** and the **Article Translation** permissions **Edit**, **Publish** and **Submit for Translation**.
3. **Make an app for OpenLoc.** In **External Client App Manager**, create an app:
   - Turn on OAuth. The callback URL is required but not used: enter `https://localhost/callback`.
   - Add the scope **Manage user data via APIs (api)** and tick **Enable Client Credentials Flow**.
   - After you create it, edit its policies: under **OAuth Policies**, tick **Enable Client Credentials Flow** and set **Run As** to the user from step 2.
   - On its **Settings** tab, open **OAuth Settings** → **Consumer Key and Secret** and copy both. Salesforce may email you a code first.
4. **Connect it in OpenLoc.** Add **Salesforce Knowledge** from the list, click **Add Salesforce org** and fill in the **Access** card. If it shows **Connect with**, pick **Consumer secret**:
   - **Consumer secret** and **Consumer key**: from step 3.
   - **My Domain address**, such as `https://acme.my.salesforce.com`: under **My Domain** in Salesforce Setup.
   - **Article object**: keep `Knowledge__kav` unless your org gave Knowledge another name.
   - **Fields**: empty takes the title, the summary and every custom text field.
   - **Record types**: empty takes every article. To take only some, enter their developer names, one per line. OpenLoc reads at most 20,000 articles from one Salesforce org: with more, a sync fails until you name the record types to take.
   - **Translated articles**: **Save as draft** or **Publish**.
   - **Language codes**: only where Salesforce differs from OpenLoc, one per line, such as `en = en_US`. Other codes go with an underscore (`pt-BR` becomes `pt_BR`).
5. Fill in the **Projects** card as for any connector.

A sync takes in published articles whose main language is the source language. Each finished language is saved as the article's own translation.

## Sync and delivery

A sync runs on its schedule or when you click **Sync now**. It reads the files that match the repo's patterns. When some are new or changed, it creates one project from the repo's template, with its languages. A sync that finds nothing new creates no project. While the storage of the plan is full, a sync fails and creates no project; a file that alone does not fit is listed under **Show skipped files** and the next sync tries it again (see **Usage** in [Organization settings](/docs/reference/settings#organization-settings)). A new version of a file whose content is the same as the last one taken in, such as a design edit that leaves its text alone, is not taken in and does not count as changed. Files in a format the connector cannot translate, and files with no text to translate, are skipped and listed in the history. When the content system's rate limit stops a sync partway, the project gets the files already read, and the next sync takes in the rest.

To take in every file again, also the files taken in before, click the arrow next to **Sync now**, pick **Sync all files again** and confirm. One sync takes in up to 500 files and creates one project with them; the next syncs take in the rest, 500 at a time. After that, syncs again take in only new and changed files. If the project an item was last taken in for is deleted, the next sync takes in the same content again.

When a job in such a project is completed, its translations go back to the system. GitHub receives one branch and one pull request per project, with a commit for each language as it finishes (a language with many files arrives as several commits), at the path set in **Translated file path**. Delivery can take up to a minute after the job completes.

The connector's page lists its repos with their status, last sync and schedule. Open one to manage it:

- **Settings**: edit the same fields (owners and admins).
- **Items**: the files the repo took in, each with the version last synced.
- **History**: every sync and delivery, newest first, with its status, a link to the project or to where the translations went (the pull request on GitHub), any error, and **Show skipped files**.

A repo's status reads **Active**, **Last sync failed**, **Sign-in lost** or **Integration removed**. **Sign-in lost** means the content system no longer accepts the sign-in: syncs and deliveries stop until an owner or admin opens it and clicks **Sign in again**, which keeps its settings and history and retries the deliveries that failed. For **Integration removed**, add the integration again. The remove button (owners and admins) stops syncs and deliveries, deletes the saved token or sign-in, and keeps the history.

## Check that an AI provider is connected

A provider that reviews translations can run [quality estimation and post-editing](/docs/concepts/quality-estimation), and each one needs its own API key for your organization — nothing runs before somebody adds one.

On **Integrations**, find the provider's row. A status such as **1 key** means it has a key and can be picked for a QE+APE step; machine translation providers (DeepL, Google Translate) only translate. A row that reads **No keys**, or ends with **Add**, has none: a step pointing at that provider approves nothing, and its machine translations go straight to human review. Open the provider's page to add an API key under **Keys**. A key is not edited in place: to change one, remove it (the trash icon at the end of its row) and add a new one. The new key starts with no limits and its own count for the month: set its limits again.

When you add a key to an **Assistant** integration, OpenLoc asks one of its models for a short answer. If none answers, for example because the provider account has no billing set up, the key is not saved and the form says why. A **Microsoft Azure** key is asked only once its deployments are listed.

A status in red such as **1 key rejected** means the provider refused a key (error 401 or 403). Under **Keys**, that key shows a red **Rejected** chip and a reason, for example "The provider rejected this key (error 401). Check the key, or remove it and add a new one." Any call that uses the key sets the mark: machine translation, an AI step, the assistant, or loading the provider's models. The next call the key passes clears it, and so does changing the endpoint. A new key is checked when you add it.

### Connect Microsoft Azure

**Microsoft Azure** runs OpenAI models on your own Azure OpenAI or Azure AI Foundry resource, so it has no default address:

1. Open the **Microsoft Azure** page from the list. Under **Endpoint**, at the bottom of the page, paste your resource's endpoint and click **Update**. **Add key** stays disabled until the endpoint is saved.
2. Under **Keys**, at the top of the page, click **Add key** and add the resource's key.
3. Under **Deployments**, click **Add deployment** for each deployment on the resource: its **Deployment name** and the **Base model** it runs, such as gpt-5.

The **Microsoft Azure · Assistant** integration shares this endpoint and its deployments; its page holds the keys the assistant uses.

These deployments are the models an [AI engine](/docs/guides/ai-engines-and-prompts#create-an-ai-engine) or the [AI assistant](/docs/guides/ai-assistant#choose-a-model) can pick for that key. A deployment an engine uses cannot be removed.

### Connect Google Gemini

**Google Gemini** takes a key from Google AI Studio. Open its page and add the key under **Keys**. The endpoint is optional: leave it blank to use Google's Gemini API, or enter your own address.

### Connect Langdock

**Langdock** is a model gateway: one key reaches the text models of your Langdock workspace (OpenAI, Claude, Gemini, Mistral, Llama and others). It has no default address, because it is reached by region:

1. Open the **Langdock** page from the list. Under **Region**, at the bottom of the page, choose **EU**, **US**, **Switzerland** or **Global** and click **Update**. **Add key** stays disabled, with "Save the region below first.", until the region is saved.
2. Under **Keys**, click **Add key** and add your Langdock API key. OpenLoc checks it against Langdock's model list when you save.

Every text model of the workspace in the saved region can be picked for an [AI engine](/docs/guides/ai-engines-and-prompts#create-an-ai-engine) (AI translation, LLM steps and QE+APE) and for the [AI assistant](/docs/guides/ai-assistant#choose-a-model). Langdock serves Claude and Gemini models in the EU and US regions only, so **Switzerland** and **Global** offer the other models, and a Langdock page cannot switch to them while an AI engine on its keys uses a Claude or Gemini model. The **Langdock · Assistant** page holds the keys the assistant uses.

### What leaves your organization

While a check runs, the segments being judged go to the provider you picked for that step. No provider receives anything once the check is done.

## Limit what an AI key uses

Owners and admins can cap the tokens a key uses per calendar month (UTC), as the provider counts them: one limit over all models, or a choice of the models the key may call, each with or without its own limit. Machine translation by an AI engine, AI steps (quality estimation and post-editing) and the assistant all count. Project managers and linguists see no usage or limits.

On a language model provider's page (OpenAI, Claude, Microsoft Azure, Google Gemini, Langdock, or your own language model integration), each key's row under **Keys** has a limit chip: **No limit**, **N% of limit** (yellow from 80%) or a red **Limit reached**. With **Per model**, the chip reads **N models on**, or **N% of a model limit** (yellow from 80%) and a red **Model limit reached** for the fullest model limit. Hover over it to see each model that is on, with its tokens this month and its limit. Click the chip and the row opens the limit form under the key (click it again to close it). Pick **One limit** and enter a whole number of tokens above 0, or leave the field empty for no limit. Or pick **Per model**: it lists the provider's models, and any model the key used this month or has a limit for, each with its tokens this month and **Off** until you tick it. Tick each model the key may call, then enter its limit or leave the field empty for no limit. The key calls no model left off, nor a model the provider adds later, until you tick it. Tick at least one model. Then click **Save**; when it is greyed, its tooltip says why. Saving one kind of limit removes the other. A change applies to the next AI call, at most a few seconds later. Owners and admins also get a notification at 80% and another at 100%.

The **Usage** box after the box with **Keys** and **Endpoint** shows one key in one month. Its heading reads **Usage of key** *key* **in** *month*: pick the key and one of the last 12 months there, or click the chart button (**Show usage**) on a key's row, which also scrolls to the box and highlights it. It shows the key's **Tokens** with a bar against its limit, and a table of **Model**, what it was **Used for** (**MT**, **QE** and **APE** together for an AI review step, or **Assistant**) and its tokens.

For your own language model integration, only the tokens it reports count: a limit stops nothing if it reports none.

At the limit OpenLoc sends no more calls with that key (with a model limit, to that model) until the 1st of the next month (UTC), or until an owner or admin raises or clears the limit. Segments refused at the limit fail with a message that names the key and the limit (and the model, for a model limit), and are not retried by themselves. The assistant says its key reached its limit, and names the model for a model limit. A call to a model that is off for the key is refused the same way, with a message that names the model and says it is off. The trial AI credit is not a key of yours: it has its own limit and counts toward no key's limit.

## In a vendor organization

A [vendor organization](/docs/guides/customers-and-vendors#work-as-a-vendor) has **Integrations** in its left menu too, but the page holds only the five Assistant integrations: **OpenAI · Assistant**, **Claude · Assistant**, **Microsoft Azure · Assistant**, **Google Gemini · Assistant** and **Langdock · Assistant**. They hold the keys its [AI assistant](/docs/guides/ai-assistant) answers with, and each opens its own page with its keys, as in a client organization. There are no other providers, no other integrations and no Store. Admins add and change the keys; project managers see them read-only; linguists cannot open the page. When the client has switched the assistant off, a notice at the top says assistant keys are not used.

## Connect AI tools instead

To let Claude or another AI assistant work with your projects, memories and terms, use a personal access key or a connected app. See [MCP settings](/docs/guides/mcp).
