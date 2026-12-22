---
title: "Start"
summary: "The first-setup steps of a new organization: the Store, AI, MCP, the first project, the team and integrations."
order: 15
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - web/src/pages/GetStartedPage.tsx
  - web/src/components/get-started/**
  - web/src/lib/get-started.ts
  - internal/getstarted/**
  - internal/aisetup/**
related:
  - getting-started/welcome
  - guides/ai-assistant
  - guides/integrations
---
While a step is left, owners and admins open on the **Start** page; project managers open on **Projects** and reach it from the bar. **Start** in the account menu always opens the page, also when every step is finished. Each first-setup step has its own card, and one is open at a time. A step's buttons are under its text, each with its **Skip for now** after it:

- **Connect to the Store** — only on your own server, and only for the server's admin. **Connect to the Store** signs you in and asks you to accept the Store's terms; integrations from the Store do not work until you do. **Skip for now** moves on.
- **Set up AI** — for the whole team: project managers use what you set up here. This step cannot be skipped, and the next steps open once the assistant has a working key or the credit. It stays finished after your trial ends. When the provider rejects the assistant's key, the page says so, and the step opens again if you have no project yet. A test organization has no trial AI credit and needs keys of its own. Its choices:
  - **Add your AI key for the assistant** — for the chat in OpenLoc. It has no **Skip for now**. Where your server offers the trial AI credit, **No key? $10 free credit** follows **Add a key** (with your organization's limit; once a key is added, only **$10 free credit**). It opens the assistant's credit: what it is, where its AI model runs, and **Accept free credit** to turn it on. The assistant's credit finishes the step. While it is on, the line says **Free credit on. Manage**. See [AI assistant](/docs/guides/ai-assistant#use-the-trial-ai-credit).
  - **Add your AI key for translation** — for AI translation in projects, and optional. **Skip for now** skips it for the whole organization, and its title then says **Skipped**; you can still add the key later. Where your server offers a credit for translation, it has its own **No key? $10 free credit** line and dialog (with its own limit): a second credit, turned on and used up apart from the assistant's. While a credit is on, its dialog says what is left of it. When the credit for translation is used up, its line says **Free credit used up** and the page says AI cannot translate. Once a key of your own for translation works, that key translates, not the credit. The two keys are added apart, also when they are the same key. An Azure key can translate once its connection lists a deployment. A key its provider rejected cannot, and the page says so. If your projects already translate on the credit, they go on with it until your key works; the page says that too.

  The finished step stays open until translation has a key or its credit, or is skipped, and while something you set up does not work; the page says what does not work. You can close it.
- **Connect MCP** — optional. You can also use OpenLoc from your own AI tools outside of OpenLoc. **Set up MCP** starts it; the step is finished while you have an AI tool under **Connections** on **MCP settings**. **Skip for now** skips it for you alone. Once your organization has a project and the other steps are finished, it counts as skipped.
- **Create your first project** — see [below](#your-first-project). It is finished once your organization has a project; a draft does not count. Owners and admins can **Skip for now**; a project manager's step stays until they have a project.
- **Invite your team members** — optional. **Invite your team** opens **Organization** → **People** and marks the button that adds a member. The step is finished once someone is invited or your team has a second member. **Skip for now** moves on.
- **Install integrations** — optional. **Open Integrations** takes you there and marks the list: **Add** the integrations you need, then open one to add its key or connect it. **Nothing to install** skips the step. An AI key belongs to **Set up AI** and does not finish this step.

A finished step has a check after its name, and a skipped one says **Skipped**. Click it, or the arrow at its right end, to open or close the same choices, with what is done marked, such as **Added** beside **Manage keys**. A skipped step opens too, so you can still do it; it has no second **Skip for now**. Only the step to do now has a main button in the primary colour.

A step finishes by itself when its work is done. A skipped **Connect to the Store**, **Add your AI key for translation**, **Create your first project**, **Invite your team members** or **Install integrations** is remembered for the whole organization. Project managers see **Connect MCP** and **Create your first project**. Linguists and customers have no **Start** page.

Under the title, owners and admins read **Setup guide for owners and admins**. **See the setup guide for project managers** shows what a new project manager gets, and **Back to the guide for owners and admins** returns. A platform admin who opens your organization sees the page as well. In both cases the buttons do not work: it is only to look at.

## Your first project

**Ask the assistant** puts a ready message in the chat and switches the chat to **Allow write**, so the assistant can create the project. Read it, attach your files if you have them, and send it. The assistant asks for the project name and the languages, then creates the project. The chat stays on **Allow write** until you change it. The button stays after your first project: use it again for the next one. The assistant then uses the parts that are already there.

The project depends on whether AI can translate:

- **With a key for translation, or the credit when you have no such key** — AI translates each file on upload. Then one Hybrid step checks the translation and fixes it with AI (QE + APE), and a person finishes it. On a server without that AI review step, people translate and review what AI translated, and the step says so. For an owner or admin, the message asks the assistant to create the template **<your name> · AI translation** with the parts it needs first, then the project. Project managers cannot create AI engines, so OpenLoc makes the template **AI translation** for them when they click the button; from then on, every message uses that template. You can use the template for other projects and change it like any other.
- **Without** — the **Default** workflow: people translate, then review. The step tells you how to get AI translation.

While the assistant is off, the step has **New project** instead, which opens the [New project](/docs/getting-started/first-project) page.

Engines that run on the credit move to your own key when you add your first key for translation, or for an Azure key, its first deployment. If the provider does not answer at that moment, OpenLoc tries again every 10 minutes.

## The bar on other pages

While a step is left, a blue bar at the top of every other page names your next step, for example "Your next step: connect MCP". Its **Start** link returns to the **Start** page. When a step's button sent you to another page, the bar names that step and marks the control to use there. The bar stays until every step is done or skipped. A test organization has the **Start** page but not the bar.
