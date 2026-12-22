import { useEffect, useRef, useState, forwardRef } from 'react'
import { Extension } from '@tiptap/core'
import RichTextCellEditor, { type RichTextCellEditorHandle } from './RichTextCellEditor'
import type { SpellFixActions } from '../lib/spellcheck-scope'
import type { RefResolver } from '../lib/xliff-tag-label'
import type { LineCaret } from '../lib/line-caret'
import type { EntryCaret } from '../lib/entry-caret'
import { createLineMoves } from '../lib/tiptap-line-moves'
import { NBSP } from '../lib/special-characters'
import { createTermSuggest, type TermSuggestion } from '../lib/tiptap-term-suggest'
import type { TermCandidate } from '../lib/term-suggest'
import { TermSuggestPopup } from './editor/TermSuggestPopup'

export type SegmentEditorHandle = RichTextCellEditorHandle

// PM position ↔ plain-text offset conversion lives on the editor handle
// (`posToOffset` / `selectPlainRange`), backed by `lib/pm-offset.ts`.

interface SegmentEditorProps {
  initialText: string
  readOnly: boolean
  placeholder?: string
  className?: string
  language?: string
  spellCheck?: boolean
  spellJobId?: number
  spellFixActions?: SpellFixActions
  spellSourceText?: string
  showWhitespace?: boolean
  /** Resolves cross-reference chips to their term. */
  resolveRef?: RefResolver
  /** The file's strings are plain text: load and save them as typed. */
  plainText?: boolean
  /** Track changes: the text to mark changes against; null shows none. */
  trackChangesFrom?: string | null
  onTextChange: (plainText: string) => void
  onSelectionChange?: (from: number, to: number) => void
  onConfirmAndAdvance: (to: ConfirmTarget) => void
  /** `caret` is where the next or previous segment's caret goes: set when an
   *  arrow key leaves this segment from its last or first line. */
  onNavigate: (dir: 'next' | 'prev', caret?: LineCaret) => void
  /** Where the caret goes when the editor mounts; the end of the text when
   *  absent. */
  initialCaret?: EntryCaret
  onDeactivate: () => void
  onCopySource: () => void
  // F8: insert the next missing source tag, placeable or term at cursor.
  // Alt-F8: insert all remaining missing tags, placeables and terms at cursor.
  onInsertNextFromSource?: () => void
  onInsertAllFromSource?: () => void
  // Mod-Shift-Backspace: clear the translation.
  onClearTranslation?: () => void
  /** Target terms to complete while typing; empty turns the suggestions off. */
  termSuggestions?: readonly TermCandidate[]
  /** The source term beside each suggestion runs in this language. */
  sourceLanguage?: string
  /** A term suggestion was accepted. */
  onTermInserted?: () => void
}

const NO_TERM_SUGGESTIONS: readonly TermCandidate[] = []

/** Where a confirm moves to: the next segment that awaits a confirm (Mod-Enter),
 *  or the next one whatever its status (Mod-Alt-Enter). */
export type ConfirmTarget = 'next-to-confirm' | 'next'

// CAT-only keyboard shortcuts: Mod-Enter, Mod-Alt-Enter, Tab/Shift-Tab, Mod-Shift-s,
// Escape, F8 (next source tag, placeable or term), Alt-F8 (all of them),
// Mod-Shift-Space (a non-breaking space), and plain Enter as a no-op. Up/Down
// are createLineMoves'.
// An open term suggestion (createTermSuggest) takes Tab, Enter, Escape and
// Up/Down first.
function createSegmentKeymap(props: {
  onConfirmAndAdvance: (to: ConfirmTarget) => void
  onNavigate: (dir: 'next' | 'prev', caret?: LineCaret) => void
  onDeactivate: () => void
  onCopySource: () => void
  onInsertNextFromSource: () => void
  onInsertAllFromSource: () => void
  onClearTranslation: () => void
  readOnly: boolean
}) {
  return Extension.create({
    name: 'segmentKeymap',
    addKeyboardShortcuts() {
      return {
        'Mod-Enter': () => {
          if (!props.readOnly) props.onConfirmAndAdvance('next-to-confirm')
          return true
        },
        'Mod-Alt-Enter': () => {
          if (!props.readOnly) props.onConfirmAndAdvance('next')
          return true
        },
        // A segment is one paragraph: plain Enter
        // does nothing. Shift+Enter is the line break.
        'Enter': () => true,
        'Tab': () => {
          props.onNavigate('next')
          return true
        },
        'Shift-Tab': () => {
          props.onNavigate('prev')
          return true
        },
        'Mod-Shift-s': () => {
          if (!props.readOnly) props.onCopySource()
          return true
        },
        'Escape': () => {
          props.onDeactivate()
          return true
        },
        'F8': () => {
          if (!props.readOnly) props.onInsertNextFromSource()
          return true
        },
        'Alt-F8': () => {
          if (!props.readOnly) props.onInsertAllFromSource()
          return true
        },
        'Mod-Shift-Backspace': () => {
          props.onClearTranslation()
          return true
        },
        'Mod-Shift-Space': () => {
          if (!props.readOnly) this.editor.commands.insertContent({ type: 'text', text: NBSP })
          return true
        },
      }
    },
  })
}

const SegmentEditor = forwardRef<SegmentEditorHandle, SegmentEditorProps>(function SegmentEditor(props, ref) {
  const {
    initialText,
    readOnly,
    placeholder = 'Click to translate',
    className = '',
    language,
    spellCheck,
    spellJobId,
    spellFixActions,
    spellSourceText,
    showWhitespace,
    resolveRef,
    plainText,
    trackChangesFrom,
    onTextChange,
    onSelectionChange,
    onConfirmAndAdvance,
    onNavigate,
    initialCaret,
    onDeactivate,
    onCopySource,
    onInsertNextFromSource,
    onInsertAllFromSource,
    onClearTranslation,
    termSuggestions = NO_TERM_SUGGESTIONS,
    sourceLanguage = '',
    onTermInserted,
  } = props

  // Refs keep the keymap closure pointing at the latest callbacks without
  // re-creating the TipTap extension (which can't be hot-swapped).
  const onConfirmRef = useRef(onConfirmAndAdvance)
  const onNavRef = useRef(onNavigate)
  const onDeactivateRef = useRef(onDeactivate)
  const onCopySourceRef = useRef(onCopySource)
  const onInsertNextRef = useRef(onInsertNextFromSource)
  const onInsertAllRef = useRef(onInsertAllFromSource)
  const onClearRef = useRef(onClearTranslation)
  const readOnlyRef = useRef(readOnly)

  useEffect(() => { onConfirmRef.current = onConfirmAndAdvance }, [onConfirmAndAdvance])
  useEffect(() => { onNavRef.current = onNavigate }, [onNavigate])
  useEffect(() => { onDeactivateRef.current = onDeactivate }, [onDeactivate])
  useEffect(() => { onCopySourceRef.current = onCopySource }, [onCopySource])
  useEffect(() => { onInsertNextRef.current = onInsertNextFromSource }, [onInsertNextFromSource])
  useEffect(() => { onInsertAllRef.current = onInsertAllFromSource }, [onInsertAllFromSource])
  useEffect(() => { onClearRef.current = onClearTranslation }, [onClearTranslation])
  useEffect(() => { readOnlyRef.current = readOnly }, [readOnly])
  const termSuggestionsRef = useRef(termSuggestions)
  useEffect(() => { termSuggestionsRef.current = termSuggestions }, [termSuggestions])
  const onTermInsertedRef = useRef(onTermInserted)
  useEffect(() => { onTermInsertedRef.current = onTermInserted }, [onTermInserted])
  const initialCaretRef = useRef(initialCaret)
  useEffect(() => { initialCaretRef.current = initialCaret }, [initialCaret])

  const keymapExt = useRef(
    createSegmentKeymap({
      onConfirmAndAdvance: to => onConfirmRef.current(to),
      onNavigate: (dir, caret) => onNavRef.current(dir, caret),
      onDeactivate: () => onDeactivateRef.current(),
      onCopySource: () => onCopySourceRef.current(),
      onInsertNextFromSource: () => onInsertNextRef.current?.(),
      onInsertAllFromSource: () => onInsertAllRef.current?.(),
      onClearTranslation: () => onClearRef.current?.(),
      get readOnly() { return readOnlyRef.current },
    })
  )
  const lineMovesExt = useRef(
    createLineMoves({
      onLeave: (dir, caret) => onNavRef.current(dir, caret),
      entryCaret: () => initialCaretRef.current,
    })
  )

  const [suggestion, setSuggestion] = useState<TermSuggestion | null>(null)
  const [termSuggest] = useState(() => createTermSuggest({
    getCandidates: () => termSuggestionsRef.current,
    readOnly: () => readOnlyRef.current,
    onChange: setSuggestion,
    onAccept: () => onTermInsertedRef.current?.(),
  }))

  return (
    <>
      <RichTextCellEditor
        ref={ref}
        initialText={initialText}
        readOnly={readOnly}
        placeholder={placeholder}
        className={`segment-editor ${className}`}
        dataTestId="segment-editor"
        innerTestId="segment-editor-inner"
        language={language}
        spellCheck={spellCheck}
        spellJobId={spellJobId}
        spellFixActions={spellFixActions}
        spellSourceText={spellSourceText}
        showWhitespace={showWhitespace}
        resolveRef={resolveRef}
        plainText={plainText}
        trackChangesFrom={trackChangesFrom}
        extraExtensions={[termSuggest.extension, keymapExt.current, lineMovesExt.current]}
        initialCaret={initialCaret}
        onTextChange={onTextChange}
        onSelectionChange={onSelectionChange}
      />
      <TermSuggestPopup
        suggestion={suggestion}
        anchorRect={termSuggest.anchorRect}
        targetLanguage={language ?? ''}
        sourceLanguage={sourceLanguage}
        onPick={termSuggest.accept}
        onClose={termSuggest.close}
      />
    </>
  )
})

export default SegmentEditor
