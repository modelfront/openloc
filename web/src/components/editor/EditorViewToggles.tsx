import { useState } from 'react'
import { BookA, FileDiff } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { readStorage, writeStorage } from '@/lib/safe-storage'
import { KeyboardShortcutsButton } from './KeyboardShortcutsButton'

/** Flips a stored on/off view choice. */
function toggleStored(key: string) {
  return (v: boolean) => {
    const next = !v
    writeStorage(key, String(next))
    return next
  }
}

/** The editor's per-user choices: hidden characters, track changes and term
 *  suggestions (on unless switched off). */
export function useEditorViewOptions() {
  const [showWhitespace, setShowWhitespace] = useState(() => readStorage('cat-show-whitespace') === 'true')
  const [trackChanges, setTrackChanges] = useState(() => readStorage('cat-track-changes') === 'true')
  const [termSuggestions, setTermSuggestions] = useState(() => readStorage('cat-term-suggestions') !== 'false')
  return {
    showWhitespace,
    toggleWhitespace: () => setShowWhitespace(toggleStored('cat-show-whitespace')),
    trackChanges,
    toggleTrackChanges: () => setTrackChanges(toggleStored('cat-track-changes')),
    termSuggestions,
    toggleTermSuggestions: () => setTermSuggestions(toggleStored('cat-term-suggestions')),
  }
}

export type EditorViewOptions = ReturnType<typeof useEditorViewOptions>

interface EditorViewTogglesProps {
  view: EditorViewOptions
  /** Track changes has a finished step to compare with. */
  hasPreviousStep: boolean
  /** Track changes is on and has a step to compare with. */
  showTrackChanges: boolean
  previousStepName: string | undefined
}

/** The filter bar's view buttons: track changes, hidden characters, term
 *  suggestions, shortcuts. */
export function EditorViewToggles({ view, hasPreviousStep, showTrackChanges, previousStepName }: EditorViewTogglesProps) {
  return (
    <>
      {hasPreviousStep ? (
        <Tooltip>
          <TooltipTrigger render={
            <Button
              variant="outline"
              size="icon-toolbar"
              aria-label="Track changes"
              aria-pressed={showTrackChanges}
              onClick={view.toggleTrackChanges}
            />
          }>
            <FileDiff className="size-3.5" />
          </TooltipTrigger>
          <TooltipContent>{`Track changes: mark what changed since ${previousStepName ?? 'the previous step'}`}</TooltipContent>
        </Tooltip>
      ) : (
        <Button
          variant="outline"
          size="icon-toolbar"
          aria-label="Track changes"
          disabled
          disabledReason="Track changes: available once a workflow step is finished"
        >
          <FileDiff className="size-3.5" />
        </Button>
      )}
      <Tooltip>
        <TooltipTrigger render={
          <Button
            variant="outline"
            aria-pressed={view.showWhitespace}
            size="icon-toolbar"
            className="text-xs font-mono"
            onClick={view.toggleWhitespace}
          />
        }>
          ¶
        </TooltipTrigger>
        <TooltipContent>Toggle hidden characters and full tag names (spaces, tabs, newlines, &lt;sub&gt;)</TooltipContent>
      </Tooltip>
      <Tooltip>
        <TooltipTrigger render={
          <Button
            variant="outline"
            size="icon-toolbar"
            aria-label="Term suggestions"
            aria-pressed={view.termSuggestions}
            onClick={view.toggleTermSuggestions}
          />
        }>
          <BookA className="size-3.5" />
        </TooltipTrigger>
        <TooltipContent>Term suggestions: offer glossary terms as you type (Tab or Enter accepts)</TooltipContent>
      </Tooltip>
      <KeyboardShortcutsButton />
    </>
  )
}
