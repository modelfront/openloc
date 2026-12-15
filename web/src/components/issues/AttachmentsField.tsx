import { useRef } from 'react'
import { Paperclip, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import { formatFileSize } from '@/lib/file-size'
import { MAX_ATTACHMENTS } from './attachments'

/**
 * Files attached to a form: pick files (any type unless `accept` narrows
 * it), up to `max`. Each file shows as a chip (`FileChip`) with a remove
 * button. `onAdd` gets the picked files, to check against the limits
 * (`addAttachments`); `IssueTextField` also places picked images in its text.
 */
export function AttachmentsField({
  value, onAdd, onRemove, disabled, max = MAX_ATTACHMENTS, accept, label = 'Attach files', testId = 'attachments-field',
}: {
  value: File[]
  onAdd: (added: File[]) => void
  onRemove: (index: number) => void
  disabled?: boolean
  max?: number
  /** The file types the picker offers, as for `<input accept>`. */
  accept?: string
  label?: string
  testId?: string
}) {
  const inputRef = useRef<HTMLInputElement>(null)
  const pick = (files: FileList | null) => {
    if (files) onAdd(Array.from(files))
    if (inputRef.current) inputRef.current.value = ''
  }
  const full = value.length >= max
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-1.5" data-testid={testId}>
      <input
        ref={inputRef}
        type="file"
        multiple
        accept={accept}
        className="hidden"
        data-testid={`${testId}-input`}
        onChange={e => pick(e.target.files)}
      />
      <Button variant="outline" size="sm" onClick={() => inputRef.current?.click()} disabled={disabled || full}
        disabledReason={full ? `At most ${max} files.` : undefined}>
        <Paperclip />
        {label}
      </Button>
      {value.map((f, i) => (
        <FileChip key={`${f.name}-${i}`} name={f.name} detail={formatFileSize(f.size)} testId={`${testId}-file`}
          onRemove={() => onRemove(i)} disabled={disabled} />
      ))}
    </div>
  )
}

/** One attached file: its name and a detail (its size), with a remove
 * button when `onRemove` is given. */
export function FileChip({ name, detail, onRemove, disabled, testId }: {
  name: string
  detail?: string
  onRemove?: () => void
  disabled?: boolean
  testId?: string
}) {
  return (
    <span className="inline-flex items-center gap-0.5" data-testid={testId}>
      <Chip color="grey" icon={<Paperclip />} tooltip={name}>
        <span className="max-w-48 truncate">{name}</span>
        {detail && <span className="text-muted-foreground">{detail}</span>}
      </Chip>
      {onRemove && (
        <Button variant="ghost" size="icon-xs" disabled={disabled} onClick={onRemove}
          aria-label={`Remove ${name}`} tooltip={`Remove ${name}`}>
          <X />
        </Button>
      )}
    </span>
  )
}
