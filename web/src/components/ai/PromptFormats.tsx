import { useState } from 'react'
import { useGuideReveal } from '@/lib/guide-reveal'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
import { FormField } from '@/components/ui/form-field'
import { SectionInfo } from '@/components/ui/section-info'
import { TextLink } from '@/components/ui/text-link'
import { usePromptPreview } from './PromptSends'
import type { OutputMode } from './output-mode'
import type { DocumentContextMode } from '../../api'
import { CodeBlock } from '@/components/ui/code-block'

// Only the output format is shown. The INPUT needs no description: a segment
// arrives as JSON with named keys, and a model reads "source" or "tm_matches"
// without being told what they are. The Context section already shows the exact
// body those keys are built into.
export function PromptFormats({ mode, segmentContext, documentContext, revealAnchor }: {
  mode: OutputMode
  segmentContext: string[]
  documentContext?: DocumentContextMode
  /** A tour step pointing here opens the section. */
  revealAnchor?: string
}) {
  const [open, setOpen] = useState(false)
  useGuideReveal(revealAnchor, () => setOpen(true))
  return (
    <div className="space-y-2">
      <div className="flex items-center gap-1.5">
        <DisclosureToggle
          open={open}
          onToggle={() => setOpen(v => !v)}
          controls="ai-prompt-output_format"
          variant="field"
          className="text-sm"
          data-testid="ai-prompt-output_format-toggle"
        >
          Output format
        </DisclosureToggle>
        <SectionInfo label="About Output format" size="sm" data-testid="output-format-info">
          Added to every request and fixed by the prompt type: you cannot edit it here. The prompt tells the model what to return; the JSON schema holds every reply to that shape.{' '}
          <TextLink to="/docs/guides/ai-engines-and-prompts#write-your-own-system-prompt">Learn more</TextLink>
        </SectionInfo>
      </div>
      {open && (
        <div id="ai-prompt-output_format" className="pl-5">
          <OutputFormat mode={mode} segmentContext={segmentContext} documentContext={documentContext} />
        </div>
      )}
    </div>
  )
}

// The schema follows from the mode, not the provider: OpenAI and Claude receive
// the same one and differ only in the request field it rides in. So there is no
// provider to choose here — one schema, shown once. It starts closed: the prompt
// above says in words what the schema enforces, and the JSON is for the reader
// who wants the exact rule.
function OutputFormat({ mode, segmentContext, documentContext }: { mode: OutputMode; segmentContext: string[]; documentContext?: DocumentContextMode }) {
  const { data, isLoading, isError } = usePromptPreview(mode, segmentContext, { documentContext })
  const [showSchema, setShowSchema] = useState(false)
  if (isLoading) return <p className="text-xs text-muted-foreground">Loading…</p>
  if (isError || !data) return <p className="text-xs text-muted-foreground">This could not be loaded.</p>
  return <div className="space-y-5">
    <FormField label="Prompt">
      <CodeBlock wrap data-testid="prompt-output_format">
        {data.output_format.trim()}
      </CodeBlock>
    </FormField>
    {data.output_schema && (
      <div className="space-y-2">
        <DisclosureToggle
          open={showSchema}
          onToggle={() => setShowSchema(v => !v)}
          controls="ai-prompt-output-schema"
          variant="field"
          data-testid="prompt-output-schema-toggle"
        >
          JSON schema
        </DisclosureToggle>
        {showSchema && (
          <CodeBlock id="ai-prompt-output-schema" data-testid="prompt-output-schema">
            {JSON.stringify(data.output_schema, null, 2)}
          </CodeBlock>
        )}
      </div>
    )}
  </div>
}
