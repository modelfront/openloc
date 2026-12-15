import { readStorage, writeStorage } from '@/lib/safe-storage'

/** The Document Picture-in-Picture API (Chrome, Edge): a window that stays on top. */
interface DocumentPictureInPicture {
  requestWindow(options?: WindowSize): Promise<Window>
}

export interface WindowSize {
  width: number
  height: number
}

const SIZE_KEY = 'cat-preview-window-size'

/** Smallest size worth reopening at; a smaller stored size is ignored. */
const MIN_REMEMBERED = 200

/**
 * The size the preview window opens at: the size the user last gave it, or,
 * the first time, most of the screen's height and a little under half its
 * width. A starting size only: the user resizes the window freely.
 */
export function previewWindowSize(): WindowSize {
  try {
    const stored = JSON.parse(readStorage(SIZE_KEY) ?? 'null') as Partial<WindowSize> | null
    if (stored && Number(stored.width) >= MIN_REMEMBERED && Number(stored.height) >= MIN_REMEMBERED) {
      return { width: Math.round(Number(stored.width)), height: Math.round(Number(stored.height)) }
    }
  } catch {
    // A broken entry: fall back to the first-time size.
  }
  return { width: Math.round(window.screen.availWidth * 0.45), height: Math.round(window.screen.availHeight * 0.85) }
}

/** Keeps the preview window's size for the next time it opens. */
export function rememberPreviewWindowSize(size: WindowSize): void {
  writeStorage(SIZE_KEY, JSON.stringify(size))
}

function pictureInPicture(): DocumentPictureInPicture | null {
  const api = (window as Window & { documentPictureInPicture?: DocumentPictureInPicture }).documentPictureInPicture
  return api && typeof api.requestWindow === 'function' ? api : null
}

/**
 * Opens path, the popped-out preview page, in a separate window at
 * previewWindowSize, which the user can resize freely. Where the browser has Document
 * Picture-in-Picture, the window stays on top of every other window and shows
 * the page in a frame that fills it; elsewhere it is a pop-up window named
 * name, which a second call reuses.
 * Resolves to how it opened, or null when the browser blocked it. Call it
 * from a click: both kinds need the user's gesture.
 */
export async function openPreviewWindow(path: string, name: string): Promise<'on-top' | 'popup' | null> {
  const pip = pictureInPicture()
  if (pip) {
    try {
      const win = await pip.requestWindow(previewWindowSize())
      const doc = win.document
      doc.title = 'Document preview'
      doc.body.style.margin = '0'
      const frame = doc.createElement('iframe')
      frame.src = path
      frame.title = 'Document preview'
      frame.style.cssText = 'border:0;width:100vw;height:100vh;display:block'
      doc.body.append(frame)
      return 'on-top'
    } catch {
      // Refused (no gesture, or a policy): a pop-up window still works.
    }
  }
  const { width, height } = previewWindowSize()
  const win = window.open(path, name, `popup,width=${width},height=${height}`)
  return win ? 'popup' : null
}
