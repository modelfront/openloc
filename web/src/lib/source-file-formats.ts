/**
 * Accepted source-file extensions for project uploads.
 *
 * Must stay in sync with `FormatFromFilename` / `DetectFormat` in
 * `internal/parser/json_i18n.go` — an extension missing here is silently
 * unreachable from the UI even though the backend supports it.
 *
 * `.xml` covers both Android string resources and generic XML documents
 * (SCHEMA ST4, DocBook, DITA, in-house schemas); the backend picks the parser
 * by root element, so there's nothing to choose at upload time.
 *
 * `.htm` and `.html` cover MadCap Flare topics too, told apart by the MadCap
 * namespace on the root element; the other Flare files have extensions of
 * their own.
 */
/** Bilingual XLIFF extensions: plain XLIFF and the Trados, Phrase and memoQ forms. */
export const XLIFF_EXTENSIONS = ['.xliff', '.xlf', '.sdlxliff', '.mxliff', '.mqxliff'] as const

/** Whether a file name has one of the XLIFF_EXTENSIONS. */
export const isXliffFilename = (name: string) =>
  XLIFF_EXTENSIONS.some(ext => name.toLowerCase().endsWith(ext))

export const SOURCE_FILE_EXTENSIONS = [
  '.json',
  '.po',
  '.pot',
  ...XLIFF_EXTENSIONS,
  '.md',
  '.mdx',
  '.html',
  '.htm',
  '.txt',
  '.xml',
  '.strings',
  '.xlsx',
  '.docx',
  '.pptx',
  '.idml',
  '.svg',
  '.flsnp',
  '.flmsp',
  '.fltoc',
  '.flbrs',
  '.flvar',
  '.flglo',
  '.flmco',
  '.flpgl',
  '.fllng',
  '.fltar',
  '.pdf',
] as const

/** Value for an `<input type="file">` accept attribute. */
export const SOURCE_FILE_ACCEPT = SOURCE_FILE_EXTENSIONS.join(',')

/** SOURCE_FILE_ACCEPT plus the org's extra file endings. */
export function sourceFileAccept(endings: Iterable<string>): string {
  return [SOURCE_FILE_ACCEPT, ...endings].join(',')
}
