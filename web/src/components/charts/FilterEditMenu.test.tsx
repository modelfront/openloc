// The edit menu lists the controls a bar can offer, plus any still on the bar
// that it can no longer offer (a deleted label), so those can be unticked.
import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { FilterEditMenu } from './FilterEditMenu'

describe('FilterEditMenu', () => {
  it('lists an active control that is no longer available, so it can be removed', async () => {
    const user = userEvent.setup()
    const onRemove = vi.fn()
    render(
      <FilterEditMenu
        label="dashboard"
        onRename={vi.fn()}
        available={['date_range']}
        active={['date_range', 'label:9']}
        values={{}}
        onAdd={vi.fn()}
        onRemove={onRemove}
        testId="dash-edit"
        freezes={false}
      />,
    )
    await user.click(screen.getByTestId('dash-edit'))
    const stale = await screen.findByTestId('dash-edit-filter-label-9')
    expect(stale).toHaveTextContent('Label')
    await user.click(stale)
    expect(onRemove).toHaveBeenCalledWith('label:9', '')
  })
})
