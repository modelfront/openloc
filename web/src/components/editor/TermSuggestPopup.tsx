import { Button } from '@/components/ui/button'
import { Popover, PopoverContent } from '@/components/ui/popover'
import { textDirection } from '@/lib/text-direction'
import type { TermSuggestion } from '@/lib/tiptap-term-suggest'

interface TermSuggestPopupProps {
  suggestion: TermSuggestion | null
  /** Where the typed part starts, in viewport coordinates. */
  anchorRect: () => DOMRect | null
  targetLanguage: string
  sourceLanguage: string
  onPick: (index: number) => void
  onClose: () => void
}

/**
 * The segment editor's glossary type-ahead: the target terms that complete the
 * typed word, each with its source term. Keys stay in the editor (Tab or Enter
 * accepts the highlighted one, ↑/↓ move, Escape closes), so the popup never
 * takes focus; a click picks an option too.
 *
 * The popup is portaled to the body, so it inherits the page's direction, not
 * the editor's: each text carries its own language's. The list opens from the
 * start of the typed word — its right edge in a right-to-left target, where a
 * left-aligned list would open over the text before the word.
 */
export function TermSuggestPopup({ suggestion, anchorRect, targetLanguage, sourceLanguage, onPick, onClose }: TermSuggestPopupProps) {
  const targetDir = textDirection(targetLanguage)
  return (
    <Popover open={suggestion !== null} onOpenChange={open => { if (!open) onClose() }}>
      {suggestion && (
        <PopoverContent
          anchor={{ getBoundingClientRect: () => anchorRect() ?? new DOMRect() }}
          align={targetDir === 'rtl' ? 'end' : 'start'}
          size="compact"
          initialFocus={false}
          finalFocus={false}
          className="w-auto max-w-96 gap-0 p-1"
          role="listbox"
          aria-label="Term suggestions"
          data-testid="term-suggest-popup"
        >
          {suggestion.options.map((option, i) => (
            <Button
              key={option.insert}
              variant="ghost"
              size="sm"
              role="option"
              aria-selected={i === suggestion.index}
              tabIndex={-1}
              className="justify-between gap-4"
              data-testid="term-suggest-option"
              // Keep the caret in the editor: the pick goes back to it.
              onMouseDown={e => e.preventDefault()}
              onClick={() => onPick(i)}
            >
              <span className="truncate" dir={targetDir} lang={targetLanguage}>{option.insert}</span>
              <span className="truncate font-normal text-muted-foreground" dir={textDirection(sourceLanguage)} lang={sourceLanguage}>{option.source}</span>
            </Button>
          ))}
        </PopoverContent>
      )}
    </Popover>
  )
}
