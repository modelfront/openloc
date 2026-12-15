import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ANY_OPTION, MultiCombobox, nextAnyValues } from './combobox'

const options = [
  { value: '1', label: 'Translation' },
  { value: '2', label: 'Review' },
]

describe('nextAnyValues', () => {
  it('picking Any clears the values', () => {
    expect(nextAnyValues(['1', '2'], ['1', '2', ANY_OPTION])).toEqual([])
  })
  it('picking a value clears Any', () => {
    expect(nextAnyValues([ANY_OPTION], [ANY_OPTION, '1'])).toEqual(['1'])
  })
  it('adds and removes values', () => {
    expect(nextAnyValues(['1'], ['1', '2'])).toEqual(['1', '2'])
    expect(nextAnyValues(['1', '2'], ['2'])).toEqual(['2'])
  })
  it('removing the last value leaves Any', () => {
    expect(nextAnyValues(['1'], [])).toEqual([])
  })
  it('removing Any while it shows keeps Any', () => {
    expect(nextAnyValues([ANY_OPTION], [])).toEqual([])
  })
})

describe('MultiCombobox with anyLabel', () => {
  it('shows the Any option for an empty value and never stores it', () => {
    const onChange = vi.fn()
    render(<MultiCombobox value={[]} onChange={onChange} options={options} anyLabel="Any step" aria-label="Steps" />)
    expect(screen.getByRole('button', { name: 'Steps' })).toHaveTextContent('Any step')
    expect(onChange).not.toHaveBeenCalled()
  })
  it('shows the picks, not Any, once something is picked', () => {
    render(<MultiCombobox value={['2']} onChange={() => {}} options={options} anyLabel="Any step" aria-label="Steps" />)
    const field = screen.getByRole('button', { name: 'Steps' })
    expect(field).toHaveTextContent('Review')
    expect(field).not.toHaveTextContent('Any step')
  })
  it('picking a value from Any stores just that value; picking Any stores none', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    const { rerender } = render(<MultiCombobox value={[]} onChange={onChange} options={options} anyLabel="Any step" aria-label="Steps" />)
    await user.click(screen.getByRole('button', { name: 'Steps' }))
    await user.click(await screen.findByRole('option', { name: /Review/ }, { timeout: 3000 }))
    expect(onChange).toHaveBeenLastCalledWith(['2'])

    rerender(<MultiCombobox value={['2']} onChange={onChange} options={options} anyLabel="Any step" aria-label="Steps" />)
    await user.click(await screen.findByRole('option', { name: /Any step/ }, { timeout: 3000 }))
    expect(onChange).toHaveBeenLastCalledWith([])
  })
})
