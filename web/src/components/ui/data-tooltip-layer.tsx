import { useEffect, useState } from "react"

import { Tooltip, TooltipContent } from "@/components/ui/tooltip"

// The attribute that gives a DOM node outside React (an editor decoration, a
// tag chip's node view) the app's tooltip. Set it where a native `title`
// would go; the browser's own popup is never used.
export const DATA_TOOLTIP = "data-tooltip"

const OPEN_DELAY_MS = 200

/**
 * One app-wide tooltip for `[data-tooltip]` nodes. Mounted once at the root:
 * it follows the pointer and keyboard focus and anchors the shared tooltip to
 * the node under them, so code that builds DOM by hand needs no React.
 */
export function DataTooltipLayer() {
  const [target, setTarget] = useState<HTMLElement | null>(null)

  useEffect(() => {
    let current: HTMLElement | null = null
    let timer: ReturnType<typeof setTimeout> | undefined
    const show = (event: Event) => {
      // The pointer on the open tooltip (its arrow can sit over a small
      // node) is still on the node.
      if (event.target instanceof Element && event.target.closest('[data-slot="tooltip-content"]')) return
      const node = event.target instanceof Element
        ? event.target.closest<HTMLElement>(`[${DATA_TOOLTIP}]`)
        : null
      if (node === current) return
      current = node
      clearTimeout(timer)
      if (!node) {
        setTarget(null)
        return
      }
      timer = setTimeout(() => setTarget(node), OPEN_DELAY_MS)
    }
    const hide = () => {
      current = null
      clearTimeout(timer)
      setTarget(null)
    }
    document.addEventListener("pointerover", show)
    document.addEventListener("focusin", show)
    document.addEventListener("pointerdown", hide)
    document.addEventListener("keydown", hide)
    return () => {
      clearTimeout(timer)
      document.removeEventListener("pointerover", show)
      document.removeEventListener("focusin", show)
      document.removeEventListener("pointerdown", hide)
      document.removeEventListener("keydown", hide)
    }
  }, [])

  // The editor redraws its decorations and tag chips under a still pointer:
  // while a hint is open, close it once its node leaves the page.
  useEffect(() => {
    if (!target) return
    const observer = new MutationObserver(() => {
      if (!target.isConnected) setTarget(null)
    })
    observer.observe(document.body, { childList: true, subtree: true })
    return () => observer.disconnect()
  }, [target])

  const label = target?.isConnected ? target.getAttribute(DATA_TOOLTIP) : null
  return (
    <Tooltip open={!!label} onOpenChange={open => { if (!open) setTarget(null) }}>
      <TooltipContent anchor={target} data-testid="data-tooltip">
        {label}
      </TooltipContent>
    </Tooltip>
  )
}
