// "Show steps for" / "Edit steps for": buttons for a few target languages, a
// searchable picker for many.
import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, cleanup, fireEvent, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StepLanguageSwitch } from './StepLanguageSwitch'

vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

afterEach(cleanup)

const SIX = ['de', 'fr', 'es', 'it', 'ja', 'ko']
const SEVEN = [...SIX, 'pt-br']

function setup(targetLanguages: string[], value: string | null = null) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  qc.setQueryData(['languages'], [
    { code: 'fr', name: 'French' },
    { code: 'pt-br', name: 'Portuguese (Brazil)' },
  ])
  const onChange = vi.fn()
  render(
    <QueryClientProvider client={qc}>
      <StepLanguageSwitch targetLanguages={targetLanguages} value={value} onChange={onChange} />
    </QueryClientProvider>,
  )
  return { onChange }
}

describe('StepLanguageSwitch', () => {
  it('shows a button per language up to six languages', () => {
    setup(SIX)
    const group = screen.getByRole('radiogroup', { name: 'Show steps for' })
    expect(within(group).getAllByRole('radio')).toHaveLength(7)
    expect(screen.queryByRole('combobox')).toBeNull()
  })

  it('shows one searchable picker from seven languages, All steps first', () => {
    setup(SEVEN)
    expect(screen.queryByRole('radiogroup')).toBeNull()
    const picker = screen.getByTestId('workflow-language-view') as HTMLSelectElement
    expect(picker.tagName).toBe('SELECT')
    expect(picker.value).toBe('all')
    const options = Array.from(picker.options).filter(o => o.value !== '')
    expect(options.map(o => o.value)).toEqual(['all', ...SEVEN])
    expect(options[0].textContent).toBe('All steps')
    // A language reads by its name, with its code as the chip; a code the
    // language list does not name reads as the code.
    const fr = options.find(o => o.value === 'fr')!
    expect(fr.textContent).toBe('French')
    expect(fr.dataset.chip).toBe('FR')
    expect(options.find(o => o.value === 'pt-br')!.textContent).toBe('Portuguese (Brazil)')
    expect(options.find(o => o.value === 'ja')!.textContent).toBe('ja')
  })

  it('the picker hands back the language, and null for All steps', () => {
    const { onChange } = setup(SEVEN, 'fr')
    const picker = screen.getByTestId('workflow-language-view') as HTMLSelectElement
    expect(picker.value).toBe('fr')
    fireEvent.change(picker, { target: { value: 'pt-br' } })
    expect(onChange).toHaveBeenLastCalledWith('pt-br')
    fireEvent.change(picker, { target: { value: 'all' } })
    expect(onChange).toHaveBeenLastCalledWith(null)
  })
})
