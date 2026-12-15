import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { CheckboxList } from './checkbox-list'

const items = [{ key: 'a', label: 'Alpha' }, { key: 'b', label: 'Beta' }]

describe('CheckboxList', () => {
  it('shows the count and toggles one row into a new selection', async () => {
    const onChange = vi.fn()
    const user = userEvent.setup()
    render(<CheckboxList label="Items" items={items} selected={new Set(['a'])} onChange={onChange} data-testid="list" />)
    expect(screen.getByText('Items (1 selected)')).toBeInTheDocument()
    await user.click(screen.getByText('Beta'))
    expect(onChange).toHaveBeenCalledWith(new Set(['a', 'b']))
  })

  it('Select all picks every item, Clear none', async () => {
    const onChange = vi.fn()
    const user = userEvent.setup()
    render(<CheckboxList label="Items" items={items} selected={new Set(['a'])} onChange={onChange} data-testid="list" />)
    await user.click(screen.getByTestId('list-select-all'))
    expect(onChange).toHaveBeenLastCalledWith(new Set(['a', 'b']))
    await user.click(screen.getByTestId('list-clear'))
    expect(onChange).toHaveBeenLastCalledWith(new Set())
  })

  it('shows the placeholder instead of an empty list', () => {
    render(<CheckboxList label="Items" items={[]} selected={new Set<string>()} onChange={vi.fn()} placeholder="Loading…" />)
    expect(screen.getByText('Loading…')).toBeInTheDocument()
  })
})
