// West of UTC, so the end of a hold shows in the viewer's zone, not in UTC.
process.env.TZ = 'America/Los_Angeles'

import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { VendorStatus } from '../../api'
import { VendorStatusSection, useVendorStatusDraft, type StatusScope } from './VendorStatusSection'
import { formatDateTime } from '@/lib/datetime-format'
import { chipTextClass } from '@/components/ui/chip'
import { format } from 'date-fns'
import { PICKER_FLOW_TIMEOUT, clickDay, clickDone, openPicker, typeTime } from '@/test/deadline-picker'

/** A day a month ahead, in the viewer's zone, as the calendar names it. */
const DAY = format(new Date(Date.now() + 30 * 86_400_000), 'yyyy-MM-dd')

/** The section as a window holds it, with the change its Save would send. */
function Harness({ current, scope = 'vendor' }: { current: VendorStatus; scope?: StatusScope }) {
  const draft = useVendorStatusDraft(current)
  return (
    <>
      <VendorStatusSection draft={draft} scope={scope} canChange testId="s" />
      <output data-testid="change">{JSON.stringify(draft.change())}</output>
      <output data-testid="changed">{String(draft.changed)}</output>
      <output data-testid="loses">{String(draft.losesAccess)}</output>
    </>
  )
}

const change = () => JSON.parse(screen.getByTestId('change').textContent ?? '{}')

describe('VendorStatusSection', () => {
  it('shows when a hold ends in Disabled, in the viewer\'s time zone', () => {
    render(<Harness current={{ status: 'on_hold', on_hold_until: '2026-12-01T17:00:00Z', note: null }} />)
    expect(screen.getByTestId('s-current')).toHaveTextContent(`disabled at ${formatDateTime('2026-12-01T17:00:00Z')}`)
  })

  it('draws each status option in its chip colour', () => {
    render(<Harness current={{ status: 'active', on_hold_until: null, note: null }} />)
    expect(screen.getByTestId('s-picker-testing').querySelector('span')).toHaveClass(chipTextClass('blue'))
    expect(screen.getByTestId('s-picker-active').querySelector('span')).toHaveClass(chipTextClass('green'))
  })

  it('says plainly what the picked status means, for a vendor and for a member', async () => {
    const user = userEvent.setup()
    const { unmount } = render(<Harness current={{ status: 'active', on_hold_until: null, note: null }} />)
    // Active needs no explanation.
    expect(screen.queryByTestId('s-hint')).toBeNull()
    await user.click(screen.getByTestId('s-picker-testing'))
    expect(screen.getByTestId('s-hint')).toHaveTextContent('Gets tasks during a trial period.')
    await user.click(screen.getByTestId('s-picker-disabled'))
    expect(screen.getByTestId('s-hint')).toHaveTextContent("Can't sign in. Open tasks go back to you.")
    unmount()

    render(<Harness current={{ status: 'active', on_hold_until: null, note: null }} scope="member" />)
    await user.click(screen.getByTestId('s-picker-disabled'))
    expect(screen.getByTestId('s-hint')).toHaveTextContent("Can't sign in. Open tasks go back to the queue.")
  })

  it('takes a note only for On hold and Disabled, and asks to confirm a change that ends access', async () => {
    const user = userEvent.setup()
    render(<Harness current={{ status: 'active', on_hold_until: null, note: null }} />)
    expect(screen.queryByTestId('s-note')).toBeNull()
    await user.click(screen.getByTestId('s-picker-testing'))
    expect(screen.queryByTestId('s-note')).toBeNull()
    await user.click(screen.getByTestId('s-picker-on_hold'))
    expect(screen.getByTestId('s-note')).toBeInTheDocument()
    await user.click(screen.getByTestId('s-picker-disabled'))
    expect(screen.getByTestId('s-note')).toBeInTheDocument()
    expect(screen.getByTestId('loses')).toHaveTextContent('true')
    await user.click(screen.getByTestId('s-picker-archived'))
    expect(screen.queryByTestId('s-note')).toBeNull()
    expect(change()).toEqual({ status: 'archived', note: null })
  })

  it('sees nothing changed for a status that takes no note but has one stored', () => {
    // The API takes a note with every status; the window shows it and keeps it.
    render(<Harness current={{ status: 'archived', on_hold_until: null, note: 'left the agency' }} />)
    expect(screen.getByTestId('s-current')).toHaveTextContent('left the agency')
    expect(screen.getByTestId('changed')).toHaveTextContent('false')
  })

  it('sends the picked Disable at time as an instant, from the viewer\'s wall clock', async () => {
    const user = userEvent.setup()
    render(<Harness current={{ status: 'active', on_hold_until: null, note: null }} />)
    await user.click(screen.getByTestId('s-picker-on_hold'))
    openPicker('s-until')
    clickDay(DAY)
    typeTime('10:30')
    clickDone()
    // The process runs in Los Angeles: 10:30 there, sent in UTC.
    expect(change()).toEqual({ status: 'on_hold', note: null, on_hold_until: new Date(`${DAY}T10:30:00`).toISOString() })
  }, PICKER_FLOW_TIMEOUT)

  it('counts a new Disable at time alone as a change', () => {
    const until = new Date(`${DAY}T09:00:00`).toISOString()
    render(<Harness current={{ status: 'on_hold', on_hold_until: until, note: null }} />)
    expect(screen.getByTestId('changed')).toHaveTextContent('false')
    openPicker('s-until')
    typeTime('11:00')
    clickDone()
    expect(screen.getByTestId('changed')).toHaveTextContent('true')
    expect(change().on_hold_until).toBe(new Date(`${DAY}T11:00:00`).toISOString())
  }, PICKER_FLOW_TIMEOUT)

  it('does not carry the note of the current status over to a new one', async () => {
    const user = userEvent.setup()
    render(<Harness current={{ status: 'disabled', on_hold_until: null, note: 'security incident' }} />)
    expect(screen.getByTestId('s-note')).toHaveValue('security incident')
    expect(screen.getByTestId('changed')).toHaveTextContent('false')

    await user.click(screen.getByTestId('s-picker-on_hold'))
    expect(screen.getByTestId('s-note')).toHaveValue('')
    expect(change()).toEqual({ status: 'on_hold', note: null, on_hold_until: null })
    // Leaving Disabled gives access back: nothing to confirm.
    expect(screen.getByTestId('loses')).toHaveTextContent('false')
  })
})
