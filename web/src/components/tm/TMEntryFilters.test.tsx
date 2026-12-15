import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { TMEntryFilters } from './TMEntryFilters'
import type { TMEntrySearch } from '@/hooks/useTMEntrySearch'

const search = {
  text: '', setText: () => {}, debouncedText: '', draftInvalid: false, invalid: false,
  options: { searchSource: true, searchTarget: true, caseSensitive: false, useRegex: false, exactMatch: false },
  setOptions: () => {},
} as unknown as TMEntrySearch

function renderFilters(selectedEditor: string, onSelectEditor = vi.fn()) {
  render(
    <TMEntryFilters
      selectedPair="all" onSelectPair={() => {}} onStatusChange={() => {}} search={search} serverSearchError={null}
      editors={['Ana <ana@test.com>', 'Ben <ben@test.com>']}
      selectedEditor={selectedEditor} onSelectEditor={onSelectEditor}
    />,
  )
  return onSelectEditor
}

describe('TMEntryFilters editor filter', () => {
  it('picks a last editor from the TM editors', async () => {
    const user = userEvent.setup()
    const onSelect = renderFilters('')
    expect(screen.getByTestId('tm-editor-filter')).toHaveTextContent('Edited by')
    await user.click(screen.getByTestId('tm-editor-filter'))
    await user.click(screen.getByTestId('tm-editor-filter-option-Ben <ben@test.com>'))
    expect(onSelect).toHaveBeenCalledWith('Ben <ben@test.com>')
  })

  it('names the picked editor in the field', () => {
    renderFilters('Ana <ana@test.com>')
    expect(screen.getByTestId('tm-editor-filter')).toHaveTextContent('Ana <ana@test.com>')
  })
})
