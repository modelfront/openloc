import { toast } from 'sonner'
import { formatFileSize } from '@/lib/file-size'

/** What the server accepts on one report or one reply. */
export const MAX_ATTACHMENTS = 10
const MAX_ATTACHMENT_BYTES = 25 * 1024 * 1024

/** How many files a form takes, how large each may be, and optionally how
 *  large all of them may be together. */
export interface AttachmentLimits {
  max: number
  maxBytes: number
  maxTotalBytes?: number
  /** Says why a file was left out; a toast by default. */
  onReject?: (message: string) => void
}
const ISSUE_LIMITS: AttachmentLimits = { max: MAX_ATTACHMENTS, maxBytes: MAX_ATTACHMENT_BYTES }

/**
 * The files of `current` plus those of `added` that fit the limits (an
 * issue's by default). A file that does not fit is left out, and
 * `limits.onReject` (a toast by default) says why.
 */
export function addAttachments(current: File[], added: File[], limits: AttachmentLimits = ISSUE_LIMITS): File[] {
  const reject = limits.onReject ?? ((message: string) => { toast.error(message) })
  const out = [...current]
  let total = out.reduce((n, f) => n + f.size, 0)
  for (const f of added) {
    if (out.length >= limits.max) {
      reject(`Attach at most ${limits.max} files.`)
      break
    }
    if (f.size > limits.maxBytes) {
      reject(`${f.name} is too large (max ${formatFileSize(limits.maxBytes)}).`)
      continue
    }
    if (limits.maxTotalBytes != null && total + f.size > limits.maxTotalBytes) {
      reject(`${f.name} does not fit: the files may be ${formatFileSize(limits.maxTotalBytes)} in all.`)
      continue
    }
    total += f.size
    out.push(f)
  }
  return out
}

/**
 * Images shown inside the text. The text keeps `![name](upload:N)` where an
 * image goes, N being the image's place in the form's files; the tracker
 * stores the files and shows each in its place.
 */
const UPLOAD_REF = /!\[([^\]\n]{0,255})\]\(upload:(\d{1,3})\)/g

/** The types the server shows as images; any other file stays in the list. */
const INLINE_IMAGE_TYPES = new Set(['image/png', 'image/jpeg', 'image/webp', 'image/gif'])
export const isInlineImage = (f: File) => INLINE_IMAGE_TYPES.has(f.type)

/** The reference for file `index`, its name made safe for the brackets. */
export function uploadRef(name: string, index: number): string {
  return `![${name.replace(/[[\]\n\r]/g, ' ').slice(0, 255)}](upload:${index})`
}

/**
 * `text` with references to `images` put at `at`, each on its own line, and
 * the cursor just after them.
 */
export function insertUploadRefs(text: string, at: number, images: { name: string; index: number }[]) {
  if (images.length === 0) return { text, cursor: at }
  const before = text.slice(0, at), after = text.slice(at)
  const lead = before === '' || before.endsWith('\n') ? '' : '\n'
  const trail = after === '' || after.startsWith('\n') ? '' : '\n'
  const refs = lead + images.map(i => uploadRef(i.name, i.index)).join('\n') + trail
  return { text: before + refs + after, cursor: before.length + refs.length - trail.length }
}

/**
 * `text` once file `removed` leaves the form: its references go, and those of
 * the files after it move down one place.
 */
export function dropUploadRef(text: string, removed: number): string {
  return text.replace(UPLOAD_REF, (ref, name: string, n: string) => {
    const i = Number(n)
    if (i === removed) return ''
    return i > removed ? uploadRef(name, i - 1) : ref
  })
}
