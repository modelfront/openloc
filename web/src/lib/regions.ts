/**
 * The full names of the hosting regions the sign-in pages and the trial AI
 * credit name. The server sends only a region's code; a code with no entry
 * here is shown as the code alone.
 */
const REGION_NAMES: Readonly<Record<string, string>> = {
  eu: 'European Union',
  us: 'United States',
  uk: 'United Kingdom',
  ch: 'Switzerland',
}

/** A region code as people read it: "EU". */
export function regionCode(code: string): string {
  return code.toUpperCase()
}

/** Sorts region codes in the order every server shows them: US first, then by code. */
export function compareRegions(a: string, b: string): number {
  return Number(b === 'us') - Number(a === 'us') || a.localeCompare(b)
}

/** The region's full name, or `undefined` for a code with no entry. */
export function regionName(code: string): string | undefined {
  return Object.hasOwn(REGION_NAMES, code) ? REGION_NAMES[code] : undefined
}
