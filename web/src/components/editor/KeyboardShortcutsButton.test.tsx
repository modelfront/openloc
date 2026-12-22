import fs from 'node:fs'
import path from 'node:path'
import { describe, it, expect, afterEach, vi } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { KeyboardShortcutsButton } from './KeyboardShortcutsButton'

afterEach(cleanup)

async function openPopup() {
  render(<KeyboardShortcutsButton />)
  await userEvent.setup().click(screen.getByRole('button', { name: 'Keyboard shortcuts' }))
  return screen.findByTestId('keyboard-shortcuts-list')
}

// The popup's group titles are the section headings of the Keyboard shortcuts
// help page, in the same order; the page's closing Notes section is not a group.
const HELP_PAGE = path.resolve(__dirname, '../../../../internal/productdocs/content/reference/keyboard-shortcuts.md')
const GROUPS = fs.readFileSync(HELP_PAGE, 'utf8')
  .split('\n')
  .filter(line => line.startsWith('## '))
  .map(line => line.slice(3).trim())
  .filter(title => title !== 'Notes')

describe('KeyboardShortcutsButton', () => {
  it('lists the shortcuts under titled groups, in order', async () => {
    const list = await openPopup()
    const titles = within(list).getAllByRole('heading').map(h => h.textContent)
    expect(GROUPS).toHaveLength(9)
    expect(titles).toEqual(GROUPS)
  })

  it('puts each shortcut under its group', async () => {
    const list = await openPopup()
    const group = (title: string) => within(list).getByRole('group', { name: title })

    expect(within(group('Confirm & clear')).getByText('Clear translation')).toBeInTheDocument()
    expect(within(group('Confirm & clear')).getByText('Alt+Shift+Enter')).toBeInTheDocument()
    expect(within(group('Split & join')).getByText('Alt+Shift+J')).toBeInTheDocument()
    expect(within(group('Select segments')).getByText('Shift+Click #')).toBeInTheDocument()
    expect(within(group('Move between segments')).queryByText('Clear translation')).toBeNull()
  })

  it('lists the shortcuts of the Find, Replace and Concordance fields and the panel resize handles', async () => {
    const list = await openPopup()
    const search = within(list).getByRole('group', { name: 'Search & replace' })
    expect(within(search).getByText('Enter in Find')).toBeInTheDocument()
    expect(within(search).getByText('Enter in Replace')).toBeInTheDocument()
    expect(within(search).getByText('Enter in Concordance')).toBeInTheDocument()
    const panels = within(list).getByRole('group', { name: 'Panels' })
    expect(within(panels).getByText('← / → on the sidebar edge')).toBeInTheDocument()
    expect(within(panels).getByText('↑ / ↓ on the preview edge')).toBeInTheDocument()
  })

  it('says which keys keep their meaning in other text boxes, and what has no shortcut', async () => {
    await openPopup()
    expect(screen.getByText(/In other text boxes, such as Find or a comment, Enter, Tab and the arrow keys keep their usual meaning/)).toBeInTheDocument()
    expect(screen.getByText(/No shortcut for Spell check, Run QA or Complete step/)).toBeInTheDocument()
  })

  it('shows Ctrl and Alt off a Mac', async () => {
    const list = await openPopup()
    expect(within(list).getByText('Ctrl+Alt+Enter')).toBeInTheDocument()
    expect(within(list).getByText('Alt+Shift+T')).toBeInTheDocument()
  })
})

describe('KeyboardShortcutsButton on a Mac', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.resetModules()
  })

  it('shows Mac keys, never Ctrl or Alt', async () => {
    vi.stubGlobal('navigator', { ...navigator, platform: 'MacIntel' })
    vi.resetModules()
    const { KeyboardShortcutsButton: MacButton } = await import('./KeyboardShortcutsButton')
    render(<MacButton />)
    await userEvent.setup().click(screen.getByRole('button', { name: 'Keyboard shortcuts' }))
    const list = await screen.findByTestId('keyboard-shortcuts-list')

    expect(within(list).getByText('⌘⌥Enter')).toBeInTheDocument()
    expect(within(list).getByText('⌥⇧T')).toBeInTheDocument()
    expect(within(list).getByText('⌘Click')).toBeInTheDocument()
    expect(within(list).queryAllByText(/Ctrl|Alt/)).toEqual([])
  })
})
