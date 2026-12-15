import { hasXliffTags } from './xliff-tiptap'

// XLIFF tag wrappers, dropped when the stored text is compared with the
// editor's plain text for dirty detection.
const XLIFF_WRAPPER_RE = /<(bpt|ept|ph|it|x|bx|ex|g|hi|sub)(\s[^>]*)?>(.+?)<\/\1>|<(bpt|ept|ph|it|x|bx|ex|g|hi|sub)(\s[^>]*)?\/>/g

export const withoutXliffTags = (text: string) => (hasXliffTags(text) ? text.replace(XLIFF_WRAPPER_RE, '') : text)

/**
 * The text an open row's dirty detection compares, for a stored version
 * (raw: its rich text, else its text). A tag-only segment's target may be
 * tags alone, so its row compares the whole rich text; any other row its
 * plain text.
 */
export function baselineEditText(tagOnly: boolean, raw: string): string {
  return tagOnly ? raw : withoutXliffTags(raw)
}

/**
 * The same text for what the editor holds: shape is the editor's serialized
 * content once it has changed (null before), editText its plain text, or
 * the stored raw text until the editor first reports.
 */
export function editedEditText(
  tagOnly: boolean,
  shape: { text: string; richText: string | undefined } | null,
  editText: string,
): string {
  if (!tagOnly) return withoutXliffTags(shape?.text ?? editText)
  return shape ? shape.richText || withoutXliffTags(shape.text) : editText
}
