import { describe, expect, it } from 'vitest'
import { FILTER_FORMATS, FILTER_FORMAT_LABELS, fileFormatLabel, PICKABLE_FILTER_FORMATS, TAG_PATTERN_FORMATS, endingProfileOf, fileEndingsOf, filterFormatHint, filterFormatOfFilename, isMarkupFilename, uploadFilterFormat } from './filter-formats'
import { addFileEnding, normalizeFileEnding } from './filter-options'
import { SOURCE_FILE_EXTENSIONS, sourceFileAccept } from './source-file-formats'
import { isXLSXFile } from './xlsx-columns'
import { isXMLFile } from './xml-limit'

describe('MDX files', () => {
  it('are a filter format with tag patterns, picked by the .mdx extension and accepted for upload', () => {
    expect(filterFormatOfFilename('pages/Index.MDX')).toBe('mdx')
    expect(filterFormatOfFilename('notes.md')).toBe('markdown')
    expect(FILTER_FORMAT_LABELS.mdx).toBe('MDX')
    expect(TAG_PATTERN_FORMATS).toContain('mdx')
    expect(SOURCE_FILE_EXTENSIONS).toContain('.mdx')
  })
})

describe('MadCap Flare files', () => {
  it('are a filter format without tag patterns, picked by their own extensions and accepted for upload', () => {
    for (const name of ['Snippets/Warning.FLSNP', 'page.flmsp', 'Contents.fltoc', 'guide.flbrs', 'General.flvar', 'terms.flglo', 'answers.flmco', 'Print.flpgl', 'Language-Skin.fllng', 'PDF.fltar']) {
      expect(filterFormatOfFilename(name)).toBe('flare')
      expect(SOURCE_FILE_EXTENSIONS).toContain(name.slice(name.lastIndexOf('.')).toLowerCase())
    }
    expect(FILTER_FORMAT_LABELS.flare).toBe('MadCap Flare')
    expect(TAG_PATTERN_FORMATS).not.toContain('flare')
    expect(filterFormatHint('flare')).toContain('.flsnp')
  })

  it('read an .htm name alone as an HTML file', () => {
    expect(filterFormatOfFilename('Install.htm')).toBe('html')
    expect(filterFormatHint('html')).toContain('Not MadCap Flare topics')
  })

  it('are inspected before the upload, with .htm and .html files', () => {
    for (const name of ['Install.htm', 'index.HTML', 'Warning.flsnp', 'Contents.fltoc']) expect(isMarkupFilename(name)).toBe(true)
    for (const name of ['notes.txt', 'catalog.xlsx', 'strings.xml']) expect(isMarkupFilename(name)).toBe(false)
  })

  it('read an .htm as Flare only when the server inspected it as a topic', () => {
    expect(uploadFilterFormat('Install.htm', { format: 'flare' })).toBe('flare')
    expect(uploadFilterFormat('Hours.htm', { format: 'html' })).toBe('html')
    expect(uploadFilterFormat('Hours.htm')).toBe('html')
    expect(uploadFilterFormat('Warning.flsnp')).toBe('flare')
    expect(uploadFilterFormat('notes.json', { format: 'flare' })).toBe('json_i18n')
  })
})

describe('SVG files', () => {
  it('are a filter format with tag patterns, picked by the .svg extension', () => {
    expect(filterFormatOfFilename('artwork/Sticker.SVG')).toBe('svg')
    expect(FILTER_FORMAT_LABELS.svg).toBe('SVG')
    expect(TAG_PATTERN_FORMATS).toContain('svg')
  })
})

describe("the org's extra file endings", () => {
  const endings = fileEndingsOf([
    { id: 7, format: 'json_i18n', extensions: ['.arb'] },
    { id: 8, format: 'xml', extensions: ['.pxml'] },
    { id: 9, format: 'xlsx', extensions: ['.xlsm'] },
    { id: 1, format: 'txt', extensions: [] },
  ])

  it('read a file OpenLoc does not know in the format of the configuration that names its ending', () => {
    expect(filterFormatOfFilename('app_en.ARB', endings)).toBe('json_i18n')
    expect(endingProfileOf('app_en.arb', endings)).toEqual({ id: 7, format: 'json_i18n' })
    expect(uploadFilterFormat('Catalog.pxml', undefined, endings)).toBe('xml')
    expect(isXLSXFile(new File([], 'book.xlsm'), endings)).toBe(true)
    expect(isXMLFile(new File([], 'Catalog.PXML'), endings)).toBe(true)
  })

  it('leave every other file as it was', () => {
    expect(filterFormatOfFilename('app_en.arb')).toBeNull()
    expect(filterFormatOfFilename('messages.properties', endings)).toBeNull()
    expect(endingProfileOf('strings.json', endings)).toBeNull()
    expect(isXLSXFile(new File([], 'book.xlsx'))).toBe(true)
    expect(isXMLFile(new File([], 'book.xlsm'), endings)).toBe(false)
  })

  it('win over an ending OpenLoc learned after the organization stored it, as on the server', () => {
    const stored = fileEndingsOf([{ id: 4, format: 'txt', extensions: ['.md'] }])
    expect(filterFormatOfFilename('keys.md', stored)).toBe('txt')
    expect(endingProfileOf('keys.md', stored)).toEqual({ id: 4, format: 'txt' })
    expect(filterFormatOfFilename('keys.md')).toBe('markdown')
  })

  it('are accepted by the file picker', () => {
    expect(sourceFileAccept(endings.keys()).split(',')).toEqual(expect.arrayContaining(['.json', '.arb', '.pxml', '.xlsm']))
  })

  it('are checked when added: a bad or known ending is refused with the reason, a repeat changes nothing', () => {
    expect(addFileEnding(['.arb'], 'Props')).toEqual({ endings: ['.arb', '.props'] })
    expect(addFileEnding(['.arb'], '.ARB')).toEqual({ endings: ['.arb'] })
    expect(addFileEnding([], '.prop erties')).toEqual({ error: '".prop erties" is not a file ending. Use a dot and up to 20 letters or digits, such as .arb.' })
    expect(addFileEnding([], 'json')).toEqual({ error: 'OpenLoc already reads .json files. Add only endings it does not read.' })
    expect(addFileEnding([], '.zip')).toEqual({ error: 'OpenLoc already reads .zip files. Add only endings it does not read.' })
    const full = Array.from({ length: 20 }, (_, i) => `.e${i}`)
    expect(addFileEnding(full, '.e20')).toEqual({ error: 'A file configuration can have at most 20 extra file endings.' })
  })

  it('are typed in any case, with or without the dot', () => {
    expect(normalizeFileEnding(' ARB ')).toBe('.arb')
    expect(normalizeFileEnding('.Pxml')).toBe('.pxml')
    expect(normalizeFileEnding('  ')).toBe('')
  })
})

describe('InDesign files', () => {
  it('are a filter format without tag patterns, picked by the .idml extension', () => {
    expect(filterFormatOfFilename('print/Brochure.IDML')).toBe('idml')
    expect(FILTER_FORMAT_LABELS.idml).toBe('InDesign')
    expect(filterFormatHint('idml')).toBe('.idml')
    expect(TAG_PATTERN_FORMATS).not.toContain('idml')
    expect(filterFormatOfFilename('Brochure.indd')).toBeNull()
  })
})

describe('regex text', () => {
  it('is a format of its own with no ending, tag patterns and no project pick', () => {
    expect(FILTER_FORMATS).toContain('regex')
    expect(PICKABLE_FILTER_FORMATS).not.toContain('regex')
    expect(PICKABLE_FILTER_FORMATS).toContain('txt')
    expect(TAG_PATTERN_FORMATS).toContain('regex')
    expect(filterFormatHint('regex')).toBe('only the endings you add below.')
    expect(filterFormatHint('regex', ['.dat', '.lng'])).toBe('.dat, .lng')
  })

  it('shows its name, not its code, on a file row', () => {
    expect(fileFormatLabel('regex')).toBe('REGEX TEXT')
    expect(fileFormatLabel('json_i18n')).toBe('JSON_I18N')
  })

  it('is the format of a file with a regex text configuration\'s ending', () => {
    const endings = fileEndingsOf([{ id: 9, format: 'regex', extensions: ['.dat'] }])
    expect(filterFormatOfFilename('Strings.DAT', endings)).toBe('regex')
    expect(filterFormatOfFilename('strings.dat')).toBeNull()
  })
})
