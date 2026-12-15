// The Get started page (components/get-started): its words, which step is
// open, and the trip a step makes to another page. The server decides who
// sees which step and how far the organization got (api/get-started.ts).
import type { GetStartedStatus, GetStartedStep, GetStartedStepId } from '@/api/get-started'
import { vendorName } from '@/components/ai/vendor-catalog'

/** The Get started page; every "back to setup" goes here. */
export const GET_STARTED_PATH = '/get-started'

export const STEP_TITLES: Record<GetStartedStepId, string> = {
  ai: 'Set up the AI assistant',
  store: 'Connect to the Store',
  integrations: 'Install integrations',
  mcp: 'Connect MCP',
}

/** The open step: the first one still to do. */
export function openStep(s: GetStartedStatus): GetStartedStep | undefined {
  return s.steps.find(st => st.state === 'todo')
}

/** A step is left for this person: the strip shows, whatever they hid. */
export const guideLeft = (s: GetStartedStatus | undefined): boolean =>
  !!s && s.audience !== 'none' && !!openStep(s)

/**
 * Every step is finished and the first project is still to come: the page
 * says how to start it, until the person asks the assistant or a project exists.
 */
export const firstProjectLeft = (s: GetStartedStatus | undefined): boolean =>
  !!s && s.audience !== 'none' && !openStep(s) && s.assistant_ready && !s.has_project && !s.hidden

/** The Get started page has something to show: a step, or the first project. */
export const guideOpen = (s: GetStartedStatus | undefined): boolean => guideLeft(s) || firstProjectLeft(s)

/** The landing at "/" opens the guide: it has something to show and the person did not hide the page. */
export const guideShown = (s: GetStartedStatus | undefined): boolean => guideOpen(s) && !s!.hidden

/** What Ask the assistant puts in the chat once setup is done; the person sends it. */
export const FIRST_PROJECT_PROMPT = 'What do I need to create my first project?'

/** What the trial AI credit is, on the card and on the Assistant's page. */
export const TRIAL_AI_CREDIT_TEXT =
  'No key needed. What the assistant reads goes to an AI model at Amazon Web Services, in your server’s region. ' +
  'Provided as is. Off at any time.'

/** What a done or skipped step says after its title. */
export function stepNote(st: GetStartedStep): string {
  if (st.state === 'skipped') return st.id === 'integrations' ? 'Nothing to install' : 'Skipped'
  if (st.id === 'ai') return st.detail === 'trial_ai_credit' ? 'Trial AI credit' : `Your ${vendorName(st.detail ?? '')} key`
  if (st.id === 'store' || st.id === 'mcp') return 'Connected'
  if (st.id === 'integrations') return 'Installed'
  return 'Done'
}

/**
 * A trip: a step sends the person to another page, where a strip says which
 * step it is and the guide marks the control to use (data-guide).
 */
export type Trip = 'ai-key' | 'mcp' | 'store' | 'integrations'

interface TripDef {
  path: string
  anchor: string
  title: string
  body: string
}

export const TRIPS: Record<Trip, TripDef> = {
  'ai-key': {
    path: '/integrations?type=assistant',
    anchor: 'integrations.list',
    title: 'Add your AI key',
    body: 'Open a provider’s Assistant row and add your key there.',
  },
  mcp: {
    path: '/mcp-settings',
    anchor: 'mcp_settings.connect',
    title: 'Connect MCP',
    body: 'Add OpenLoc to your AI tool with these steps. Once you approve the request, the tool shows up under Connections.',
  },
  store: {
    path: '/integrations-store',
    anchor: 'store.connect',
    title: 'Connect to the Store',
    body: 'You sign in at the Store and accept its terms. Then you come back here.',
  },
  integrations: {
    path: '/integrations',
    anchor: 'integrations.list',
    title: 'Install what you need',
    body: 'Click Add on the integrations you need. Open one marked Added, such as a machine translation engine, to add its key or connect it.',
  },
}

const TRIP_KEY = 'get-started-trip'

export function currentTrip(): Trip | null {
  try {
    const t = sessionStorage.getItem(TRIP_KEY)
    return t && t in TRIPS ? (t as Trip) : null
  } catch {
    return null
  }
}

export function startTrip(t: Trip): void {
  try {
    sessionStorage.setItem(TRIP_KEY, t)
  } catch {
    // Without storage the page opens without the strip.
  }
}

export function endTrip(): void {
  try {
    sessionStorage.removeItem(TRIP_KEY)
  } catch {
    // Nothing to end.
  }
}

/** The step a trip belongs to: MCP is its own step for a manager, a row of the AI step for an admin. */
export function tripStep(s: GetStartedStatus, t: Trip): GetStartedStepId {
  if (t === 'mcp') return s.steps.some(st => st.id === 'mcp') ? 'mcp' : 'ai'
  return t === 'ai-key' ? 'ai' : t
}

/** The strip's words: "Get started · Step 2 of 4: connect to the Store". */
export function stepLabel(s: GetStartedStatus, id: GetStartedStepId): string {
  const n = s.steps.findIndex(st => st.id === id) + 1
  const title = STEP_TITLES[id]
  return `Get started · Step ${n} of ${s.steps.length}: ${title.charAt(0).toLowerCase()}${title.slice(1)}`
}

/** The page the trip opens, without its query. */
export const tripPathname = (t: Trip) => TRIPS[t].path.split('?')[0]
