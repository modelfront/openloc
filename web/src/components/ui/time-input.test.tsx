import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest'
import { render, screen, cleanup } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { TimeInput } from './time-input'
import { AUTO_FORMAT, setDateTimeFormat } from '@/lib/datetime-format'

afterEach(() => {
  cleanup()
  setDateTimeFormat(AUTO_FORMAT)
})

function Harness({ initial = '', onChange }: { initial?: string; onChange: (t: string) => void }) {
  const [value, setValue] = useState(initial)
  return (
    <>
      <TimeInput value={value} onChange={t => { onChange(t); setValue(t) }} />
      {/* Somewhere for Tab to move focus to, so the field blurs. */}
      <button type="button">elsewhere</button>
    </>
  )
}

const options = () => screen.queryAllByRole('option').map(o => o.textContent)

describe('TimeInput', () => {
  beforeEach(() => setDateTimeFormat({ ...AUTO_FORMAT, time_format: '24h' }))

  it('opens on click with every 15 minutes, not filtered by its own value', async () => {
    render(<Harness initial="17:00" onChange={() => {}} />)
    await userEvent.click(screen.getByLabelText('Time'))
    expect(options()).toHaveLength(96)
    expect(options().slice(0, 3)).toEqual(['00:00', '00:15', '00:30'])
  })

  it('typing replaces the time and filters the list', async () => {
    render(<Harness initial="21:00" onChange={() => {}} />)
    const input = screen.getByLabelText('Time')
    await userEvent.click(input)
    await userEvent.keyboard('17')
    expect(input).toHaveValue('17')
    expect(options()).toEqual(['17:00', '17:15', '17:30', '17:45'])
  })

  it('a single digit finds the zero-padded hour', async () => {
    render(<Harness onChange={() => {}} />)
    await userEvent.click(screen.getByLabelText('Time'))
    await userEvent.keyboard('9')
    expect(options()).toEqual(['09:00', '09:15', '09:30', '09:45'])
  })

  it('picking an option commits it', async () => {
    const onChange = vi.fn()
    render(<Harness initial="21:00" onChange={onChange} />)
    await userEvent.click(screen.getByLabelText('Time'))
    await userEvent.keyboard('17')
    await userEvent.click(screen.getByRole('option', { name: '17:30' }))
    expect(onChange).toHaveBeenLastCalledWith('17:30')
    expect(screen.getByLabelText('Time')).toHaveValue('17:30')
  })

  it('a complete typed time commits as it is typed, even off the list', async () => {
    const onChange = vi.fn()
    render(<Harness initial="21:00" onChange={onChange} />)
    await userEvent.click(screen.getByLabelText('Time'))
    await userEvent.keyboard('17:40')
    expect(onChange).toHaveBeenLastCalledWith('17:40')
  })

  it('a short form commits on blur, normalised', async () => {
    const onChange = vi.fn()
    render(<Harness initial="21:00" onChange={onChange} />)
    await userEvent.click(screen.getByLabelText('Time'))
    await userEvent.keyboard('930')
    expect(onChange).not.toHaveBeenCalled()
    await userEvent.tab()
    expect(onChange).toHaveBeenLastCalledWith('09:30')
    expect(screen.getByLabelText('Time')).toHaveValue('09:30')
  })

  it('text that is not a time reverts on blur and changes nothing', async () => {
    const onChange = vi.fn()
    render(<Harness initial="21:00" onChange={onChange} />)
    await userEvent.click(screen.getByLabelText('Time'))
    await userEvent.keyboard('99')
    await userEvent.tab()
    expect(onChange).not.toHaveBeenCalled()
    expect(screen.getByLabelText('Time')).toHaveValue('21:00')
  })
})

// On the 12-hour clock the field and the list read like the times shown
// elsewhere ("5:30 PM"); the value stays "HH:mm".
describe('TimeInput on the 12-hour clock', () => {
  beforeEach(() => setDateTimeFormat({ ...AUTO_FORMAT, time_format: '12h' }))
  const norm = (t: string | null) => (t ?? '').replace(/\s/g, ' ')

  it('shows its value and the list with AM/PM', async () => {
    render(<Harness initial="17:00" onChange={() => {}} />)
    const input = screen.getByLabelText('Time')
    expect(norm((input as HTMLInputElement).value)).toBe('5:00 PM')
    await userEvent.click(input)
    expect(options().slice(0, 2).map(norm)).toEqual(['12:00 AM', '12:15 AM'])
  })

  it('"5p" finds the afternoon times, and picking one commits the 24-hour value', async () => {
    const onChange = vi.fn()
    render(<Harness initial="09:00" onChange={onChange} />)
    await userEvent.click(screen.getByLabelText('Time'))
    await userEvent.keyboard('5p')
    expect(options().map(norm)).toEqual(['5:00 PM', '5:15 PM', '5:30 PM', '5:45 PM'])
    await userEvent.click(screen.getAllByRole('option')[2])
    expect(onChange).toHaveBeenLastCalledWith('17:30')
    expect(norm((screen.getByLabelText('Time') as HTMLInputElement).value)).toBe('5:30 PM')
  })

  it('"5:40" waits for AM/PM; "5:40 pm" commits as typed', async () => {
    const onChange = vi.fn()
    render(<Harness initial="09:00" onChange={onChange} />)
    await userEvent.click(screen.getByLabelText('Time'))
    await userEvent.keyboard('5:40')
    expect(onChange).not.toHaveBeenCalled()
    await userEvent.keyboard(' pm')
    expect(onChange).toHaveBeenLastCalledWith('17:40')
  })
})

// With the browser's own format, the list writes times the way the browser's
// language does, which parseTime may not read ("오후 5:30"). Picking one still
// sets that time.
describe('TimeInput in a browser whose language writes times its own way', () => {
  const ownToLocaleTimeString = Date.prototype.toLocaleTimeString
  beforeEach(() => {
    setDateTimeFormat(AUTO_FORMAT)
    vi.spyOn(Date.prototype, 'toLocaleTimeString').mockImplementation(function (this: Date, locale, options) {
      return ownToLocaleTimeString.call(this, locale ?? 'ko-KR', options)
    })
  })
  afterEach(() => vi.restoreAllMocks())

  it('picking a time from the list commits it', async () => {
    const onChange = vi.fn()
    render(<Harness initial="09:00" onChange={onChange} />)
    await userEvent.click(screen.getByLabelText('Time'))
    const option = screen.getAllByRole('option')[70] // 17:30
    expect(option.textContent).toMatch(/오후/)
    await userEvent.click(option)
    expect(onChange).toHaveBeenLastCalledWith('17:30')
  })
})
