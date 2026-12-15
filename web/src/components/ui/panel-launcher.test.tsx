import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { PanelLauncher } from './panel-launcher'

const resize = { reopenDragProps: { onPointerDown: vi.fn() }, isResizing: false }

describe('PanelLauncher', () => {
  it('a bottom panel tab reads across and drags up and down; a click opens', () => {
    const onClick = vi.fn()
    render(<PanelLauncher label="Document preview" edge="top" resize={resize} onClick={onClick} tooltip="Open" />)
    const tab = screen.getByRole('button', { name: /document preview/i })
    expect(tab.className).toContain('cursor-row-resize')
    expect(tab.innerHTML).not.toContain('writing-mode')
    fireEvent.pointerDown(tab)
    expect(resize.reopenDragProps.onPointerDown).toHaveBeenCalled()
    fireEvent.click(tab)
    expect(onClick).toHaveBeenCalled()
  })

  it('a side panel tab reads down the edge and drags sideways', () => {
    render(<PanelLauncher label="Resources" edge="left" resize={resize} onClick={() => {}} tooltip="Open" />)
    const tab = screen.getByRole('button', { name: /resources/i })
    expect(tab.className).toContain('cursor-col-resize')
    expect(tab.innerHTML).toContain('writing-mode')
  })
})
