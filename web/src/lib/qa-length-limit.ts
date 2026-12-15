import { parseQARuleConfig } from './qa-rule-config'

/** The largest fixed limit the server takes. */
export const MAX_FIXED_LENGTH_LIMIT = 2147483647

/** The length limit QA rule's config. */
export interface LengthLimitConfig {
  /** The limit of a segment whose file gives none; 0 for no fixed limit. */
  max_length: number
}

/** The length limit rule's stored config, in any shape the API sends it. */
export function parseLengthLimitConfig(raw: unknown): LengthLimitConfig {
  const n = parseQARuleConfig(raw).max_length
  return { max_length: typeof n === 'number' && Number.isInteger(n) && n > 0 && n <= MAX_FIXED_LENGTH_LIMIT ? n : 0 }
}

/** What the fixed limit field's text saves: empty is no fixed limit (0), a
 *  whole number above 0 is that limit, anything else cannot be saved (null). */
export function parseFixedLimit(raw: string): number | null {
  const text = raw.trim()
  if (text === '') return 0
  if (!/^\d+$/.test(text)) return null
  const n = Number(text)
  return n <= MAX_FIXED_LENGTH_LIMIT ? n : null
}
