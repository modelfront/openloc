import { describe, it, expect, vi } from 'vitest'
import type { ReactNode, ComponentProps } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { CreatedByFilterChip } from './CreatedByFilterChip'
import type { CreatorRef } from '../../lib/creators'

// The popover mechanics (base-ui portal + open state) aren't what this tests,
// and jsdom portals make them noisy — render the content inline so the
// assertions are about the option set and the chip's label resolution.
vi.mock('@/components/ui/popover', () => ({
  Popover: ({ children }: { children?: ReactNode }) => <div>{children}</div>,
  PopoverTrigger: ({ children, ...rest }: ComponentProps<'button'>) => <button type="button" {...rest}>{children}</button>,
  PopoverContent: ({ children }: { children?: ReactNode }) => <div>{children}</div>,
}))

const ME = 1
const CREATORS: CreatorRef[] = [
  { id: ME, name: 'Me Myself' },
  { id: 2, name: 'Ana Ruiz' },
  { id: 3, name: 'nameless@test.com' },
]

function renderChip(props: Partial<Parameters<typeof CreatedByFilterChip>[0]> = {}) {
  const onChange = props.onChange ?? vi.fn()
  render(
    <CreatedByFilterChip
      value={null}
      myUserId={ME}
      options={CREATORS}
      {...props}
      onChange={onChange}
    />,
  )
  return { onChange }
}

describe('CreatedByFilterChip', () => {
  it('draws no icon on All and Me, and a person icon on each other creator', () => {
    renderChip()
    expect(screen.getByRole('button', { name: 'All' }).querySelector('svg')).toBeNull()
    expect(screen.getByRole('button', { name: 'Me' }).querySelector('svg')).toBeNull()
    expect(screen.getByRole('button', { name: 'Ana Ruiz' }).querySelector('svg.lucide-user')).not.toBeNull()
  })

  it('offers All, Me and each other creator (never the current user twice)', () => {
    renderChip()

    expect(screen.getByRole('button', { name: 'All' })).toBeInTheDocument()
    // The idle chip names the no-filter option the same way.
    expect(screen.getByTestId('filter-created-by')).toHaveTextContent('Created by:All')
    expect(screen.getByText('Me')).toBeInTheDocument()
    // The current user is covered by "Me" — their name isn't repeated.
    expect(screen.queryByText('Me Myself')).toBeNull()
    expect(screen.getByText('Ana Ruiz')).toBeInTheDocument()
    // A creator with no display name arrives pre-resolved to their email.
    expect(screen.getByText('nameless@test.com')).toBeInTheDocument()
  })

  // The whole point of taking options from creators rather than org members:
  // an option that can only ever return an empty list is noise. Pins that
  // members who created nothing are not offered.
  it('offers nobody who is absent from the creator list', () => {
    renderChip({ options: [{ id: 2, name: 'Ana Ruiz' }] })

    expect(screen.getByText('Ana Ruiz')).toBeInTheDocument()
    expect(screen.queryByText('Ivy Inhouse')).toBeNull()
    expect(screen.queryByText('nameless@test.com')).toBeNull()
  })

  it('hides "Me" when the current user has created nothing here', () => {
    renderChip({ options: [{ id: 2, name: 'Ana Ruiz' }] })

    expect(screen.queryByText('Me')).toBeNull()
    expect(screen.getByRole('button', { name: 'All' })).toBeInTheDocument()
  })

  it('offers only All when nothing in the list has a creator', () => {
    renderChip({ options: [] })

    expect(screen.getByRole('button', { name: 'All' })).toBeInTheDocument()
    expect(screen.queryByText('Me')).toBeNull()
  })

  it('reports the picked creator id, and null for All', async () => {
    const { onChange } = renderChip()

    await userEvent.click(screen.getByText('Ana Ruiz'))
    expect(onChange).toHaveBeenCalledWith(2)

    await userEvent.click(screen.getByText('Me'))
    expect(onChange).toHaveBeenLastCalledWith(ME)

    await userEvent.click(screen.getByRole('button', { name: 'All' }))
    expect(onChange).toHaveBeenLastCalledWith(null)
  })

  it('labels the active value as "Me" for the current user', () => {
    renderChip({ value: ME })
    expect(screen.getByTestId('filter-created-by')).toHaveTextContent('Me')
  })

  it('labels the active value with the creator name', () => {
    renderChip({ value: 2 })
    expect(screen.getByTestId('filter-created-by')).toHaveTextContent('Ana Ruiz')
  })

  // Covers both a hand-typed URL and the window before the option source
  // loads. Reading "All" while a filter is active would be a lie.
  it('falls back to #id when the filtered creator is not in the options', () => {
    renderChip({ value: 99, options: [] })
    expect(screen.getByTestId('filter-created-by')).toHaveTextContent('#99')
  })

  it('offers the groups after Me, labels the chip with the picked group, and reports a pick', async () => {
    const onGroupChange = vi.fn()
    renderChip({
      groups: [{ key: 'team', label: 'Team', icon: null }, { key: 'customers', label: 'Customers', icon: null }],
      group: 'customers',
      onGroupChange,
    })

    expect(screen.getByTestId('filter-created-by')).toHaveTextContent('Customers')
    const texts = screen.getAllByRole('button').map(b => b.textContent)
    expect(texts.indexOf('Team')).toBeGreaterThan(texts.indexOf('Me'))
    expect(texts.indexOf('Ana Ruiz')).toBeGreaterThan(texts.indexOf('Customers'))
    // All is not shown as picked while a group is.
    expect(screen.getByRole('button', { name: 'All' }).closest('button')).not.toHaveClass('bg-primary/10')

    await userEvent.click(screen.getByTestId('filter-created-by-team'))
    expect(onGroupChange).toHaveBeenCalledWith('team')
  })
  // The people come from the server's search, so they show as sent; the fixed
  // options are filtered here, like the options of every other filter chip.
  it('narrows the fixed options to the typed text and keeps the people the server matched', async () => {
    const onSearchChange = vi.fn()
    renderChip({
      groups: [{ key: 'team', label: 'Team', icon: null }, { key: 'customers', label: 'Customers', icon: null }],
      onGroupChange: vi.fn(),
      onSearchChange,
      options: [{ id: ME, name: 'Me Myself' }, { id: 2, name: 'Rita Requester' }],
    })

    await userEvent.type(screen.getByTestId('filter-created-by-search'), 'rita')
    expect(onSearchChange).toHaveBeenLastCalledWith('rita')
    expect(screen.queryByRole('button', { name: 'All' })).toBeNull()
    expect(screen.queryByText('Me')).toBeNull()
    expect(screen.queryByText('Team')).toBeNull()
    expect(screen.queryByText('Customers')).toBeNull()
    expect(screen.getByText('Rita Requester')).toBeInTheDocument()

    await userEvent.clear(screen.getByTestId('filter-created-by-search'))
    await userEvent.type(screen.getByTestId('filter-created-by-search'), 'cust')
    expect(screen.getByText('Customers')).toBeInTheDocument()
    expect(screen.queryByText('Team')).toBeNull()
  })

  it('finds "Me" by the current user\'s own name', async () => {
    renderChip({ onSearchChange: vi.fn(), options: [{ id: ME, name: 'Me Myself' }] })
    await userEvent.type(screen.getByTestId('filter-created-by-search'), 'myself')
    expect(screen.getByText('Me')).toBeInTheDocument()
    expect(screen.queryByText('No matches')).toBeNull()
  })

  it('finds "Me" by the current user\'s own email', async () => {
    renderChip({ onSearchChange: vi.fn(), myEmail: 'me@test.com', options: [{ id: ME, name: 'Me Myself' }] })
    await userEvent.type(screen.getByTestId('filter-created-by-search'), 'me@test')
    expect(screen.getByText('Me')).toBeInTheDocument()
    expect(screen.queryByText('No matches')).toBeNull()
  })
})
