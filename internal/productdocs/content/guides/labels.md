---
title: "Labels"
summary: "Classify projects with labels such as Customer and Domain, choose the values each label allows, and filter projects by them."
order: 45
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-11
sources:
  - web/src/pages/LabelsPage.tsx
  - web/src/components/label/**
  - web/src/components/customer/**
  - web/src/components/project/ProjectFilterBar.tsx
  - internal/label/**
related:
  - guides/projects-and-files
  - guides/templates
  - guides/analytics
  - guides/translation-memory
  - reference/roles-and-permissions
---
A **label** classifies a project: **Customer** (the company you translate for), **Domain** (the subject matter), and any others your organization adds.

## Who can do what

| Action | Owner | Admin | Project manager |
| --- | --- | --- | --- |
| Create labels, add values, and choose a project's labels | ✓ | ✓ | ✓ |
| Delete a value, or a whole label | ✓ | ✓ | — |

Linguists cannot open **Labels**. See [Roles and permissions](/docs/reference/roles-and-permissions).

## Create a label

1. Open **Labels** in the left menu.
2. Click **Add label**, type a name (up to 200 characters) and click **Add**.

**Customer** and **Domain** are there from the start. They work like any label you add, except that they cannot be deleted — they sit at the top of the list with no bin.

Every label, including **Customer** and **Domain**, can group a chart and be a dashboard filter. A label you create or delete appears in or leaves the chart builder's list at once. See [Dashboards](/docs/guides/analytics#build-a-dashboard).

Owners and admins can also reach the same list from **Manage labels** on the **New project** form, without leaving the form.

## Add the values a label allows

A label is a fixed set of choices, and a project picks one of them.

On the **Labels** page, click the label's values field, type the value and choose **Add "…"**. The panel stays open, so several values can be added in a run.

A name — the label's or a value's — cannot be changed once it exists. Projects already carry it, so renaming would quietly rewrite what they were classified as. Add the spelling you want, move the projects to it, then delete the old one.

## Delete a value or a label (owner or admin)

Untick a value to delete it. A value no project uses goes at once. A value marked **In use** asks first: **Delete value?** names how many projects carry it, and **Delete** removes it from those projects and from any template that presets it.

The bin deletes a whole label, and its values with it, after you confirm. It stays greyed out while any of the label's values is in use; hovering it names those values and how many projects use each. Delete those values or change the projects first.

## Put a label on a project

- **New project:** **Customer** and **Domain** are always on the form. **Add labels** puts another one there.
- **Existing project:** the same fields sit at the top of the project page. The change is recorded in the project's **History** tab.
- **Template:** a template presets labels, and a project started from it begins with them.

Every label is optional. An archived project is read-only, so its labels cannot be changed until it is unarchived. Translation memories carry a customer of their own, which makes the right memory easy to find when setting up a project.

## Filter projects by customer

On the **Projects** page, click the filter icon at the end of the filter bar, pick **Customer**, then pick a value; the customer then shows as a chip on the bar. The **Projects** list shows each project's customer in its row. Filters are part of the page address, so a filtered view can be bookmarked.
