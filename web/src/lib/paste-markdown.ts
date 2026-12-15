import type { ClipboardEvent } from 'react'
import TurndownService from 'turndown'
import { gfm } from '@joplin/turndown-plugin-gfm'

// Copied formatted text (a chat answer, a web page, a document) carries its
// formatting only in `text/html`; a textarea takes `text/plain` and loses it.
// Fields that render Markdown turn that HTML into Markdown instead.

const turndown = new TurndownService({ headingStyle: 'atx', codeBlockStyle: 'fenced', bulletListMarker: '-', emDelimiter: '_' })
turndown.use(gfm)
// `- item`, not turndown's `-   item`: people read and edit the raw text.
// Nested lines are indented to the item's text, as Markdown expects.
turndown.addRule('listItem', {
  filter: 'li',
  replacement: (content, node) => {
    const parent = node.parentNode as HTMLElement
    let prefix = '- '
    if (parent.nodeName === 'OL') {
      const start = Number(parent.getAttribute('start') ?? 1)
      prefix = `${start + Array.prototype.indexOf.call(parent.children, node)}. `
    }
    const body = content.replace(/^\n+/, '').replace(/\n+$/, '\n').replace(/\n(?=.)/g, '\n' + ' '.repeat(prefix.length))
    return prefix + body + (node.nextSibling && !body.endsWith('\n') ? '\n' : '')
  },
})
// Google Docs wraps the whole copy in a `<b style="font-weight:normal">` and
// marks bold and italics with span styles.
const GOOGLE_DOCS_WRAPPER = 'b[id^="docs-internal-guid"]'
turndown.addRule('googleDocsWrapper', {
  filter: node => node.matches(GOOGLE_DOCS_WRAPPER),
  replacement: content => content,
})
const isBold = (el: Element) => /font-weight:\s*(bold|[6-9]00)\b/.test(el.getAttribute('style') ?? '')
const isItalic = (el: Element) => /font-style:\s*italic\b/.test(el.getAttribute('style') ?? '')
const styledSpan = (el: Element) => el.nodeName === 'SPAN' && (isBold(el) || isItalic(el))
turndown.addRule('styledSpan', {
  filter: styledSpan,
  replacement: (content, node) => {
    if (!content.trim()) return content
    const el = node as Element
    const italic = isItalic(el) ? `_${content}_` : content
    return isBold(el) ? `**${italic}**` : italic
  },
})
// A code block turndown does not fence (it fences only `<pre><code>`): a bare
// `<pre>`, or a chat app's `<pre>` with a label and a copy button around its
// one `<code>` and no text of its own: that `<code>` alone goes into the
// fence. Any other `<pre>` is fenced whole.
turndown.addRule('otherPre', {
  filter: node => node.nodeName === 'PRE' && node.firstChild?.nodeName !== 'CODE',
  replacement: (_content, node) => {
    const codes = (node as Element).querySelectorAll('code')
    const ownText = Array.from(node.childNodes).some(n => n.nodeType === Node.TEXT_NODE && n.textContent?.trim())
    const code = ((codes.length === 1 && !ownText ? codes[0] : node).textContent ?? '').replace(/\n$/, '')
    const fence = '`'.repeat(Math.max(3, ...(code.match(/`+/g) ?? []).map(run => run.length + 1)))
    return `\n\n${fence}\n${code}\n${fence}\n\n`
  },
})
// A pasted image is not one of the issue's files: keep its alt text only.
turndown.addRule('image', {
  filter: 'img',
  replacement: (_content, node) => (node as Element).getAttribute('alt') ?? '',
})

// HTML with none of these is styled plain text (an editor copies code as
// coloured spans): converting it would only escape its `*` and `_`.
const FORMATTING = `strong, b:not(${GOOGLE_DOCS_WRAPPER}), em, i, h1, h2, h3, h4, h5, h6, ul, ol, table, pre, code, a[href], blockquote, del, s`
// Styled spans count only in a Google Docs copy: an editor theme shows
// comments in italics too. Another source that marks bold only with styles
// pastes as plain text.
const hasFormatting = (body: HTMLElement) =>
  body.querySelector(FORMATTING) !== null
  || Array.from(body.querySelectorAll(`${GOOGLE_DOCS_WRAPPER} span[style]`)).some(styledSpan)

export function htmlToMarkdown(html: string): string {
  return turndown.turndown(html).trim()
}

/** The clipboard's formatted text as Markdown, or null when it holds none. */
export function pastedMarkdown(data: DataTransfer): string | null {
  const html = data.getData('text/html')
  if (!html) return null
  const doc = new DOMParser().parseFromString(html, 'text/html')
  if (!hasFormatting(doc.body)) return null
  return htmlToMarkdown(doc.body.innerHTML) || null
}

/**
 * Pastes formatted text into a Markdown textarea as Markdown, in place of the
 * selection; any other paste is left to the browser. Text over the field's
 * `maxLength` is cut, as the browser cuts a plain paste.
 */
export function pasteAsMarkdown(e: ClipboardEvent<HTMLTextAreaElement>, onChange: (text: string) => void) {
  const md = pastedMarkdown(e.clipboardData)
  if (md === null) return
  e.preventDefault()
  const el = e.currentTarget
  const { value, selectionStart: start, selectionEnd: end } = el
  const room = el.maxLength >= 0 ? el.maxLength - (value.length - (end - start)) : Infinity
  const inserted = md.slice(0, Math.max(0, room))
  const cursor = start + inserted.length
  onChange(value.slice(0, start) + inserted + value.slice(end))
  requestAnimationFrame(() => el.setSelectionRange(cursor, cursor))
}
