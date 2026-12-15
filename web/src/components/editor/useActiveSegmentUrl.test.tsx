// A comment notice clicked while the editor of the same job is open moves the
// editor to the segment it names; the URL's own trailing `seg` never does.
import { describe, it, expect, vi } from 'vitest'
import { act, render } from '@testing-library/react'
import { MemoryRouter, useLocation, useNavigate, type NavigateFunction } from 'react-router-dom'
import type { IndexLookup } from '@/lib/editor-index'
import { FOLLOW_LINK_STATE, useActiveSegmentUrl } from './useActiveSegmentUrl'

const indexLookup = {
  bySegment: new Map([[11, 0], [12, 1], [13, 2]]),
  byPosition: new Map([[0, 0], [5, 1], [9, 2]]),
} as unknown as IndexLookup

function Harness({ scrollToRow, onNavigate, onSearch }: {
  scrollToRow: (i: number) => Promise<boolean>
  onNavigate: (n: NavigateFunction) => void
  onSearch: (search: string) => void
}) {
  onNavigate(useNavigate())
  onSearch(useLocation().search)
  useActiveSegmentUrl({ activeSegmentId: 11, ready: true, indexLookup, scrollToRow })
  return null
}

function setup(url = '/edit?seg=11') {
  const scrollToRow = vi.fn().mockResolvedValue(true)
  let navigate!: NavigateFunction
  const at = { search: '' }
  render(
    <MemoryRouter initialEntries={[url]}>
      <Harness scrollToRow={scrollToRow} onNavigate={n => { navigate = n }} onSearch={s => { at.search = s }} />
    </MemoryRouter>,
  )
  return { scrollToRow, at, navigate: (to: string, state?: unknown) => act(() => { void navigate(to, { state }) }) }
}

describe('useActiveSegmentUrl', () => {
  it('opens the segment a followed link names, once', () => {
    const { scrollToRow, navigate } = setup()
    scrollToRow.mockClear() // the restore of the URL the editor opened on

    navigate('/edit?seg=13&comment=5', FOLLOW_LINK_STATE)
    expect(scrollToRow).toHaveBeenCalledTimes(1)
    expect(scrollToRow).toHaveBeenCalledWith(2)
  })

  it('opens the first segment of the position a link names (a part of a split task)', () => {
    const { scrollToRow, at } = setup('/edit?pos=9')
    expect(scrollToRow).toHaveBeenCalledWith(2)
    // Then the URL names the open segment, so a reload returns to it.
    expect(at.search).toBe('?seg=11')
  })

  it('leaves the open row alone when the URL changes without the follow mark', () => {
    const { scrollToRow, navigate } = setup()
    scrollToRow.mockClear()

    navigate('/edit?seg=12')
    expect(scrollToRow).not.toHaveBeenCalled()
  })
})
