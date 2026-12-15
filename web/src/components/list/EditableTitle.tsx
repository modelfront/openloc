import { useEffect, useState } from 'react'
import { Pencil } from 'lucide-react'
import { InlineRenameField } from './InlineRenameField'
import { Button } from '@/components/ui/button'
import { TruncatedText } from '@/components/ui/truncated-text'
import { cn } from '@/lib/utils'

interface Props {
  /** Current name shown as the title. */
  name: string
  /**
   * Called with the trimmed new name — only when it actually changed. Needed
   * only where the title can be edited; a read-only title (`canEdit={false}`)
   * leaves it out.
   */
  onRename?: (name: string) => void
  /** Hide the pencil (e.g. non-admins on the project page). Defaults to true. */
  canEdit?: boolean
  /**
   * Drive the edit state from outside, for callers whose rename lives in a
   * MENU rather than on the pencil. Both must be passed together; omitting them
   * keeps the component self-contained, which is how every earlier caller uses
   * it.
   */
  editing?: boolean
  onEditingChange?: (editing: boolean) => void
  /** Classes for the display title text (size / weight / color). */
  className?: string
  /** Classes for the edit field; a page title's size by default, so a card
   *  or row passes its own. */
  fieldClassName?: string
  /** The edit field's accessible name. */
  fieldLabel?: string
  /**
   * Whether the name itself takes keyboard focus, so the full name is
   * reachable without a mouse. Turn it off when the name sits inside a control
   * that already takes focus (a button): a focusable element inside a button
   * is invalid, and the button announces the full name anyway.
   */
  focusable?: boolean
  /** How many lines the name may wrap to before it is cut short (`TruncatedText`). */
  lines?: 1 | 2
  'data-testid'?: string
}

/**
 * The one way an entity name is displayed: it truncates to the width it has and
 * offers the full text in a tooltip once the ellipsis hides something. With the
 * pencil (the default) it also renames in place — clicking swaps in a compact
 * edit field, and `onRename` fires only when the value actually changed. With
 * `canEdit={false}` it is the read-only name a list row or chip shows.
 */
export function EditableTitle({
  name, onRename, canEdit = true, className, focusable = true, lines, 'data-testid': testId,
  editing: editingProp, onEditingChange,
  fieldClassName = 'text-xl font-semibold w-80', fieldLabel = 'Rename',
}: Props) {
  const [ownEditing, setOwnEditing] = useState(false)
  const controlled = editingProp !== undefined
  const editing = controlled ? editingProp : ownEditing
  const setEditing = (next: boolean) => {
    if (!controlled) setOwnEditing(next)
    onEditingChange?.(next)
  }
  const [value, setValue] = useState('')

  // A controlled caller opens the field without going through the pencil, so
  // the draft is seeded here rather than in the click handler.
  useEffect(() => {
    if (editing) setValue(name)
    // eslint-disable-next-line react-hooks/exhaustive-deps -- only on open
  }, [editing])

  if (editing) {
    const submit = () => {
      const next = value.trim()
      setEditing(false)
      if (next && next !== name) onRename?.(next)
    }
    return (
      <InlineRenameField
        value={value}
        onChange={setValue}
        onSubmit={submit}
        onCancel={() => setEditing(false)}
        aria-label={fieldLabel}
        className={fieldClassName}
      />
    )
  }

  return (
    <span className={cn('inline-flex min-w-0 items-center gap-2', className)}>
      {/* A runaway name truncates instead of pushing the pencil (or the row's
          actions) off the viewport; the tooltip is the way back to the full
          name. */}
      <TruncatedText focusable={focusable} lines={lines}>{name}</TruncatedText>
      {canEdit && !controlled && (
        <Button
          type="button"
          variant="ghost"
          size="icon-xs"
          onClick={() => { setValue(name); setEditing(true) }}
          data-testid={testId}
          tooltip="Rename"
          className="text-gray-400 hover:text-gray-600 dark:text-gray-500 dark:hover:text-gray-300"
        >
          <Pencil className="w-4 h-4" />
        </Button>
      )}
    </span>
  )
}
