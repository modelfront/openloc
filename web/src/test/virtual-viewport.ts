import { vi } from 'vitest'

/**
 * jsdom has no layout, so a virtualizer measures every box as 0 and mounts no
 * rows. This gives every element a `width` × `height` box, so the rows that
 * fit on screen mount. Returns the undo; `vi.restoreAllMocks()` undoes it too.
 */
export function mockVirtualViewport(width: number, height: number): () => void {
  const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue(
    { top: 0, left: 0, right: width, bottom: height, width, height, x: 0, y: 0, toJSON: () => ({}) } as DOMRect)
  const offset = vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(height)
  return () => { rect.mockRestore(); offset.mockRestore() }
}
