import type { ComponentProps } from 'react'
import EditorSidebar from '@/components/EditorSidebar'
import { PanelLauncher } from '@/components/ui/panel-launcher'
import { PanelResizeHandle } from '@/components/ui/panel-resize-handle'
import { cn } from '@/lib/utils'
import type { EditorSidebarState } from './useEditorSidebar'

type SidebarProps = Omit<
  ComponentProps<typeof EditorSidebar>,
  'onInsertMatch' | 'onTermClick' | 'onTermHover' | 'onClose'
>

interface EditorSidebarPaneProps extends SidebarProps {
  sidebar: EditorSidebarState
}

/**
 * The Resources panel beside the segment grid: its drag handle, the panel,
 * and the tab that reopens it once closed.
 */
export function EditorSidebarPane({ sidebar, ...panelProps }: EditorSidebarPaneProps) {
  const { sidebarOpen, sidebarResize, openSidebarByClick } = sidebar
  return (
    <>
      {/* Drag handle for the panel's width. Kept in flow (not absolute) so
          the grid and the panel simply share what's left of the row. */}
      {sidebarOpen && <PanelResizeHandle resize={sidebarResize} data-testid="resize-sidebar" />}
      <div
        className={cn('overflow-hidden shrink-0', !sidebarResize.isResizing && 'transition-all duration-200 ease-in-out')}
        style={{
          width: sidebarOpen ? `${sidebarResize.width}px` : '0px',
          opacity: sidebarOpen ? 1 : 0,
        }}
      >
        {sidebarOpen && (
          <EditorSidebar
            {...panelProps}
            onInsertMatch={sidebar.handleSidebarInsert}
            onTermClick={sidebar.handleTermClick}
            onTermHover={sidebar.handleTermHover}
            onClose={sidebar.handleSidebarClose}
          />
        )}
      </div>
      {/* Collapsed handle — the reopen affordance once the sidebar is
          closed, sitting right where the panel was. Click it, or drag it
          leftwards to pull the panel back out at the width you want. */}
      {!sidebarOpen && (
        <PanelLauncher
          label="Resources"
          edge="left"
          resize={sidebarResize}
          onClick={openSidebarByClick}
          tooltip="Open TM & terminology sidebar — drag to set its width"
          data-testid="open-sidebar"
          // The open panel carries the same anchor; only one renders.
          data-guide="editor.sidebar"
        />
      )}
    </>
  )
}
