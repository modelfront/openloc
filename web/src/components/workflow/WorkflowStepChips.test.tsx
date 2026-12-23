// The "(deleted router)" warning belongs to steps that run an AI router —
// hybrid and ai. A Pre-translation step never has one, so it must not wear it.
import { describe, it, expect, afterEach } from 'vitest'
import { render, screen, cleanup } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { WorkflowStepChips, type ChipStep } from './WorkflowStepChips'

afterEach(cleanup)

function renderChips(steps: ChipStep[], forLanguage?: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  qc.setQueryData(['ai-routers'], [])
  qc.setQueryData(['members'], [])
  return render(<MemoryRouter><QueryClientProvider client={qc}><WorkflowStepChips steps={steps} forLanguage={forLanguage} /></QueryClientProvider></MemoryRouter>)
}

it('renders nothing before a workflow is chosen', () => {
  const { container } = renderChips([])
  expect(container).toBeEmptyDOMElement()
})

describe('WorkflowStepChips — deleted router warning', () => {
  it('does not flag a Pre-translation step, which has no router', () => {
    renderChips([{ name: 'Pre-translation', step_type: 'pretranslate', ai_router_id: null }])
    expect(screen.getByTestId('step-type-pretranslate')).toBeInTheDocument()
    expect(screen.queryByText('(deleted router)')).not.toBeInTheDocument()
    expect(screen.getByText('→ Automated')).toBeInTheDocument()
  })

  it('still flags an ai step whose router is gone', () => {
    renderChips([{ name: 'Auto APE', step_type: 'ai', ai_router_id: null }])
    expect(screen.getByText('(deleted router)')).toBeInTheDocument()
  })
})

describe('languages a step runs for', () => {
  it('names them on a step that does not run for all, and says nothing on one that does', () => {
    renderChips([
      { name: 'Translation', step_type: 'human' },
      { name: 'Extra review', step_type: 'human', language_scope: 'only', scope_languages: ['fr', 'de'] },
      { name: 'Review', step_type: 'human', language_scope: 'except', scope_languages: ['ja'] },
    ])
    expect(screen.queryByTestId('workflow-step-runs-for-0')).not.toBeInTheDocument()
    expect(screen.getByTestId('workflow-step-runs-for-1')).toHaveTextContent('· only de, fr')
    expect(screen.getByTestId('workflow-step-runs-for-2')).toHaveTextContent('· all except ja')
  })
})

describe('one language\'s workflow', () => {
  const steps: ChipStep[] = [
    { name: 'Translation', step_type: 'human' },
    { name: 'Legal review', step_type: 'human', language_scope: 'only', scope_languages: ['de'] },
    { name: 'Review', step_type: 'human', language_scope: 'except', scope_languages: ['ja'] },
    { name: 'Sign-off', step_type: 'human' },
  ]

  it('numbers the steps the language gets in its own order and leaves out a step it skips', () => {
    renderChips(steps, 'fr')
    expect(screen.getByTestId('workflow-step-dot-0')).toHaveTextContent('1')
    expect(screen.queryByTestId('workflow-step-dot-1')).not.toBeInTheDocument()
    expect(screen.queryByTestId('workflow-step-badge-1')).not.toBeInTheDocument()
    expect(screen.queryByText('Legal review')).not.toBeInTheDocument()
    expect(screen.queryByTestId('workflow-step-runs-for-1')).not.toBeInTheDocument()
    expect(screen.getByTestId('workflow-step-dot-2')).toHaveTextContent('2')
    expect(screen.getByTestId('workflow-step-dot-3')).toHaveTextContent('3')
  })

  it('says nothing about languages on the steps the language gets', () => {
    renderChips(steps, 'de')
    expect(screen.getByText('Legal review')).toBeInTheDocument()
    expect(screen.getByTestId('workflow-step-dot-1')).toHaveTextContent('2')
    expect(screen.queryByTestId('workflow-step-runs-for-1')).not.toBeInTheDocument()
    expect(screen.queryByTestId('workflow-step-runs-for-2')).not.toBeInTheDocument()
  })

  it('keeps the project\'s numbers and the language notes without a language', () => {
    renderChips(steps)
    expect(screen.getByTestId('workflow-step-dot-3')).toHaveTextContent('4')
    expect(screen.getByTestId('workflow-step-runs-for-1')).toHaveTextContent('· only de')
  })
})

describe('pre-translation row', () => {
  it('heads the rail unnumbered, with the steps still counting from 1', () => {
    const qc = new QueryClient()
    render(
      <MemoryRouter>
        <QueryClientProvider client={qc}>
          <WorkflowStepChips
            steps={[{ name: 'Review', step_type: 'human', step_definition_id: 1 }]}
            pretranslation={<span>Default MT router</span>}
          />
        </QueryClientProvider>
      </MemoryRouter>,
    )
    const row = screen.getByTestId('workflow-pretranslation')
    expect(row).toHaveTextContent('Pre-translation')
    expect(row).toHaveTextContent('Default MT router')
    expect(row.querySelector('[aria-hidden]')).not.toHaveTextContent(/\d/)
    expect(screen.getByTestId('workflow-step-badge-0')).toHaveTextContent('Review')
    expect(screen.getByTestId('workflow-step-dot-0')).toHaveTextContent('1')
  })
})

describe('AI router name', () => {
  it('links to the AI page pointing at that router\'s card', () => {
    const qc = new QueryClient()
    qc.setQueryData(['ai-routers'], [])
    qc.setQueryData(['members'], [])
    render(
      <MemoryRouter>
        <QueryClientProvider client={qc}>
          <WorkflowStepChips steps={[{ name: 'Auto APE', step_type: 'ai', step_definition_id: 2, ai_router_id: 12, ai_router_name: 'Default QE+APE router' }]} />
        </QueryClientProvider>
      </MemoryRouter>,
    )
    expect(screen.getByRole('link', { name: 'Default QE+APE router' })).toHaveAttribute('href', '/ai?attention=ai-router-12')
  })
})

describe('router engine logos', () => {
  it("shows the logos of an AI step's router engines next to its name", () => {
    const qc = new QueryClient()
    qc.setQueryData(['ai-routers'], [{ id: 12, name: 'Review router', unusable: '', rules: [], engines: [{ provider: 'claude', name: 'Claude review' }] }])
    qc.setQueryData(['members'], [])
    render(
      <MemoryRouter>
        <QueryClientProvider client={qc}>
          <WorkflowStepChips steps={[{ name: 'Auto APE', step_type: 'ai', step_definition_id: 2, ai_router_id: 12 }]} />
        </QueryClientProvider>
      </MemoryRouter>,
    )
    expect(screen.getByRole('img', { name: 'Claude review' })).toBeInTheDocument()
  })
})
