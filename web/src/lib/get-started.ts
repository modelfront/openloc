// The Start page (components/get-started): its words, which step is
// open, and the trip a step makes to another page. The server decides who
// sees which step and how far the organization got (api/get-started.ts).
import type { GetStartedStatus, GetStartedStep, GetStartedStepId } from '@/api/get-started'

/** The Start page; the bar's link goes here. */
export const GET_STARTED_PATH = '/start'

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

/** This person has the guide: its page opens and the account menu links to it, also once setup is finished. */
export const hasGuide = (s: GetStartedStatus | undefined): s is GetStartedStatus => !!s && s.audience !== 'none'

/** A step is left for this person: the strip shows, whatever they hid. */
export const guideLeft = (s: GetStartedStatus | undefined): boolean => hasGuide(s) && !!openStep(s)

/**
 * Every step is finished and the first project is still to come: the page
 * says how to start it, until the person asks the assistant or a project exists.
 */
export const firstProjectLeft = (s: GetStartedStatus | undefined): boolean =>
  hasGuide(s) && !openStep(s) && s.assistant_ready && !s.has_project && !s.hidden

/** The landing at "/" opens the guide: a step or the first project is left, and the person did not put the guide away. */
export const guideShown = (s: GetStartedStatus | undefined): boolean => (guideLeft(s) && !s!.hidden) || firstProjectLeft(s)

/** What Ask the assistant puts in the chat once setup is done; the person sends it. */
export const FIRST_PROJECT_PROMPT = 'What do I need to create my first project?'

/** What the trial AI credit is, on the card and on the Assistant's page. */
export const TRIAL_AI_CREDIT_TEXT =
  'No key needed. What the assistant reads goes to an AI model at Amazon Web Services, in your server’s region. ' +
  'Beside a key of your own, it is one more model in the chat’s model menu. Provided as is. Off at any time.'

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

export const tripStep = (t: Trip): GetStartedStepId => (t === 'ai-key' ? 'ai' : t)

export function stripLine(id: GetStartedStepId): string {
  const title = STEP_TITLES[id]
  return `Want to start using OpenLoc for real? Your next step: ${title.charAt(0).toLowerCase()}${title.slice(1)}`
}

/** The page the trip opens, without its query. */
export const tripPathname = (t: Trip) => TRIPS[t].path.split('?')[0]
