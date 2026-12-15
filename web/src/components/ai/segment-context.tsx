import { CheckboxField } from '@/components/ui/checkbox-field'
import { CodeBlock } from '@/components/ui/code-block'
import { SectionInfo } from '@/components/ui/section-info'
import { useState, type ReactNode } from 'react'
import type { DocumentContextMode } from '../../api'
import { useGuideReveal } from '@/lib/guide-reveal'
import { previewJSON } from '@/lib/json-preview'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
import { usePromptPreview } from './PromptSends'
import type { OutputMode } from './output-mode'
import { DocumentContextInfo, DocumentContextSlider } from './document-context-slider'

// What a request carries besides the instructions, in two parts: the document
// around the batch, and what each segment of the batch carries. Each part ends
// with a live preview of its message (PromptSends).
//
// Keys mirror segmentprompt.Optional in Go — the server drops anything it does
// not recognise, so the two lists disagreeing is a missing checkbox, never a
// broken request.

export interface SegmentContextField {
  key: string
  label: string
  description: string
  /** Describes the translation, so an MT prompt, which has none yet, never offers it. */
  needsTarget?: boolean
}

/**
 * The optional context, in the order it appears in the generated body. Matches
 * and terms describe the SOURCE, so they suit every mode; QA findings describe
 * the translation. The value is stored in this order; the checkboxes show
 * terms first.
 */
export const SEGMENT_CONTEXT_FIELDS: SegmentContextField[] = [
  {
    key: 'tm_match',
    label: 'Matches',
    description: 'The closest translation memory entries: source, target and match score after penalties.',
  },
  {
    key: 'terms',
    label: 'Terms',
    description: 'The approved and forbidden glossary terms that appear in this segment’s source text, with each concept’s definition, domain and notes when filled in.',
  },
  {
    key: 'qa',
    label: 'QA',
    description: 'The results of the QA checks on each segment: rule name, severity and message.',
    needsTarget: true,
  },
]

const CHECKBOX_ORDER = ['terms', 'tm_match', 'qa']

export function SegmentContextField({
  mode, value, onChange, readOnly, revealAnchor, documentContext = 'none', documentFields, tmMatchLimit,
}: {
  mode: OutputMode
  value: string[]
  onChange: (next: string[]) => void
  readOnly?: boolean
  /** A tour step pointing here opens the section. */
  revealAnchor?: string
  /** The prompt's document context, so the preview shows its message. */
  documentContext?: DocumentContextMode
  /** The document-context controls, the first part of the section. */
  documentFields?: ReactNode
  /** The TM-match count field, shown while matches are sent. */
  tmMatchLimit?: ReactNode
}) {
  const [open, setOpen] = useState(false)
  useGuideReveal(revealAnchor, () => setOpen(true))
  const toggle = (key: string, checked: boolean) => {
    // Rebuilt from the canonical list rather than pushed/spliced, so the stored
    // order always matches the order the body generates in — and a retired key
    // drops out on the next edit instead of lingering unseen.
    onChange(SEGMENT_CONTEXT_FIELDS
      .map(f => f.key)
      .filter(k => (k === key ? checked : value.includes(k))))
  }

  const row = (f: SegmentContextField, checked: boolean, disabled: boolean) => (
    <div key={f.key} className="flex items-center gap-2">
      <CheckboxField
        checked={checked}
        disabled={disabled}
        onChange={c => toggle(f.key, c)}
        label={f.label}
        data-testid={`segment-context-${f.key}`}
      />
      <SectionInfo label={`About ${f.label}`} size="sm">{f.description}</SectionInfo>
    </div>
  )
  const fields = CHECKBOX_ORDER
    .map(k => SEGMENT_CONTEXT_FIELDS.find(f => f.key === k)!)
    .filter(f => mode !== 'mt' || !f.needsTarget)
  const segmentBody = (
    <>
      <div className="flex flex-wrap items-center gap-x-6 gap-y-1">
        <CheckboxField label="Source text" checked disabled onChange={() => {}} data-testid="segment-context-source_text" />
        {mode !== 'mt' && (
          <CheckboxField label="Target text" checked disabled onChange={() => {}} data-testid="segment-context-target_text" />
        )}
        {fields.map(f => row(f, value.includes(f.key), !!readOnly))}
      </div>
      {tmMatchLimit && <div className="mt-3">{tmMatchLimit}</div>}
      <SegmentPreview mode={mode} value={value} documentContext={documentContext} />
    </>
  )

  return (
    <div className="space-y-2">
      <DisclosureToggle
        open={open}
        onToggle={() => setOpen(v => !v)}
        controls="ai-prompt-context"
        variant="field"
        className="text-sm"
        data-testid="ai-prompt-context-toggle"
      >
        Context
      </DisclosureToggle>
      {open && (
        <div id="ai-prompt-context" className="space-y-3 pl-5" data-testid="segment-context">
          <ContextPanel title="Document context" info={<DocumentContextInfo />}>
            {documentFields}
          </ContextPanel>
          <ContextPanel title="Segment context">
            {segmentBody}
          </ContextPanel>
        </div>
      )}
    </div>
  )
}

// One of the two parts of Context, framed so the file around the batch and
// what each batch segment carries read as different things.
function ContextPanel({ title, info, children }: { title: string; info?: ReactNode; children: ReactNode }) {
  return (
    <section className="space-y-3 rounded-md border border-border p-3" aria-label={title}>
      <h3 className="flex items-center gap-1.5 text-sm font-medium">
        {title}
        {info && <SectionInfo label={`About ${title}`} size="sm" data-testid="document-context-info">{info}</SectionInfo>}
      </h3>
      {children}
    </section>
  )
}

// A preview of one part of the request: a caption saying which part, then the
// example in a CodeBlock.
function PreviewBlock({ caption, testId, children }: { caption: string; testId: string; children: ReactNode }) {
  return (
    <div className="mt-3 space-y-1">
      <p className="text-xs text-muted-foreground">{caption}</p>
      <CodeBlock data-testid={testId}>{children}</CodeBlock>
    </div>
  )
}

function PreviewState({ isLoading }: { isLoading: boolean }) {
  return <p className="mt-3 text-xs text-muted-foreground">{isLoading ? 'Loading…' : 'Context preview could not be loaded.'}</p>
}

function SegmentPreview({ mode, value, documentContext }: { mode: OutputMode; value: string[]; documentContext: DocumentContextMode }) {
  const { data, isLoading, isError } = usePromptPreview(mode, value, { documentContext })
  if (isLoading || isError || !data) return <PreviewState isLoading={isLoading} />
  return (
    <PreviewBlock caption="Example of the batch: one entry per segment." testId="context-json-preview">
      {previewJSON(data.context_preview)}
    </PreviewBlock>
  )
}

// Only the whole-file context repeats across requests of a run, so only Max is cached
// by the provider; nearby segments change per batch.
const DOCUMENT_PREVIEW_CAPTIONS: Record<DocumentContextMode, string> = {
  none: '',
  neighbors: 'Example of what is sent with each batch.',
  file: 'Example of what is sent with each batch. It repeats across batches, so the AI provider caches it.',
}

function DocumentPreview({ mode, value, documentContext }: { mode: OutputMode; value: string[]; documentContext: DocumentContextMode }) {
  const { data, isLoading, isError } = usePromptPreview(mode, value, { documentContext })
  if (documentContext === 'none') return null
  if (isLoading || isError || !data) return <PreviewState isLoading={isLoading} />
  if (!data.document_preview) return null
  return (
    <PreviewBlock caption={DOCUMENT_PREVIEW_CAPTIONS[documentContext]} testId="document-context-preview">
      {previewJSON(JSON.parse(data.document_preview))}
    </PreviewBlock>
  )
}

/** One line on what a prompt sends besides its batch, for the engine form. */
export function documentContextSummary(p: { document_context?: string; neighbor_count?: number }): string {
  switch (p.document_context) {
    case 'neighbors':
      return `Context: nearby segments, ${p.neighbor_count || 2} on each side`
    case 'file':
      return 'Context: max'
    default:
      return 'Context: batch only'
  }
}

/**
 * The first part of the Context section: how much of the file a request
 * carries around its own segments, and a preview of that message.
 */
export function DocumentContextFields({
  mode, neighbors, onChange, readOnly, error, outputMode, segmentContext,
}: {
  mode: DocumentContextMode
  neighbors: number
  /** A stop on the slider: the mode, and the neighbor count for `neighbors`. */
  onChange: (mode: DocumentContextMode, neighbors?: number) => void
  readOnly?: boolean
  error?: string
  /** The prompt's output mode and segment context, for the preview query. */
  outputMode: OutputMode
  segmentContext: string[]
}) {
  return (
    <div data-testid="document-context">
      <DocumentContextSlider mode={mode} neighbors={neighbors} onChange={onChange} readOnly={readOnly} />
      {error && <p className="mt-1 text-xs text-destructive">{error}</p>}
      <DocumentPreview mode={outputMode} value={segmentContext} documentContext={mode} />
    </div>
  )
}
