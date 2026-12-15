import { useCallback, useEffect, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { isFollowLink } from './useActiveSegmentUrl'
import { writeStorage } from '@/lib/safe-storage'
import { panelInsertApproves, panelInsertText, type PanelInsert } from '@/lib/panel-insert'
import { useMediaQuery } from '@/hooks/useMediaQuery'
import { usePanelResize } from '@/hooks/usePanelResize'
import { useLatestRef } from '@/hooks/useLatestRef'
import type { ActiveSegment } from './useActiveSegment'

/** Width the Resources panel opens at on a click, and its starting width. */
const SIDEBAR_CLICK_WIDTH = 320

interface Options {
  active: Pick<ActiveSegment, 'activeInsertRef'>
  /** The open segment's tagged source, for re-anchoring TM match tags on insert. */
  activeSourceRich: string
  canEdit: boolean
  plainTextFile: boolean
}

/**
 * The Resources panel: whether it is open, its width, and the inserts and
 * term clicks it sends into the open segment.
 */
export function useEditorSidebar({ active, activeSourceRich, canEdit, plainTextFile }: Options) {
  const { activeInsertRef } = active
  // Read by the inserts, which the keyboard path runs inside a keydown
  // handler: they must not close over state.
  const activeSourceRichRef = useLatestRef(activeSourceRich)
  const canEditRef = useLatestRef(canEdit)
  const plainTextFileRef = useLatestRef(plainTextFile)

  // A link to a comment (?comment=, from a mention or reply notice) opens the
  // panel that shows it, at any width and whatever the stored choice; this
  // is not saved.
  const [openForComment] = useState(() => new URLSearchParams(window.location.search).has('comment'))
  const [sidebarOpen, setSidebarOpen] = useState(() => {
    if (openForComment) return true
    try { return localStorage.getItem('cat-sidebar-open') !== 'false' } catch { return true }
  })
  // The same for a comment link followed while the editor is open (the bell
  // navigates with FOLLOW_LINK_STATE). Keyed on the navigation, so a later
  // close by the user stands until the next followed link.
  const location = useLocation()
  const followsComment = isFollowLink(location.state) && new URLSearchParams(location.search).has('comment')
  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect -- follows the URL, an outside value
    if (followsComment) setSidebarOpen(true)
  }, [location.key, followsComment])

  // A Resources-panel insert: the click on a TM match or MT suggestion, and
  // Ctrl+1..5. An exact TM match is approved too. It depends only on refs, so
  // it never changes.
  const handleSidebarInsert = useCallback((insert: PanelInsert) => {
    if (!canEditRef.current) return
    activeInsertRef.current.replaceAll?.(
      panelInsertText(insert, activeSourceRichRef.current, plainTextFileRef.current),
      insert.insertToken,
      panelInsertApproves(insert),
    )
  }, [activeInsertRef, activeSourceRichRef, canEditRef, plainTextFileRef])

  // Restore on a History row: the open row saves the past version as a draft.
  const handleRestore = useCallback((text: string) => {
    if (!canEditRef.current) return
    activeInsertRef.current.restore?.(text)
  }, [activeInsertRef, canEditRef])

  // Stable sidebar callbacks: they depend only on refs.
  const handleTermClick = useCallback((src: string, tgt: string) => activeInsertRef.current.selectAndReplace(src, tgt), [activeInsertRef])
  const handleTermHover = useCallback((src: string, tgt: string) => activeInsertRef.current.selectTerm?.(src, tgt), [activeInsertRef])
  const handleSidebarClose = useCallback(() => {
    setSidebarOpen(false)
    writeStorage('cat-sidebar-open', 'false')
  }, [])
  const handleSidebarOpen = useCallback(() => {
    setSidebarOpen(true)
    writeStorage('cat-sidebar-open', 'true')
  }, [])
  // Resources panel width. Dragging it all the way in closes the panel rather
  // than leaving a strip nothing fits in; past the maximum the segment grid is
  // the one that suffers.
  const sidebarResize = usePanelResize({
    storageKey: 'cat-sidebar-width',
    min: 30,
    max: 640,
    fallback: SIDEBAR_CLICK_WIDTH,
    label: 'Resize resources panel',
    onCollapse: handleSidebarClose,
    onExpand: handleSidebarOpen,
  })
  // Clicking the closed panel's tab opens it at SIDEBAR_CLICK_WIDTH, whatever
  // the last dragged width was. Dragging that tab instead chooses its own width.
  const openSidebarByClick = useCallback(() => {
    handleSidebarOpen()
    if (!sidebarResize.wasDragged()) sidebarResize.setWidth(SIDEBAR_CLICK_WIDTH)
  }, [handleSidebarOpen, sidebarResize])

  // Auto-collapse the Resources sidebar on narrow viewports (< 1200px) so the
  // segment grid keeps enough room. This is a display override, not a
  // preference change: we never write localStorage here, so widening the window
  // restores whatever the user last chose. The reopen handle still works as a
  // temporary manual override while narrow (it does persist, via handleSidebarOpen).
  const isNarrow = useMediaQuery('(max-width: 1199px)')
  useEffect(() => {
    if (openForComment) return
    if (isNarrow) {
      // eslint-disable-next-line react-hooks/set-state-in-effect -- follows the viewport width, an outside value
      setSidebarOpen(false)
    } else {
      try { setSidebarOpen(localStorage.getItem('cat-sidebar-open') !== 'false') } catch { setSidebarOpen(true) }
    }
  }, [isNarrow, openForComment])

  return {
    sidebarOpen,
    sidebarResize,
    openSidebarByClick,
    handleSidebarClose,
    handleSidebarInsert,
    handleRestore,
    handleTermClick,
    handleTermHover,
  }
}

export type EditorSidebarState = ReturnType<typeof useEditorSidebar>
