// A comment link followed while the editor is open opens the Resources panel
// that shows the comment, even when the user closed it; any other move in
// the URL leaves the panel as the user set it.
import { describe, it, expect, beforeEach } from 'vitest'
import { act, render } from '@testing-library/react'
import { MemoryRouter, useNavigate, type NavigateFunction } from 'react-router-dom'
import { FOLLOW_LINK_STATE } from './useActiveSegmentUrl'
import { useEditorSidebar } from './useEditorSidebar'

const active = { activeInsertRef: { current: { selectAndReplace: () => {}, selectTerm: () => {} } } }

function Harness({ onState }: { onState: (open: boolean, navigate: NavigateFunction) => void }) {
  const navigate = useNavigate()
  const { sidebarOpen } = useEditorSidebar({ active, activeSourceRich: '', canEdit: true, plainTextFile: false })
  onState(sidebarOpen, navigate)
  return null
}

function setup() {
  let open = true
  let navigate!: NavigateFunction
  render(
    <MemoryRouter initialEntries={['/edit?seg=1']}>
      <Harness onState={(o, n) => { open = o; navigate = n }} />
    </MemoryRouter>,
  )
  return {
    open: () => open,
    go: (to: string, state?: unknown) => act(() => { void navigate(to, { state }) }),
  }
}

describe('useEditorSidebar', () => {
  beforeEach(() => {
    try { localStorage.setItem('cat-sidebar-open', 'false') } catch { /* storage blocked */ }
  })

  it('opens the closed panel for a followed comment link', () => {
    const s = setup()
    expect(s.open()).toBe(false)
    s.go('/edit?seg=2&comment=5', FOLLOW_LINK_STATE)
    expect(s.open()).toBe(true)
  })

  it('stays closed for a URL change without the follow mark, or a followed link with no comment', () => {
    const s = setup()
    s.go('/edit?seg=2&comment=5')
    expect(s.open()).toBe(false)
    s.go('/edit?seg=3', FOLLOW_LINK_STATE)
    expect(s.open()).toBe(false)
  })
})
