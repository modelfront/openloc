// The MadCap Flare question of an upload: one row per file with tracked
// changes, its name beside a choice between reading every change as accepted
// and not uploading the file, with one choice for all of them when there are
// several; and a Retry for each .htm or Flare file the server could not read.
// Shared by the project page's upload dialog and the New project wizard's.

import { Alert } from '@/components/ui/alert'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { EditableTitle } from '@/components/list/EditableTitle'
import { LoadFailed } from '@/components/layout/LoadFailed'
import type { MarkupUploadChoices, TrackedChangesAnswer } from '@/hooks/useMarkupUploadChoices'

const OPTIONS: { value: TrackedChangesAnswer; label: string }[] = [
  { value: 'accept', label: 'Read as accepted' },
  { value: 'skip', label: "Don't upload" },
]

/** What reading tracked changes as accepted does, for count files. Also the
 *  MadCap Flare project dialog's. */
export function TrackedChangesNote({ count }: { count: number }) {
  return (
    <Alert tone="warning">
      {count === 1 ? 'This file has' : 'These files have'} tracked changes. Read as accepted
      translates the text as if you accepted every change in Flare: deleted text is left out, and the
      translated file has no change marks.
    </Alert>
  )
}

export function UploadTrackedChangesRows({ markup }: { markup: Pick<MarkupUploadChoices, 'entries' | 'setAll' | 'failures' | 'retry'> }) {
  const { entries, setAll, failures, retry } = markup
  if (entries.length === 0 && failures.length === 0) return null
  const first = entries[0]?.answer ?? null
  const common = entries.every(e => e.answer === first) ? first : null
  return (
    <div className="space-y-1.5" data-testid="upload-tracked-changes">
      {entries.length > 0 && <TrackedChangesNote count={entries.length} />}
      {entries.length > 1 && (
        <div className="flex items-center gap-2 border-b border-gray-200 pb-1.5 dark:border-gray-800">
          <span className="flex-1 text-sm font-medium">All {entries.length} files</span>
          <ChoiceToggle
            size="sm"
            value={common}
            onChange={setAll}
            options={OPTIONS}
            aria-label="Tracked changes in every file"
            data-testid="upload-tracked-changes-all"
          />
        </div>
      )}
      {/* A big batch, or many failed reads, scrolls here, so the dialog's
          buttons stay on screen. */}
      <div className="max-h-[30vh] space-y-1.5 overflow-y-auto">
        {failures.map(f => (
          <section key={f.key} className="space-y-1">
            <div className="flex text-sm"><EditableTitle name={f.file.name} canEdit={false} /></div>
            <LoadFailed what="file" error={f.error} onRetry={retry} />
          </section>
        ))}
        {entries.map(e => (
          <div key={e.key} className="flex items-center gap-2">
            <div className="flex min-w-0 flex-1 text-sm"><EditableTitle name={e.file.name} canEdit={false} /></div>
            <ChoiceToggle
              size="sm"
              value={e.answer}
              onChange={e.setAnswer}
              options={OPTIONS}
              aria-label={`Tracked changes in ${e.file.name}`}
              data-testid={`upload-tracked-changes-${e.file.name}`}
            />
          </div>
        ))}
      </div>
    </div>
  )
}
