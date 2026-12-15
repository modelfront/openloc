import type { FuzzyBand, JobAnalysis } from '@/api/analyses'
import type { AnalysisBandsSetup } from '@/lib/analysis-bands'

/** A fuzzy band covering min–max with the given counts, the rest zero. */
export const fuzzyBand = (min: number, max: number, counts: Partial<FuzzyBand> = {}): FuzzyBand => ({
  min, max,
  segments: 0, words: 0, characters: 0,
  segments_auto_approved: 0, words_auto_approved: 0, characters_auto_approved: 0,
  weight_pct: 0, weighted_words: 0, weighted_words_auto_approved: 0,
  ...counts,
})

/** The bands of an organization that never set its own: 85–99% and 65–84%. */
export const DEFAULT_FUZZY: FuzzyBand[] = [fuzzyBand(85, 99), fuzzyBand(65, 84)]

/** A breakdown row with the default fuzzy bands; `fields` may override any. */
export const analysisRow = (fields: Partial<JobAnalysis> & Record<string, unknown>): JobAnalysis =>
  ({ fuzzy_bands: DEFAULT_FUZZY, ...fields }) as unknown as JobAnalysis

/** An organization's analysis bands: the default ones unless `over` changes them. */
export const orgBands = (over: Partial<AnalysisBandsSetup> = {}): AnalysisBandsSetup => ({
  repetitions: 0, tm_101: 0, tm_100: 0,
  fuzzy: [{ min: 85, weight_pct: 50 }, { min: 65, weight_pct: 100 }],
  new: 100, qe: 0, ...over,
})
