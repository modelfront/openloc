import { useRef, type ClipboardEvent, type ComponentProps } from 'react'
import { useFileDrop } from '@/hooks/useFileDrop'
import { Textarea } from '@/components/ui/textarea'
import { pasteAsMarkdown } from '@/lib/paste-markdown'
import { AttachmentsField } from './AttachmentsField'
import { addAttachments, dropUploadRef, insertUploadRefs, isInlineImage } from './attachments'

type TextareaProps = Omit<ComponentProps<typeof Textarea>, 'value' | 'onChange' | 'onPaste' | 'onDrop' | 'onDragOver' | 'ref'>

/**
 * The text of an issue or a reply with its files. An image pasted, dropped or
 * picked goes into the text where the cursor is, as an `upload:N` reference
 * the tracker shows as the image, so it sits next to the sentence it
 * explains; any other file joins the list under the field. Removing a file
 * removes its reference. Formatted text is pasted as Markdown.
 */
export function IssueTextField({
  value, onChange, files, onFilesChange, disabled, filesTestId, hint, ...textarea
}: TextareaProps & {
  value: string
  onChange: (text: string) => void
  files: File[]
  onFilesChange: (files: File[]) => void
  filesTestId: string
  /** Small print under the files. */
  hint?: string
}) {
  const ref = useRef<HTMLTextAreaElement>(null)
  // Where the cursor was when the field lost focus: the Attach button takes
  // the focus, and its images still go where the user was typing.
  const caret = useRef<number | null>(null)

  const add = (added: File[]) => {
    const kept = addAttachments(files, added)
    const el = ref.current
    const at = el && document.activeElement === el ? el.selectionStart : (caret.current ?? value.length)
    const images = kept.slice(files.length).map((f, i) => ({ file: f, index: files.length + i })).filter(x => isInlineImage(x.file))
    const { text, cursor } = insertUploadRefs(value, Math.min(at, value.length), images.map(x => ({ name: x.file.name, index: x.index })))
    onFilesChange(kept)
    if (text === value) return
    onChange(text)
    caret.current = cursor
    requestAnimationFrame(() => {
      el?.focus()
      el?.setSelectionRange(cursor, cursor)
    })
  }
  const remove = (index: number) => {
    onFilesChange(files.filter((_, j) => j !== index))
    onChange(dropUploadRef(value, index))
  }
  const onPaste = (e: ClipboardEvent<HTMLTextAreaElement>) => {
    const pasted = Array.from(e.clipboardData.files)
    if (pasted.length === 0) return pasteAsMarkdown(e, onChange)
    e.preventDefault()
    add(pasted)
  }
  const drop = useFileDrop(add, disabled)

  return (
    <div className="space-y-2">
      <Textarea
        {...textarea}
        ref={ref}
        value={value}
        disabled={disabled}
        onChange={e => onChange(e.target.value)}
        onBlur={e => { caret.current = e.target.selectionStart; textarea.onBlur?.(e) }}
        onPaste={onPaste}
        {...drop.handlers}
        dropTarget={drop.dragging}
      />
      <div>
        <AttachmentsField value={files} onAdd={add} onRemove={remove} disabled={disabled} testId={filesTestId} />
        {hint && <p className="mt-1 text-xs text-muted-foreground">{hint}</p>}
      </div>
    </div>
  )
}
