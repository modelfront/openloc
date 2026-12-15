import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { PromptSends } from './PromptSends'

const previewAIPrompt = vi.fn()

vi.mock('../../api', () => ({
  previewAIPrompt: (input: unknown) => previewAIPrompt(input),
}))

const PREVIEW = {
  instruction: '', appended: '\n\nReturn exactly one result per input segment.', system_prompt: '',
  context_preview: [], output_format: '', mode: 'mt', schema_enforced: true,
  document_preview: '', batch_segments: 10, batch_chars: 12000,
}

function renderSends(props: Partial<Parameters<typeof PromptSends>[0]> = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <PromptSends mode="mt" segmentContext={[]} {...props} />
    </QueryClientProvider>,
  )
}

beforeEach(() => { vi.clearAllMocks() })

// The engine row's panel is where the batch limits become visible: they come
// from the row's settings, so the panel sends them and shows what comes back.
describe('PromptSends — what an engine row sends', () => {
  it('shows the batch limits of the row it is on', async () => {
    previewAIPrompt.mockResolvedValue({ ...PREVIEW, batch_segments: 5, batch_chars: 20000 })
    renderSends({ model: 'gpt-4o', settings: { batch_segments: 5, batch_chars: 20000 } })

    expect(await screen.findByTestId('prompt-batch-limits')).toHaveTextContent('up to 5 segments and 20,000 characters')
    expect(previewAIPrompt).toHaveBeenCalledWith(expect.objectContaining({ settings: { batch_segments: 5, batch_chars: 20000 } }))
  })

  it('shows the document context the prompt sends', async () => {
    previewAIPrompt.mockResolvedValue({ ...PREVIEW, document_preview: '{"document_context":[{"id":"1","source":"<source text>"}]}' })
    renderSends({ documentContext: 'neighbors', settings: {} })

    expect(await screen.findByTestId('prompt-document-preview')).toHaveTextContent('document_context')
    expect(previewAIPrompt).toHaveBeenCalledWith(expect.objectContaining({ document_context: 'neighbors' }))
  })

  // The prompt editor has no engine row, so it shows no limits.
  it('shows no batch limits without a row', async () => {
    previewAIPrompt.mockResolvedValue(PREVIEW)
    renderSends()

    await screen.findByTestId('prompt-contract')
    expect(screen.queryByTestId('prompt-batch-limits')).not.toBeInTheDocument()
  })
})
