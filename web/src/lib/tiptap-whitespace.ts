import { Extension } from '@tiptap/core'
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Decoration, DecorationSet, type EditorView } from '@tiptap/pm/view'
import { WS_MARKERS } from './whitespace-markers'
import { DATA_TOOLTIP } from '@/components/ui/data-tooltip-layer'

const wsPluginKey = new PluginKey('whitespaceMarkers')

/**
 * TipTap extension that shows whitespace and invisible characters
 * as visible overlays in the editor. Uses the same CSS classes as
 * WhitespaceText component — proven to not break layout.
 *
 * Toggled via ProseMirror transaction meta (reactive, no stale closures).
 */
export const WhitespaceMarkers = Extension.create({
  name: 'whitespaceMarkers',

  addOptions() {
    return { enabled: false }
  },

  addProseMirrorPlugins() {
    const initialEnabled = this.options.enabled

    return [
      new Plugin({
        key: wsPluginKey,
        state: {
          init: () => initialEnabled,
          apply: (tr, prev) => {
            const toggled = tr.getMeta(wsPluginKey)
            return toggled !== undefined ? toggled : prev
          },
        },
        props: {
          decorations(state) {
            const enabled = wsPluginKey.getState(state)
            if (!enabled) return DecorationSet.empty

            const decorations: Decoration[] = []
            const docSize = state.doc.content.size

            state.doc.descendants((node, pos) => {
              // Inline whitespace chars (space, tab, NBSP, ZW, soft hyphen…)
              if (node.isText && node.text) {
                for (let i = 0; i < node.text.length; i++) {
                  const m = WS_MARKERS[node.text[i]]
                  if (m) {
                    decorations.push(
                      Decoration.inline(pos + i, pos + i + 1, { class: m.cls, [DATA_TOOLTIP]: m.name })
                    )
                  }
                }
                return
              }

              // Paragraph break (Enter). In ProseMirror, Enter splits
              // the doc into multiple paragraph nodes — there's no \n char to
              // decorate inline. We render ¶ as a widget at the end of every
              // paragraph except the last (matching the read-only WhitespaceText
              // rule that puts ¶ before each \n but not after the final char).
              if (node.type.name === 'paragraph') {
                const isLast = pos + node.nodeSize >= docSize
                if (!isLast) {
                  decorations.push(
                    Decoration.widget(
                      pos + node.nodeSize - 1,
                      () => {
                        const el = document.createElement('span')
                        el.className = 'ws-pilcrow'
                        el.textContent = '¶'
                        el.setAttribute('aria-hidden', 'true')
                        return el
                      },
                      { side: 1, key: `pilcrow-${pos}`, ignoreSelection: true }
                    )
                  )
                }
                return
              }

              // Hard line break (Shift+Enter → hardBreak node).
              // Render as ¶ (same as paragraph break) so edit mode matches
              // read-only at all times. The save path serializes hardBreak
              // to '\n', which read-only also renders as ¶ — emitting a
              // separate ↵ would create a symbol flip across the save
              // boundary.
              if (node.type.name === 'hardBreak') {
                decorations.push(
                  Decoration.widget(
                    pos,
                    () => {
                      const el = document.createElement('span')
                      el.className = 'ws-pilcrow'
                      el.textContent = '¶'
                      el.setAttribute('aria-hidden', 'true')
                      return el
                    },
                    { side: -1, key: `hardbreak-${pos}`, ignoreSelection: true }
                  )
                )
              }
            })

            return DecorationSet.create(state.doc, decorations)
          },
        },
      }),
    ]
  },
})

/** Dispatch a transaction that toggles whitespace visibility */
export function toggleWhitespace(editor: { view: EditorView }, enabled: boolean) {
  const tr = editor.view.state.tr.setMeta(wsPluginKey, enabled)
  editor.view.dispatch(tr)
}
