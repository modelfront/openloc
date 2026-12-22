import type { ClipboardEvent, KeyboardEvent, ReactNode } from 'react'
import { RotateCcw, Upload } from 'lucide-react'
import type { PortalRequest } from '@/api'
import { Textarea } from '@/components/ui/textarea'
import { Button } from '@/components/ui/button'
import { FileDropOverlay } from '@/components/ui/file-drop-overlay'
import { AttachmentsField, FileChip } from '@/components/issues/AttachmentsField'
import { useFileDrop } from '@/hooks/useFileDrop'
import { formatFileSize } from '@/lib/file-size'
import { wordCount } from '@/lib/portal'
import { sourceFileAccept } from '@/lib/source-file-formats'

/**
 * One box for a text or files. It keeps its shape whatever it holds: the
 * text area, or the files on their way (`uploading`) or waiting in the
 * draft, in a dashed box of the same height. Add files stays below it,
 * on the left; on the right, the character count for a text (only for a
 * workflow that takes text), or a button that removes a draft's files.
 */
export function PortalInputBox({
  text, onTextChange, onSubmitText, onFiles, uploading, draft, onClearDraft, clearing, maxTextChars, busy, invalid, textField,
  takesText = true, fileEndings,
}: {
  text: string
  onTextChange: (text: string) => void
  /** Enter in the text: translate it. */
  onSubmitText: () => void
  onFiles: (files: File[]) => void
  /** Files being sent right now. */
  uploading: File[]
  /** Files stored in the user's draft, waiting for languages. */
  draft: PortalRequest | null
  onClearDraft: () => void
  clearing: boolean
  maxTextChars: number
  busy: boolean
  invalid: boolean
  /** The workflow translates pasted text too; without it the box asks for files. */
  takesText?: boolean
  /** The textarea's name, ref and blur from the form. */
  textField: { name: string; ref: (el: HTMLTextAreaElement | null) => void; onBlur: () => void }
  /** The org's extra file endings, offered by Add files too. */
  fileEndings: string[]
}) {
  const { dragging, handlers } = useFileDrop(onFiles, busy)
  const holdsFiles = uploading.length > 0 || (draft?.files.length ?? 0) > 0

  const onPaste = (e: ClipboardEvent<HTMLElement>) => {
    const pasted = Array.from(e.clipboardData.files)
    if (pasted.length === 0) return
    e.preventDefault()
    onFiles(pasted)
  }
  // Enter translates, as in a chat box; Shift+Enter starts a new line. A
  // key that ends an input-method composition (Japanese, Chinese) does not.
  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key !== 'Enter' || e.shiftKey || e.nativeEvent.isComposing) return
    e.preventDefault()
    onSubmitText()
  }

  return (
    <div className="space-y-2">
      {holdsFiles || !takesText ? (
        // Files only: a files-only setup takes no typing, so the box is a drop
        // area; it takes pasted files too.
        <div
          {...handlers}
          onPaste={onPaste}
          // Focusable while empty, so a keyboard user can paste files into it.
          tabIndex={holdsFiles ? undefined : 0}
          role="group"
          aria-label="Files to translate"
          className="relative flex min-h-40 flex-wrap content-start items-start gap-1.5 rounded-lg border border-dashed border-input p-3 outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
          data-testid="portal-file-drop"
        >
          <FileDropOverlay show={dragging} label="Drop files to translate" />
          {!holdsFiles && (
            <span className="m-auto flex items-center gap-2 self-center text-sm text-muted-foreground">
              <Upload className="size-4" aria-hidden />
              Drop files here, or add them below
            </span>
          )}
          {draft?.files.map(f => (
            <FileChip key={f.id} name={f.name} detail={wordCount(f.word_count)} testId="portal-draft-file" />
          ))}
          {uploading.map((f, i) => (
            <FileChip key={`${f.name}-${i}`} name={f.name} detail={formatFileSize(f.size)} testId="portal-uploading-file" />
          ))}
        </div>
      ) : (
        <Textarea
          {...textField}
          {...handlers}
          value={text}
          onChange={e => onTextChange(e.target.value)}
          onPaste={onPaste}
          onKeyDown={onKeyDown}
          dropTarget={dragging}
          rows={8}
          placeholder="Type or paste text and press Enter, or drop files here"
          aria-label="Text to translate"
          aria-invalid={invalid}
          inputClassName="min-h-40"
          data-testid="portal-text"
        />
      )}
      <div className="flex items-start justify-between gap-2">
        <AttachmentsField
          value={[]}
          onAdd={onFiles}
          onRemove={() => {}}
          disabled={busy}
          accept={sourceFileAccept(fileEndings)}
          label="Add files"
          testId="portal-files"
        />
        {draft ? (
          <ClearButton onClick={onClearDraft} loading={clearing} />
        ) : (
          !holdsFiles && takesText && (
            <p className="shrink-0 text-xs text-muted-foreground" data-testid="portal-text-count">
              {text.length.toLocaleString()} / {maxTextChars.toLocaleString()} characters
            </p>
          )
        )}
      </div>
    </div>
  )
}

function ClearButton({ onClick, loading }: { onClick: () => void; loading: boolean }): ReactNode {
  return (
    <Button variant="ghost" size="icon-sm" onClick={onClick} loading={loading}
      aria-label="Remove all files" tooltip="Remove all files" data-testid="portal-clear-files">
      <RotateCcw />
    </Button>
  )
}
