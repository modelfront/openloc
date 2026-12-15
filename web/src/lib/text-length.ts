import { hasXliffTags, tokenize, type Token } from './xliff-tiptap'
import { decodeEntities, placeholderContent } from './xliff-tag-label'

/**
 * How many characters a segment's text has for a length limit: Unicode code
 * points of the text a reader sees. An inline tag counts 0, except a chip that
 * stands for text the file writes out, and a line break, which counts 1. Such
 * a chip is a tag-pattern chip, which counts the code it protects
 * (`{{ name }}`), or a placeholder with text of its own that is not markup
 * (`<ph id="1">{name}</ph>` counts 6, `<ph id="1">&lt;br/&gt;</ph>` 0).
 * Variables that are plain text (`{name}`, `%s`) count as written.
 *
 * `rich` is read when it holds an inline tag, else `plain`. The text between
 * the tags of rich text is stored unescaped and counts as it is. Formatting
 * the editor keeps in plain text as HTML counts 0.
 *
 * internal/inlinetag/length.go is the same rule for the QA check;
 * internal/inlinetag/testdata/length_cases.json pins both.
 */
export function textLength(plain: string, rich?: string | null): number {
  const tokens = rich ? tokenize(rich) : []
  if (tokens.every(t => t.type === 'text')) return codePoints(editorText(plain))
  let n = 0
  for (const t of tokens) n += t.type === 'text' ? codePoints(t.raw) : chipLength(t)
  return n
}

/**
 * The length of the open segment's text as a save stores it. `draft` is the
 * editor's rich text while it holds tag chips, else the same string as `text`:
 * a tag the user typed as text that is not an XLIFF inline tag stays text.
 */
export function draftLength(text: string, draft: string): number {
  return textLength(text, draft !== text || hasXliffTags(draft) ? draft : null)
}

/**
 * Tells a placeholder that holds a tag of the file's format, such as `<br/>`,
 * from one that holds a variable.
 */
function isMarkup(s: string): boolean {
  return s.startsWith('<') && s.endsWith('>')
}

/** What one inline tag adds to the length. */
function chipLength(t: Token): number {
  if (t.name === 'x') {
    const code = / ctype="x-pattern"/.test(t.raw) ? /\soriginal_markup="([^"]*)"/.exec(t.raw) : null
    if (code && code[1] !== '') return codePoints(decodeEntities(code[1]))
    if (/\sctype="lb"/.test(t.raw)) return 1
  }
  const text = placeholderContent(t.raw)
  if (text !== '' && !isMarkup(text)) return codePoints(text)
  return t.name === 'br' ? 1 : 0
}

/**
 * Plain text as the editor shows it: text that holds bold, italic,
 * superscript or subscript is saved as HTML, so every mark that HTML can hold
 * goes (underline, strike, code and link too), its breaks become line breaks
 * and its escapes are undone. Text without formatting is taken as it is.
 */
function editorText(plain: string): string {
  if (!/<(?:strong|em|sup|sub)>/.test(plain)) return plain
  return decodeEntities(
    plain
      .replace(/<br\s*\/?>|<\/p><p>/g, '\n')
      .replace(/<\/?(?:strong|em|sup|sub|u|s|code|a|p)(?:\s[^>]*)?>/g, '')
      .replace(/&nbsp;/g, ' '),
  )
}

/** Code points, a Windows line ending as one. */
function codePoints(s: string): number {
  return [...s].length - (s.match(/\r\n/g)?.length ?? 0)
}
