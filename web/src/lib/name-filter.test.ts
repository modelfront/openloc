import { describe, it, expect, vi, afterEach } from 'vitest'
import { NAME_REGEX_CHUNK, NAME_REGEX_HELP_PATTERNS, matchesName, nameRegexError, regexNameMatches, regexNameMatchesInChunks } from './name-filter'

describe('matchesName', () => {
  it('finds the text anywhere in the name, in any case', () => {
    expect(matchesName('Legal EN-DE 2024', 'en-de')).toBe(true)
    expect(matchesName('Legal EN-DE 2024', 'LEGAL')).toBe(true)
    expect(matchesName('Legal EN-DE 2024', 'medical')).toBe(false)
  })

  it('ignores accents on either side', () => {
    expect(matchesName('Médical FR', 'medical')).toBe(true)
    expect(matchesName('Medical FR', 'médical')).toBe(true)
    expect(matchesName('Straße', 'STRASSE')).toBe(false)
  })

  it('ignores spaces around the text, but not inside it', () => {
    expect(matchesName('Legal 2024', '  legal ')).toBe(true)
    expect(matchesName('Legal 2024', 'legal  2024')).toBe(false)
  })

  it('an empty or blank text matches every name', () => {
    expect(matchesName('Anything', '')).toBe(true)
    expect(matchesName('Anything', '   ')).toBe(true)
  })

  describe('in a browser set to Turkish', () => {
    // Turkish lower-cases "I" to a dotless "ı", so a locale-aware fold would
    // stop "medical" from finding "MEDICAL".
    afterEach(() => { vi.restoreAllMocks() })

    it('still ignores case', () => {
      const lower = String.prototype.toLocaleLowerCase
      vi.spyOn(String.prototype, 'toLocaleLowerCase').mockImplementation(function (this: string, locales?: Intl.LocalesArgument) {
        return lower.call(this, locales ?? 'tr')
      })
      expect(matchesName('MEDICAL FR', 'medical')).toBe(true)
      expect(matchesName('Legal EN-IT', 'it')).toBe(true)
    })
  })
})

describe('regexNameMatches', () => {
  const names = ['Legal EN-DE', 'Médical FR', 'Marketing 2026', 'Old legal']
  const keep = (q: string) => {
    const matches = regexNameMatches(q, names)
    return names.filter((_, i) => matches[i])
  }
  const test1 = (q: string, name: string) => regexNameMatches(q, [name])[0]

  it('runs the pattern as a "contains" test that ignores case', () => {
    expect(keep('^legal')).toEqual(['Legal EN-DE'])
    expect(keep('legal|marketing')).toEqual(['Legal EN-DE', 'Marketing 2026', 'Old legal'])
    expect(keep('\\d{4}$')).toEqual(['Marketing 2026'])
  })

  it('ignores accents on both the pattern and the name', () => {
    expect(keep('^medical')).toEqual(['Médical FR'])
    expect(keep('^médical')).toEqual(['Médical FR'])
    expect(test1('médical', 'Medical EN')).toBe(true)
  })

  it('a negative pattern drops a name that has the word with an accent', () => {
    expect(test1('^(?!.*medical)', 'Médical FR')).toBe(false)
    expect(test1('^(?!.*médical)', 'Medical EN')).toBe(false)
  })

  it('keeps Korean syllables whole', () => {
    // Decomposed, 가-힣 becomes a range of jamo that runs backwards.
    expect(nameRegexError('^[가-힣]+', true)).toBeNull()
    expect(test1('^[가-힣]+', '한국어 TM')).toBe(true)
    expect(test1('^한.$', '한국')).toBe(true)
  })

  it('keeps the meaning of upper-case escapes', () => {
    // \D is "not a digit"; lower-casing the pattern would turn it into \d.
    expect(test1('^\\D+$', 'Legal')).toBe(true)
    expect(test1('^\\D+$', '2026')).toBe(false)
  })

  it('runs lookbehind', () => {
    expect(keep('(?<!old )legal')).toEqual(['Legal EN-DE'])
  })

  it('a pattern that does not compile matches nothing', () => {
    expect(keep('(legal')).toEqual([])
  })
})

describe('regexNameMatchesInChunks', () => {
  it('reports before each chunk and returns every match in order', () => {
    const names = Array.from({ length: 2 * NAME_REGEX_CHUNK + 1 }, (_, i) => `TM ${i}`)
    let reports = 0
    const matches = regexNameMatchesInChunks('[05]$', names, () => { reports++ })

    expect(reports).toBe(3)
    expect(matches).toHaveLength(names.length)
    expect(names.filter((_, i) => matches[i])).toEqual(names.filter(n => n.endsWith('0') || n.endsWith('5')))
  })

  it('an empty list makes no report', () => {
    let reports = 0
    expect(regexNameMatchesInChunks('x', [], () => { reports++ })).toEqual([])
    expect(reports).toBe(0)
  })
})

describe('nameRegexError', () => {
  it('names the error of a pattern that does not compile', () => {
    expect(nameRegexError('(legal', true)).toEqual({
      summary: 'Invalid regular expression',
      detail: expect.stringMatching(/regular expression/i),
    })
  })

  it('is null for a valid pattern, an empty one, and plain text', () => {
    expect(nameRegexError('^legal', true)).toBeNull()
    // Compiling never backtracks; only running the pattern can be slow.
    expect(nameRegexError('(a+)+$', true)).toBeNull()
    expect(nameRegexError('', true)).toBeNull()
    expect(nameRegexError('(legal', false)).toBeNull()
  })
})

describe('NAME_REGEX_HELP_PATTERNS', () => {
  it.each(NAME_REGEX_HELP_PATTERNS)('$pattern matches its sample', ({ pattern, sample }) => {
    expect(regexNameMatches(pattern, [sample])).toEqual([true])
  })

  it('the negative lookahead row keeps a name that has the word out', () => {
    expect(regexNameMatches('^(?!.*old)', ['Old legal'])).toEqual([false])
  })
})
