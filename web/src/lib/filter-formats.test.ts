import { describe, expect, it } from 'vitest'
import { FILTER_FORMAT_LABELS, TAG_PATTERN_FORMATS, filterFormatOfFilename } from './filter-formats'
import { SOURCE_FILE_EXTENSIONS } from './source-file-formats'

describe('MDX files', () => {
  it('are a filter format with tag patterns, picked by the .mdx extension and accepted for upload', () => {
    expect(filterFormatOfFilename('pages/Index.MDX')).toBe('mdx')
    expect(filterFormatOfFilename('notes.md')).toBe('markdown')
    expect(FILTER_FORMAT_LABELS.mdx).toBe('MDX')
    expect(TAG_PATTERN_FORMATS).toContain('mdx')
    expect(SOURCE_FILE_EXTENSIONS).toContain('.mdx')
  })
})

describe('SVG files', () => {
  it('are a filter format with tag patterns, picked by the .svg extension', () => {
    expect(filterFormatOfFilename('artwork/Sticker.SVG')).toBe('svg')
    expect(FILTER_FORMAT_LABELS.svg).toBe('SVG')
    expect(TAG_PATTERN_FORMATS).toContain('svg')
  })
})
