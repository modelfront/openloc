# Roadmap

Updated: 2026-12-23

This page shows what we work on now and what comes next. It is not a commitment: there are no dates, and the order can change. We build first what our Early Access Program participants need most.

What connects today: AI assistants over MCP (Claude, ChatGPT, Claude Code, Codex, Copilot Studio), the customer API, OpenAI, Azure, Claude, Gemini and Langdock for AI steps, DeepL and Google Translate for machine translation, and Google and Microsoft sign-in. The OpenLoc Integration Store adds more, such as ModelFront and content connectors for GitHub, Zendesk, Contentful, Figma, HubSpot and Salesforce Knowledge. The connectors listed below are not available yet.

## Features

Each line carries the area it belongs to.

- `editor` Progress per job and workflow step: approved, edited and remaining words, with a CSV download
- `editor` More segment filters and sort orders, such as segments with tags
- `editor` Create a view from the open file with the current filter
- `editor` Select a range of segments with Shift-click
- `editor` Ignore several QA findings at once
- `projects` Select several projects and change them in one go
- `projects` Upload a plain zip and add every supported file in it
- `projects` Save a project as a template from its page
- `files` Choose the segmentation profile per file
- `files` Reference files on a project
- `files` Match segments by string ID
- `files` PowerPoint: chart text and slide masters
- `files` Markdown: formatting and links protected as tags
- `files` Bilingual Excel: pick the target column when you add the file
- `files` Download the translation of a PDF as a Word document
- `files` Several file configurations with the same custom file ending
- `memory` Select, label and filter translation memory entries, and delete several at once
- `memory` Import a TMX from the New project page
- `memory` Save pending entries to the memory before the project is complete
- `terminology` Term base matches for plural and other inflected forms
- `terminology` Import memoQ term base exports
- `workflow` Workflow steps that do not block the next one
- `workflow` Default assignee per workflow step and target language
- `analytics` Full analysis breakdown by segments, words and characters, with totals
- `analytics` Projects delivered on time versus overdue
- `analytics` Linguist quality from reviewer edits
- `analytics` Dashboards in Power BI, Tableau, Looker and Snowflake
- `ai` Copilot as an AI provider
- `ai` Estimated token use and cost of AI steps
- `ai` OpenLoc apps in the Claude, ChatGPT and Copilot app directories
- `ai` AI steps see more context: developer notes, file and project details, more memory matches
- `platform` An access role for people in your organization outside the localization team
- `platform` SAML single sign-on
- `platform` Custom roles and permissions
- `platform` Webhooks for job and project events
- `platform` See which projects an integration created, and open the integration from its projects
- `platform` The OpenLoc interface in more languages
- `connector` Adobe Experience Manager, Sitecore, Iterable and SharePoint
- `connector` Contentstack, Drupal, WordPress and Confluence
- `connector` ServiceNow
- `connector` Paligo
- `connector` GitLab
- `connector` Adobe Commerce and Adobe Marketo Engage
- `connector` Jira and Slack
- `connector` More: Sanity, OpenText, Document360, Intercom, Freshdesk, Tridion, IXIA CCMS, Bitbucket, Salesforce Marketing Cloud, Akeneo, Plytix, n8n, Adobe Workfront, monday.com, MultiTerm, Quickterm, TermWeb, Trados Studio
- …

The list grows as we go. Items are added as teams ask for them and move up as we start on them.

## Bugs

The ones worth knowing about before you plan around them. Each is real, reproducible and on our list.

- `terminology` Term base matching misses plural forms, such as "devices" for "device".
- `editor` Track changes marks nothing in a segment with bold, italic, superscript or subscript text.
- `workflow` The Read box on a term base assignment has no effect.
- `workflow` Project history and deadline reminder emails show deadlines in UTC or server time, not in your time zone.
- `editor` The QA number check flags tag ids as added numbers.

This is not the full list. Found another one? Report it from inside the app, or open an issue here.

Something missing? Open an issue or get in touch: https://openloc.com/contact/
