// Files attached to the next message. The file uploads
// right away; the message then carries one note per file with its upload_id,
// which the import tools take.
import { useCallback, useRef, useState } from 'react'
import { Paperclip, X } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import { uploadChatFile, type ChatUpload } from '../../api'

/** Files one message carries; the batch attach tool takes the same number. */
export const MAX_CHAT_ATTACHMENTS = 100

/** Bytes one message carries in all; the batch attach tool takes the same. */
export const MAX_CHAT_ATTACHMENT_BYTES = 500 * 1024 * 1024

/** Files that upload at the same time. */
export const CHAT_UPLOAD_CONCURRENCY = 4

/**
 * How long one file may take to upload. The message box waits for uploads,
 * so a stuck one must end. The files uploading together share the line, so
 * each gets 5 minutes per file in flight: a 50 MB file at about 1.5 Mbit/s.
 */
export const CHAT_UPLOAD_TIMEOUT_MS = CHAT_UPLOAD_CONCURRENCY * 5 * 60_000

export interface ChatUploadProgress {
  current: number
  total: number
}

/**
 * Picks the files that still fit the message, in order: past the count limit
 * the rest are left out, and a file that would pass the total size is skipped.
 */
function fitting(files: File[], attached: ChatUpload[]): { batch: File[]; tooBig: File[] } {
  let room = Math.max(MAX_CHAT_ATTACHMENTS - attached.length, 0)
  let bytes = attached.reduce((sum, u) => sum + u.size_bytes, 0)
  const batch: File[] = []
  const tooBig: File[] = []
  for (const file of files) {
    if (room === 0) break
    if (bytes + file.size > MAX_CHAT_ATTACHMENT_BYTES) {
      tooBig.push(file)
      continue
    }
    batch.push(file)
    bytes += file.size
    room--
  }
  return { batch, tooBig }
}

/**
 * Uploads picked or dropped files, a few at a time. `attached` is what the
 * message already has: files past the count or total size limit are left out
 * with a toast, and a file that fails says so in its own toast while the
 * others go on.
 */
export function useChatUploads(attached: ChatUpload[], onAdded: (u: ChatUpload) => void) {
  const [progress, setProgress] = useState<ChatUploadProgress | null>(null)
  const busy = useRef(false)
  const add = useCallback(async (files: File[]) => {
    if (files.length === 0) return
    if (busy.current) {
      toast.error('Wait until the files being uploaded are done')
      return
    }
    const { batch, tooBig } = fitting(files, attached)
    if (batch.length + tooBig.length < files.length) toast.error(`Up to ${MAX_CHAT_ATTACHMENTS} files per message`)
    if (tooBig.length > 0) {
      const which = tooBig.length === 1 ? tooBig[0].name : `${tooBig.length} files`
      toast.error(`Up to ${MAX_CHAT_ATTACHMENT_BYTES / 1024 / 1024} MB of files per message. Left out: ${which}.`)
    }
    if (batch.length === 0) return
    busy.current = true
    let done = 0
    const report = () => setProgress({ current: Math.min(done + 1, batch.length), total: batch.length })
    const upload = async (file: File) => {
      const controller = new AbortController()
      const timer = setTimeout(() => controller.abort(), CHAT_UPLOAD_TIMEOUT_MS)
      try {
        onAdded(await uploadChatFile(file, controller.signal))
      } catch (err) {
        const reason = controller.signal.aborted ? 'The upload took too long. Try again.' : (err as Error).message
        toast.error(`${file.name}: ${reason}`)
      } finally {
        clearTimeout(timer)
        done++
        report()
      }
    }
    const queue = [...batch]
    const worker = async () => {
      for (let file = queue.shift(); file; file = queue.shift()) await upload(file)
    }
    try {
      report()
      await Promise.all(Array.from({ length: Math.min(CHAT_UPLOAD_CONCURRENCY, batch.length) }, worker))
    } finally {
      busy.current = false
      setProgress(null)
    }
  }, [attached, onAdded])
  return { add, progress }
}

export function ChatAttachButton({ onPick, progress, full, disabled }: {
  onPick: (files: File[]) => void
  progress: ChatUploadProgress | null
  /** The message has as many files as it can take. */
  full: boolean
  disabled?: boolean
}) {
  const inputRef = useRef<HTMLInputElement>(null)
  const title = progress
    ? `Uploading ${progress.current} of ${progress.total}…`
    : full
      ? `Up to ${MAX_CHAT_ATTACHMENTS} files per message`
      : 'Attach a file (TMX, terms, a document to translate)'
  return (
    <>
      <input
        ref={inputRef}
        type="file"
        multiple
        className="hidden"
        data-testid="chat-attach-input"
        onChange={e => {
          onPick(Array.from(e.target.files ?? []))
          e.target.value = ''
        }}
      />
      <Button
        variant="ghost"
        size="icon-sm"
        color="muted"
        onClick={() => inputRef.current?.click()}
        disabled={disabled || full}
        loading={progress !== null}
        tooltip={title}
        data-testid="chat-attach"
      >
        <Paperclip className="size-3.5" />
      </Button>
    </>
  )
}

export function ChatAttachmentChips({ attachments, onRemove }: { attachments: ChatUpload[]; onRemove: (id: string) => void }) {
  if (attachments.length === 0) return null
  return (
    <div className="mb-1.5 flex max-h-24 flex-wrap gap-1 overflow-y-auto" data-testid="chat-attachments">
      {attachments.map(a => (
        <span key={a.id} className="inline-flex items-center gap-0.5">
          <Chip color="grey" icon={<Paperclip />}>{a.filename}</Chip>
          <Button variant="ghost" size="icon-xs" onClick={() => onRemove(a.id)} tooltip={`Remove ${a.filename}`}>
            <X className="h-3 w-3" />
          </Button>
        </span>
      ))}
    </div>
  )
}
