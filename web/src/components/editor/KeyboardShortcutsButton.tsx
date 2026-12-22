import { Keyboard } from 'lucide-react'
import { formatShortcut } from '@/lib/platform'
import { Button } from '@/components/ui/button'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'

/** The filter bar's keyboard button and the shortcut list it opens. */
export function KeyboardShortcutsButton() {
  const groups: { title: string; shortcuts: { keys: string[]; desc: string }[] }[] = [
    {
      title: 'Move between segments',
      shortcuts: [
        { keys: ['Tab'], desc: 'Next segment (without confirming)' },
        { keys: ['shift', 'Tab'], desc: 'Previous segment' },
        { keys: ['↓ / ↑'], desc: 'Next / previous segment, from the last / first line' },
        { keys: ['mod', 'G'], desc: 'Jump to segment #' },
        { keys: ['Escape'], desc: 'Exit editing' },
      ],
    },
    {
      title: 'Confirm & clear',
      shortcuts: [
        { keys: ['mod', 'Enter'], desc: 'Confirm segment & go to the next unconfirmed one' },
        { keys: ['mod', 'alt', 'Enter'], desc: 'Confirm segment & go to the next one' },
        { keys: ['alt', 'shift', 'Enter'], desc: 'Unconfirm segment, keep the text' },
        { keys: ['mod', 'shift', 'Backspace'], desc: 'Clear translation' },
      ],
    },
    {
      title: 'Write & format',
      shortcuts: [
        { keys: ['shift', 'Enter'], desc: 'Line break inside the segment' },
        { keys: ['mod', 'shift', 'Space'], desc: 'Non-breaking space (more symbols: the Ω button)' },
        { keys: ['mod', 'shift', 'S'], desc: 'Copy source to target' },
        { keys: ['mod', 'B'], desc: 'Bold' },
        { keys: ['mod', 'I'], desc: 'Italic' },
        { keys: ['mod', 'Z'], desc: 'Undo' },
      ],
    },
    {
      title: 'Tags, placeables & terms',
      shortcuts: [
        { keys: ['F8'], desc: 'Insert next missing tag, placeable (number, URL, variable…) or term' },
        { keys: ['alt', 'F8'], desc: 'Insert all missing tags, placeables and terms' },
        { keys: ['Tab / Enter'], desc: 'Accept the term suggestion while typing (Escape closes it)' },
        { keys: ['alt', 'shift', 'G'], desc: 'Add the selected words to the term base' },
      ],
    },
    {
      title: 'Translation memory',
      shortcuts: [
        { keys: ['mod', '1..5'], desc: 'Insert TM match #1–5' },
      ],
    },
    {
      title: 'Split & join',
      shortcuts: [
        { keys: ['alt', 'shift', 'T'], desc: 'Split the segment where you clicked in the source' },
        { keys: ['alt', 'shift', 'J'], desc: 'Join with the next sentence or piece' },
      ],
    },
    {
      title: 'Search & replace',
      shortcuts: [
        { keys: ['mod', 'K'], desc: 'Concordance search — looks up the selected phrase' },
        { keys: ['mod', 'F'], desc: 'Search all segments' },
        { keys: ['mod', 'H'], desc: 'Find and replace' },
        { keys: ['Enter in Find'], desc: 'Filter to the matches, then go to the next one' },
        { keys: ['Enter in Replace'], desc: 'Replace the match & go to the next one' },
        { keys: ['Enter in Concordance'], desc: 'Run the search' },
      ],
    },
    {
      title: 'Select segments',
      shortcuts: [
        { keys: ['mod', 'Click'], desc: 'Add segment to selection, or remove it' },
        { keys: ['shift', 'Click #'], desc: 'Select a range of segments' },
        { keys: ['Escape'], desc: 'Clear selection (when not editing)' },
      ],
    },
    {
      title: 'Panels',
      shortcuts: [
        { keys: ['← / → on the sidebar edge'], desc: 'Widen / narrow the Resources sidebar' },
        { keys: ['↑ / ↓ on the preview edge'], desc: 'Make the Document preview taller / shorter' },
      ],
    },
  ]

  return (
    <Dialog>
      <Tooltip>
        <TooltipTrigger render={
          <DialogTrigger
            render={
              <Button
                variant="outline"
                size="icon-toolbar"
                aria-label="Keyboard shortcuts"
              />
            }
          />
        }>
          <Keyboard className="size-3.5" />
        </TooltipTrigger>
        <TooltipContent>Keyboard shortcuts</TooltipContent>
      </Tooltip>
      <DialogContent className="flex max-h-[85vh] flex-col sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Keyboard shortcuts</DialogTitle>
        </DialogHeader>
        <div className="-mx-1 mt-2 min-h-0 flex-1 space-y-5 overflow-y-auto px-1" data-testid="keyboard-shortcuts-list">
          {groups.map(g => {
            const headingId = `shortcut-group-${g.title.replace(/\W+/g, '-').toLowerCase()}`
            return (
              <section key={g.title} role="group" aria-labelledby={headingId} className="space-y-2">
                <h3 id={headingId} className="text-sm font-medium text-foreground">{g.title}</h3>
                {g.shortcuts.map(s => (
                  <div key={s.keys.join() + s.desc} className="flex items-center justify-between gap-4">
                    <span className="text-sm text-gray-600 dark:text-gray-400">{s.desc}</span>
                    <kbd className="shrink-0 px-2 py-1 text-xs font-mono bg-gray-100 dark:bg-gray-800 border border-gray-200 dark:border-gray-700 rounded">{formatShortcut(s.keys)}</kbd>
                  </div>
                ))}
              </section>
            )
          })}
        </div>
        <div className="space-y-1 border-t pt-3 text-xs text-muted-foreground">
          <p>In other text boxes, such as Find or a comment, Enter, Tab and the arrow keys keep their usual meaning.</p>
          <p>No shortcut for Spell check, Run QA or Complete step: use the toolbar.</p>
        </div>
      </DialogContent>
    </Dialog>
  )
}
