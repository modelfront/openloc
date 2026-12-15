import DOMPurify from 'dompurify'

/**
 * The preview frame's policy: no script and no network. Inline styles, and
 * images and fonts the document carries itself (data:, or blob: URLs the Word
 * renderer makes), are all it loads.
 */
export const PREVIEW_CSP = "default-src 'none'; style-src 'unsafe-inline'; img-src data: blob:; font-src data: blob:"

/** What the preview adds to the document: the clickable segments and the active one. */
const PREVIEW_STYLE = [
  '.ol-seg,[data-seg]{cursor:pointer}',
  '.ol-seg:hover,[data-seg]:hover{background:rgba(59,130,246,.12)}',
  '.ol-active,.ol-active:hover{background:rgba(250,204,21,.45);box-shadow:0 0 0 2px rgba(245,158,11,.9);border-radius:2px}',
  // SVG text has no background: a halo drawn under the letters stands in.
  'tspan.ol-seg:hover{stroke:rgba(59,130,246,.35);stroke-width:4px;paint-order:stroke;stroke-linejoin:round}',
  'tspan.ol-active,tspan.ol-active:hover{stroke:rgba(250,204,21,.9);stroke-width:4px;paint-order:stroke;stroke-linejoin:round}',
  // An InDesign frame whose text does not fit (idml-overset.ts): a red outline
  // and plus, as InDesign marks it, and its text cut where the frame ends.
  '.bx.ol-overset{outline:1px solid #dc2626}',
  '.bx.ol-overset::after{content:"+";position:absolute;right:-6px;bottom:-6px;width:11px;height:11px;box-sizing:border-box;border:1px solid #dc2626;background:#fff;color:#dc2626;font:700 11px/9px system-ui,sans-serif;text-align:center;pointer-events:none}',
  '.bx.ol-overset>.tx{justify-content:flex-start!important}',
  '.bx.ol-overset>.tx{clip-path:inset(0 0 var(--ol-cut,0) 0)}',
].join('')

const PURIFY = {
  WHOLE_DOCUMENT: true,
  FORBID_TAGS: ['base', 'meta', 'link', 'form', 'iframe', 'frame', 'object', 'embed', 'script', 'noscript'],
  FORBID_ATTR: ['srcset', 'ping', 'target', 'action', 'formaction'],
}

/**
 * The frame document for a preview: html sanitized, with the policy as the
 * first thing in its head and the preview's own style sheet. With no html it
 * is an empty document the Word renderer fills.
 */
export function previewSrcDoc(html = ''): string {
  const clean = DOMPurify.sanitize(html, PURIFY)
  const doc = new DOMParser().parseFromString(clean, 'text/html')
  const meta = doc.createElement('meta')
  meta.setAttribute('http-equiv', 'Content-Security-Policy')
  meta.setAttribute('content', PREVIEW_CSP)
  const style = doc.createElement('style')
  style.textContent = PREVIEW_STYLE
  doc.head.prepend(meta)
  doc.head.append(style)
  return '<!DOCTYPE html>' + doc.documentElement.outerHTML
}
