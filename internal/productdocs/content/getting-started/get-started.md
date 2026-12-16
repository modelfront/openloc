---
title: "Start"
summary: "The first-setup steps of a new organization: the AI assistant, MCP, the Store and integrations, then the first project."
order: 15
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-16
sources:
  - web/src/pages/GetStartedPage.tsx
  - web/src/components/get-started/**
  - web/src/lib/get-started.ts
  - internal/getstarted/**
related:
  - getting-started/welcome
  - guides/ai-assistant
  - guides/integrations
---
While a step or the first project is left, owners and admins open on the **Start** page; project managers open on **Projects** and reach it from the bar. **Start** in the account menu always opens the page, also when every step is finished. Each first-setup step has its own card, and one is open at a time:

- **Set up the AI assistant** — **Add a key** takes you to **Integrations** to add your own AI key, or **Turn on** turns on the trial AI credit (shown only where your server offers it; the title names your organization's limit, for example **Use the US$10 trial AI credit**; see [AI assistant](/docs/guides/ai-assistant)). With a key added, the credit stays on offer under the finished step until you turn it on. This step cannot be skipped: the next steps open once the assistant has a key or the credit. It stays finished after your trial ends. A test organization has no trial AI credit and needs a key of its own.
- **Connect MCP** — optional. **Set up MCP** lets you use OpenLoc from your own AI tools; the step is finished while you have an AI tool under **Connections** on **MCP settings**. **Skip for now** skips it for you alone. Once your organization has a project and the other steps are finished, it counts as skipped.
- **Connect to the Store** — only on your own server, and only for the server's admin. **Connect to the Store** signs you in and asks you to accept the Store's terms; integrations from the Store do not work until you do. **Skip for now** moves on.
- **Install integrations** — **Open Integrations** takes you there and marks the list: **Add** the integrations you need, then open one to add its key or connect it. **Nothing to install** skips the step.

A finished step has a check after its name, and a skipped one says **Skipped**. Click it to open the same choices again, with what is done marked, such as **Added** beside **Manage keys**. A skipped step opens too, so you can still do it.

A step finishes by itself when its work is done. A skipped **Connect to the Store** or **Install integrations** is remembered for the whole organization. Project managers see only **Connect MCP**, and a note while the assistant waits for an admin's key. Linguists and customers have no **Start** page.

## Your first project

When every step is done or skipped and your organization has no project yet, a last card says **You're set. Create your first project.** **Ask the assistant** opens the AI assistant with the question **What do I need to create my first project?** typed in, ready to send. After that click, or once your organization has a project (a draft does not count), this card goes away; the finished steps stay on the page.

## The bar on other pages

While a step is left, a blue bar at the top of every other page names your next step, for example "Your next step: connect MCP". Its **Start** link returns to the **Start** page. When a step's button sent you to another page, the bar names that step and marks the control to use there. The bar stays until every step is done or skipped. A test organization has the **Start** page but not the bar.
