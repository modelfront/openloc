---
title: "Start"
summary: "The first-setup steps of a new organization: the Store, AI, MCP, the first project, the team and integrations."
order: 15
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-23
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
- **Set up AI** — for the whole team: project managers use what you set up here. This step cannot be skipped. It is finished, and the next step opens, once the assistant has a working key or the credit, and translation has a key or its credit or is skipped. It stays finished after your trial ends. When the provider rejects the assistant's key, the page says so, and the step opens again if you have no project yet. A test organization has no trial AI credit and needs keys of its own. Its choices:
  - **Add your AI key for the assistant** — for the chat in OpenLoc. It has no **Skip for now**. Where your server offers the trial AI credit, **No key? $10 free credit** follows **Add a key** (with your organization's limit; once a key is added, only **$10 free credit**). It opens the assistant's credit: what it is, where its AI model runs, and **Accept**, which turns it on and closes the dialog. While it is on, the line says **You added $10 free credit. Manage**, and once it is spent, **$10 free credit used up. Manage**. See [AI assistant](/docs/guides/ai-assistant#use-the-trial-ai-credit).
  - **Add your AI key for translation** — for AI translation in projects, and optional. **Skip for now** skips it for the whole organization, and its title then says **Skipped**; you can still add the key later. Where your server offers a credit for translation, it has its own **No key? $10 free credit** line and dialog (with its own limit): a second credit, turned on and used up apart from the assistant's. While a credit is on, its dialog says what is left of it, and **Turn off** turns it off and closes the dialog. When the credit for translation is used up, its line says **$10 free credit used up** and the page says AI cannot translate. Once a key of your own for translation works, that key translates, not the credit. The two keys are added apart, also when they are the same key. An Azure key can translate once its connection lists a deployment. A key its provider rejected cannot, and the page says so. If your projects already translate on the credit, they go on with it until your key works; the page says that too.

  Each of the two has a check after its title while it works, on a key or on its credit.

  While **Connect to the Store** is still to do, or no later step is left, the assistant alone finishes the step. It then starts open while translation has no key, no credit and no skip. It also starts open while something you set up does not work, and the page says what does not work. You can close it.
- **Connect MCP** — optional. You can also use OpenLoc from your own AI tools outside of OpenLoc. **Set up MCP** starts it; the step is finished while you have an AI tool under **Connections** on **MCP settings**. **Skip for now** skips it for you alone. Once your organization has a project and the other steps are finished, it counts as skipped.
- **Create your first project** — see [below](#your-first-project). While the assistant works, it is finished by a project that the assistant, or your own AI tool over MCP, creates, or by one older than the assistant: made before its first key was added or its credit was last turned on, whichever came first. While the assistant is off, any project finishes it, and it stays finished. A draft does not count. Owners and admins can **Skip for now**. A project manager's step also ends when an owner or admin has skipped it and your organization has a project.
- **Invite your team members** — optional. **Invite your team** opens **Organization** → **People** and marks the button that adds a member. The step is finished once someone is invited or your team has a second member. **Skip for now** moves on.
- **Install integrations** — optional. **Open Integrations** takes you there and marks the list: **Add** the integrations you need, then open one to add its key or connect it. **Skip for now** moves on. An AI key belongs to **Set up AI** and does not finish this step.

A finished step has a check after its name, and a skipped one says **Skipped**. Click it, or the arrow at its right end, to open or close the same choices, with what is done marked, such as **Connected**. A skipped step opens too, so you can still do it; it has no second **Skip for now**. Only the step to do now has a main button in the primary colour.

A step finishes by itself when its work is done. A skipped **Connect to the Store**, **Add your AI key for translation**, **Create your first project**, **Invite your team members** or **Install integrations** is remembered for the whole organization. Project managers see **Connect MCP** and **Create your first project**. Linguists and customers have no **Start** page.

Under the title, owners and admins read **Setup guide for owners and admins**. **See the setup guide for project managers** shows what a new project manager gets, and **Back to the guide for owners and admins** returns. A platform admin who opens your organization sees the page as well. In both cases the buttons do not work: it is only to look at.

## Your first project

**Ask the assistant** puts a ready message in the chat and switches the chat to **Allow write**, so the assistant can create the project. Read it, attach your files if you have them, and send it. The assistant asks for the project name and the languages, then creates the project. The chat stays on **Allow write** until you change it. The button stays after your first project: use it again for the next one. The assistant then uses the parts that are already there.

The project depends on whether AI can translate:

- **With a key for translation, or the credit when you have no such key** — AI translates each file on upload. Then one Hybrid step checks the translation and fixes it with AI (QE + APE), and a person finishes it. On a server without that AI review step, people translate and review what AI translated, and the step says so. If your organization has no AI engine yet, OpenLoc makes the template **AI translation**, with the parts it needs, as soon as you turn on the credit for translation or add your first key for translation (for an Azure key, its first deployment). The message then asks the assistant to create the project from that template. Without that template, an owner's or admin's message asks the assistant to create **<your name> · AI translation** and its parts first; for a project manager, who cannot create AI engines, OpenLoc makes **AI translation** when they click the button. You can use the template for other projects and change it like any other.
- **Without** — the **Default** workflow: people translate, then review. The step tells you how to get AI translation.

While the assistant is off, the step has **New project** instead, which opens the [New project](/docs/getting-started/first-project) page.

Engines that run on the credit move to your own key when you add your first key for translation, or for an Azure key, its first deployment. If the provider does not answer when you add a key, OpenLoc tries again every 10 minutes, to move the engines and to make **AI translation**.

## The bar on other pages

While a step is left, a blue bar at the top of every other page names your next step, for example "Your next step: connect MCP". Its **Start** link returns to the **Start** page. When a step's button sent you to another page, the bar names that step and marks the control to use there. The bar stays until every step is done or skipped. A test organization has the **Start** page but not the bar.
