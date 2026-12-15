/** "3 segments" / "1 segment" / "1,234 segments" — the count, formatted for the locale, with its noun, plural unless it is 1. Null renders nothing. */
export function count(n: number | null, noun: string): string {
  if (n === null) return ''
  return `${n.toLocaleString()} ${noun}${n === 1 ? '' : 's'}`
}

/** "1 matches" / "3 match": the count with its verb, for "N match the filters". */
export function matchCount(n: number): string {
  return `${n} ${n === 1 ? 'matches' : 'match'}`
}

/** "1 task is" / "3 tasks are": the count with its noun and verb, for "N tasks are already done". */
export function countIs(n: number, noun: string): string {
  return `${count(n, noun)} ${n === 1 ? 'is' : 'are'}`
}

/** "a Claude" / "an OpenAI": the word with "a", or "an" before a vowel. */
export function withArticle(word: string): string {
  return `${/^[aeiou]/i.test(word) ? 'an' : 'a'} ${word}`
}
