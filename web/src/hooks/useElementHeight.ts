import { useCallback, useState } from 'react'

/**
 * A callback ref and the height of the element it is put on, kept current as
 * the element resizes; null until an element is attached.
 */
export function useElementHeight(): [(el: HTMLElement | null) => (() => void) | undefined, number | null] {
  const [height, setHeight] = useState<number | null>(null)
  const ref = useCallback((el: HTMLElement | null) => {
    if (!el) return undefined
    const measure = () => setHeight(el.getBoundingClientRect().height)
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(el)
    return () => observer.disconnect()
  }, [])
  return [ref, height]
}
