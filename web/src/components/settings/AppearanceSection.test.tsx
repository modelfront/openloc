import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AppearanceSection } from './AppearanceSection'
import { toast } from 'sonner'
import type { Appearance } from '../../api/appearance'
import { BUILTIN_PALETTES, DEFAULT_DARK_ID } from '../../lib/palettes'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('next-themes', () => ({ useTheme: () => ({ theme: 'dark', setTheme: vi.fn() }) }))

// save reports whether it sent the save; saveConfirmed resolves once the
// server has it. Both succeed unless a test says otherwise.
const save = vi.fn<(next: Appearance) => boolean>(() => true)
const saveConfirmed = vi.fn<(next: Appearance) => Promise<boolean>>(async () => true)
let loaded = true
let loadError: unknown = null
const reload = vi.fn()
const leaveEventTheme = vi.fn()
let appearance: Appearance
vi.mock('../../hooks/useAppearance', () => ({
  useAppearance: () => ({ appearance, save, saveConfirmed, leaveEventTheme, saving: false, loaded, loadError, reload }),
}))

// A day with no event theme on it: the section shows the theme of the day.
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 5, 15, 12))
})
afterEach(() => { vi.useRealTimers() })

beforeEach(() => {
  save.mockClear()
  save.mockImplementation(() => true)
  loaded = true
  loadError = null
  reload.mockClear()
  saveConfirmed.mockClear()
  saveConfirmed.mockImplementation(async () => true)
  vi.mocked(toast.success).mockClear()
  vi.mocked(toast.error).mockClear()
  leaveEventTheme.mockClear()
  appearance = { light_palette: 'light-default', dark_palette: 'black-true', event_palette: '', event_auto: true, event_auto_off: '', custom_palettes: [] }
})

describe('AppearanceSection', () => {
  it('names the theme and its palette in the header, with the palettes shown', () => {
    render(<AppearanceSection />)
    const section = screen.getByRole('region', { name: 'Appearance' })
    expect(within(section).getByText('Dark · True black')).toBeVisible()
    expect(within(section).getAllByText('True black').length).toBeGreaterThan(0)
  })

  it('renders the built-in palettes for both modes', () => {
    render(<AppearanceSection />)
    expect(screen.getByText('True black')).toBeInTheDocument()
    expect(screen.getByText('Graphite')).toBeInTheDocument()
    expect(screen.getByText('Dim')).toBeInTheDocument()
    expect(screen.getByText('Default light')).toBeInTheDocument()
  })

  it('lists the event themes in a lane of their own, after the light palettes', () => {
    render(<AppearanceSection />)
    const lanes = screen.getAllByRole('group').map(g => g.getAttribute('aria-label'))
    expect(lanes).toEqual(['Dark palette', 'Light palette', 'Event themes'])
    const events = screen.getByRole('group', { name: 'Event themes' })
    for (const id of ['eltiemeso', 'new-year', 'halloween']) {
      expect(within(events).getByTestId(`palette-${id}`)).toBeInTheDocument()
    }
    expect(within(screen.getByRole('group', { name: 'Dark palette' })).queryByTestId('palette-halloween')).toBeNull()
  })

  it('saves a picked event theme without touching the light and dark palettes', async () => {
    const user = userEvent.setup()
    render(<AppearanceSection />)
    await user.click(screen.getByTestId('palette-halloween'))
    expect(save).toHaveBeenCalledWith(expect.objectContaining({
      event_palette: 'halloween', light_palette: 'light-default', dark_palette: 'black-true',
    }))
  })

  it('names the event theme in the header and turns it off from its lane', async () => {
    appearance = { ...appearance, event_palette: 'new-year' }
    const user = userEvent.setup()
    render(<AppearanceSection />)
    expect(screen.getByText('Dark · New year event theme')).toBeVisible()
    await user.click(within(screen.getByRole('group', { name: 'Event themes' })).getByRole('button', { name: 'Turn off' }))
    expect(leaveEventTheme).toHaveBeenCalledOnce()
  })

  // A hidden extra: the heading is a toggle for the apricot O in the wordmark.
  it('clicking the Event themes heading turns the apricot O on and off, in this browser only', async () => {
    const user = userEvent.setup()
    render(<AppearanceSection />)
    const heading = screen.getByRole('button', { name: 'Event themes' })
    expect(heading).toHaveAttribute('aria-pressed', 'false')
    await user.click(heading)
    expect(heading).toHaveAttribute('aria-pressed', 'true')
    expect(localStorage.getItem('openloc-apricot-o')).toBe('1')
    expect(save).not.toHaveBeenCalled()
    await user.click(heading)
    expect(heading).toHaveAttribute('aria-pressed', 'false')
    expect(localStorage.getItem('openloc-apricot-o')).toBeNull()
  })

  it('while the apricot O is on, offers a Turn off with the apricot beside the event themes', async () => {
    const user = userEvent.setup()
    render(<AppearanceSection />)
    expect(screen.queryByRole('button', { name: 'Turn off the apricot in the logo' })).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Event themes' }))
    const off = screen.getByRole('button', { name: 'Turn off the apricot in the logo' })
    expect(off.querySelector('svg')).not.toBeNull()
    await user.click(off)
    expect(screen.getByRole('button', { name: 'Event themes' })).toHaveAttribute('aria-pressed', 'false')
    expect(screen.queryByRole('button', { name: 'Turn off the apricot in the logo' })).toBeNull()
    expect(save).not.toHaveBeenCalled()
  })

  it('shows each event theme\'s days and an opt-out switch that saves at once', async () => {
    const user = userEvent.setup()
    render(<AppearanceSection />)
    const events = screen.getByRole('group', { name: 'Event themes' })
    expect(within(events).getByTestId('palette-halloween')).toHaveTextContent('Oct 29 – 31')
    const auto = screen.getByRole('switch', { name: 'Turn event themes on automatically on their days' })
    expect(auto).toBeChecked()
    await user.click(auto)
    expect(save).toHaveBeenCalledWith(expect.objectContaining({ event_auto: false }))
  })

  it('choosing a mode while an event theme is on leaves the event theme', async () => {
    appearance = { ...appearance, event_palette: 'halloween' }
    const user = userEvent.setup()
    render(<AppearanceSection />)
    await user.click(screen.getByRole('radio', { name: 'Light' }))
    expect(leaveEventTheme).toHaveBeenCalledOnce()
  })

  it('choosing a mode while an event theme is on by itself, on its days, leaves it too', async () => {
    vi.setSystemTime(new Date(2026, 9, 30, 12))
    appearance = { ...appearance, event_palette: '', event_auto: true }
    const user = userEvent.setup()
    render(<AppearanceSection />)
    await user.click(screen.getByRole('radio', { name: 'Light' }))
    expect(leaveEventTheme).toHaveBeenCalledOnce()
  })

  it('choosing a mode with no event theme on leaves nothing', async () => {
    const user = userEvent.setup()
    render(<AppearanceSection />)
    await user.click(screen.getByRole('radio', { name: 'Light' }))
    expect(leaveEventTheme).not.toHaveBeenCalled()
  })

  // Palettes picked before the stored appearance loads would be saved over
  // it from the defaults: none are shown until it is there.
  it('shows no palettes while the appearance is loading', () => {
    loaded = false
    render(<AppearanceSection />)
    expect(screen.queryByRole('group', { name: 'Dark palette' })).toBeNull()
    expect(screen.queryByRole('switch')).toBeNull()
  })

  it('says the appearance failed to load, with a Retry, and shows no palettes', async () => {
    loaded = false
    loadError = new Error('failed to get appearance')
    const user = userEvent.setup()
    render(<AppearanceSection />)
    expect(screen.getByText(/Couldn't load the appearance/)).toBeVisible()
    expect(screen.queryByRole('group', { name: 'Dark palette' })).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Retry' }))
    expect(reload).toHaveBeenCalledOnce()
  })

  it('offers no Turn off while no event theme is on', () => {
    render(<AppearanceSection />)
    expect(screen.queryByRole('button', { name: 'Turn off' })).toBeNull()
  })

  it('saves the chosen palette for its mode', async () => {
    const user = userEvent.setup()
    render(<AppearanceSection />)
    await user.click(screen.getByTestId('palette-graphite'))
    expect(save).toHaveBeenCalledWith(expect.objectContaining({ dark_palette: 'graphite' }))
  })

  it('duplicates a built-in into an editable custom copy (pre-filled from the source)', async () => {
    const user = userEvent.setup()
    render(<AppearanceSection />)
    await user.click(screen.getByRole('button', { name: 'Duplicate Dim' }))
    const dialog = await screen.findByRole('dialog')
    // Pre-filled from Dim: "(copy)" name + Dim's colors.
    expect(within(dialog).getByPlaceholderText('My palette')).toHaveValue('Dim (copy)')
    await user.click(within(dialog).getByRole('button', { name: /^create$/i }))
    expect(saveConfirmed).toHaveBeenCalledWith(expect.objectContaining({
      dark_palette: expect.stringMatching(/^custom-/), // new id, not 'dim'
      custom_palettes: expect.arrayContaining([
        expect.objectContaining({
          name: 'Dim (copy)',
          mode: 'dark',
          anchors: expect.objectContaining({ bg: '#09090b', accent: '#3b82f6' }),
        }),
      ]),
    }))
  })

  // The editor closes, and says the palette was created, only once the server
  // has it: a failed save would otherwise lose the palette the user built.
  it('closes the editor and says it was created only after the server has the palette', async () => {
    let confirm: (ok: boolean) => void = () => {}
    saveConfirmed.mockImplementation(() => new Promise<boolean>(r => { confirm = r }))
    const user = userEvent.setup()
    render(<AppearanceSection />)
    await user.click(screen.getByRole('button', { name: 'Duplicate Dim' }))
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: /^create$/i }))
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(toast.success).not.toHaveBeenCalled()
    await act(async () => { confirm(true) })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(toast.success).toHaveBeenCalledWith('Palette created')
  })

  // Each Create makes a new palette id: a second click while the first save
  // is on its way would add a second copy of the palette.
  it('sends one palette when Create is clicked again while the save is on its way', async () => {
    let confirm: (ok: boolean) => void = () => {}
    saveConfirmed.mockImplementation(() => new Promise<boolean>(r => { confirm = r }))
    const user = userEvent.setup()
    render(<AppearanceSection />)
    await user.click(screen.getByRole('button', { name: 'Duplicate Dim' }))
    const dialog = await screen.findByRole('dialog')
    const create = within(dialog).getByRole('button', { name: /^create$/i })
    await user.click(create)
    expect(create).toBeDisabled()
    await user.click(create)
    expect(saveConfirmed).toHaveBeenCalledOnce()
    // Nor can the editor close while the save runs: a failed save keeps the palette.
    expect(within(dialog).getByRole('button', { name: /^cancel$/i })).toBeDisabled()
    await user.keyboard('{Escape}')
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    await act(async () => { confirm(true) })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  // The save failed, or the appearance did not load so nothing was sent: the
  // palette stays in the open editor, with no message saying it was created.
  it('keeps the editor open and says nothing was created when the save did not go through', async () => {
    saveConfirmed.mockImplementation(async () => false)
    const user = userEvent.setup()
    render(<AppearanceSection />)
    await user.click(screen.getByRole('button', { name: 'Duplicate Dim' }))
    const create = within(await screen.findByRole('dialog')).getByRole('button', { name: /^create$/i })
    await user.click(create)
    await waitFor(() => expect(saveConfirmed).toHaveBeenCalled())
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(toast.success).not.toHaveBeenCalled()
    // Create works again, so the user can retry.
    await waitFor(() => expect(create).toBeEnabled())
    await user.click(create)
    expect(saveConfirmed).toHaveBeenCalledTimes(2)
  })

  describe('deleting a custom palette', () => {
    const mine = { id: 'custom-mine', name: 'Mine', mode: 'dark' as const, anchors: BUILTIN_PALETTES.find(p => p.id === 'dim')!.anchors }

    it('saves the list without it, falls back to the default when it was on, and says so once saved', async () => {
      appearance = { ...appearance, dark_palette: 'custom-mine', custom_palettes: [mine] }
      const user = userEvent.setup()
      render(<AppearanceSection />)
      await user.click(screen.getByRole('button', { name: 'Delete Mine' }))
      expect(saveConfirmed).toHaveBeenCalledWith(expect.objectContaining({ custom_palettes: [], dark_palette: DEFAULT_DARK_ID }))
      await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Palette deleted'))
    })

    it('says nothing was deleted when the save did not go through', async () => {
      appearance = { ...appearance, custom_palettes: [mine] }
      saveConfirmed.mockImplementation(async () => false)
      const user = userEvent.setup()
      render(<AppearanceSection />)
      await user.click(screen.getByRole('button', { name: 'Delete Mine' }))
      await waitFor(() => expect(saveConfirmed).toHaveBeenCalled())
      expect(toast.success).not.toHaveBeenCalled()
    })
  })

  it('creates a custom palette via the editor and makes it active', async () => {
    const user = userEvent.setup()
    render(<AppearanceSection />)
    // First "New palette" button belongs to the Dark group (rendered first).
    await user.click(screen.getAllByText('New palette')[0])
    const dialog = await screen.findByRole('dialog')
    await user.type(within(dialog).getByPlaceholderText('My palette'), 'Midnight')
    await user.click(within(dialog).getByRole('button', { name: /^create$/i }))
    expect(saveConfirmed).toHaveBeenCalledWith(expect.objectContaining({
      dark_palette: expect.stringMatching(/^custom-/),
      custom_palettes: expect.arrayContaining([
        expect.objectContaining({ name: 'Midnight', mode: 'dark' }),
      ]),
    }))
  })
})
