import { replaceSymbolFontChars } from './word-symbols'

/** Bytes of the marked Word file. */
export function decodeBase64(b64: string): Uint8Array {
  const bin = atob(b64)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

const DOCX_OPTIONS = {
  inWrapper: true,
  breakPages: true,
  ignoreLastRenderedPageBreak: true,
  useBase64URL: true,
  renderAltChunks: false,
  renderComments: false,
}

/**
 * Renders the Word file into the frame; docx-preview loads only when needed.
 * The parsed file gets its symbol-font characters swapped for Unicode before
 * it renders. The rendered nodes go in two containers of their own in the
 * body (the styles, then the pages): the head holds the frame's policy and
 * the preview's styles.
 */
export async function renderDocx(doc: Document, data: Uint8Array): Promise<void> {
  const { parseAsync, renderDocument } = await import('docx-preview')
  const word = await parseAsync(data, DOCX_OPTIONS)
  replaceSymbolFontChars(word)
  const nodes = await renderDocument(word, DOCX_OPTIONS)
  const styles = doc.createElement('div')
  const pages = doc.createElement('div')
  for (const node of nodes) (node.nodeName === 'STYLE' ? styles : pages).appendChild(node)
  doc.body.replaceChildren(styles, pages)
}
