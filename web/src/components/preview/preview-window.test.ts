import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { openPreviewWindow, previewWindowSize, rememberPreviewWindowSize } from './preview-window'

type WithPip = Window & { documentPictureInPicture?: { requestWindow: (o?: object) => Promise<Window> } }

beforeEach(() => {
  localStorage.clear()
  vi.spyOn(window.screen, 'availWidth', 'get').mockReturnValue(2000)
  vi.spyOn(window.screen, 'availHeight', 'get').mockReturnValue(1000)
})

afterEach(() => {
  delete (window as WithPip).documentPictureInPicture
  vi.restoreAllMocks()
})

describe('openPreviewWindow', () => {
  it('opens a window that stays on top, framing the preview page, where the browser can', async () => {
    const pipDoc = document.implementation.createHTMLDocument('')
    const requestWindow = vi.fn(async () => ({ document: pipDoc }) as unknown as Window)
    ;(window as WithPip).documentPictureInPicture = { requestWindow }
    const open = vi.spyOn(window, 'open')

    expect(await openPreviewWindow('/projects/2/jobs/9/preview', 'openloc-preview-9')).toBe('on-top')
    expect(requestWindow).toHaveBeenCalledWith({ width: 900, height: 850 })
    const frame = pipDoc.querySelector('iframe')!
    expect(frame.getAttribute('src')).toBe('/projects/2/jobs/9/preview')
    expect(open).not.toHaveBeenCalled()
  })

  it('falls back to a small pop-up window when the on-top window is refused', async () => {
    ;(window as WithPip).documentPictureInPicture = { requestWindow: vi.fn(async () => { throw new Error('NotAllowedError') }) }
    const open = vi.spyOn(window, 'open').mockReturnValue({} as Window)
    expect(await openPreviewWindow('/p', 'n')).toBe('popup')
    expect(open).toHaveBeenCalledWith('/p', 'n', 'popup,width=900,height=850')
  })

  it('opens a small pop-up window in a browser without the on-top window, or reports it blocked', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue({} as Window)
    expect(await openPreviewWindow('/p', 'n')).toBe('popup')
    open.mockReturnValue(null)
    expect(await openPreviewWindow('/p', 'n')).toBeNull()
  })
})

describe('previewWindowSize', () => {
  it('opens roomy the first time: 45% of the screen wide, 85% high', () => {
    expect(previewWindowSize()).toEqual({ width: 900, height: 850 })
  })

  it('reopens at the size the user last gave the window', () => {
    rememberPreviewWindowSize({ width: 1500, height: 980 })
    expect(previewWindowSize()).toEqual({ width: 1500, height: 980 })
  })

  it('ignores a size too small to use, or a broken entry', () => {
    rememberPreviewWindowSize({ width: 120, height: 90 })
    expect(previewWindowSize()).toEqual({ width: 900, height: 850 })
    localStorage.setItem('cat-preview-window-size', '{oops')
    expect(previewWindowSize()).toEqual({ width: 900, height: 850 })
  })
})
