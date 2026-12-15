---
title: "Dashboards"
summary: "Build dashboards of words, time, quality and MT usage, and ask the AI assistant for numbers."
order: 100
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-14
sources:
  - web/src/pages/DashboardsPage.tsx
  - web/src/pages/PinnedDashboardPage.tsx
  - web/src/pages/DashboardPage.tsx
  - web/src/pages/ChartPage.tsx
  - web/src/pages/SharedChartPage.tsx
  - web/src/components/charts/**
  - internal/analytics/**
  - internal/dashboard/**
  - internal/dashboarddefaults/**
  - internal/metrics/**
related:
  - concepts/analysis-bands
  - guides/ai-assistant
---

## Ask the assistant for numbers

The built-in AI assistant answers "how much" and "how many" questions across the whole organization: source volume, post-editing volume over time, translation activity by type (TM, MT, post-edit, human), MT engine usage, AI engine usage, AI token usage, auto-approved words, recorded post-editing time, post-editing effort, and QA issues. You can group by target language, user, project, customer, any other project label (such as Domain), MT engine, AI engine, workflow step, origin, status, and by day, week or month. Work done outside a workflow step, such as pre-translation, has an empty workflow step.

**Source volume** is everything that entered translation: each segment once per target language, on the day it was added, with its source words. Group it by origin to see how it was first filled (TM, MT, post-edit, file import, or nothing automatic), or by status to see where it stands now. **Post-editing volume** counts every segment a person confirmed, whether or not they changed the text, plus text somebody typed and left unconfirmed when their step was completed, credited to the person who typed it (see [a segment's history](/docs/guides/cat-editor#see-a-segments-history)). **Post-editing effort** measures rewriting only, so a confirm that changed nothing does not enter its average. **Post-editing time** is the time a segment was the active one in the editor, added up over every visit and recorded when someone confirms it with Ctrl+Enter; **Confirm** in the selection bar, **Approve all and complete** and draft saves record none. **Auto-approved** counts each segment once, on the day quality prediction approved it; group it by segment type to see whether the approved text came from MT, TM or a file import. **Words per hour** is source words divided by the hours of active editing; each segment's words count once, against all its editing time; a chart's **Unit** control does not change it, because it plots the rate. **Step turnaround** covers completed human and hybrid workflow steps, dated by completion: the average hours from the step becoming active to its completion, plus how many finished on time, late or with no deadline. AI and pre-translation steps are left out. The user is the step's assignee; work a [vendor organization](/docs/guides/customers-and-vendors) did shows under the vendor's name, never its people, on every chart grouped or filtered by user. Group source volume by **TM match** to split it into the bands 100%, 95-99%, 85-94%, 75-84%, 50-74%, Below 50% and No match, the same bands as the [project analysis](/docs/concepts/analysis-bands); only a segment filled from the TM has a band. Post-editing effort also shows an edit rate, the edit distance as a percent of source characters, and can be grouped by segment type. **QA issues** counts open findings; ignored ones are left out.

Open the assistant with the round button at the bottom right and ask, for example: "How many words did we process per month this year, by target language?" It queries the data and can draw the result as a chart in the chat. Every answer states how the measure is defined. See [AI assistant](/docs/guides/ai-assistant).

## Build a dashboard

A dashboard is a page of saved charts. The charts are live: each one re-runs its query when you open the page. Dashboards live on two tabs: **Organization dashboards**, which the whole organization sees, and **My dashboards**, which only you see. A third tab, **Pinned**, collects what you pin from either (see [Pin dashboards and charts](#pin-dashboards-and-charts)).

1. Open **Dashboards** in the left menu.
2. Click **New dashboard**, type a **Name** and click **Create**. Owners and admins also choose who sees it under **Visible to**. The new dashboard is empty and opens straight away.
3. Click **New chart** and pick a **Metric**. The **Title** fills in from it.
4. Choose a **Chart type** and what goes on the **X axis** (for a pie, **One slice per**). **Breakdown by** splits the chart into one series per value, for example one line per target language; it starts at **No breakdown**. Tick the **Units** to show and, under **Filters on this card**, any dropdowns the chart should carry itself. Every project label, the built-in Domain label and your own, is offered on every metric as a breakdown, a slice or bar category, and a filter dropdown, under the label's name.
5. Click **Create chart**.

Instead of the form, click **Ask the assistant** in the **New chart** dialog: the chat opens with a prompt for a chart this dashboard does not have yet, ready to edit and send. You can also ask the assistant directly, for example "Chart MT usage by engine and save it to a dashboard called Vendors". Switch it to **Allow write** mode when it asks: saving a chart is a change, so read-only mode cannot do it. A dashboard the assistant creates goes under **My dashboards** unless you ask for it to be shared.

Each dashboard card previews its first four charts. Open a dashboard by clicking its card. Each chart card shows its title; hover over the title to see what the chart counts, and click it to open the chart on its own page. When the dashboard has a **Date range** filter, it sets the period for every chart. Use the breadcrumb at the top (**Dashboards** › **Organization dashboards**, **My dashboards** or **Pinned**) to go back. A chart with no data shows **No data in this period yet.**; a chart whose definition is no longer valid shows an error in its card instead of breaking the page.

A chart with several series or slices, and any chart with a **Breakdown by**, shows a legend under it. Click an entry to show only that series or slice; the others stay in the legend, greyed out and struck through. Click more entries to add them, or a shown one to take it out. Taking out the last one shows everything again. Reloading the page shows everything again. The biggest entry comes first, and a pie shows its seven biggest slices and one "Other" for the rest. Hover over an entry to highlight it in the chart and see its number in a tooltip: a slice's value, or a series' total for the period, with its unit and its share of what is shown. Averages, such as post-editing effort, show no total. Hovering the chart itself highlights the band, bar or slice under the pointer the same way. The chart's tooltip lists every series, or every slice of a pie with its share in percent of the slices still shown, sets the one under the pointer in bold, and ends with their total when they add up. This works the same on a chart's own page, on a shared chart link and in the AI assistant.

## Change a dashboard or a chart

You can change your own dashboards under **My dashboards** and the charts on them. On the **Organization dashboards** tab, owners and admins can. On a dashboard you cannot change, **New chart** does not appear.

- **Rename a dashboard or pick its filters.** Click the pencil next to the dashboard's name and choose **Rename**, or tick an entry under **Filters** to add that dropdown to the dashboard's filter row. Unticking one asks first: the dropdown goes away and the charts stay fixed at the value it had.
- **Edit a chart.** Hover over the chart card and click the pencil. The same form opens with the chart's choices in place; change them and click **Save chart**.
- **Reorder.** Drag a dashboard card, or a chart card, by the grip at its top edge. With the keyboard: Space, the arrow keys, then Space.
- **Move or copy a dashboard.** Hover over its card and click the folder icon: **Move to Organization dashboards** / **Move to My dashboards**, or **Copy to Organization dashboards** / **Copy to My dashboards**. Anyone who can see a shared dashboard can copy it into **My dashboards**.
- **Move or copy a chart.** Hover over the chart card, click the folder icon, and pick a dashboard under **Move to** or **Copy to**. Copying needs only the right to change the dashboard it goes to, so you can copy a shared chart into your own dashboard. If that dashboard's own filters would take over a filter the chart has, you are asked before it moves.

## Pin dashboards and charts

Pinning builds a personal view of the dashboards and charts you check most. Pins are yours alone.

- **Pin.** Click the pin before the name of a dashboard or chart, on its card or its own page. It fills once pinned. Pinning a dashboard pins all its charts, including ones added later. Pinning one chart adds it to a pinned dashboard with the same name as the chart's dashboard, created if missing. Unpinning one chart leaves the dashboard's other charts pinned, and the dashboard's own pin then shows as unpinned.
- **Open Pinned.** **Pinned** is the last tab on **Dashboards**, greyed out while nothing is pinned. **Dashboards** opens on **Pinned** when you have pins, otherwise on **Organization dashboards**. Clicking a pinned dashboard stays in **Pinned**.
- **Arrange it.** In **Pinned** you can drag pinned dashboards and charts to reorder them, move a chart to another pinned dashboard, rename a pinned dashboard, and add or remove its filters. Removing a filter there does not freeze a value. None of this changes the original dashboards, and nothing is created in **Pinned**: there is no **New dashboard** or **New chart**, and chart titles are not editable.
- **Open the original.** Opening a chart shows its original chart page. Edits there change the original chart, if you may edit it.

A chart you can no longer see leaves **Pinned**.

## Download or share a chart

The download icon on a chart card, and on a chart's own page, saves the chart as a spreadsheet, with the rows the chart shows under the current filters.

On a chart's own page, the share icon hands the chart to someone else:

- If you can change the chart, it creates a link. Anyone signed in to your organization can open it, even if they cannot normally see the dashboard it lives on, and the link keeps the filters you had selected. **Stop sharing** in the same dialog turns the link off.
- Otherwise it copies the address of the page, which opens for people who can already see the chart.

A shared link opens the chart on a page of its own, with its **Date range**, **Unit** and **Granularity** filters and the download icon.

## Reset the organization dashboards

Owners and admins can replace the **Organization dashboards** tab with the built-in dashboards: **Volume**, **Productivity**, **Leverage** and **AI**. **Productivity** puts your people side by side, one bar per person on each chart: words per hour, post-editing volume and time, edit distance and edit rate, step turnaround, and steps on time and late. Below them, the same work by target language, workflow step and segment type: words per hour by target language, step turnaround by workflow step, and edit rate by segment type and by target language. Pick a person with its filter. A new organization starts with this set. On that tab, click the reset icon at the end of the tab row, then **Delete and reset**. The dialog says how many people would lose pinned charts. This deletes every organization dashboard, including ones your team created, and share links to charts on them stop working. Dashboards under **My dashboards** are not affected. When the tab is empty, owners and admins see **Add the standard dashboards**, which opens the same dialog. Other members see that an owner or admin adds them. In a [vendor organization](#dashboards-in-a-vendor-organization), the reset installs only **Productivity**.

## Dashboards in a vendor organization

A [vendor organization](/docs/guides/customers-and-vendors#work-as-a-vendor) has **Dashboards** too, over its own work in its client's projects. Charts name the vendor's own people. A vendor organization starts with one dashboard, **Productivity**, with the same charts as a client's.

The chart builder offers only the measures about people's work: post-editing volume, post-editing time, words per hour, post-editing effort and step turnaround. You can group and filter by person, language, project, workflow step and segment type. There is no customer or project label, because those belong to the client. **Ask the assistant** works too, on the vendor organization's own AI key, if the client allows the assistant for it. The client sees the vendor as one organization on its own charts.

## Delete a dashboard or a chart

Hover over the dashboard card (or the chart card), click the trash icon that appears, and confirm. You can delete your own dashboards under **My dashboards** and the charts on them. On the **Organization dashboards** tab, only owners and admins can delete. Deleting a dashboard removes all its charts. There is no undo, but you can rebuild a chart with **New chart** or by asking the assistant.
