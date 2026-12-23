/**
 * What the content connectors in the Store call their parts. A connector is
 * an extension with the `cms_connector` capability, added from the Store or
 * as a zip; one this list does not name has sources and opens its delivery
 * in its own name.
 */

export interface CmsConnector {
  id: string
  name: string
  /** What one configured use of it is called, singular and plural. */
  instance?: readonly [string, string]
  /** The text of the link a delivery returns; default "Open in <name>". */
  deliveryLink?: string
  /** The account people sign in with, when it is not the connector's name. */
  account?: string
  /** The heading of its steps in the help page "Integrations"; none, no link. */
  guide?: string
}

export const CMS_CONNECTORS: CmsConnector[] = [
  { id: 'contentful', name: 'Contentful', instance: ['space', 'spaces'] },
  { id: 'github', name: 'GitHub', instance: ['repo', 'repos'], deliveryLink: 'Open pull request' },
  { id: 'zendesk', name: 'Zendesk', instance: ['account', 'accounts'], guide: 'connect-zendesk' },
  { id: 'figma', name: 'Figma' },
  { id: 'hubspot', name: 'HubSpot', instance: ['account', 'accounts'] },
  { id: 'salesforce', name: 'Salesforce Knowledge', instance: ['Salesforce org', 'Salesforce orgs'], account: 'Salesforce', guide: 'connect-salesforce-knowledge' },
]

const SOURCE = ['source', 'sources'] as const

/** What a connector's configured uses are called: GitHub has repos, an unknown one has sources. */
export function instanceNoun(connectorId: string): readonly [string, string] {
  return CMS_CONNECTORS.find(c => c.id === connectorId)?.instance ?? SOURCE
}

/** The help section with a connector's setup steps, or undefined when the help has none. */
export function setupGuidePath(connectorId: string): string | undefined {
  const guide = CMS_CONNECTORS.find(c => c.id === connectorId)?.guide
  return guide && `/docs/guides/integrations#${guide}`
}

/** The sign-in button: "Sign in with Salesforce". */
export function signInLabel(connector: { id: string; name: string }): string {
  return `Sign in with ${CMS_CONNECTORS.find(c => c.id === connector.id)?.account ?? connector.name}`
}

/** The text of a delivery's link: GitHub's pull request, else where the content system shows it. */
export function deliveryLinkLabel(connectorId: string): string {
  const c = CMS_CONNECTORS.find(c => c.id === connectorId)
  return c?.deliveryLink ?? (c ? `Open in ${c.name}` : 'Open delivery')
}

/** What removing an integration does: a connector's repos or sources stop; a provider's keys go. */
export function removeConsequence(connectorId: string, instances: number, provider = false): string {
  if (provider) return 'Its API keys are deleted. Engines that use them stop until you choose a new key for them.'
  if (instances === 0) return 'You can add it again at any time.'
  const [one, many] = instanceNoun(connectorId)
  const which = instances === 1 ? `Its ${one} stops` : `Its ${instances} ${many} stop`
  return `${which} syncing and sending translations until you add it again. Settings and history are kept.`
}
