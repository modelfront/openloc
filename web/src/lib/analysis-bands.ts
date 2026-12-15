// The bands of a saved analysis and their weights. The fuzzy bands are set as
// cuts: each cut is the lowest match percent of one band, highest first
// ([85, 65] gives 85–99% and 65–84%). The server checks the same rules
// (internal/analysisbands).
import { fuzzyBandLabel, type FuzzyRange } from '@/api/analyses'
import type { Setup as AnalysisBandsSetup } from '@/types/analysisbands'

/** The most fuzzy bands a setup may have. */
export const MAX_BANDS = 6

/** The bands of cuts, highest first: each from its cut to one below the cut above (99 for the first). */
export function rangesOf(cuts: readonly number[]): FuzzyRange[] {
  let max = 99
  return cuts.map(min => {
    const range = { min, max }
    max = min - 1
    return range
  })
}

/** The bands of cuts in words, such as "85–99%, 65–84%". */
export const describeBands = (cuts: readonly number[]) => rangesOf(cuts).map(fuzzyBandLabel).join(', ')

/**
 * The cuts sorted highest first, or the reason they cannot be saved. Any
 * order is fine; each must be a whole percent from 1 to 99, no two the same.
 */
export function checkCuts(cuts: readonly number[]): { cuts: number[] } | { error: string } {
  if (cuts.length === 0) return { error: 'Add at least one band.' }
  if (cuts.length > MAX_BANDS) return { error: `Use at most ${MAX_BANDS} bands.` }
  if (cuts.some(c => !Number.isInteger(c) || c < 1 || c > 99)) return { error: 'A band must start at a whole number from 1 to 99.' }
  const sorted = [...cuts].sort((a, b) => b - a)
  if (sorted.some((c, i) => i > 0 && c === sorted[i - 1])) return { error: 'Two bands cannot start at the same percent.' }
  return { cuts: sorted }
}

/** A start for a new band below the others, or null when there is no room. */
export function nextCut(cuts: readonly number[]): number | null {
  if (cuts.length >= MAX_BANDS) return null
  const lowest = cuts.length ? Math.min(...cuts) : 100
  if (lowest <= 1) return null
  return Math.max(1, lowest - 10)
}

export type { Setup as AnalysisBandsSetup, FuzzyWeight } from '@/types/analysisbands'

/** Whether two setups hold the same bands and weights, whatever their key order. */
export function sameSetup(a: AnalysisBandsSetup, b: AnalysisBandsSetup): boolean {
  return (['repetitions', 'tm_101', 'tm_100', 'new', 'qe'] as const).every(k => a[k] === b[k]) &&
    a.fuzzy.length === b.fuzzy.length &&
    a.fuzzy.every((f, i) => f.min === b.fuzzy[i].min && f.weight_pct === b.fuzzy[i].weight_pct)
}

/** A typed weight as a whole percent from 0 to 100, or null. */
export function parseWeight(text: string): number | null {
  if (text.trim() === '') return null
  const n = Number(text)
  return Number.isInteger(n) && n >= 0 && n <= 100 ? n : null
}

/** The fuzzy bands of a setup with their weights, and New's, such as "85–99% at 50%, 65–84% at 100%, New at 100%". */
export const describeWeightedBands = (s: AnalysisBandsSetup) =>
  [...rangesOf(s.fuzzy.map(f => f.min)).map((r, i) => `${fuzzyBandLabel(r)} at ${s.fuzzy[i].weight_pct}%`), `New at ${s.new}%`].join(', ')

/** The weight of one of an analysis's band columns (a fixed band, or a fuzzy band named `fuzzy_<min>`), for its Weight row. */
export function weightLabel(s: AnalysisBandsSetup, band: string): string | undefined {
  const pct = band.startsWith('fuzzy_')
    ? s.fuzzy.find(f => f.min === Number(band.slice('fuzzy_'.length)))?.weight_pct
    : ({ repetitions: s.repetitions, tm_101: s.tm_101, tm_100: s.tm_100, new: s.new } as Record<string, number>)[band]
  return pct == null ? undefined : `${pct}%`
}
