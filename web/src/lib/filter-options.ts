// A filter profile's options as the editor holds them, as the API stores
// them, and as one line of the list. Mirrors internal/filterprofile's
// normalized(): only the format's fields, inline HTML on by default, lists
// trimmed and de-duplicated, column letters upper-cased.

import { z } from 'zod'
import type { FilterOptions, FilterXLSXRules, RegexRule, TagPattern, XLSXTargetColumn } from '@/api'
import { FILTER_FORMATS, INLINE_HTML_FORMATS, TAG_PATTERN_FORMATS, type FilterFormat } from './filter-formats'
import { SOURCE_FILE_EXTENSIONS } from './source-file-formats'

/** One element's translated attributes, as the HTML and XML editors list them. */
export interface AttributeRow {
  element: string
  attributes: string[]
}

/** The options of every format, flat, as the editor's form holds them. */
export interface FilterOptionValues {
  inlineHTML: boolean
  sheets: string[]
  headerRow: boolean
  columns: string[]
  /** Each target language's column, next to the one source column in `columns`. */
  targetColumns: XLSXTargetColumn[]
  /** The letter of the column whose cell is its row's context; '' for none. */
  contextColumn: string
  /** The letter of the column whose cell is the most characters its row's translation may have; '' for none. */
  limitColumn: string
  htmlAttributes: AttributeRow[]
  metaDescription: boolean
  skipPre: boolean
  xmlInline: string[]
  /** "name=value" markers. */
  xmlNoTranslate: string[]
  xmlRefElements: string[]
  xmlRefAttributes: string[]
  xmlSkip: string[]
  /** Translated attributes per element; the element "*" is every element. */
  xmlAttributes: AttributeRow[]
  /** Where an XML file stores its character limit: 'attribute', 'tag', or '' for none. */
  xmlLimitKind: string
  /** The name of that attribute or tag. */
  xmlLimitName: string
  svgSkip: string[]
  /** "name=value" markers. */
  svgNoTranslate: string[]
  svgTitleDesc: boolean
  /** InDesign: translate the text placed only on parent pages. */
  idmlParentPages: boolean
  /** Regular expressions whose matches become protected tags. */
  tagPatterns: TagPattern[]
  /** JSON: regular expressions on the dotted key path; a matched key is not translated. */
  jsonExcludeKeys: string[]
  /** Regex text: the rules whose named groups say what to translate. */
  regexRules: RegexRule[]
}

/** The server's caps (internal/filterprofile). */
export const MAX_TAG_PATTERNS = 20
export const MAX_TAG_PATTERN = 200
export const MAX_KEY_PATTERNS = 20
export const MAX_KEY_PATTERN = 200
export const MAX_REGEX_RULES = 20
export const MAX_REGEX_RULE = 1000

/** Common patterns the editor adds in one click, with an example of what each protects. */
export const TAG_PATTERN_PRESETS: readonly (TagPattern & { example: string })[] = [
  { name: 'Template output', pattern: String.raw`\{\{[\s\S]*?\}\}`, example: '{{ user.name }}' },
  { name: 'Template tag', pattern: String.raw`\{%[\s\S]*?%\}`, example: '{% if paid %}' },
  { name: 'Placeholder', pattern: String.raw`\{[^{}\s]+\}`, example: '{count}, {0}' },
  { name: 'Square brackets', pattern: String.raw`\[[^\[\]]+\]`, example: '[button]' },
  { name: 'printf placeholder', pattern: String.raw`%(?:\d+\$)?[-+ 0#]*\d*(?:\.\d+)?[sdif]`, example: '%s, %1$d' },
]

/** Common regex text rules, written as Go RE2 patterns, with an example line each reads. */
export const REGEX_RULE_PRESETS: readonly (TagPattern & { example: string })[] = [
  { name: 'Key = text', pattern: String.raw`^[ \t]*(?P<key>[^=#;\s][^=\n]*?)[ \t]*=[ \t]*(?P<source>.*)$`, example: 'title = Welcome' },
  { name: 'Quoted text', pattern: String.raw`"(?P<source>(?:[^"\\\n]|\\.)*)"`, example: '"Welcome"' },
  { name: 'Key, text and translation in tabs', pattern: String.raw`^(?P<key>[^\t\n]*)\t(?P<source>[^\t\n]*)\t(?P<target>[^\t\n]*)$`, example: 'title⇥Welcome⇥Bienvenue' },
]

// The parser's defaults (internal/parser DefaultHTMLOptions,
// DefaultXMLOptions, DefaultFlareOptions, DefaultSVGOptions and
// DefaultIDMLOptions): what a new HTML, XML, MadCap Flare, SVG or InDesign
// profile starts with.
export const DEFAULT_HTML_ATTRIBUTES: Record<string, string[]> = {
  a: ['title'], abbr: ['title'], img: ['alt', 'title'], input: ['alt', 'value', 'title', 'placeholder'], td: ['abbr'], th: ['abbr'],
}
export const DEFAULT_XML: Omit<Required<NonNullable<FilterOptions['xml']>>, 'limit'> = {
  inline_elements: ['b', 'i', 'em', 'strong', 'u', 'sup', 'sub', 'br', 'span', 'a', 'code', 'tt', 'small', 'big'],
  no_translate: [{ name: 'translate', value: 'no' }, { name: 'translatable', value: 'false' }],
  ref_elements: ['meta-ref'],
  ref_attributes: ['linkid'],
  skip_elements: [],
  attributes: {},
}
/** A MadCap Flare profile's defaults (internal/parser DefaultFlareOptions): XML
 *  options, with names written without the MadCap: prefix. */
export const DEFAULT_FLARE: typeof DEFAULT_XML = {
  inline_elements: [
    'b', 'i', 'em', 'strong', 'u', 'sup', 'sub', 'br', 'span', 'a', 'code', 'tt', 'small', 'big',
    'img', 'kbd', 'var', 'samp', 'cite', 'q', 'abbr', 'mark', 's', 'font',
    'variable', 'snippetText', 'conditionalText', 'keyword', 'concept', 'conceptLink',
    'annotation', 'toggler', 'footnote', 'glossaryTerm', 'xref',
    'expanding', 'expandingHead', 'expandingBody', 'popup', 'popupHead', 'popupBody', 'dropDownHotspot',
  ],
  no_translate: [{ name: 'translate', value: 'no' }, { name: 'Type', value: 'DateTime' }],
  ref_elements: ['xref'],
  ref_attributes: [],
  skip_elements: ['script', 'style', 'pre', 'codeSnippetBody', 'codeSnippetCopyButton'],
  attributes: { TocEntry: ['Title'], keyword: ['term'], '*': ['alt', 'title'] },
}
export const DEFAULT_SVG: Required<NonNullable<FilterOptions['svg']>> = {
  skip_elements: [],
  no_translate: [{ name: 'translate', value: 'no' }],
  title_and_desc: true,
}
export const DEFAULT_IDML: Required<NonNullable<FilterOptions['idml']>> = {
  parent_pages: true,
}

/** Lines and links inside an SVG text: tags of its segment, which cannot be
 *  skipped (internal/parser SVGInlineElements). */
const SVG_INLINE_ELEMENTS = ['tspan', 'textPath', 'a', 'tref', 'altGlyph']

/** An XML-style name: a letter, '_' or ':' first, then also digits, '-' and '.'. */
const NAME_RE = /^[\p{L}_:][\p{L}\d_:.-]*$/u
export const isMarkupName = (n: string) => NAME_RE.test(n) && n.length <= 100
/** Attributes a translator may set: text a reader sees or hears, plus value
 *  on an input. The server's allowlist (internal/parser htmlTextAttr). */
const TEXT_ATTRS = new Set(['alt', 'title', 'placeholder', 'abbr', 'label', 'summary', 'aria-label', 'aria-description', 'aria-placeholder', 'aria-roledescription', 'aria-valuetext'])
/** Elements that configure the page: none of their attributes is translated. */
const CONFIG_ELEMENTS = new Set(['meta', 'link', 'base', 'html', 'head'])
function isTextHTMLAttribute(element: string, attribute: string): boolean {
  const name = attribute.toLowerCase()
  return TEXT_ATTRS.has(name) || (name === 'value' && element.toLowerCase() === 'input')
}

/** The element name that stands for every element in an XML profile's
 *  translated attributes (internal/parser XMLAnyElement). */
const XML_ANY_ELEMENT = '*'
/** XML attributes that are never text, by name without prefix, in lower case:
 *  identifiers, links, the language and styles (internal/parser
 *  xmlNeverTextAttrs). */
const XML_NEVER_TEXT_ATTRS = new Set(['xmlns', 'id', 'lang', 'space', 'base', 'href', 'src', 'class', 'style'])
/** Whether an XML attribute can never be translated, in any case: one of the
 *  names above, or the shape of an event handler, "on" and then letters only,
 *  which a browser runs as script (internal/parser XMLNeverTextAttribute). */
const isXMLNeverTextAttribute = (name: string) => XML_NEVER_TEXT_ATTRS.has(name.toLowerCase()) || /^on[a-z]+$/i.test(name)

/** Excel's limits: a sheet name has 1 to 31 characters, the last column is XFD. */
export const MAX_SHEET_NAME = 31
const MAX_COLUMN = 16384
/** The server's cap on a profile name. */
export const MAX_NAME = 100

/** The most extra file endings a configuration has (internal/filterprofile MaxExtensions). */
export const MAX_FILE_ENDINGS = 20

export const hasInlineHTML = (format: FilterFormat) => INLINE_HTML_FORMATS.includes(format)
export const hasTagPatterns = (format: FilterFormat) => TAG_PATTERN_FORMATS.includes(format)

/** Tag patterns as stored: names trimmed, empty and repeated patterns dropped. A pattern keeps its spaces. */
export function tagPatternsOf(rows: TagPattern[]): TagPattern[] {
  const out: TagPattern[] = []
  for (const r of rows) {
    if (r.pattern && !out.some(o => o.pattern === r.pattern)) out.push({ name: r.name.trim(), pattern: r.pattern })
  }
  return out
}

/** The 1-based number of a column letter ("A" = 1, "AA" = 27); 0 when it is not one. */
export function columnNumber(letters: string): number {
  if (!/^[A-Z]{1,3}$/.test(letters)) return 0
  let n = 0
  for (const ch of letters) n = n * 26 + (ch.charCodeAt(0) - 64)
  return n <= MAX_COLUMN ? n : 0
}

function uniqueTrimmed(values: string[], upper: boolean): string[] {
  const out: string[] = []
  for (const raw of values) {
    const v = upper ? raw.trim().toUpperCase() : raw.trim()
    if (v && !out.includes(v)) out.push(v)
  }
  return out
}

/** "FR C": a target column's language, upper-cased like every code in the app, then its letter. */
export function targetColumnLabel(t: XLSXTargetColumn, joiner = ' '): string {
  return `${t.language.toUpperCase()}${joiner}${t.column}`
}

/** Target column rows as stored: trimmed, column upper-cased, empty rows dropped. */
function targetColumnsOf(rows: XLSXTargetColumn[]): XLSXTargetColumn[] {
  return rows
    .map(r => ({ language: r.language.trim(), column: r.column.trim().toUpperCase() }))
    .filter(r => r.language || r.column)
}

/**
 * The first problem with target columns, as the server words it
 * (internal/parser ValidateXLSXTargets); null when there is none.
 */
export function targetColumnsProblem(columns: string[], rows: XLSXTargetColumn[]): string | null {
  const targets = targetColumnsOf(rows)
  if (targets.length === 0) return null
  const sources = uniqueTrimmed(columns, true)
  if (sources.length !== 1) return 'Choose exactly one source column for the translations to go next to.'
  const owner = new Map<string, string>()
  const langs = new Set<string>()
  for (const t of targets) {
    if (!t.language) return `Choose the language for column ${t.column}.`
    if (!columnNumber(t.column)) return `"${t.column}" is not a column, such as C.`
    if (t.column === sources[0]) return `Column ${t.column} holds the source text, so ${t.language} cannot be written into it.`
    if (langs.has(t.language)) return `${t.language} has two target columns.`
    const other = owner.get(t.column)
    if (other) return `Column ${t.column} is the target of both ${other} and ${t.language}.`
    langs.add(t.language)
    owner.set(t.column, t.language)
  }
  return null
}

/**
 * The problem with a context column, as the server words it (internal/parser
 * ValidateXLSXContextColumn); null when there is none. '' is no context column.
 */
export function contextColumnProblem(context: string, columns: string[], targets: XLSXTargetColumn[]): string | null {
  return infoColumnProblem(context, 'context', 'D', columns, targets)
}

/**
 * The problem with a character limit column, as the server words it
 * (internal/parser ValidateXLSXLimitColumn); null when there is none. '' is
 * no limit column.
 */
export function limitColumnProblem(limit: string, context: string, columns: string[], targets: XLSXTargetColumn[]): string | null {
  const problem = infoColumnProblem(limit, 'the character limit', 'E', columns, targets)
  if (problem) return problem
  const c = limit.trim().toUpperCase()
  return c && c === context.trim().toUpperCase() ? `Column ${c} is both context and the character limit. Choose one.` : null
}

/**
 * The checks every column that is read and never translated shares: a real
 * column, and none of the columns to translate or the target columns. `role`
 * is what the column holds and `example` a letter to suggest.
 */
function infoColumnProblem(letter: string, role: string, example: string, columns: string[], targets: XLSXTargetColumn[]): string | null {
  const c = letter.trim().toUpperCase()
  if (!c) return null
  if (!columnNumber(c)) return `"${c}" is not a column, such as ${example}.`
  if (uniqueTrimmed(columns, true).includes(c)) return `Column ${c} is both translated and ${role}. Choose one.`
  if (targetColumnsOf(targets).some(t => t.column === c)) return `Column ${c} is both a target and ${role}. Choose one.`
  return null
}

/** Stored attributes as editor rows, by element name. */
function attributeRows(attributes: Record<string, string[]>): AttributeRow[] {
  return Object.entries(attributes)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([element, names]) => ({ element, attributes: [...names] }))
}

/** Editor rows as stored: names trimmed (lower-cased for HTML, whose names
 *  are case-insensitive), an element named twice merged, empty rows dropped. */
function attributesOf(rows: AttributeRow[], lower: boolean): Record<string, string[]> {
  const fold = (s: string) => (lower ? s.trim().toLowerCase() : s.trim())
  const attributes: Record<string, string[]> = {}
  for (const row of [...rows].sort((a, b) => a.element.localeCompare(b.element))) {
    const element = fold(row.element)
    const names = uniqueTrimmed([...(attributes[element] ?? []), ...row.attributes.map(fold)], false)
    if (element && names.length) attributes[element] = names
  }
  return attributes
}

/** Whether a format's profile holds XML options: generic XML and MadCap Flare. */
export const hasXMLOptions = (format: FilterFormat) => format === 'xml' || format === 'flare'

type XMLValues = Pick<
  FilterOptionValues,
  'xmlInline' | 'xmlNoTranslate' | 'xmlRefElements' | 'xmlRefAttributes' | 'xmlSkip' | 'xmlAttributes' | 'xmlLimitKind' | 'xmlLimitName'
>

/** The editor's XML fields for stored XML options. */
function xmlValues(xml: NonNullable<FilterOptions['xml']>): XMLValues {
  return {
    xmlInline: [...xml.inline_elements],
    xmlNoTranslate: xml.no_translate.map(markerText),
    xmlRefElements: [...xml.ref_elements],
    xmlRefAttributes: [...xml.ref_attributes],
    xmlSkip: [...xml.skip_elements],
    // A profile stored without attributes has none.
    xmlAttributes: attributeRows(xml.attributes ?? {}),
    xmlLimitKind: xml.limit?.kind ?? '',
    xmlLimitName: xml.limit?.name ?? '',
  }
}

/** The XML fields a new profile of format starts with: generic XML and
 *  MadCap Flare share the fields, each with defaults of its own. */
export const xmlDefaultValues = (format: FilterFormat): XMLValues => xmlValues(format === 'flare' ? DEFAULT_FLARE : DEFAULT_XML)

/** The editor's values for stored options; a format's missing fields take their defaults. */
export function valuesOf(options: FilterOptions | undefined): FilterOptionValues {
  const html = options?.html
  const svg = options?.svg ?? DEFAULT_SVG
  return {
    inlineHTML: options?.inline_html ?? true,
    sheets: [...(options?.xlsx?.sheets ?? [])],
    headerRow: options?.xlsx?.header_row ?? false,
    columns: [...(options?.xlsx?.columns ?? [])],
    targetColumns: (options?.xlsx?.target_columns ?? []).map(t => ({ ...t })),
    contextColumn: options?.xlsx?.context_column ?? '',
    limitColumn: options?.xlsx?.limit_column ?? '',
    htmlAttributes: attributeRows(html?.attributes ?? DEFAULT_HTML_ATTRIBUTES),
    metaDescription: html?.meta_description ?? true,
    skipPre: html?.skip_pre ?? true,
    ...xmlValues(options?.xml ?? DEFAULT_XML),
    svgSkip: [...svg.skip_elements],
    svgNoTranslate: svg.no_translate.map(markerText),
    svgTitleDesc: svg.title_and_desc,
    idmlParentPages: (options?.idml ?? DEFAULT_IDML).parent_pages,
    tagPatterns: (options?.tag_patterns ?? []).map(p => ({ ...p })),
    jsonExcludeKeys: [...(options?.json?.exclude_keys ?? [])],
    regexRules: (options?.regex?.rules ?? []).map(r => ({ ...r })),
  }
}

/** {name: "translate", value: "no"} → "translate=no". */
const markerText = (m: { name: string; value: string }) => `${m.name}=${m.value}`

/** Markers as stored: trimmed, de-duplicated, nameless ones dropped. */
const markersOf = (texts: string[]) => uniqueTrimmed(texts, false).map(parseMarker).filter(m => m.name)

/** "translate=no" → {name: "translate", value: "no"}; the value may be empty. */
export function parseMarker(text: string): { name: string; value: string } {
  const i = text.indexOf('=')
  return i < 0 ? { name: text.trim(), value: '' } : { name: text.slice(0, i).trim(), value: text.slice(i + 1).trim() }
}

/** The options a save sends for format: its own fields only, normalized. */
export function optionsOf(format: FilterFormat, v: FilterOptionValues): FilterOptions {
  const out: FilterOptions = {}
  if (hasInlineHTML(format)) out.inline_html = v.inlineHTML
  if (hasTagPatterns(format)) out.tag_patterns = tagPatternsOf(v.tagPatterns)
  if (format === 'xlsx') {
    out.xlsx = {
      sheets: uniqueTrimmed(v.sheets, false), header_row: v.headerRow, columns: uniqueTrimmed(v.columns, true),
      target_columns: targetColumnsOf(v.targetColumns), context_column: v.contextColumn.trim().toUpperCase(),
      limit_column: v.limitColumn.trim().toUpperCase(),
    }
  }
  if (format === 'html') {
    out.html = { attributes: attributesOf(v.htmlAttributes, true), meta_description: v.metaDescription, skip_pre: v.skipPre }
  }
  if (hasXMLOptions(format)) {
    out.xml = {
      inline_elements: uniqueTrimmed(v.xmlInline, false),
      no_translate: markersOf(v.xmlNoTranslate),
      ref_elements: uniqueTrimmed(v.xmlRefElements, false),
      ref_attributes: uniqueTrimmed(v.xmlRefAttributes, false),
      skip_elements: uniqueTrimmed(v.xmlSkip, false),
      attributes: attributesOf(v.xmlAttributes, false),
    }
    // Names are matched by their local part: a namespace prefix is dropped.
    const name = v.xmlLimitName.trim()
    if (v.xmlLimitKind) out.xml.limit = { kind: v.xmlLimitKind, name: name.slice(name.lastIndexOf(':') + 1) }
  }
  if (format === 'svg') {
    out.svg = { skip_elements: uniqueTrimmed(v.svgSkip, false), no_translate: markersOf(v.svgNoTranslate), title_and_desc: v.svgTitleDesc }
  }
  if (format === 'idml') out.idml = { parent_pages: v.idmlParentPages }
  if (format === 'json_i18n') out.json = { exclude_keys: uniqueTrimmed(v.jsonExcludeKeys, false) }
  if (format === 'regex') out.regex = { rules: tagPatternsOf(v.regexRules) }
  return out
}

/** Rules that choose nothing: the upload asks which columns to translate. */
export function xlsxRulesEmpty(r: FilterXLSXRules | undefined): boolean {
  return !r || (r.sheets.length === 0 && !r.header_row && r.columns.length === 0 && r.target_columns.length === 0
    && !r.context_column && !r.limit_column)
}

/** "B, C, D" — at most `max` items, then "+N more". */
function listText(items: string[], max = 4): string {
  return items.length <= max ? items.join(', ') : `${items.slice(0, max).join(', ')} +${items.length - max} more`
}

/** One line for the list: what the profile does with a file. */
export function optionsSummary(format: FilterFormat, options: FilterOptions | undefined): string {
  if (format === 'html') {
    const v = valuesOf(options)
    const elements = v.htmlAttributes.map(r => r.element)
    return [
      elements.length ? `Attributes of ${listText(elements)}` : 'No attributes',
      v.metaDescription ? 'meta description' : 'no meta description',
      v.skipPre ? '<pre> kept as is' : '<pre> translated',
    ].join(' · ')
  }
  if (hasXMLOptions(format)) {
    const v = valuesOf(options)
    const parts = [`${v.xmlInline.length} inline ${v.xmlInline.length === 1 ? 'element' : 'elements'}`]
    if (v.xmlSkip.length) parts.push(`skips ${listText(v.xmlSkip)}`)
    if (v.xmlNoTranslate.length) parts.push(listText(v.xmlNoTranslate))
    const elements = v.xmlAttributes.map(r => (r.element === XML_ANY_ELEMENT ? 'every element' : r.element))
    if (elements.length) parts.push(`attributes of ${listText(elements)}`)
    if (v.xmlLimitKind) parts.push(`character limit in the ${v.xmlLimitName} ${v.xmlLimitKind}`)
    return parts.join(' · ')
  }
  const patterns = hasTagPatterns(format) ? (options?.tag_patterns?.length ?? 0) : 0
  const patternText = patterns ? [`${patterns} tag ${patterns === 1 ? 'pattern' : 'patterns'}`] : []
  if (format === 'svg') {
    const v = valuesOf(options)
    const parts = [v.svgTitleDesc ? 'Title and description' : 'No title or description']
    if (v.svgSkip.length) parts.push(`skips ${listText(v.svgSkip)}`)
    if (v.svgNoTranslate.length) parts.push(listText(v.svgNoTranslate))
    return [...parts, ...patternText].join(' · ')
  }
  if (format === 'idml') return valuesOf(options).idmlParentPages ? 'Parent pages translated' : 'Parent pages skipped'
  if (format === 'regex') {
    const rules = options?.regex?.rules.length ?? 0
    return [rules === 1 ? '1 rule' : `${rules} rules`, ...patternText].join(' · ')
  }
  if (!hasInlineHTML(format)) return patternText[0] ?? 'Default reading'
  const parts: string[] = []
  if (format === 'xlsx') {
    const r = options?.xlsx
    if (xlsxRulesEmpty(r)) {
      parts.push('Upload asks for columns')
    } else if (r) {
      if (r.sheets.length) parts.push(`${r.sheets.length === 1 ? 'Sheet' : 'Sheets'} ${listText(r.sheets)}`)
      parts.push(r.columns.length ? `${r.columns.length === 1 ? 'Column' : 'Columns'} ${listText(r.columns)}` : 'Every text cell')
      if (r.target_columns.length) parts.push(`Translations in ${listText(r.target_columns.map(t => targetColumnLabel(t)))}`)
      if (r.context_column) parts.push(`context in ${r.context_column}`)
      if (r.limit_column) parts.push(`limit in ${r.limit_column}`)
      if (r.header_row) parts.push('header row')
    }
  }
  parts.push((options?.inline_html ?? true) ? 'Strings contain HTML' : 'Plain text strings')
  const keys = format === 'json_i18n' ? (options?.json?.exclude_keys ?? []) : []
  if (keys.length) parts.push(`leaves out ${listText(keys)}`)
  return [...parts, ...patternText].join(' · ')
}

function namesRefine(kind: 'element' | 'attribute') {
  return (names: string[], ctx: z.RefinementCtx) => {
    const bad = names.find(n => !isMarkupName(n.trim()))
    if (bad !== undefined) ctx.addIssue({ code: 'custom', message: `"${bad}" is not an ${kind} name.` })
  }
}

/** Why an XML character limit cannot be saved, or null. No kind is no limit: its name is not stored. */
export function xmlLimitProblem(kind: string, name: string): string | null {
  if (!kind) return null
  const local = name.trim().slice(name.trim().lastIndexOf(':') + 1)
  if (!local) return `Name the ${kind} that holds the character limit.`
  return isMarkupName(local) ? null : `"${name.trim()}" is not ${kind === 'tag' ? 'an element' : 'an attribute'} name.`
}

function markersRefine(markers: string[], ctx: z.RefinementCtx) {
  // An empty value would match every element without the attribute.
  const bad = markers.find(m => !isMarkupName(parseMarker(m).name) || parseMarker(m).value === '')
  if (bad !== undefined) ctx.addIssue({ code: 'custom', message: `"${bad}" is not a marker: write attribute=value, such as translate=no.` })
}

/** The shape of an extra file ending as stored: a dot, then letters, digits,
 *  - and _ (internal/filterprofile extensionPattern). */
const FILE_ENDING = /^\.[a-z0-9][a-z0-9_-]{0,19}$/

/** A typed file ending as stored: trimmed, lower case, with its dot. */
export function normalizeFileEnding(text: string): string {
  const v = text.trim().toLowerCase()
  return v && !v.startsWith('.') ? `.${v}` : v
}

/** Endings OpenLoc reads on its own (`.zip` is a Flare package); the server
 *  refuses a few more, such as .doc. */
const KNOWN_ENDINGS = new Set<string>([...SOURCE_FILE_EXTENSIONS, '.zip'])

/** Same wording as the server. */
const notAnEnding = (ending: string) => `"${ending}" is not a file ending. Use a dot and up to 20 letters or digits, such as .arb.`

/** Adds a typed ending to the list, or says why it cannot be added. */
export function addFileEnding(endings: string[], text: string): { endings: string[] } | { error: string } {
  const e = normalizeFileEnding(text)
  if (endings.includes(e)) return { endings }
  if (!FILE_ENDING.test(e)) return { error: notAnEnding(e) }
  if (KNOWN_ENDINGS.has(e)) return { error: `OpenLoc already reads ${e} files. Add only endings it does not read.` }
  if (endings.length >= MAX_FILE_ENDINGS) return { error: `A file configuration can have at most ${MAX_FILE_ENDINGS} extra file endings.` }
  return { endings: [...endings, e] }
}

/** The editor's form: name, format (picked on create), extra file endings
 *  and the options. */
export const filterProfileSchema = z.object({
  name: z.string().trim().min(1, 'Enter a name.').max(MAX_NAME, `A name has at most ${MAX_NAME} characters.`),
  // Kept a plain string: the form starts with no format picked.
  format: z.string().refine(f => (FILTER_FORMATS as readonly string[]).includes(f), 'Choose a format.'),
  extensions: z.array(z.string()).superRefine((endings, ctx) => {
    // Only the shape: a stored ending OpenLoc has learned to read since stays,
    // and a known one is refused when it is added (addFileEnding).
    const bad = endings.find(e => !FILE_ENDING.test(e))
    if (bad !== undefined) ctx.addIssue({ code: 'custom', message: notAnEnding(bad) })
    if (endings.length > MAX_FILE_ENDINGS) ctx.addIssue({ code: 'custom', message: `A file configuration can have at most ${MAX_FILE_ENDINGS} extra file endings.` })
  }),
  options: z.object({
    inlineHTML: z.boolean(),
    sheets: z.array(z.string()).superRefine((sheets, ctx) => {
      const bad = sheets.find(s => !s.trim() || s.trim().length > MAX_SHEET_NAME)
      if (bad !== undefined) ctx.addIssue({ code: 'custom', message: `"${bad}" is not a sheet name: 1 to ${MAX_SHEET_NAME} characters.` })
    }),
    headerRow: z.boolean(),
    columns: z.array(z.string()).superRefine((columns, ctx) => {
      const bad = columns.find(c => !columnNumber(c.trim().toUpperCase()))
      if (bad !== undefined) ctx.addIssue({ code: 'custom', message: `"${bad}" is not a column letter, such as B or AA.` })
    }),
    htmlAttributes: z.array(z.object({ element: z.string(), attributes: z.array(z.string()) })).superRefine((rows, ctx) => {
      for (const row of rows) {
        const element = row.element.trim()
        if (!element && row.attributes.length === 0) continue
        if (!isMarkupName(element)) {
          ctx.addIssue({ code: 'custom', message: `"${element}" is not an element name.` })
          return
        }
        if (CONFIG_ELEMENTS.has(element.toLowerCase())) {
          ctx.addIssue({ code: 'custom', message: `The attributes of ${element} cannot be translated: it configures the page.` })
          return
        }
        const bad = row.attributes.find(a => !isMarkupName(a.trim()))
        if (bad !== undefined) {
          ctx.addIssue({ code: 'custom', message: `"${bad}" is not an attribute name.` })
          return
        }
        const unsafe = row.attributes.find(a => !isTextHTMLAttribute(element, a.trim()))
        if (unsafe !== undefined) {
          ctx.addIssue({ code: 'custom', message: `"${unsafe}" cannot be translated: only text attributes such as alt, title, placeholder, label and aria-label can, and value on an input.` })
          return
        }
      }
    }),
    metaDescription: z.boolean(),
    skipPre: z.boolean(),
    xmlInline: z.array(z.string()).superRefine(namesRefine('element')),
    xmlNoTranslate: z.array(z.string()).superRefine(markersRefine),
    xmlRefElements: z.array(z.string()).superRefine(namesRefine('element')),
    xmlRefAttributes: z.array(z.string()).superRefine(namesRefine('attribute')),
    xmlSkip: z.array(z.string()).superRefine(namesRefine('element')),
    xmlAttributes: z.array(z.object({ element: z.string(), attributes: z.array(z.string()) })).superRefine((rows, ctx) => {
      for (const row of rows) {
        const element = row.element.trim()
        if (!element && row.attributes.length === 0) continue
        if (element !== XML_ANY_ELEMENT && !isMarkupName(element)) {
          ctx.addIssue({ code: 'custom', message: `"${element}" is not an element name.` })
          return
        }
        const names = row.attributes.map(a => a.trim())
        const bad = names.find(a => !isMarkupName(a))
        if (bad !== undefined) {
          ctx.addIssue({ code: 'custom', message: `"${bad}" is not an attribute name.` })
          return
        }
        // The parser matches names without their prefix.
        const prefixed = [element, ...names].find(n => n.includes(':'))
        if (prefixed !== undefined) {
          ctx.addIssue({ code: 'custom', message: `"${prefixed}" has a prefix. Write the name without it: "${prefixed.slice(prefixed.lastIndexOf(':') + 1)}".` })
          return
        }
        const never = names.find(isXMLNeverTextAttribute)
        if (never !== undefined) {
          ctx.addIssue({ code: 'custom', message: `The attribute "${never}" cannot be translated: identifiers, links, languages, styles and scripts are never text.` })
          return
        }
      }
    }),
    xmlLimitKind: z.string(),
    xmlLimitName: z.string(),
    svgSkip: z.array(z.string()).superRefine(namesRefine('element')).superRefine((names, ctx) => {
      const inline = names.map(n => n.trim()).find(n => SVG_INLINE_ELEMENTS.includes(n))
      if (inline) ctx.addIssue({ code: 'custom', message: `${inline} is a line or a link inside a text: it cannot be skipped. Skip the text or the group around it.` })
    }),
    svgNoTranslate: z.array(z.string()).superRefine(markersRefine),
    svgTitleDesc: z.boolean(),
    idmlParentPages: z.boolean(),
    targetColumns: z.array(z.object({ language: z.string(), column: z.string() })),
    contextColumn: z.string(),
    limitColumn: z.string(),
    tagPatterns: z.array(z.object({ name: z.string(), pattern: z.string() })).superRefine((rows, ctx) => {
      const kept = tagPatternsOf(rows)
      if (kept.length > MAX_TAG_PATTERNS) ctx.addIssue({ code: 'custom', message: `A file configuration can have at most ${MAX_TAG_PATTERNS} tag patterns.` })
      const long = rows.findIndex(r => r.pattern.length > MAX_TAG_PATTERN)
      if (long >= 0) ctx.addIssue({ code: 'custom', message: `Tag pattern ${long + 1} is too long: at most ${MAX_TAG_PATTERN} characters.` })
      const unnamed = rows.findIndex(r => r.name.trim() && !r.pattern)
      if (unnamed >= 0) ctx.addIssue({ code: 'custom', message: `Tag pattern ${unnamed + 1} has a name but no pattern.` })
    }),
    jsonExcludeKeys: z.array(z.string()).superRefine((patterns, ctx) => {
      const kept = uniqueTrimmed(patterns, false)
      if (kept.length > MAX_KEY_PATTERNS) ctx.addIssue({ code: 'custom', message: `A file configuration can have at most ${MAX_KEY_PATTERNS} key patterns.` })
      const long = kept.findIndex(p => p.length > MAX_KEY_PATTERN)
      if (long >= 0) ctx.addIssue({ code: 'custom', message: `Key pattern ${long + 1} is too long: at most ${MAX_KEY_PATTERN} characters.` })
    }),
    regexRules: z.array(z.object({ name: z.string(), pattern: z.string() })).superRefine((rows, ctx) => {
      const problem = regexRulesProblem(rows)
      if (problem) ctx.addIssue({ code: 'custom', message: problem })
    }),
  }).superRefine((o, ctx) => {
    const problem = targetColumnsProblem(o.columns, o.targetColumns)
    if (problem) ctx.addIssue({ code: 'custom', path: ['targetColumns'], message: problem })
    const contextProblem = contextColumnProblem(o.contextColumn, o.columns, o.targetColumns)
    if (contextProblem) ctx.addIssue({ code: 'custom', path: ['contextColumn'], message: contextProblem })
    const limitProblem = limitColumnProblem(o.limitColumn, o.contextColumn, o.columns, o.targetColumns)
    if (limitProblem) ctx.addIssue({ code: 'custom', path: ['limitColumn'], message: limitProblem })
    const xmlLimit = xmlLimitProblem(o.xmlLimitKind, o.xmlLimitName)
    if (xmlLimit) ctx.addIssue({ code: 'custom', path: ['xmlLimitName'], message: xmlLimit })
  }),
}).superRefine((v, ctx) => {
  // A regex text configuration is reached only by its endings, and reads only what its rules find.
  if (v.format !== 'regex') return
  if (v.extensions.length === 0) ctx.addIssue({ code: 'custom', path: ['extensions'], message: 'Add at least one file ending: a regex text configuration reads only files with its endings.' })
  if (tagPatternsOf(v.options.regexRules).length === 0) ctx.addIssue({ code: 'custom', path: ['options', 'regexRules'], message: 'Add at least one rule with a source group.' })
})

/** A group named source, as Go writes it: (?P<source>…) or (?<source>…). */
const SOURCE_GROUP = /\(\?P?<source>/

/** Why regex text rules cannot be saved, or null. The server checks the
 *  rest (internal/parser ValidateRegexRule). */
export function regexRulesProblem(rows: RegexRule[]): string | null {
  if (tagPatternsOf(rows).length > MAX_REGEX_RULES) return `A file configuration can have at most ${MAX_REGEX_RULES} rules.`
  const long = rows.findIndex(r => r.pattern.length > MAX_REGEX_RULE)
  if (long >= 0) return `Rule ${long + 1} is too long: at most ${MAX_REGEX_RULE} characters.`
  const unnamed = rows.findIndex(r => r.name.trim() && !r.pattern)
  if (unnamed >= 0) return `Rule ${unnamed + 1} has a name but no pattern.`
  const noSource = rows.findIndex(r => r.pattern && !SOURCE_GROUP.test(r.pattern))
  if (noSource >= 0) return `Rule ${noSource + 1} needs a group named source, such as (?P<source>.+).`
  return null
}

export type FilterProfileForm = z.infer<typeof filterProfileSchema>

/** By format in display order; per format the built-ins first, then by name. */
export function sortFilterProfiles<T extends { format: string; builtin: boolean; name: string }>(profiles: T[]): T[] {
  const rank = (f: string) => {
    const i = (FILTER_FORMATS as readonly string[]).indexOf(f)
    return i < 0 ? FILTER_FORMATS.length : i
  }
  return [...profiles].sort((a, b) =>
    rank(a.format) - rank(b.format) || Number(b.builtin) - Number(a.builtin) || a.name.localeCompare(b.name))
}
