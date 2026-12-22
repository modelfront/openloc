// The file formats filter profiles exist for, in display order, with their
// labels and the extensions they cover. Kept in step with
// internal/filterprofile.Formats.

export type FilterFormat = 'html' | 'xlsx' | 'json_i18n' | 'po' | 'txt' | 'markdown' | 'mdx' | 'xml' | 'svg' | 'flare' | 'idml' | 'regex'

export const FILTER_FORMATS: readonly FilterFormat[] = ['html', 'xlsx', 'json_i18n', 'po', 'txt', 'markdown', 'mdx', 'xml', 'svg', 'flare', 'idml', 'regex']

/** Formats a project, template or org default may name a configuration for
 *  (internal/filterprofile Pickable): regex text is reached only by its
 *  configurations' extra file endings. */
export const PICKABLE_FILTER_FORMATS: readonly FilterFormat[] = FILTER_FORMATS.filter(f => f !== 'regex')

export const isPickableFilterFormat = (format: string) => (PICKABLE_FILTER_FORMATS as readonly string[]).includes(format)

export const FILTER_FORMAT_LABELS: Record<FilterFormat, string> = {
  html: 'HTML',
  xlsx: 'Excel',
  json_i18n: 'JSON',
  po: 'PO',
  txt: 'Plain text',
  markdown: 'Markdown',
  mdx: 'MDX',
  xml: 'XML',
  svg: 'SVG',
  flare: 'MadCap Flare',
  idml: 'InDesign',
  regex: 'Regex text',
}

/** The help page that lists every supported file format, with or without configurations. */
export const SUPPORTED_FORMATS_DOC_PATH = '/docs/reference/file-formats'

/** Extensions per format, for the picker's hint. */
export const FILTER_FORMAT_EXTENSIONS: Record<FilterFormat, string> = {
  html: '.html, .htm',
  xlsx: '.xlsx',
  json_i18n: '.json',
  po: '.po, .pot',
  txt: '.txt',
  markdown: '.md',
  mdx: '.mdx',
  xml: '.xml',
  svg: '.svg',
  flare: '.htm, .html, .flsnp, .flmsp, .fltoc, .flbrs, .flvar, .flglo, .flmco, .flpgl, .fllng, .fltar',
  idml: '.idml',
  // None of its own: only its configurations' extra endings.
  regex: '',
}

/** What a format's extensions leave out, where it matters. */
export const FILTER_FORMAT_NOTES: Partial<Record<FilterFormat, string>> = {
  html: 'Not MadCap Flare topics: those are read with a MadCap Flare configuration.',
  xml: 'Not Android string resources: those are read on their own and have no file configurations.',
  flare: 'An .htm or .html file is a Flare topic when its html element declares the MadCap namespace. A page of a built output is read as HTML.',
  regex: 'Only files with the extra file endings of a configuration. Its rules say what to translate.',
}

/** The extensions that are always MadCap Flare files (internal/parser
 *  flareExtensions); a topic is an .htm file, told apart by its content. */
const FLARE_EXTENSIONS = ['flsnp', 'flmsp', 'fltoc', 'flbrs', 'flvar', 'flglo', 'flmco', 'flpgl', 'fllng', 'fltar']

/** The extensions (the format's own, then a configuration's extra ones) with
 *  the format's note, for a one-line hint. */
export function filterFormatHint(format: FilterFormat, extraEndings: readonly string[] = []): string {
  // Regex text reads only its own endings: the list says it all.
  if (format === 'regex') return extraEndings.length ? extraEndings.join(', ') : 'only the endings you add below.'
  const files = [FILTER_FORMAT_EXTENSIONS[format], ...extraEndings].filter(Boolean).join(', ')
  const note = FILTER_FORMAT_NOTES[format]
  if (!note) return files
  return files ? `${files}. ${note}` : note
}

/** Formats whose strings may hold HTML ("Strings contain HTML"). */
export const INLINE_HTML_FORMATS: readonly FilterFormat[] = ['json_i18n', 'po', 'txt', 'xlsx']

/** Formats whose profiles have tag patterns (internal/parser TagPatternFormat). */
export const TAG_PATTERN_FORMATS: readonly FilterFormat[] = ['json_i18n', 'po', 'txt', 'xlsx', 'markdown', 'mdx', 'svg', 'regex']

/** The Files tab shows the name Regex text, not its code regex. */
export function fileFormatLabel(format: string): string {
  return format === 'regex' ? 'REGEX TEXT' : format.toUpperCase()
}

export function isFilterFormat(v: string): v is FilterFormat {
  return (FILTER_FORMATS as readonly string[]).includes(v)
}

/** The org's extra file endings (".arb"), each to the file configuration
 *  that reads it (internal/filterprofile normalizeExtensions). */
export type FileEndings = ReadonlyMap<string, { id: number; format: string }>

/** The extra file endings of `profiles`. */
export function fileEndingsOf(profiles: readonly { id: number; format: string; extensions?: string[] | null }[]): FileEndings {
  const out = new Map<string, { id: number; format: string }>()
  for (const p of profiles) for (const ext of p.extensions ?? []) out.set(ext, { id: p.id, format: p.format })
  return out
}

/** A file name's ending, lower case with the dot; "" when it has none. */
export function fileEnding(name: string): string {
  const dot = name.lastIndexOf('.')
  return dot < 0 ? '' : name.slice(dot).toLowerCase()
}

/** The org's file configuration that reads a file by its ending. It comes
 *  before OpenLoc's own endings, as on the server (filterprofile.DetectFormat),
 *  so an ending OpenLoc learns after an org stored it keeps the org's
 *  configuration. */
export function endingProfileOf(name: string, endings?: FileEndings): { id: number; format: FilterFormat } | null {
  const hit = endings?.get(fileEnding(name))
  return hit && isFilterFormat(hit.format) ? { id: hit.id, format: hit.format } : null
}

/** The filter format of an uploaded file's name; null when it has no filter
 *  profiles. An ending an org's configuration names, in `endings`, is that
 *  configuration's format. A .xml file may be Android string resources, which
 *  have none: the server decides from the content and refuses a pick for
 *  those. An .htm or .html file may be a MadCap Flare topic: the upload
 *  inspects it. */
export function filterFormatOfFilename(name: string, endings?: FileEndings): FilterFormat | null {
  return endingProfileOf(name, endings)?.format ?? knownFilterFormat(name)
}

function knownFilterFormat(name: string): FilterFormat | null {
  const ext = name.toLowerCase().split('.').pop() ?? ''
  if (FLARE_EXTENSIONS.includes(ext)) return 'flare'
  switch (ext) {
    case 'html':
    case 'htm':
      return 'html'
    case 'xlsx':
      return 'xlsx'
    case 'json':
      return 'json_i18n'
    case 'po':
    case 'pot':
      return 'po'
    case 'txt':
      return 'txt'
    case 'md':
      return 'markdown'
    case 'mdx':
      return 'mdx'
    case 'xml':
      return 'xml'
    case 'svg':
      return 'svg'
    case 'idml':
      return 'idml'
    default:
      return null
  }
}

/** The format a file is read as: by its name, except that an .htm or .html
 *  file the server inspected as a MadCap Flare topic is Flare. */
export function uploadFilterFormat(name: string, inspected?: { format: string }, endings?: FileEndings): FilterFormat | null {
  const byName = filterFormatOfFilename(name, endings)
  return byName === 'html' && inspected?.format === 'flare' ? 'flare' : byName
}

/** Whether the server reads this file's format from its content before the
 *  upload (an .htm or .html file may be a Flare topic) or checks it for
 *  tracked changes (any Flare file). */
export function isMarkupFilename(name: string): boolean {
  const format = filterFormatOfFilename(name)
  return format === 'html' || format === 'flare'
}
