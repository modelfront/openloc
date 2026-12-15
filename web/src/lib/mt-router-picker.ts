// The MT router picker of a settings page (project, template, New project):
// the Machine translation card and the router select inside it.
import { attentionHref, drawAttention } from '@/lib/attention'

const MT_SECTION = '[data-testid="mt-section"]'
const MT_ROUTER_SELECT = '[data-testid="mt-router-select"]'

/** The attention key the Machine translation card declares. */
export const MT_ROUTER_PICKER_KEY = 'mt-router-picker'

/** Takes the user to the router picker on this page. */
export const focusMTRouter = () => drawAttention({ target: MT_SECTION, focus: MT_ROUTER_SELECT })

/** Opens the settings page at `path` on its router picker. The card claims
 *  the key when it renders, however long that takes: `focusMTRouter` right
 *  after `navigate()` can run out of frames first, because React renders the
 *  new page in a transition. */
export const mtRouterPickerHref = (path: string) => attentionHref(path, MT_ROUTER_PICKER_KEY)

/** Focuses the router select without scrolling; the claim scrolls to the card. */
export const focusMTRouterSelect = () => {
  document.querySelector<HTMLElement>(MT_ROUTER_SELECT)?.focus({ preventScroll: true })
}
