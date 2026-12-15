---
title: "How TM matching works"
summary: "Context matches, exact matches, fuzzy bands, penalties and the lookup order of several memories."
order: 20
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-09
sources:
  - internal/settings/tm_lookup_order.go
  - internal/translationmemory/**
  - internal/tmprofile/**
  - internal/strdist/**
  - internal/pipeline/translate.go
  - internal/pipeline/tm_write.go
  - internal/pipeline/tmwrite.go
  - web/src/components/tm/TMEntryFilters.tsx
  - web/src/components/tm/TMEntryProjectCell.tsx
  - web/src/components/settings/TMScoringFields.tsx
  - web/src/lib/tm-diff.ts
  - internal/placeable/**
  - web/src/lib/tm-penalties.ts
  - web/src/components/EditorSidebarTMMatchCard.tsx
  - web/src/components/project/TMAssignmentSection.tsx
limitations:
  - android-tm-generations
related:
  - guides/translation-memory
  - concepts/analysis-bands
  - concepts/how-a-translation-flows
  - reference/segment-statuses
screenshots:
  - tm-assignments.png
---
When a project is pre-translated, and again while a linguist works in the editor, every segment is looked up in the project's memories and comes back with a percentage.

## Three kinds of match

**Exact match (100%).** The source text of the segment is identical, character for character, to a stored entry, and nothing else counts against it (see penalties below). The stored translation is filled in. Whether the segment also becomes **Approved** on its own, or **Approved** and locked, depends on the **Scope** of the job's current workflow step ([Scope of a step](#scope-of-a-step)). No editor is recorded for an approval; the segment's history shows a TM event instead of a name.

**Context match (101%).** An exact match where the surrounding text also matches. When a human confirms a segment, the memory remembers the sentence before it and the sentence after it. If a later document has the same sentence with the same neighbours, the match is shown as 101%. This matters for short sentences such as "Open" where the right translation depends on where the sentence sits. A 101% match behaves like a 100% match, but the step's Scope treats it as its own type, **ICE**.

Both neighbours have to match — one is not enough. For the first and last segment of a document, the missing neighbour counts as a match, so they can reach 101% too. The neighbours are the rows of the job as they are now: when a segment is split or joined in the editor, the pieces of a split are each other's neighbours.

Entries imported from a TMX, XLIFF, Excel or CSV file carry no context, so they can only reach 100%. A memory remembers only the most recent context for each sentence.

**Fuzzy match (below 100%).** The comparison is exact: capital letters, spaces and punctuation all count as differences, and the result is rounded to a whole percent. A fuzzy match is filled in for the linguist to fix, but it is never approved automatically — it stays at **Pretranslated**. In the editor, the sidebar highlights what differs between the hit and the segment, in both directions — see [CAT editor](/docs/guides/cat-editor).

Fuzzy candidates come from a search copy of each memory, which follows every change within seconds: see [When new entries become searchable](/docs/guides/translation-memory#when-new-entries-become-searchable).

## Placeables in a match

When a match's source differs from the segment's only in [placeables](/docs/guides/cat-editor#insert-placeables) (numbers, dates, amounts, web and email addresses, variables, codes) or in [terms](/docs/guides/terminology) from the project's term bases, the segment's values are put into the match's target. A term is replaced with the approved translation of the segment's term. This happens in pre-translation, in Apply TM, and when a linguist inserts a match from the editor's Resources panel by click or Ctrl/Cmd+1..5. The match keeps its percentage and is not approved. Its card shows a grey **Placeables updated** chip, and the segment's **Match** percentage shows a wand icon.

Nothing is changed when the sources differ anywhere else. Each value is fixed on its own: one is left as the match has it when it, or the old term's translation, does not appear exactly once in the target, and the others are still fixed. A term is also left as it is when the segment's term has no approved translation, or more than one. A source term marked forbidden counts as ordinary text.

## The fuzzy match threshold

Matches below the threshold are not offered at all. The default is **75%**. You change it in project settings, under Translation memory: the field is **Fuzzy match threshold**. Set it to 100% to accept exact matches only. Templates carry the same setting, so new projects start with your preferred value.

![The match scoring fields and the numbered list of translation memories in project settings](assets/tm-assignments.png)

## Penalties

A penalty is a number of points taken off a match. Penalties add up, and they change two things at once: the percentage you see, and whether the match may be approved automatically. Any match that loses even one point is filled in for review, never approved or locked. This is deliberate: a penalty means something about the match is not fully trusted. Only a clean match can be approved or locked without a human — no penalty, same language on both sides, identical text.

| Penalty | When it applies | Default | Where to change |
|---|---|---|---|
| Language-variant mismatch | The entry is in a different region of the same language, for example a Brazilian Portuguese entry on a European Portuguese project. Charged once for the source side and once for the target side. | 1% per side | Translation memory, **Language-variant mismatch penalty** |
| Near-exact | The stored sentence differs only in punctuation, capital letters or spacing, like "Hello." for "Hello". | 1% | Translation memory, **Near-exact penalty** |
| Per-memory | Every match from one specific memory, for example a client-supplied or legacy memory you trust less. | 0% | The **Penalty** column on that memory's row |
| Reversed memory | Every match from a memory used in the reverse language pair, for example an English→Italian memory on an Italian→English project. See [Memories in the reverse language pair](#memories-in-the-reverse-language-pair). | 5% | Translation memory, **Reversed TM penalty** |

A near-exact match starts from 100 and loses the penalty, so "Hello." against "Hello" reads 99%, not the 83% that plain character similarity would give. Three kinds of difference count as near-exact: capital letters anywhere in the sentence, extra spaces anywhere in the sentence, and punctuation at the very start or end. Punctuation *inside* a sentence, such as a comma that changes the meaning, is a normal fuzzy match.

Setting a penalty to 0% tells the system that the difference does not matter — but the penalties behave differently here, and the difference matters:

- **Language-variant mismatch at 0%.** A Brazilian entry on a European project counts as a true exact match again and is approved automatically. Use this on purpose, not by accident.
- **Near-exact at 0%.** The match reads 100%, but the segment is still filled in for review. Only text that is identical, character for character, is ever approved without a person — "Hello." and "Hello" are not the same text, whatever the penalty says.
- **Reversed memory at 0%.** The match reads 100%, but it is still filled in for review. A translation does not always read back to its source, so a match from a reversed memory is never approved without a person.

In the editor, a match card that lost points shows its text match crossed out before its percentage and lists each deduction when you point at it — see [Use the sidebar](/docs/guides/cat-editor#use-the-sidebar).

## Scope of a step

Pre-translation reads the **Scope** of the job's current workflow step, set in the step library ([Define steps in the step library](/docs/guides/workflows-and-tasks#set-a-steps-scope)). A clean exact match is approved when its type, **ICE (101%)** or **100% TM**, is under **Approve** in that Scope, and approved and locked when it is under **Lock**. A type under neither is filled in for review. The first step of an existing workflow approves ICE (101%) and 100% TM, so nothing changes until someone edits a step's Scope. A match with a penalty, from a different region of the language or from a reversed memory is never approved or locked, whatever the Scope says. A 100% or 101% match that a bilingual file brought counts as **File import**, not as **100% TM** or **ICE**.

## Several memories

Each project has a numbered list of memories; the top row is the **Master**. The lookup goes down the list in order. A memory is used when its languages share a base language with the project's, so an `en` memory serves an `en-US` project and the other way round.

When more than one memory has a match, **TM lookup order** decides which one fills the segment. It sits under the list of memories and appears once the list has two or more:

- **By match percentage** (the default). Every memory is searched for an exact match first, so a lower memory only fills segments the memories above it did not match exactly. The segments still empty are then searched for a fuzzy match, and the first memory with a match above the threshold wins, even if a memory further down holds a higher percentage.
- **By TM order.** The first memory is searched for an exact and then a fuzzy match before the next memory is asked. A fuzzy match from a higher memory is kept even if a lower memory has an exact one.

Inside one memory, the best percentage wins. A penalty lowers the percentage, so a clean entry outranks an equally similar penalised one.

A memory's name opens that memory in a new tab. Each row has two checkboxes: **Read** means the memory is used for matches, **Write** means confirmed translations are saved into it.

![By match percentage: exact matches let every memory fill what the ones above it missed. For fuzzy matches the search stops at the first memory above the threshold, so a better percentage further down the list is never reached.](assets/tm-lookup-order.svg)

The **TM matches** list in the editor follows the same setting. By match percentage, it merges every Read memory and sorts by percentage, so its top hit is not always the one pre-translation filled in. By TM order, it lists the matches memory by memory in list order, best percentage first within each memory.

The list scores each hit as pre-translation does, a 101% context match included, and a hit inserted from it is recorded with the percentage its card shows. See [Origins and other marks](/docs/reference/segment-statuses#origins-and-other-marks).

## What is written back, and when

- **A person confirms a segment** (one, many at once, or lock), in any workflow step. It is saved to the write memories as a **Pending** entry linked to the project. On a job that is already completed, it is saved as a confirmed entry at once.
- **The job is completed.** Every **Approved** segment of the last step is saved as a confirmed entry, which every project can use, and the project's pending entry for the same sentence is removed.

Segments an AI step approved — the **Auto-approved** status — are never written, and neither is a fuzzy fill nobody touched. An **Approved** segment marked **Confirmed by assistant** is written only once a person confirms it ([why](/docs/guides/ai-assistant#segments-the-assistant-confirms)). A confirmation that comes from an uploaded bilingual file or an XLIFF re-import is also **Approved**, but it is written only once a person confirms it in OpenLoc, and so is a segment a step approved when it started ([step scope](/docs/guides/workflows-and-tasks#set-a-steps-scope)). A manager's [Save to TM](/docs/guides/translation-memory#save-to-tm-without-completing) is the exception: it writes those file confirmations and step approvals, and auto-approved segments too when the project allows it. See [Why auto-approved text never enters the translation memory](/docs/concepts/quality-estimation#why-auto-approved-text-never-enters-the-translation-memory).

One case follows from the status rather than from the rule: an exact match that pre-translation approved for you is **Approved**, so completing the job copies it into the write memories like any other approved segment. That does no harm — the text came out of a memory to begin with — but it does mean a write memory can gain entries nobody typed.

Each memory keeps one confirmed entry per source sentence **per language pair**, plus one pending entry per sentence in each project. Confirming the same sentence again replaces the stored translation; the old one is kept in the entry's history. Entries are stored with the project's own language codes. Each piece of a split segment, and each joined row, is looked up and saved as its own entry, because it has its own source text. An import follows the same rule by default: a unit with the same languages, source and inline tags as an entry in the memory, or as an earlier unit of the file, but another target is a conflict, and the import's conflict policy decides whether it replaces the target, is skipped, is added as a second entry, or waits for a person. A unit identical to an entry already there is always skipped. See [Import and export TMX](/docs/guides/translation-memory#import-and-export-tmx).

## Memories in the reverse language pair

A memory also serves a project in the reverse language pair: an English→Italian memory helps an Italian→English project. Its Italian side is compared with the segment, and its English side is the suggestion. Such a memory is offered when its source language is one of the project's target languages and the project's source language is one of its targets; a memory that serves the project in its own direction is always used that way.

A memory used in reverse is checked after every memory in the project's own direction, and the sequence lists it under them: it is a fallback, so its match never takes a segment that another memory would fill. It is also read only. Nothing confirmed in the project is ever saved to it, even with **Write** on: save the new pairs to a memory in the project's own direction. Its matches are marked **Reversed** in the editor and in concordance, are docked by the **Reversed TM penalty**, never score 101%, and are never approved automatically, also in pre-translation, where they are filled in for review. A memory can be used in reverse in a project only; a template or a TM profile has no languages of its own, so it offers every memory, and each project made from it decides the direction from its own languages.

## Pending entries

A pending entry is a translation confirmed in a project whose job is not complete yet. Only that project is offered it, so text a reviewer may still change does not reach other projects. Inside the project it works like any entry, in pre-translation (exact and fuzzy), the **TM matches** list and concordance, and an exact pending match is approved like a confirmed one. When pre-translation finds a pending and a confirmed entry for the same sentence, it takes the pending one: that is the project's latest decision. A grey **Pending** chip marks it on the match card, in concordance and in the TM browser. **Read** and **Write** still apply: a memory with only **Write** ticked gives no matches, pending or not.

When the project is completed, its remaining pending entries are deleted; for a large project this can take up to 15 minutes. Pending entries do not count towards a memory's entry total, and a TMX export leaves them out unless you choose them ([Import and export TMX](/docs/guides/translation-memory#import-and-export-tmx)); the TM browser lists them with their project ([Browse and edit entries](/docs/guides/translation-memory#browse-and-edit-entries)).

## TM profiles

A TM profile is a named bundle of a memory list plus its match scoring. Several projects and templates can follow one profile, and editing it changes all of them at once. While a project follows a profile, its own scoring fields are read-only; "Detach and customise" copies the profile's values onto the project so you can edit them there. See [Translation memories](/docs/guides/translation-memory).

## A worked example

The memory holds "Press the Start button." and the new segment is "Press the Stop button." Turning one into the other takes three edits across 23 characters, so the similarity is about 87%. With the default 75% threshold the match is filled in and left for review. From a memory with a 5% penalty the linguist sees 82% instead; from a memory in a different region on both sides, 85%.

A percentage tells the linguist how much work to expect, not whether the work can be skipped: a 99% match is not "almost approved".
