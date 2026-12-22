const PLAN_LABELS: Record<string, string> = {
  own_content: 'Own content (free)',
  hosted: 'Hosted by OpenLoc',
  trial: 'Trial',
  team: 'Team',
  business: 'Business',
  enterprise: 'Enterprise',
}

/** The name of a Store plan. A plan the Store adds later shows as its id. */
export function storePlanLabel(plan: string): string {
  return PLAN_LABELS[plan] ?? plan
}

/** The length of the Store's trial, in days. */
export const TRIAL_DAYS = 14

/** How long an organization stays read-only after its trial, in days, before the Store's delete date. */
export const DELETE_AFTER_TRIAL_DAYS = 30

/** Our team's address, on a server we host. */
export const SUPPORT_EMAIL = 'support@openloc.com'

/** What an organization on a server we host does to go on after its trial. */
export const BUY_HOSTING = `Write to ${SUPPORT_EMAIL} to buy managed hosting and support.`
