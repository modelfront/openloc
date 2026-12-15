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
