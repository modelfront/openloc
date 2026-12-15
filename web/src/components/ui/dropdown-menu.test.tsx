import { describe, it, expect, afterEach, vi } from 'vitest'
import { render, screen, cleanup } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from './dropdown-menu'
import { menuItem, menuText } from '@/test/menu'

afterEach(cleanup)

// Base UI marks a disabled item with data-disabled on a plain element, so a
// native :disabled style never matches it. The item itself must dim on that
// attribute and drop the pointer cursor, or it looks clickable.
describe('DropdownMenuItem', () => {
  it('looks disabled when it is disabled', async () => {
    render(
      <DropdownMenu>
        <DropdownMenuTrigger>Open</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem data-testid="on">On</DropdownMenuItem>
          <DropdownMenuItem disabled data-testid="off">Off</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>,
    )
    await userEvent.click(screen.getByText('Open'))
    const off = await menuItem('off')
    expect(off).toHaveAttribute('data-disabled')
    expect(off.className).toMatch(/\bdata-disabled:opacity-50\b/)
    expect(off.className).toMatch(/\bdata-disabled:cursor-default\b/)
    expect((await menuItem('on')).hasAttribute('data-disabled')).toBe(false)
  })
})

describe('a searchable DropdownMenu', () => {
  const menu = (searchable: boolean) => (
    <DropdownMenu searchable={searchable}>
      <DropdownMenuTrigger>Open</DropdownMenuTrigger>
      <DropdownMenuContent data-testid="people">
        <DropdownMenuItem data-testid="ada">Ada Lovelace</DropdownMenuItem>
        <DropdownMenuItem data-testid="alan">Alan Turing</DropdownMenuItem>
        <DropdownMenuItem data-testid="grace" label="Grace Hopper">
          <span>Grace Hopper</span>
          <span>Linguist</span>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )

  it('keeps only the items that match the typed text', async () => {
    render(menu(true))
    await userEvent.click(screen.getByText('Open'))
    await menuItem('ada')
    await userEvent.type(screen.getByTestId('people-search'), 'al')
    expect(await menuItem('alan')).toBeInTheDocument()
    expect(screen.queryByTestId('ada')).toBeNull()
    expect(screen.queryByTestId('grace')).toBeNull()
  })

  it('matches an item on its label, not on the rest of its row', async () => {
    render(menu(true))
    await userEvent.click(screen.getByText('Open'))
    await menuItem('grace')
    const search = screen.getByTestId('people-search')
    await userEvent.type(search, 'linguist')
    expect(await menuText('No matches')).toBeInTheDocument()
    expect(screen.queryByTestId('grace')).toBeNull()
    await userEvent.clear(search)
    await userEvent.type(search, 'hopper')
    expect(await menuItem('grace')).toBeInTheDocument()
    expect(screen.queryByText('No matches')).toBeNull()
  })

  it('Enter picks the first match', async () => {
    const onAda = vi.fn()
    const onAlan = vi.fn()
    render(
      <DropdownMenu searchable>
        <DropdownMenuTrigger>Open</DropdownMenuTrigger>
        <DropdownMenuContent data-testid="people">
          <DropdownMenuItem data-testid="ada" onClick={onAda}>Ada Lovelace</DropdownMenuItem>
          <DropdownMenuItem data-testid="alan" onClick={onAlan}>Alan Turing</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>,
    )
    await userEvent.click(screen.getByText('Open'))
    await menuItem('ada')
    await userEvent.type(screen.getByTestId('people-search'), 'al{Enter}')
    expect(onAlan).toHaveBeenCalledTimes(1)
    expect(onAda).not.toHaveBeenCalled()
  })

  it('Enter picks nothing while the first match is disabled, and the menu stays open', async () => {
    const onAlan = vi.fn()
    const onAlma = vi.fn()
    render(
      <DropdownMenu searchable>
        <DropdownMenuTrigger>Open</DropdownMenuTrigger>
        <DropdownMenuContent data-testid="people">
          <DropdownMenuItem data-testid="alan" disabled onClick={onAlan}>Alan Turing</DropdownMenuItem>
          <DropdownMenuItem data-testid="alma" onClick={onAlma}>Alma Mater</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>,
    )
    await userEvent.click(screen.getByText('Open'))
    await menuItem('alan')
    await userEvent.type(screen.getByTestId('people-search'), 'al{Enter}')
    expect(onAlan).not.toHaveBeenCalled()
    expect(onAlma).not.toHaveBeenCalled()
    expect(screen.getByTestId('alma')).toBeInTheDocument()
    // The arrow keys reach the next match, which Enter then picks.
    await userEvent.keyboard('{ArrowDown}{Enter}')
    expect(onAlma).toHaveBeenCalledTimes(1)
  })

  it('keeps its status under the search box whatever is typed, and the status is not one of the matches', async () => {
    const onAda = vi.fn()
    render(
      <DropdownMenu searchable>
        <DropdownMenuTrigger>Open</DropdownMenuTrigger>
        <DropdownMenuContent data-testid="people" status={<span data-testid="status">Could not load</span>}>
          <DropdownMenuItem data-testid="ada" onClick={onAda}>Ada Lovelace</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>,
    )
    await userEvent.click(screen.getByText('Open'))
    await menuItem('ada')
    const search = screen.getByTestId('people-search')
    await userEvent.type(search, 'zzz')
    expect(screen.queryByTestId('ada')).toBeNull()
    expect(screen.getByTestId('status')).toBeInTheDocument()
    expect(await menuText('No matches')).toBeInTheDocument()
    // "lo" is in the status text and in the name: Enter picks the name.
    await userEvent.clear(search)
    await userEvent.type(search, 'lo{Enter}')
    expect(onAda).toHaveBeenCalledTimes(1)
  })

  it('gives focus back to the search box after an action in the status', async () => {
    const onRetry = vi.fn()
    render(
      <DropdownMenu searchable>
        <DropdownMenuTrigger>Open</DropdownMenuTrigger>
        <DropdownMenuContent
          data-testid="people"
          status={<button type="button" data-testid="retry" onClick={onRetry}>Try again</button>}
        >
          <DropdownMenuItem data-testid="ada">Ada Lovelace</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>,
    )
    await userEvent.click(screen.getByText('Open'))
    await menuItem('ada')
    const search = screen.getByTestId('people-search')
    // The button stays mounted here, so nothing but the menu itself can move the focus.
    screen.getByTestId('retry').focus()
    await userEvent.keyboard('{Enter}')
    expect(onRetry).toHaveBeenCalledTimes(1)
    expect(search).toHaveFocus()
    // Typing goes on in the box with no click in between.
    await userEvent.keyboard('zzz')
    expect(search).toHaveValue('zzz')
  })

  it('says nothing about an empty list when told not to', async () => {
    render(
      <DropdownMenu searchable>
        <DropdownMenuTrigger>Open</DropdownMenuTrigger>
        <DropdownMenuContent data-testid="people" status={<span data-testid="status">Loading…</span>} empty={null} />
      </DropdownMenu>,
    )
    await userEvent.click(screen.getByText('Open'))
    expect(await menuItem('status')).toBeInTheDocument()
    expect(screen.queryByText('No matches')).toBeNull()
    await userEvent.type(screen.getByTestId('people-search'), 'zzz')
    expect(screen.getByTestId('status')).toBeInTheDocument()
    expect(screen.queryByText('No matches')).toBeNull()
  })

  it('has no search box unless asked for one', async () => {
    render(menu(false))
    await userEvent.click(screen.getByText('Open'))
    await menuItem('ada')
    expect(screen.queryByTestId('people-search')).toBeNull()
  })
})
