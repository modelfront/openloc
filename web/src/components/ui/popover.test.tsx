import { useRef } from 'react'
import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from './popover'
import { Button } from './button'

// Pins the `size` variant's class shape the way chip.test.tsx pins Chip sizes:
// the three compact call sites (QA dot, regex help, sidebar customizer) no
// longer carry padding / text-size / title-weight classes of their own, so a
// regression here would go unnoticed by their aria-only tests.
async function openPopover(size?: 'default' | 'compact') {
  render(
    <Popover>
      <PopoverTrigger render={<Button>Open</Button>} />
      <PopoverContent size={size} data-testid="popup">
        <PopoverTitle>Title</PopoverTitle>
      </PopoverContent>
    </Popover>,
  )
  await userEvent.click(screen.getByRole('button', { name: 'Open' }))
  return screen.findByRole('dialog')
}

describe('PopoverContent size', () => {
  it('default: 14px body, default padding, medium title', async () => {
    const dialog = await openPopover()
    expect(dialog.dataset.size).toBe('default')
    expect(dialog.className).toContain('text-sm')
    expect(dialog.className).toContain('p-2.5')
    expect(dialog.className).not.toContain('text-xs')
    // The title's weight follows data-size on the popup, so it needs no class of its own.
    expect(dialog.className).not.toContain('font-semibold')
  })

  it('compact: 12px body, tighter padding, title switches to semibold via data-size', async () => {
    const dialog = await openPopover('compact')
    expect(dialog.dataset.size).toBe('compact')
    for (const cls of ['gap-2', 'px-3', 'py-2.5', 'text-xs']) expect(dialog.className).toContain(cls)
    expect(dialog.className).not.toContain('text-sm')
    const title = screen.getByText('Title')
    expect(title.className).toContain('in-data-[size=compact]:font-semibold')
  })
})

// Focus moves into an opening popover without scrolling: the popup can still
// sit at its first, unplaced position, and a scrolling focus moves the page
// under the pointer.
describe('PopoverContent focus on open', () => {
  afterEach(() => vi.restoreAllMocks())

  function spyFocus() {
    const calls: { el: HTMLElement; options?: FocusOptions }[] = []
    const focus = HTMLElement.prototype.focus
    vi.spyOn(HTMLElement.prototype, 'focus').mockImplementation(function (this: HTMLElement, options?: FocusOptions) {
      calls.push({ el: this, options })
      focus.call(this, options)
    })
    return calls
  }

  it('focuses the first field, without scrolling', async () => {
    render(
      <Popover>
        <PopoverTrigger render={<Button>Open</Button>} />
        <PopoverContent>
          <input aria-label="Search" />
          <button>Apply</button>
        </PopoverContent>
      </Popover>,
    )
    const calls = spyFocus()
    await userEvent.click(screen.getByRole('button', { name: 'Open' }))
    const search = await screen.findByRole('textbox', { name: 'Search' })
    await vi.waitFor(() => expect(search).toHaveFocus())
    const intoPopup = calls.filter(c => c.el === search)
    expect(intoPopup.length).toBeGreaterThan(0)
    for (const c of intoPopup) expect(c.options).toEqual({ preventScroll: true })
  })

  it('focuses the element the caller names, without scrolling', async () => {
    function Named() {
      const ref = useRef<HTMLButtonElement>(null)
      return (
        <Popover>
          <PopoverTrigger render={<Button>Open</Button>} />
          <PopoverContent initialFocus={ref}>
            <input aria-label="Search" />
            <button ref={ref}>Apply</button>
          </PopoverContent>
        </Popover>
      )
    }
    render(<Named />)
    const calls = spyFocus()
    await userEvent.click(screen.getByRole('button', { name: 'Open' }))
    const apply = await screen.findByRole('button', { name: 'Apply' })
    await vi.waitFor(() => expect(apply).toHaveFocus())
    for (const c of calls.filter(c => c.el === apply)) expect(c.options).toEqual({ preventScroll: true })
  })
})
