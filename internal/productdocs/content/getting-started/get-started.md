---
title: "Get started"
summary: "The first-setup steps of a new organization: the AI assistant, the Store and integrations, then the first project."
order: 15
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-15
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
While a step or the first project is left and you did not hide the page, owners and admins open on the **Get started** page; project managers open on **Projects** and reach it from the bar. It lists the first-setup steps and opens one at a time, showing **Step N of M**:

1. **Set up the AI assistant** — **Add a key** takes you to **Integrations** to add your own AI key, or **Turn on** on the trial AI credit option (shown only where your server offers it; the title names your organization's limit, for example **Use the US$10 trial AI credit**) ticks the step as **Trial AI credit** (see [AI assistant](/docs/guides/ai-assistant)). **Connect MCP** (**Set up MCP**) lets you use OpenLoc from your own AI tools; it shows **Connected** while you have an AI tool under **Connections** on **MCP settings**. This step cannot be skipped: the next steps open once the assistant has a key or the credit. It stays ticked after your trial ends. A test organization has no trial AI credit and needs a key of its own.
2. **Connect to the Store** — only on your own server, and only for the server's admin. **Connect to the Store** signs you in and asks you to accept the Store's terms; integrations from the Store do not work until you do. **Skip for now** moves on.
3. **Install integrations** — **Open Integrations** takes you there and marks the list: **Add** the integrations you need, then open one to add its key or connect it. **Nothing to install** skips the step.

A step ticks by itself when its work is done, and a skipped step is remembered for the whole organization. Project managers see only the MCP step, which **Skip for now** skips for them alone, and a note while the assistant waits for an admin's key. Linguists and customers have no **Get started** page.

## Your first project

When every step is done or skipped and your organization has no project yet, the page says **You're set. Create your first project.** **Ask the assistant** opens the AI assistant with the question **What do I need to create my first project?** typed in, ready to send. After that click, or once your organization has a project (a draft does not count), the page and its account menu item go away.

## The bar on other pages

While a step is left, a blue bar at the top of every other page names the open step, for example **Get started · Step 2 of 3: connect to the Store**. **Back to setup** returns to the **Get started** page. When a step's button sent you to another page, the bar names that step and marks the control to use there. The bar stays until every step is done or skipped.

## Hide

**Hide** on the page is for you alone: you then open on **Projects**. The bar stays, and **Back to setup** or **Get started** in the account menu opens the page again.
