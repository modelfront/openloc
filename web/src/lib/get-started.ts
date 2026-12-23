// The Start page (components/get-started): its words, which step is
// open, and the trip a step makes to another page. The server decides who
// sees which step and how far the organization got (api/get-started.ts).
import type { GetStartedStatus, GetStartedStep, GetStartedStepId } from '@/api/get-started'

/** The Start page; the bar's link goes here. */
export const GET_STARTED_PATH = '/start'

export const STEP_TITLES: Record<GetStartedStepId, string> = {
  ai: 'Set up AI',
  mcp: 'Connect MCP',
  store: 'Connect to the Store',
  integrations: 'Install integrations',
  project: 'Create your first project',
  invite: 'Invite your team members',
}

/** Translation has no key added and its credit is not on, whether or not either would work. */
export const translationMissing = (s: GetStartedStatus): boolean => !s.translation_provider && !s.trial_ai_credit_translation_on

/** Translation has no key, no credit and no skip: Set up AI still has a choice to make. */
export const translationUndecided = (s: GetStartedStatus): boolean => translationMissing(s) && !s.translation_skipped

/**
 * The open step: the first one still to do. Set up AI, done with the
 * assistant's key or credit, stays the open one until translation is decided;
 * with no other step left it does not bring the guide back. A credit that
 * ended with the trial counts as decided.
 */
export function openStep(s: GetStartedStatus): GetStartedStep | undefined {
  const left = s.steps.findIndex(st => st.state === 'todo')
  const ai = s.steps.findIndex(st => st.id === 'ai' && st.state === 'done')
  return s.steps[ai >= 0 && ai < left && translationUndecided(s) && !s.trial_ai_credit_translation_ended ? ai : left]
}

/** This person has the guide: its page opens and the account menu links to it, also once setup is finished. */
export const hasGuide = (s: GetStartedStatus | undefined): s is GetStartedStatus => !!s && s.audience !== 'none'

/** A step is left for this person to do: the strip shows, whatever they hid. */
export const guideLeft = (s: GetStartedStatus | undefined): boolean => hasGuide(s) && !s.view_only && !!openStep(s)

/** The landing at "/" opens the guide: a step is left, and the person did not put the guide away. */
export const guideShown = (s: GetStartedStatus | undefined): boolean => guideLeft(s) && !s!.hidden

/** The steps marked Optional: nothing else waits for them. */
export const OPTIONAL_STEPS: ReadonlySet<GetStartedStepId> = new Set<GetStartedStepId>(['mcp', 'integrations', 'invite'])

/** What the assistant's trial AI credit is, on the Assistant's page. */
export const TRIAL_AI_CREDIT_TEXT =
  'A free credit for the AI assistant, no key needed. AI translation has a credit of its own, on the Start page. ' +
  'What it reads goes to an AI model at Amazon Web Services: in the European Union for a server there, in the United States for a server there. Provided as is. Off at any time.'

/**
 * A trip: a step sends the person to another page, where a strip says which
 * step it is and the guide marks the control to use (data-guide).
 */
export type Trip = 'ai-key' | 'translation-key' | 'mcp' | 'store' | 'integrations' | 'invite'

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
    title: 'Add your AI key for the assistant',
    body: 'Open a provider’s Assistant row and add your key there.',
  },
  'translation-key': {
    path: '/integrations?type=qe',
    anchor: 'integrations.list',
    title: 'Add your AI key for translation',
    body: 'Open Claude, OpenAI, Gemini, Azure or Langdock and add your key there.',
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
  invite: {
    path: '/org/people/team',
    anchor: 'org.invite',
    title: 'Invite your team',
    body: 'Add a member by email and choose their role. They get an invitation.',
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

export const tripStep = (t: Trip): GetStartedStepId => (t === 'ai-key' || t === 'translation-key' ? 'ai' : t)

/** The trip's work is still to do. */
export const tripLeft = (s: GetStartedStatus, t: Trip): boolean =>
  s.steps.some(st => st.id === tripStep(t) && st.state === 'todo') || (t === 'translation-key' && openStep(s)?.id === 'ai')

export function stripLine(id: GetStartedStepId): string {
  const title = STEP_TITLES[id]
  return `Want to start using OpenLoc for real? Your next step: ${title.charAt(0).toLowerCase()}${title.slice(1)}`
}

/** The page the trip opens, without its query. */
export const tripPathname = (t: Trip) => TRIPS[t].path.split('?')[0]
