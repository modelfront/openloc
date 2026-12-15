import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, cleanup } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { StepScopeFields } from './StepScopeFields'
import { StepScopeChip } from './StepScopeChip'
import type { StepScope } from '@/lib/step-scope'

afterEach(cleanup)

const scope = (s: Partial<StepScope>): StepScope => ({ exclude_types: [], approve_types: [], lock_types: [], confirmed: 'skip', ...s })
const box = (id: string) => screen.getByTestId(`step-scope-${id}`) as HTMLInputElement

function setup(value: StepScope, stepType = 'hybrid') {
  const onChange = vi.fn()
  render(<StepScopeFields value={value} onChange={onChange} stepType={stepType} />)
  return onChange
}

describe('StepScopeFields', () => {
  it('greys out In scope on a human step, empty, and says why', async () => {
    const user = userEvent.setup()
    setup(scope({}), 'hybrid')
    expect(box('scope-mt')).toBeEnabled()
    expect(box('scope-mt')).toBeChecked()
    cleanup()
    const onChange = setup(scope({}), 'human')
    expect(screen.getByRole('columnheader', { name: 'In scope' })).toBeInTheDocument()
    for (const t of ['mt', 'fuzzy_tm', 'exact_tm', 'ice', 'file_import', 'human']) {
      expect(box(`scope-${t}`)).toBeDisabled()
      expect(box(`scope-${t}`)).not.toBeChecked()
    }
    await user.hover(box('scope-mt').parentElement!)
    expect(await screen.findByText('Only for steps that run AI.')).toBeInTheDocument()
    await user.click(box('scope-mt'))
    expect(onChange).not.toHaveBeenCalled()
    expect(screen.getByRole('columnheader', { name: 'Approve' })).toBeInTheDocument()
    expect(screen.getByRole('columnheader', { name: 'Lock' })).toBeInTheDocument()
  })

  it('names each type for people, never by its id', () => {
    setup(scope({}))
    const rowNames = screen.getAllByRole('rowheader').map(c => c.textContent)
    expect(rowNames).toEqual(['MT', 'Fuzzy TM', '100% TM', 'ICE (101%)', 'File import', 'Human'])
  })

  it('marks the labels that have a tooltip', async () => {
    const user = userEvent.setup()
    setup(scope({}))
    const ice = screen.getByRole('rowheader', { name: 'ICE (101%)' }).querySelector('span')!
    expect(ice.className).toContain('decoration-dotted')
    await user.hover(ice)
    expect(await screen.findByText('Exact match in the same context.')).toBeInTheDocument()
  })

  it('keeps the last type in scope ticked, and says why', async () => {
    const user = userEvent.setup()
    const onChange = setup(scope({ exclude_types: ['mt', 'exact_tm', 'ice', 'file_import', 'human'] }))
    expect(box('scope-fuzzy_tm')).toBeChecked()
    expect(box('scope-fuzzy_tm')).toBeDisabled()
    expect(box('scope-mt')).toBeEnabled()
    await user.hover(box('scope-fuzzy_tm').parentElement!)
    expect(await screen.findByText('At least one type must stay in scope.')).toBeInTheDocument()
    await user.click(box('scope-fuzzy_tm'))
    expect(onChange).not.toHaveBeenCalled()
  })

  it('reports the whole new scope on each toggle', async () => {
    const user = userEvent.setup()
    const onChange = setup(scope({ exclude_types: ['ice'], approve_types: ['exact_tm'] }))
    await user.click(box('scope-mt'))
    expect(onChange).toHaveBeenLastCalledWith(scope({ exclude_types: ['mt', 'ice'], approve_types: ['exact_tm'] }))
    await user.click(box('scope-ice'))
    expect(onChange).toHaveBeenLastCalledWith(scope({ approve_types: ['exact_tm'] }))
    await user.click(box('approve-ice'))
    expect(onChange).toHaveBeenLastCalledWith(scope({ exclude_types: ['ice'], approve_types: ['exact_tm', 'ice'] }))
    await user.click(box('approve-exact_tm'))
    expect(onChange).toHaveBeenLastCalledWith(scope({ exclude_types: ['ice'] }))
    await user.click(box('lock-human'))
    expect(onChange).toHaveBeenLastCalledWith(scope({ exclude_types: ['ice'], approve_types: ['exact_tm'], lock_types: ['human'] }))
  })
})

describe('StepScopeChip', () => {
  it('shows the summary, with the sentences on hover', async () => {
    const user = userEvent.setup()
    render(<StepScopeChip scope={{ approve_types: ['ice'] }} stepType="human" data-testid="chip" />)
    expect(screen.getByTestId('chip')).toHaveTextContent('Approve ICE')
    await user.hover(screen.getByTestId('chip'))
    expect(await screen.findByText('Approved at start: ICE (101%).')).toBeInTheDocument()
  })

  it('renders nothing for a human step with nothing approved or locked, or for Pre-translation', () => {
    const { container } = render(<StepScopeChip scope={{}} stepType="human" />)
    expect(container).toBeEmptyDOMElement()
    cleanup()
    const pre = render(<StepScopeChip scope={{ approve_types: ['ice'] }} stepType="pretranslate" />)
    expect(pre.container).toBeEmptyDOMElement()
  })
})
