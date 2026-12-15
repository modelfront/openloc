---
title: "Glossary"
summary: "Short definitions of the words OpenLoc uses: job, band, context match, origin and more."
order: 60
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-04
sources:
  - docs/architecture.md
  - internal/mtrouter/**
  - internal/mtengine/**
  - internal/airouter/**
  - web/src/lib/segment-status.ts
  - web/src/components/SegmentRow.shared.tsx
  - internal/placeable/**
  - web/src/components/ai/APITokensSection.tsx
  - web/src/components/ai/vendor-catalog.ts
related:
  - getting-started/welcome
  - reference/segment-statuses
  - concepts/tm-matching
  - concepts/analysis-bands
---
| Term | Meaning |
|---|---|
| **Access key** | A secret key you create on the **API** page in the left navigation so a tool that cannot sign in can act as you. See [MCP settings](/docs/guides/mcp). |
| **AI router** | What a Hybrid or AI workflow step points at. It maps target languages to the AI engines that check them, with an optional default engine for the rest. See [AI](/docs/guides/ai-engines-and-prompts). |
| **Automatic post-editing (APE)** | A check that goes one step past judging a translation and proposes a corrected version. Any AI engine whose output is APE or QE+APE can do it. Fixed segments show the **APE** chip. |
| **Band** | A group in the analysis: Repetitions, 101%, 100%, a fuzzy band (85–99% and 65–84% unless your organization or project sets others) or New. It says how close the best memory match is. |
| **Bilingual file** | A file with both source and target text, such as an XLIFF or a two-column Excel sheet. Its target text is imported with the TM match or MT origin the file records, else the **File** origin; an XLIFF also brings each target's status ([how](/docs/reference/file-formats#status-in-a-bilingual-xliff)). |
| **Customer** | The client you translate for. A built-in label, so a project carries it as one of its labels. See [Labels](/docs/guides/labels). |
| **Dashboard** | A page of saved charts you build with **New chart** or by asking the AI assistant. See [Dashboards](/docs/guides/analytics). |
| **Deadline** | The due date of a workflow step on a job. New files inherit the step's default. |
| **File** | A document you upload to a project. It becomes one job per target language. See [Projects](/docs/guides/projects-and-files). |
| **Forbidden term** | A translation marked **Forbidden** in a term base. The editor warns when it appears and QA reports it. |
| **Internal match** | A segment already confirmed in the files open in the editor (in the file itself, when one file is open) whose source is like the current one, shown in the **Internal matches** section of the Resources panel. Its percent is scored like a TM match. Clicking it inserts its translation. See [CAT editor](/docs/guides/cat-editor). |
| **Job** | One file in one target language, with a workflow, assignees, a deadline and a progress bar. |
| **Label** | A named set of choices a project is classified by — **Customer** and **Domain** come built in, and an organization adds its own. A project takes at most one value per label. See [Labels](/docs/guides/labels). |
| **Locale (language variant)** | A language plus a region, such as `pt-BR`. A match from another variant is filled in but not confirmed. |
| **Machine translation (MT)** | Translation produced by software. Filled segments show the **MT** chip. See [MT](/docs/guides/machine-translation). |
| **Match** | A memory entry similar to the segment. **Exact** (100%): identical source text. **Context** (101%): the neighbours match too. **Fuzzy** (below 100%): similar; the number is the similarity after penalties. See [TM matching](/docs/concepts/tm-matching). |
| **MCP** | A standard that lets AI assistants such as Claude use your TMS as a tool. See [MCP settings](/docs/guides/mcp). |
| **MT engine** | A machine translation setup you build on the **Engines** tab of the **MT** page: a name, a provider, one key from the provider's page on **Integrations** and that provider's options. The same key can back several engines that translate differently. An MT router picks the engine for each target language. |
| **MT router** | What a project points at for machine translation. It maps target languages to MT engines, with an optional default engine for the rest. See [MT](/docs/guides/machine-translation). |
| **Organization** | Your company or team. Projects, memories, terms, members and settings belong to one organization. |
| **Origin** | Where a segment's text came from when no person typed it: TM, MT, APE or File. Shown as a chip in the **Match** column. A TM or MT fill a person has since changed keeps its chip as an outline, with "edited since" in the tooltip. |
| **Placeable** | A piece of the source that belongs in the translation unchanged: a number, date, time, measurement, amount, web or email address, software variable such as `{0}`, or product code. The editor underlines placeables with a dotted line in the source, and **F8** inserts the next missing tag or placeable. A memory match that differs from the segment only in placeables or terms arrives with the segment's values ([Placeables in a match](/docs/concepts/tm-matching#placeables-in-a-match)). See [Insert placeables](/docs/guides/cat-editor#insert-placeables). |
| **Pre-translation** | The automatic fill of a job: memory first, then machine translation. Runs on upload or with **Apply TM** and **Apply MT**. |
| **QA check** | One automatic test on a segment, for example **Empty target** or **Terminology**. See [QA profiles](/docs/guides/quality-assurance). |
| **QA profile** | A named set of QA checks with a severity for each. A project or template uses one profile. |
| **Quality estimation (QE)** | A check that decides whether a translation is good enough to approve without a person reading it. Any AI engine whose output is QE or QE+APE can do it, from any connected provider that reviews translations. Good segments become **Auto-approved**. See [Quality estimation](/docs/concepts/quality-estimation). |
| **Repetition** | A source text that appears more than once in a file, or across the files open together in the editor. Confirming the first copies the translation to the others. |
| **Roles** | **Owner**, **Admin**, **Project manager** and **Linguist**. Owners and admins run the organization, project managers run projects, linguists work on assigned tasks. See [Roles and permissions](/docs/reference/roles-and-permissions). |
| **Split and join** | **Split** cuts a segment in two at the cursor; **Join** puts the pieces of a split, neighbouring sentences of one paragraph, or (in Word and PDF files) neighbouring paragraphs, back into one row. Either changes only the job you make it in, never the same file in another language. The pieces of a split are numbered 3, 3.1 and so on. See [CAT editor](/docs/guides/cat-editor#split-and-join-segments). |
| **Status** | How far a segment is: **Untranslated**, **Pretranslated**, **Draft**, **Auto-approved** or **Approved**. A person approves with Ctrl+Enter (Cmd+Enter on Mac); an exact memory match is approved for you. See [Segment statuses](/docs/reference/segment-statuses). |
| **Task** | One workflow step on one job, as seen by the person assigned to it. The **Tasks** page lists yours. |
| **TBX** | The exchange format for terminology. Term bases import from and export to it. See [Terminology](/docs/guides/terminology#import-and-export). |
| **Term** | One word or phrase in one language inside a concept. It is **Approved**, **Forbidden** or **Pending**. |
| **TM profile** | A saved set of memory assignments that several projects follow. See [Translation memories](/docs/guides/translation-memory#share-a-setup-with-tm-profiles). |
| **Vendor** | An agency or translator that works for your organization through its own linked vendor organization, with its own admin, project managers and linguists. See [Organization](/docs/guides/customers-and-vendors#invite-a-vendor-owner-or-admin). |
| **Workflow and workflow step** | The ordered steps a job goes through, for example Translation then Review. **Complete step** moves the job on. See [Workflows](/docs/guides/workflows-and-tasks). |
| **XLIFF** | The exchange format for bilingual files. You can upload it, download any job as one, and bring an edited copy back with **Update from file**. See [Supported file formats](/docs/reference/file-formats). |
