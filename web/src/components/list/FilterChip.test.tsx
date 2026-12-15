// FilterOptions — the option list inside a filter popover. Search is on by
// default and matches an option's text, or its `keywords` when the option is
// not plain text; a short fixed list turns it off. FilterOptionGroup heads a
// run of options until a search is typed. FilterChip names a filter's own
// default in its idle frame.

import { describe, it, expect } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { FilterChip, FilterOption, FilterOptionGroup, FilterOptions } from './FilterChip'

const noop = () => {}

const LANGUAGES = [{ code: 'FR', name: 'French' }, { code: 'DE', name: 'German' }]

// Shaped like a real filter's `render`: one fragment holding "All" and a mapped
// array, so the search has to look through both.
function renderList(searchable?: boolean) {
  render(
    <FilterOptions testId="list-search" searchable={searchable}>
      <>
        <FilterOption selected onClick={noop}>All</FilterOption>
        {/* Not plain text: matched on its keywords. */}
        {LANGUAGES.map(l => (
          <FilterOption key={l.code} selected={false} onClick={noop} keywords={`${l.code} ${l.name}`}>
            <span>{l.code}</span> — {l.name}
          </FilterOption>
        ))}
        <FilterOption selected={false} onClick={noop}>Ana Ruiz</FilterOption>
      </>
    </FilterOptions>,
  )
}

// The option rows: every button but the search box's own clear button.
const options = () => screen.queryAllByRole('button').filter(b => !b.closest('[data-slot=input]'))
const shown = () => options().map(b => b.textContent)
// "No matches" must show only when nothing matched: it is worked out apart
// from the rows hiding themselves.
const expectMatches = (rows: string[]) => {
  expect(shown()).toEqual(rows)
  expect(screen.queryByText('No matches')).not.toBeInTheDocument()
}

describe('FilterOptions', () => {
  it('shows a search box by default and narrows the options as you type', () => {
    renderList()
    const box = screen.getByTestId('list-search')
    expect(shown()).toEqual(['All', 'FR — French', 'DE — German', 'Ana Ruiz'])

    fireEvent.change(box, { target: { value: 'GERM' } })
    expectMatches(['DE — German'])

    // Matches a code too, through the keywords.
    fireEvent.change(box, { target: { value: 'fr' } })
    expectMatches(['FR — French'])

    fireEvent.change(box, { target: { value: 'ana' } })
    expectMatches(['Ana Ruiz'])
  })

  it('says so when nothing matches, and shows every option again once cleared', () => {
    renderList()
    const box = screen.getByTestId('list-search')
    fireEvent.change(box, { target: { value: 'zzz' } })
    expect(options()).toHaveLength(0)
    expect(screen.getByText('No matches')).toBeInTheDocument()

    fireEvent.change(box, { target: { value: '' } })
    expect(shown()).toHaveLength(4)
    expect(screen.queryByText('No matches')).not.toBeInTheDocument()
  })

  it('has no search box for a short fixed list', () => {
    renderList(false)
    expect(screen.queryByTestId('list-search')).not.toBeInTheDocument()
    expect(shown()).toHaveLength(4)
  })
})

describe('FilterOptionGroup', () => {
  function renderGroups() {
    render(
      <FilterOptions testId="list-search">
        <FilterOption selected onClick={noop}>All</FilterOption>
        <FilterOptionGroup label="Organizations">
          <FilterOption selected={false} onClick={noop}>Acme</FilterOption>
        </FilterOptionGroup>
        <FilterOptionGroup label="People">
          <FilterOption selected={false} onClick={noop} keywords="Rita Acme">Rita</FilterOption>
        </FilterOptionGroup>
        <FilterOptionGroup>
          <FilterOption selected={false} onClick={noop}>Globex</FilterOption>
        </FilterOptionGroup>
      </FilterOptions>,
    )
  }

  it('heads each run of options, or draws a line above an unnamed one', () => {
    renderGroups()
    expect(screen.getAllByRole('group').map(g => g.getAttribute('aria-label'))).toEqual(['Organizations', 'People'])
    expect(screen.getByRole('group', { name: 'People' })).toHaveTextContent('Rita')
    expect(screen.getAllByRole('separator')).toHaveLength(1)
  })

  it('shows only the matching options while a search is typed, and finds them inside groups', () => {
    renderGroups()
    fireEvent.change(screen.getByTestId('list-search'), { target: { value: 'acme' } })
    expectMatches(['Acme', 'Rita'])
    expect(screen.queryByRole('group')).not.toBeInTheDocument()
    expect(screen.queryByRole('separator')).not.toBeInTheDocument()

    // Nothing in any group matches: "No matches" looks inside the groups too.
    fireEvent.change(screen.getByTestId('list-search'), { target: { value: 'zzz' } })
    expect(screen.getByText('No matches')).toBeInTheDocument()
  })
})

describe('FilterChip', () => {
  // The frame is on the trigger, or on the span around a removable chip.
  const frame = (testId: string) => {
    const trigger = screen.getByTestId(testId)
    return trigger.parentElement!.tagName === 'SPAN' ? trigger.parentElement! : trigger
  }
  const isActive = (el: HTMLElement) => el.className.includes('border-primary')

  it('says All while no value is set, or the default the filter names, in the idle frame', () => {
    render(
      <>
        <FilterChip label="Kind" value={null} testId="kind" render={() => null} />
        <FilterChip label="Status" value={null} defaultLabel="Active" testId="status" render={() => null} />
        <FilterChip label="Area" value={null} defaultLabel="Active" testId="area" onRemove={noop} render={() => null} />
      </>,
    )
    expect(screen.getByTestId('kind')).toHaveTextContent('Kind:All')
    expect(screen.getByTestId('status')).toHaveTextContent('Status:Active')
    expect(screen.getByTestId('area')).toHaveTextContent('Area:Active')
    for (const id of ['kind', 'status', 'area']) expect(isActive(frame(id))).toBe(false)
  })

  it('shows a set value in the active frame, removable or not', () => {
    render(
      <>
        <FilterChip label="Status" value="Closed" defaultLabel="Active" testId="status" render={() => null} />
        <FilterChip label="Area" value="Editor" testId="area" onRemove={noop} render={() => null} />
      </>,
    )
    expect(screen.getByTestId('status')).toHaveTextContent('Status:Closed')
    expect(isActive(frame('status'))).toBe(true)
    expect(isActive(frame('area'))).toBe(true)
  })
})
