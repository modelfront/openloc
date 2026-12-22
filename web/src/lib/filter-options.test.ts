import { describe, it, expect } from 'vitest'
import {
  DEFAULT_FLARE, DEFAULT_HTML_ATTRIBUTES, DEFAULT_IDML, DEFAULT_SVG, DEFAULT_XML, columnNumber, filterProfileSchema, hasXMLOptions, optionsOf, optionsSummary, sortFilterProfiles,
  targetColumnsProblem, valuesOf, xlsxRulesEmpty, contextColumnProblem, limitColumnProblem, xmlDefaultValues, xmlLimitProblem, TAG_PATTERN_PRESETS, REGEX_RULE_PRESETS,
} from './filter-options'
import type { XLSXTargetColumn } from '@/api'

const rules = (
  sheets: string[], header_row: boolean, columns: string[], target_columns: XLSXTargetColumn[] = [], context_column = '', limit_column = '',
) => ({ sheets, header_row, columns, target_columns, context_column, limit_column })

describe('columnNumber', () => {
  it('numbers letters up to XFD and refuses anything else', () => {
    expect(columnNumber('A')).toBe(1)
    expect(columnNumber('Z')).toBe(26)
    expect(columnNumber('AA')).toBe(27)
    expect(columnNumber('XFD')).toBe(16384)
    expect(columnNumber('XFE')).toBe(0)
    expect(columnNumber('b')).toBe(0)
    expect(columnNumber('A1')).toBe(0)
    expect(columnNumber('')).toBe(0)
  })
})

describe('optionsOf', () => {
  const values = { ...valuesOf(undefined), inlineHTML: false, sheets: [' Main ', 'Main', ''], headerRow: true, columns: ['b', ' C', 'B'] }

  it('keeps only the format\'s own fields', () => {
    expect(Object.keys(optionsOf('html', values))).toEqual(['html'])
    expect(Object.keys(optionsOf('xml', values))).toEqual(['xml'])
    expect(optionsOf('po', values)).toEqual({ inline_html: false, tag_patterns: [] })
    expect(optionsOf('json_i18n', values)).toEqual({ inline_html: false, tag_patterns: [], json: { exclude_keys: [] } })
    expect(optionsOf('markdown', values)).toEqual({ tag_patterns: [] })
  })

  it('starts a new HTML or XML profile from the parser defaults', () => {
    expect(optionsOf('html', valuesOf(undefined))).toEqual({
      html: { attributes: DEFAULT_HTML_ATTRIBUTES, meta_description: true, skip_pre: true },
    })
    expect(optionsOf('xml', valuesOf(undefined))).toEqual({ xml: DEFAULT_XML })
  })

  it('lower-cases and merges HTML rows, dropping empty ones', () => {
    const html = optionsOf('html', {
      ...values,
      htmlAttributes: [{ element: ' Button ', attributes: ['ARIA-label'] }, { element: 'button', attributes: ['title', 'aria-label'] }, { element: 'td', attributes: [] }],
    }).html
    expect(html?.attributes).toEqual({ button: ['aria-label', 'title'] })
  })

  it('reads do-not-translate markers as attribute=value', () => {
    expect(optionsOf('xml', { ...values, xmlNoTranslate: ['status=locked', 'hidden=', 'status=locked'] }).xml?.no_translate)
      .toEqual([{ name: 'status', value: 'locked' }, { name: 'hidden', value: '' }])
  })

  it('keeps the case of XML attribute rows, merging an element named twice and dropping empty rows', () => {
    const xml = optionsOf('xml', {
      ...values,
      xmlAttributes: [{ element: ' TocEntry ', attributes: [' Title '] }, { element: 'TocEntry', attributes: ['Title', 'Tip'] }, { element: '*', attributes: ['alt'] }, { element: 'p', attributes: [] }],
    }).xml
    expect(xml?.attributes).toEqual({ '*': ['alt'], TocEntry: ['Title', 'Tip'] })
  })

  it('reads an XML profile stored without attributes as having none', () => {
    const { attributes: _, ...stored } = DEFAULT_XML
    expect(valuesOf({ xml: stored as typeof DEFAULT_XML }).xmlAttributes).toEqual([])
    const xml = { xml: { ...DEFAULT_XML, attributes: { '*': ['title'], img: ['alt'] } } }
    expect(optionsOf('xml', valuesOf(xml))).toEqual(xml)
  })

  it('trims and de-duplicates the Excel lists, upper-casing the columns', () => {
    expect(optionsOf('xlsx', values)).toEqual({ inline_html: false, tag_patterns: [], xlsx: rules(['Main'], true, ['B', 'C']) })
  })

  it('round-trips stored options, with inline HTML on when a format has none stored', () => {
    expect(valuesOf(undefined)).toMatchObject({ inlineHTML: true, sheets: [], headerRow: false, columns: [] })
    const stored = { inline_html: true, tag_patterns: [], xlsx: rules(['S1'], false, ['D']) }
    expect(optionsOf('xlsx', valuesOf(stored))).toEqual(stored)
    const html = { html: { attributes: { a: ['title'], button: ['aria-label'] }, meta_description: false, skip_pre: false } }
    expect(optionsOf('html', valuesOf(html))).toEqual(html)
  })

  it('stores JSON key patterns trimmed and de-duplicated', () => {
    const v = { ...valuesOf(undefined), jsonExcludeKeys: [' ^@ ', '^@', '', String.raw`\.type$`] }
    expect(optionsOf('json_i18n', v).json).toEqual({ exclude_keys: ['^@', String.raw`\.type$`] })
    const stored = { inline_html: true, tag_patterns: [], json: { exclude_keys: ['^@'] } }
    expect(optionsOf('json_i18n', valuesOf(stored))).toEqual(stored)
  })
})

describe('optionsSummary', () => {
  it('says how each format reads its files', () => {
    expect(optionsSummary('html', { html: { attributes: { img: ['alt'] }, meta_description: true, skip_pre: true } }))
      .toBe('Attributes of img · meta description · <pre> kept as is')
    expect(optionsSummary('xml', { xml: { ...DEFAULT_XML, skip_elements: ['code'] } }))
      .toBe('14 inline elements · skips code · translate=no, translatable=false')
    expect(optionsSummary('xml', { xml: { ...DEFAULT_XML, attributes: { '*': ['title'], img: ['alt'] } } }))
      .toBe('14 inline elements · translate=no, translatable=false · attributes of every element, img')
    expect(optionsSummary('json_i18n', { inline_html: true })).toBe('Strings contain HTML')
    expect(optionsSummary('json_i18n', { inline_html: false, json: { exclude_keys: ['^@'] } })).toBe('Plain text strings · leaves out ^@')
    expect(optionsSummary('txt', { inline_html: false })).toBe('Plain text strings')
  })

  it('says when an Excel profile leaves the columns to the upload', () => {
    expect(xlsxRulesEmpty(rules([], false, []))).toBe(true)
    expect(optionsSummary('xlsx', { inline_html: false, xlsx: rules([], false, []) }))
      .toBe('Upload asks for columns · Plain text strings')
  })

  it('names the sheets and columns of an Excel profile, shortening long lists', () => {
    expect(optionsSummary('xlsx', { inline_html: true, xlsx: rules([], true, ['B', 'C']) }))
      .toBe('Columns B, C · header row · Strings contain HTML')
    expect(optionsSummary('xlsx', { inline_html: false, xlsx: rules(['Main'], false, ['A', 'B', 'C', 'D', 'E', 'F']) }))
      .toBe('Sheet Main · Columns A, B, C, D +2 more · Plain text strings')
    expect(optionsSummary('xlsx', { inline_html: false, xlsx: rules(['Main', 'Data'], true, []) }))
      .toBe('Sheets Main, Data · Every text cell · header row · Plain text strings')
  })
})

describe('filterProfileSchema', () => {
  const form = (patch: object = {}) => ({
    name: 'Product sheets', format: 'xlsx', extensions: [], options: valuesOf(undefined), ...patch,
  })
  const messages = (v: unknown) => {
    const r = filterProfileSchema.safeParse(v)
    return r.success ? [] : r.error.issues.map(i => `${i.path.join('.')}: ${i.message}`)
  }

  it('accepts a valid form', () => {
    expect(messages(form())).toEqual([])
  })

  it("keeps an ending OpenLoc has learned to read since it was stored: only adding one is refused", () => {
    expect(messages(form({ extensions: ['.arb', '.json'] }))).toEqual([])
  })

  it('takes extra file endings shaped as stored, and names the first that is not', () => {
    expect(messages(form({ extensions: ['.arb', '.pxml'] }))).toEqual([])
    expect(messages(form({ extensions: ['.arb', 'a.b', '.x y'] }))).toEqual(['extensions: "a.b" is not a file ending. Use a dot and up to 20 letters or digits, such as .arb.'])
  })

  it('requires a name and a known format', () => {
    expect(messages(form({ name: '  ', format: '' }))).toEqual(['name: Enter a name.', 'format: Choose a format.'])
  })

  it('names the first column that is not a letter and the first sheet name that is too long', () => {
    const options = { ...valuesOf(undefined), sheets: ['x'.repeat(32)], columns: ['b', '12', 'C'] }
    expect(messages(form({ options }))).toEqual([
      `options.sheets: "${'x'.repeat(32)}" is not a sheet name: 1 to 31 characters.`,
      'options.columns: "12" is not a column letter, such as B or AA.',
    ])
  })
})

describe('filterProfileSchema: HTML and XML', () => {
  const messages = (options: object) => {
    const r = filterProfileSchema.safeParse({ name: 'x', format: 'html', extensions: [], options: { ...valuesOf(undefined), ...options } })
    return r.success ? [] : r.error.issues.map(i => i.message)
  }

  it('refuses attributes a translator must not set, and bad names', () => {
    expect(messages({ htmlAttributes: [{ element: 'button', attributes: ['onclick'] }] }))
      .toEqual(['"onclick" cannot be translated: only text attributes such as alt, title, placeholder, label and aria-label can, and value on an input.'])
    expect(messages({ htmlAttributes: [{ element: 'a', attributes: ['HREF'] }] })).toHaveLength(1)
    expect(messages({ htmlAttributes: [{ element: '<b>', attributes: ['title'] }] })).toEqual(['"<b>" is not an element name.'])
    expect(messages({ htmlAttributes: [{ element: '', attributes: [] }] })).toEqual([])
    expect(messages({ xmlSkip: ['1code'] })).toEqual(['"1code" is not an element name.'])
    expect(messages({ xmlNoTranslate: ['=no'] })).toEqual(['"=no" is not a marker: write attribute=value, such as translate=no.'])
    // An empty value would match every element without the attribute.
    expect(messages({ xmlNoTranslate: ['translate'] })).toEqual(['"translate" is not a marker: write attribute=value, such as translate=no.'])
    expect(messages({ xmlNoTranslate: ['translate='] })).toHaveLength(1)
  })

  it('refuses XML attributes that are never text, prefixed names and bad names', () => {
    const row = (element: string, ...attributes: string[]) => ({ xmlAttributes: [{ element, attributes }] })
    expect(messages(row('TocEntry', 'Title'))).toEqual([])
    expect(messages(row('*', 'alt', 'title'))).toEqual([])
    // A row with nothing in it is still being filled in; one with attributes needs its element.
    expect(messages(row(''))).toEqual([])
    expect(messages(row('', 'alt'))).toEqual(['"" is not an element name.'])
    expect(messages(row('a', 'href')))
      .toEqual(['The attribute "href" cannot be translated: identifiers, links, languages, styles and scripts are never text.'])
    // A browser runs an on… attribute of an exported page as script.
    for (const name of ['xmlns', 'id', 'lang', 'space', 'base', 'src', 'class', 'style', 'HREF', 'Style', 'onclick', 'onLoad']) {
      expect(messages(row('*', name)), name).toHaveLength(1)
    }
    expect(messages(row('*', 'on', 'on-label'))).toEqual([])
    expect(messages(row('MadCap:keyword', 'term'))).toEqual(['"MadCap:keyword" has a prefix. Write the name without it: "keyword".'])
    expect(messages(row('img', 'xlink:title'))).toEqual(['"xlink:title" has a prefix. Write the name without it: "title".'])
    expect(messages(row('1img', 'alt'))).toEqual(['"1img" is not an element name.'])
    expect(messages(row('img', 'a b'))).toEqual(['"a b" is not an attribute name.'])
  })

  it('allows only text attributes, and none of a page-configuring element', () => {
    // A text attribute on an element that configures the page is refused too.
    expect(messages({ htmlAttributes: [{ element: 'meta', attributes: ['title'] }] }))
      .toEqual(['The attributes of meta cannot be translated: it configures the page.'])
    expect(messages({ htmlAttributes: [{ element: 'span', attributes: ['aria-label', 'label'] }, { element: 'input', attributes: ['value'] }] })).toEqual([])
    for (const [element, attribute] of [['a', 'ping'], ['link', 'imagesrcset'], ['img', 'longdesc'], ['div', 'aria-labelledby'], ['span', 'data-tooltip'], ['img', 'data-src'], ['option', 'value'], ['param', 'value']]) {
      expect(messages({ htmlAttributes: [{ element, attributes: [attribute] }] }), `${element} ${attribute}`).toHaveLength(1)
    }
  })
})

describe('sortFilterProfiles', () => {
  it('groups by format in display order, built-ins first, then by name', () => {
    const p = (name: string, format: string, builtin = false) => ({ name, format, builtin })
    const sorted = sortFilterProfiles([p('Zeta', 'po'), p('Alpha', 'po'), p('Default', 'po', true), p('Sheets', 'xlsx'), p('Pages', 'html')])
    expect(sorted.map(s => `${s.format}:${s.name}`)).toEqual(['html:Pages', 'xlsx:Sheets', 'po:Default', 'po:Alpha', 'po:Zeta'])
  })
})

describe('Excel target columns', () => {
  const fr = { language: 'fr', column: 'C' }

  it('stores trimmed rows with upper-case columns and drops empty ones', () => {
    const v = { ...valuesOf(undefined), columns: ['B'], targetColumns: [{ language: 'fr', column: ' c ' }, { language: '', column: '' }] }
    expect(optionsOf('xlsx', v).xlsx?.target_columns).toEqual([fr])
    const stored = { inline_html: true, tag_patterns: [], xlsx: rules([], true, ['B'], [fr, { language: 'de', column: 'D' }]) }
    expect(optionsOf('xlsx', valuesOf(stored))).toEqual(stored)
  })

  it('counts as rules and shows in the summary', () => {
    expect(xlsxRulesEmpty(rules([], false, [], [fr]))).toBe(false)
    expect(optionsSummary('xlsx', { inline_html: true, xlsx: rules([], true, ['B'], [fr, { language: 'de', column: 'D' }]) }))
      .toBe('Column B · Translations in FR C, DE D · header row · Strings contain HTML')
  })

  it('words each problem as the server does', () => {
    expect(targetColumnsProblem(['B'], [fr])).toBeNull()
    expect(targetColumnsProblem([], [])).toBeNull()
    expect(targetColumnsProblem(['A', 'B'], [fr])).toBe('Choose exactly one source column for the translations to go next to.')
    expect(targetColumnsProblem([], [fr])).toBe('Choose exactly one source column for the translations to go next to.')
    expect(targetColumnsProblem(['c'], [fr])).toBe('Column C holds the source text, so fr cannot be written into it.')
    expect(targetColumnsProblem(['B'], [{ language: '', column: 'D' }])).toBe('Choose the language for column D.')
    expect(targetColumnsProblem(['B'], [{ language: 'fr', column: 'C1' }])).toBe('"C1" is not a column, such as C.')
    expect(targetColumnsProblem(['B'], [fr, { language: 'fr', column: 'D' }])).toBe('fr has two target columns.')
    expect(targetColumnsProblem(['B'], [fr, { language: 'de', column: 'c' }])).toBe('Column C is the target of both fr and de.')
  })

  it('puts the problem on the target columns field', () => {
    const r = filterProfileSchema.safeParse({
      name: 'Multilingual', format: 'xlsx', extensions: [], options: { ...valuesOf(undefined), columns: ['C'], targetColumns: [fr] },
    })
    expect(r.success ? [] : r.error.issues.map(i => `${i.path.join('.')}: ${i.message}`))
      .toEqual(['options.targetColumns: Column C holds the source text, so fr cannot be written into it.'])
  })
})

describe('Excel context column', () => {
  it('round-trips, upper-cased, and counts as a rule of its own', () => {
    const v = { ...valuesOf({ inline_html: true, xlsx: rules([], false, ['B']) }), contextColumn: ' d ' }
    expect(optionsOf('xlsx', v).xlsx?.context_column).toBe('D')
    expect(valuesOf({ xlsx: rules([], false, [], [], 'D') }).contextColumn).toBe('D')
    expect(xlsxRulesEmpty(rules([], false, [], [], 'D'))).toBe(false)
    expect(optionsSummary('xlsx', { inline_html: false, xlsx: rules([], false, ['B'], [], 'D') }))
      .toBe('Column B · context in D · Plain text strings')
  })

  it('words its problems as the server does', () => {
    expect(contextColumnProblem('', ['B'], [])).toBeNull()
    expect(contextColumnProblem('d', ['B'], [])).toBeNull()
    expect(contextColumnProblem('D1', ['B'], [])).toBe('"D1" is not a column, such as D.')
    expect(contextColumnProblem('b', ['B'], [])).toBe('Column B is both translated and context. Choose one.')
    expect(contextColumnProblem('C', ['B'], [{ language: 'fr', column: 'C' }])).toBe('Column C is both a target and context. Choose one.')
  })

  it('stops the form on a context column that is also translated', () => {
    const form = { name: 'Sheets', format: 'xlsx', extensions: [], options: { ...valuesOf(undefined), columns: ['B'], contextColumn: 'B' } }
    const result = filterProfileSchema.safeParse(form)
    expect(result.success).toBe(false)
    expect(result.error?.issues.map(i => i.path.join('.'))).toContain('options.contextColumn')
  })
})

describe('Excel character limit column', () => {
  it('round-trips, upper-cased, and counts as a rule of its own', () => {
    const v = { ...valuesOf({ inline_html: true, xlsx: rules([], false, ['B']) }), limitColumn: ' e ' }
    expect(optionsOf('xlsx', v).xlsx?.limit_column).toBe('E')
    expect(valuesOf({ xlsx: rules([], false, [], [], '', 'E') }).limitColumn).toBe('E')
    expect(valuesOf(undefined).limitColumn).toBe('')
    expect(xlsxRulesEmpty(rules([], false, [], [], '', 'E'))).toBe(false)
    expect(optionsSummary('xlsx', { inline_html: false, xlsx: rules([], false, ['B'], [], '', 'E') }))
      .toBe('Column B · limit in E · Plain text strings')
    expect(optionsSummary('xlsx', { inline_html: false, xlsx: rules([], true, ['B'], [], 'D', 'E') }))
      .toBe('Column B · context in D · limit in E · header row · Plain text strings')
    const stored = { inline_html: true, tag_patterns: [], xlsx: rules([], true, ['B'], [], 'D', 'E') }
    expect(optionsOf('xlsx', valuesOf(stored))).toEqual(stored)
  })

  it('words its problems as the server does', () => {
    expect(limitColumnProblem('', '', ['B'], [])).toBeNull()
    expect(limitColumnProblem('e', 'D', ['B'], [])).toBeNull()
    expect(limitColumnProblem('E1', '', ['B'], [])).toBe('"E1" is not a column, such as E.')
    expect(limitColumnProblem('b', '', ['B'], [])).toBe('Column B is both translated and the character limit. Choose one.')
    expect(limitColumnProblem('C', '', ['B'], [{ language: 'fr', column: 'C' }])).toBe('Column C is both a target and the character limit. Choose one.')
    expect(limitColumnProblem(' d ', 'D', ['B'], [])).toBe('Column D is both context and the character limit. Choose one.')
    expect(limitColumnProblem('D', ' d ', ['B'], [])).toBe('Column D is both context and the character limit. Choose one.')
    // The server checks the columns to translate first, then the targets, then the context column.
    expect(limitColumnProblem('B', 'B', ['B'], [{ language: 'fr', column: 'B' }])).toBe('Column B is both translated and the character limit. Choose one.')
    expect(limitColumnProblem('C', 'C', ['B'], [{ language: 'fr', column: 'C' }])).toBe('Column C is both a target and the character limit. Choose one.')
  })

  it('stops the form on a limit column that is also translated', () => {
    const form = { name: 'Sheets', format: 'xlsx', extensions: [], options: { ...valuesOf(undefined), columns: ['B'], limitColumn: 'B' } }
    const result = filterProfileSchema.safeParse(form)
    expect(result.success).toBe(false)
    expect(result.error?.issues.map(i => `${i.path.join('.')}: ${i.message}`))
      .toEqual(['options.limitColumn: Column B is both translated and the character limit. Choose one.'])
  })

  it('stops the form on a limit column that is also the context column', () => {
    const form = { name: 'Sheets', format: 'xlsx', extensions: [], options: { ...valuesOf(undefined), columns: ['B'], contextColumn: 'D', limitColumn: 'D' } }
    const result = filterProfileSchema.safeParse(form)
    expect(result.error?.issues.map(i => `${i.path.join('.')}: ${i.message}`))
      .toEqual(['options.limitColumn: Column D is both context and the character limit. Choose one.'])
  })
})

describe('tag patterns', () => {
  it('stores trimmed names and drops empty and repeated patterns, keeping spaces in a pattern', () => {
    const v = { ...valuesOf(undefined), tagPatterns: [
      { name: ' Liquid ', pattern: '\\{%.*?%\\}' }, { name: '', pattern: '' }, { name: 'again', pattern: '\\{%.*?%\\}' }, { name: '', pattern: ' x ' },
    ] }
    expect(optionsOf('txt', v).tag_patterns).toEqual([{ name: 'Liquid', pattern: '\\{%.*?%\\}' }, { name: '', pattern: ' x ' }])
    expect(optionsOf('html', v).tag_patterns).toBeUndefined()
  })

  it('round-trips stored patterns', () => {
    const stored = { tag_patterns: [{ name: 'Output', pattern: '\\{\\{.*?\\}\\}' }] }
    expect(optionsOf('markdown', valuesOf(stored))).toEqual(stored)
  })

  it('counts the patterns in the summary', () => {
    expect(optionsSummary('markdown', { tag_patterns: [] })).toBe('Default reading')
    expect(optionsSummary('markdown', { tag_patterns: [{ name: '', pattern: 'a' }, { name: '', pattern: 'b' }] })).toBe('2 tag patterns')
    expect(optionsSummary('txt', { inline_html: false, tag_patterns: [{ name: '', pattern: 'a' }] })).toBe('Plain text strings · 1 tag pattern')
  })

  it('refuses too many, too long, and a name with no pattern', () => {
    const check = (tagPatterns: { name: string; pattern: string }[]) => {
      const r = filterProfileSchema.safeParse({ name: 'P', format: 'txt', extensions: [], options: { ...valuesOf(undefined), tagPatterns } })
      return r.success ? [] : r.error.issues.map(i => i.message)
    }
    expect(check([{ name: 'a', pattern: 'a' }])).toEqual([])
    expect(check(Array.from({ length: 21 }, (_, i) => ({ name: '', pattern: `p${i}` })))).toEqual(['A file configuration can have at most 20 tag patterns.'])
    expect(check([{ name: '', pattern: 'a'.repeat(201) }])).toEqual(['Tag pattern 1 is too long: at most 200 characters.'])
    expect(check([{ name: 'x', pattern: 'a' }, { name: 'Named', pattern: '' }])).toEqual(['Tag pattern 2 has a name but no pattern.'])
  })

  it('refuses too many and too long key patterns', () => {
    const check = (jsonExcludeKeys: string[]) => {
      const r = filterProfileSchema.safeParse({ name: 'P', format: 'json_i18n', extensions: [], options: { ...valuesOf(undefined), jsonExcludeKeys } })
      return r.success ? [] : r.error.issues.map(i => i.message)
    }
    expect(check(['^@'])).toEqual([])
    expect(check(Array.from({ length: 21 }, (_, i) => `k${i}`))).toEqual(['A file configuration can have at most 20 key patterns.'])
    expect(check(['a'.repeat(201)])).toEqual(['Key pattern 1 is too long: at most 200 characters.'])
  })

  it('has presets that compile and protect their example', () => {
    for (const p of TAG_PATTERN_PRESETS) {
      expect(new RegExp(p.pattern).test(p.example), p.name).toBe(true)
    }
  })
})

describe('MadCap Flare options', () => {
  it('are XML options, the only fields a Flare profile keeps', () => {
    expect(hasXMLOptions('flare')).toBe(true)
    expect(hasXMLOptions('xml')).toBe(true)
    expect(hasXMLOptions('html')).toBe(false)
    expect(Object.keys(optionsOf('flare', valuesOf({ xml: DEFAULT_FLARE, tag_patterns: [{ name: '', pattern: 'x' }] })))).toEqual(['xml'])
  })

  it('start from Flare\'s defaults when the format is picked, and from XML\'s when XML is', () => {
    const blank = valuesOf(undefined)
    const flare = { ...blank, ...xmlDefaultValues('flare') }
    expect(optionsOf('flare', flare)).toEqual({ xml: DEFAULT_FLARE })
    expect(optionsOf('xml', { ...flare, ...xmlDefaultValues('xml') })).toEqual({ xml: DEFAULT_XML })
    // The defaults pass the form's own checks.
    expect(filterProfileSchema.safeParse({ name: 'Help topics', format: 'flare', extensions: [], options: flare }).success).toBe(true)
  })

  it('round-trip stored options and are summed up like XML options', () => {
    const stored = { xml: { ...DEFAULT_FLARE, skip_elements: ['pre'], attributes: { TocEntry: ['Title'] }, limit: { kind: 'attribute' as const, name: 'maxlen' } } }
    expect(optionsOf('flare', valuesOf(stored))).toEqual(stored)
    expect(optionsSummary('flare', stored)).toBe('42 inline elements · skips pre · translate=no, Type=DateTime · attributes of TocEntry · character limit in the maxlen attribute')
  })
})

describe('SVG options', () => {
  it('start from the parser defaults and keep only the format\'s own fields', () => {
    expect(optionsOf('svg', valuesOf(undefined))).toEqual({ svg: DEFAULT_SVG, tag_patterns: [] })
    expect(Object.keys(optionsOf('xml', valuesOf(undefined)))).toEqual(['xml'])
  })

  it('round-trip stored options, lists trimmed and de-duplicated', () => {
    const stored = { svg: { skip_elements: ['g'], no_translate: [{ name: 'class', value: 'brand' }], title_and_desc: false }, tag_patterns: [] }
    expect(optionsOf('svg', valuesOf(stored))).toEqual(stored)
    const v = { ...valuesOf(stored), svgSkip: [' g ', 'g', 'clipPath'], svgNoTranslate: ['class=brand', 'class=brand'] }
    expect(optionsOf('svg', v).svg).toEqual({ skip_elements: ['g', 'clipPath'], no_translate: [{ name: 'class', value: 'brand' }], title_and_desc: false })
  })

  it('are summed up in one line', () => {
    expect(optionsSummary('svg', { svg: DEFAULT_SVG })).toBe('Title and description · translate=no')
    expect(optionsSummary('svg', { svg: { skip_elements: ['g'], no_translate: [], title_and_desc: false }, tag_patterns: [{ name: '', pattern: 'x' }] }))
      .toBe('No title or description · skips g · 1 tag pattern')
  })

  it('refuse bad names and markers', () => {
    const messages = (options: object) => {
      const r = filterProfileSchema.safeParse({ name: 'x', format: 'svg', extensions: [], options: { ...valuesOf(undefined), ...options } })
      return r.success ? [] : r.error.issues.map(i => i.message)
    }
    expect(messages({ svgSkip: ['1g'] })).toEqual(['"1g" is not an element name.'])
    expect(messages({ svgNoTranslate: ['class'] })).toEqual(['"class" is not a marker: write attribute=value, such as translate=no.'])
    expect(messages({ svgSkip: ['g', 'tspan'] })).toEqual(['tspan is a line or a link inside a text: it cannot be skipped. Skip the text or the group around it.'])
  })
})

describe('the XML character limit', () => {
  it('is none for a new profile and is not sent', () => {
    const v = valuesOf(undefined)
    expect([v.xmlLimitKind, v.xmlLimitName]).toEqual(['', ''])
    expect(optionsOf('xml', v).xml).not.toHaveProperty('limit')
  })

  it('round-trips a stored limit and names it in the summary', () => {
    const stored = { xml: { ...DEFAULT_XML, limit: { kind: 'tag', name: 'maxlen' } } }
    expect(valuesOf(stored)).toMatchObject({ xmlLimitKind: 'tag', xmlLimitName: 'maxlen' })
    expect(optionsOf('xml', valuesOf(stored))).toEqual(stored)
    expect(optionsSummary('xml', stored)).toContain('character limit in the maxlen tag')
  })

  it('trims the name, drops its namespace prefix, and drops the name of no limit', () => {
    expect(optionsOf('xml', { ...valuesOf(undefined), xmlLimitKind: 'attribute', xmlLimitName: ' ui:maxlen ' }).xml?.limit)
      .toEqual({ kind: 'attribute', name: 'maxlen' })
    expect(optionsOf('xml', { ...valuesOf(undefined), xmlLimitKind: '', xmlLimitName: 'maxlen' }).xml).not.toHaveProperty('limit')
  })

  it('needs a name that is a name', () => {
    expect(xmlLimitProblem('', '')).toBeNull()
    expect(xmlLimitProblem('', 'not a name')).toBeNull()
    expect(xmlLimitProblem('attribute', 'ui:maxlen')).toBeNull()
    expect(xmlLimitProblem('attribute', ' ')).toBe('Name the attribute that holds the character limit.')
    expect(xmlLimitProblem('tag', '')).toBe('Name the tag that holds the character limit.')
    expect(xmlLimitProblem('attribute', 'max len')).toBe('"max len" is not an attribute name.')
    expect(xmlLimitProblem('tag', '1max')).toBe('"1max" is not an element name.')
  })

  it('shows the problem under the limit field', () => {
    const form = { name: 'Strings', format: 'xml', extensions: [], options: { ...valuesOf(undefined), xmlLimitKind: 'tag', xmlLimitName: '' } }
    const result = filterProfileSchema.safeParse(form)
    expect(result.success).toBe(false)
    expect(result.error?.issues.map(i => `${i.path.join('.')}: ${i.message}`))
      .toEqual(['options.xmlLimitName: Name the tag that holds the character limit.'])
  })
})

describe('InDesign options', () => {
  it('translate parent pages by default and keep only the format\'s own field', () => {
    expect(optionsOf('idml', valuesOf(undefined))).toEqual({ idml: DEFAULT_IDML })
    expect(DEFAULT_IDML).toEqual({ parent_pages: true })
    expect(Object.keys(optionsOf('svg', valuesOf({ idml: { parent_pages: false } })))).not.toContain('idml')
  })

  it('round-trip stored options and are summed up in one line', () => {
    const stored = { idml: { parent_pages: false } }
    expect(optionsOf('idml', valuesOf(stored))).toEqual(stored)
    expect(optionsSummary('idml', stored)).toBe('Parent pages skipped')
    expect(optionsSummary('idml', { idml: DEFAULT_IDML })).toBe('Parent pages translated')
  })
})

describe('regex text (regex) configurations', () => {
  const form = (patch: object = {}) => ({
    name: 'Strings2', format: 'regex', extensions: ['.strings2'],
    options: { ...valuesOf(undefined), regexRules: [{ name: 'Entry', pattern: String.raw`^(?P<key>\w+)=(?P<source>.*)$` }] }, ...patch,
  })
  const messages = (v: unknown) => {
    const r = filterProfileSchema.safeParse(v)
    return r.success ? [] : r.error.issues.map(i => `${i.path.join('.')}: ${i.message}`)
  }

  it('sends the rules, trimmed and without empty or repeated patterns, and tag patterns', () => {
    const v = { ...valuesOf(undefined), regexRules: [{ name: ' Entry ', pattern: '(?P<source>a)' }, { name: '', pattern: '' }, { name: 'Again', pattern: '(?P<source>a)' }] }
    expect(optionsOf('regex', v)).toEqual({ tag_patterns: [], regex: { rules: [{ name: 'Entry', pattern: '(?P<source>a)' }] } })
    expect(Object.keys(optionsOf('txt', v))).not.toContain('regex')
    expect(valuesOf({ regex: { rules: [{ name: 'A', pattern: '(?P<source>a)' }] } }).regexRules).toEqual([{ name: 'A', pattern: '(?P<source>a)' }])
  })

  it('summarizes the rules', () => {
    expect(optionsSummary('regex', { regex: { rules: [{ name: '', pattern: '(?P<source>a)' }] } })).toBe('1 rule')
    expect(optionsSummary('regex', { regex: { rules: [{ name: '', pattern: '(?P<source>a)' }, { name: '', pattern: '(?P<source>b)' }] }, tag_patterns: [{ name: '', pattern: '%s' }] }))
      .toBe('2 rules · 1 tag pattern')
  })

  it('needs an ending, a rule, and a source group in every rule', () => {
    expect(messages(form())).toEqual([])
    expect(messages(form({ extensions: [] }))).toEqual(['extensions: Add at least one file ending: a regex text configuration reads only files with its endings.'])
    expect(messages(form({ options: valuesOf(undefined) }))).toEqual(['options.regexRules: Add at least one rule with a source group.'])
    const noSource = { ...valuesOf(undefined), regexRules: [{ name: '', pattern: '(?<source>a)' }, { name: '', pattern: String.raw`^(\w+)=(.*)$` }] }
    expect(messages(form({ options: noSource }))).toEqual(['options.regexRules: Rule 2 needs a group named source, such as (?P<source>.+).'])
    // Other formats need neither.
    expect(messages(form({ format: 'txt', extensions: [], options: valuesOf(undefined) }))).toEqual([])
  })

  it('offers presets that read their example', () => {
    for (const p of REGEX_RULE_PRESETS) {
      // JavaScript writes a named group (?<name>…), Go also (?P<name>…).
      const re = new RegExp(p.pattern.replaceAll('(?P<', '(?<'), 'm')
      const example = p.example.replaceAll('⇥', '\t')
      expect(re.exec(example)?.groups?.source, p.name).toBe('Welcome')
      expect(re.test(''), `${p.name} matches empty text`).toBe(false)
    }
  })
})
