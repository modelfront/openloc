---
title: "Analysis bands and word counts"
summary: "How words are counted and why they land in repetitions, 100%, fuzzy or new."
order: 30
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-08
limitations:
  - qe-approved-weight-unused
sources:
  - internal/analysis/**
  - web/src/components/org/AnalysisBands.tsx
  - web/src/components/settings/AnalysisBandsList.tsx
  - web/src/components/settings/AnalysisBandsSettings.tsx
  - internal/wordcount/**
  - internal/analytics/handler.go
  - web/src/api/analyses.ts
  - internal/analysisbands/**
  - web/src/components/org/WordCountSettings.tsx
  - internal/translation/service_draft.go
  - web/src/components/project/UploadConfirmDialog.tsx
related:
  - concepts/tm-matching
  - concepts/quality-estimation
  - guides/projects-and-files
  - guides/analytics
screenshots:
  - project-analysis.png
---
## How words are counted

A word is a run of characters between spaces, with a few exceptions:

| Text | Counts as |
|---|---|
| "Hello world" | 2 words |
| "well-known", "it's", "l'homme" | 1 word each |
| "B2B", "COVID19" | 1 word each |
| "12345", "1,000.50", "$100", "100%" | 1 word each by default; 0 when numbers are not counted as words (see below) |
| "...", "—" | 0 — punctuation on its own |
| A web address or an email address | 1 word |
| Formatting tags inside the text | 0 — removed before counting |
| Chinese, Japanese and Korean text | 1 word per character |

Words are counted once, when a file is uploaded, and stored with each segment. Every later number — job size, analysis, productivity — adds up those stored counts, so figures never drift between screens.

Owners and admins choose whether standalone numbers count: the **Settings** tab of the **Organization** page has a **Word count** section with a **Count numbers as words** switch, on by default. A change applies only to files uploaded after it. Each file keeps the rule it was counted with, including after a split or join in the editor, so earlier files and analyses keep their figures.

Other tools use other rules, so their totals for the same document can differ by a few percent. Counting numbers differently or splitting hyphenated words are the usual reasons. See [File formats](/docs/reference/file-formats) for how each format is split into segments.

## Running an analysis

An analysis is a saved, unchanging record. Run one from the project's **Analyses** tab with **New analysis**, or let the upload do it: the upload dialog has an **Auto-analyze project files** checkbox, on by default. (The **New project** form has a similar checkbox of its own, **Run analysis on upload**.) An automatic analysis waits until pre-translation for all the project's files has finished, then covers the whole project in one snapshot. Several files uploaded together produce one analysis, not one per file.

An analysis can only run once pre-translation has finished, because it measures what pre-translation produced. Start one too early and it is refused with a message naming the jobs that are not ready.

![The Analyses tab of a project](assets/project-analysis.png)

## The bands

Each segment lands in exactly one band. The band comes from the translation memory match recorded on the segment: the one pre-translation filled in, or one a linguist inserted from the editor's **Resources** panel. See [How TM matching works](/docs/concepts/tm-matching) for how that percentage is made.

| Band | What it holds |
|---|---|
| **Repetitions** | The second and later occurrences of an identical source sentence, per target language, across all files in the analysis |
| **101%** | Exact matches whose surrounding sentences also matched |
| **100%** | Exact matches |
| **85–99%** | Good fuzzy matches (default band) |
| **65–84%** | Weaker fuzzy matches (default band) |
| **New** | Everything else: no match, or a match below the lowest fuzzy band (65% by default) |

Each band shows segments, words and characters, and you can switch between the three. Under each figure a smaller number reports how many of those were **auto-approved** by quality estimation. See [Quality estimation](/docs/concepts/quality-estimation).

Three rules decide the band:

- **First occurrence keeps its band; repeats move out.** If the sentence "See page 4." appears in three files, the first copy is counted in its real band and the other two are counted as Repetitions. Nothing is counted twice, so the bands of a file always add up to its total. Repetition is exact: a sentence that differs by one comma is not a repetition.
- **Only the memory match counts.** The band reflects the memory match recorded on the segment. Inserting a TM match from the **Resources** panel records that match, and inserting an MT suggestion there counts the segment as **New**. Editing the text does not move the segment; a fuzzy match a linguist rewrote entirely still sits in its fuzzy band, because the analysis measures the starting point, not the effort spent. Automatic post-editing is the one thing that does move a segment: when an AI step rewrites a fuzzy match, the segment counts as **New** in the next analysis, because its text no longer comes from the memory.
- **Machine translation is not a band.** A segment with no memory match is New whether or not machine translation filled it in. New means "no translation memory leverage". The auto-approved sub-count is where the machine's contribution shows.

A fuzzy match below the lowest fuzzy band but above your project's threshold is still filled in for the linguist, but the analysis counts it as New. Weak matches save little time, so they are priced as new words.

### Setting the fuzzy bands

A project has 1 to 6 fuzzy bands, and you choose where each starts: a whole percent from 1% to 99%, running up to one below the next band's start; the highest runs to 99%. Repetitions, 101%, 100% and New always stay as they are; only their weights change.

- **Organization default:** owners and admins set it in the **Analysis bands** section of the **Settings** tab on the **Organization** page: one list with a row per band and a weight for each (see [Analysis weights](#analysis-weights)). A fuzzy band's start is editable, its end is worked out, and you can add and remove fuzzy bands. It starts as 85–99% and 65–84%.
- **Projects and templates:** each follows the organization's bands until a project manager clears **Use the organization's analysis bands** in the **Analysis** card of its settings. The card then shows the same list as the organization's, starting from the organization's bands, and every start and weight is editable. A change saves when you leave the field or press Enter, as does adding or removing a fuzzy band. The project's or template's list replaces the organization's entirely. A template passes its list to the projects made from it and to its duplicates.

A change applies to analyses run afterwards. Each saved analysis keeps the bands and weights it ran with, and its table, the export and the editor's leverage bar show those bands. The leverage bar uses the project's current bands.

Three other kinds of segment land in **New**, for the same reason — no memory helped: segments with no translation at all, segments the machine translated, and segments whose translation came in with the file (a pre-filled XLIFF, for example). Locked segments are not treated differently; they count in whichever band their match puts them.

## Analysis weights

Every row of the **Analysis bands** list, on the organization's **Settings** tab or in a project's or template's own list, has a weight from 0% to 100%: the share of full translation effort a band is expected to take. 0% means free, 100% means a new word. The rows are Repetitions, 101%, 100%, the fuzzy bands, New and **QE approved**.

| Band | Default weight |
|---|---|
| Repetitions, 101%, 100% | 0% |
| 85–99% | 50% |
| 65–84% | 100% |
| New | 100% |
| QE approved | 0% |

**QE approved** is saved with the bands. The words quality estimation approved count at their band's weight.

A project or template that follows the organization shows the organization's weights; one with its own list sets its own.

A new saved analysis stores the weights it ran with and shows **Weighted words**: the words of each band times its weight, rounded to the nearest word. Choose it with the metric toggle on the **Analyses** tab, or in the **Unit** filter of the expanded view. CSV and XLSX exports add two columns per band, "weighted words" and "weighted words auto-approved", and the XLSX **About** sheet lists the weights. Analyses saved before weights existed show no weighted words, and a vendor's view of an analysis shows none either. See [Projects](/docs/guides/projects-and-files#read-the-results) and [Settings](/docs/reference/settings).

## Why the analysis and the editor can disagree

The analysis is frozen at the moment it runs. The project is not.

- **The memory grows.** Every segment a linguist confirms is written to the memory. A sentence that was New in the analysis can be a 100% match in the next file.
- **Pre-translation can be rerun.** Applying the memory or machine translation again changes what the segments hold; the analysis you already took does not change with them.
- **Segments can be split or joined.** A split or join in the editor changes only the job it is made in, and no analysis runs by itself afterwards. A saved analysis keeps its numbers until a project manager runs a new one, which counts the job's rows as they are now.
- **Files can be added or deleted.** A row marked "(deleted)" belongs to a file removed after the snapshot.

When the numbers matter — a quote, a hand-off — take a fresh analysis. Older ones stay in the list so you can compare.

## A worked example

A project has two files. File A contains "Save your changes." once and file B contains it twice. The memory already holds "Save your changes" without the full stop.

- The copy in file A matches the memory at 99% (only punctuation differs), so it lands in **85–99%**.
- Both copies in file B are later occurrences of the same sentence and land in **Repetitions**.
- Each copy keeps its 3 words, so the file totals hold: 3 words in A, 6 in B.

After the linguist confirms the segment in file A, the memory holds the sentence with the full stop, and a new analysis of a third file with that sentence shows 100%.
