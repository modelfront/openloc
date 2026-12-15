import type { ReactNode } from 'react'
import type { Segment } from '../api/projects'
import { EmptyState } from '@/components/layout/EmptyState'
import { Chip } from '@/components/ui/chip'
import { EditorSidebarSection } from './EditorSidebarSection'

/** What the file says about the open segment's string. */
export type SegmentFileContext = Pick<Segment, 'string_id' | 'context' | 'notes' | 'file_notes' | 'max_length'>

interface Props {
  /** Null while no segment is open. */
  fileContext: SegmentFileContext | null
  /** How many characters the open segment's translation has now, as typed. */
  targetLength: number
  open: boolean
  onToggle: () => void
}

function Entry({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="contents">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0 wrap-anywhere text-gray-900 dark:text-gray-100">{children}</dd>
    </div>
  )
}

function NoteList({ notes }: { notes: string[] }) {
  return (
    <div className="space-y-1">
      {notes.map((note, i) => <p key={i} className="whitespace-pre-wrap">{note}</p>)}
    </div>
  )
}

/**
 * The Context section of the Resources sidebar: the string's key, where it
 * sits in the file, how many characters the translation has against the most
 * it may hold, the notes the file gives about the whole file and the
 * developer notes written next to the string, as the file gives them.
 * Read-only.
 */
export function EditorSidebarContextSection({ fileContext, targetLength, open, onToggle }: Props) {
  const stringId = fileContext?.string_id ?? ''
  const context = fileContext?.context ?? ''
  const notes = fileContext?.notes ?? []
  const fileNotes = fileContext?.file_notes ?? []
  const maxLength = fileContext?.max_length ?? null
  const empty = !stringId && !context && notes.length === 0 && fileNotes.length === 0 && maxLength === null
  return (
    <EditorSidebarSection data-testid="context-section" title="Context" open={open} onToggle={onToggle}>
      {!fileContext && <EmptyState size="panel" message="Select a segment" />}
      {fileContext && empty && <EmptyState size="panel" message="The file gives no context for this segment" />}
      {!empty && (
        <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 px-1.5 py-1 text-xs">
          {stringId && <Entry label="Key"><span className="font-mono">{stringId}</span></Entry>}
          {context && <Entry label="Context">{context}</Entry>}
          {maxLength !== null && (
            <Entry label="Max length">
              <span className="inline-flex flex-wrap items-center gap-x-2 gap-y-1" data-testid="context-max-length">
                {targetLength} of {maxLength === 1 ? '1 character' : `${maxLength} characters`}
                {targetLength > maxLength && (
                  <Chip color="red" size="small" data-testid="context-over-limit">Over by {targetLength - maxLength}</Chip>
                )}
              </span>
            </Entry>
          )}
          {fileNotes.length > 0 && (
            <Entry label={fileNotes.length === 1 ? 'File note' : 'File notes'}><NoteList notes={fileNotes} /></Entry>
          )}
          {notes.length > 0 && (
            <Entry label={notes.length === 1 ? 'Note' : 'Notes'}><NoteList notes={notes} /></Entry>
          )}
        </dl>
      )}
    </EditorSidebarSection>
  )
}
