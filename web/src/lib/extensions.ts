import type { ExtensionSetting } from '@/api'

// The allowed_hosts entry that stands for the host of the endpoint the user sets.
const BASE_URL_HOST = '{settings.base_url}'

/**
 * The hosts an extension may call, in words. The template entry names the
 * endpoint the user sets: on an AI key, or on a connection.
 */
export function sendsDataTo(hosts: string[], endpoint = 'the endpoint set on its key'): string {
  return hosts.map(h => (h === BASE_URL_HOST ? endpoint : h)).join(', ')
}

/**
 * The manifest's license key setting, when the extension sells its own
 * licenses and asks for one. The key is write-only: a blank field keeps the
 * saved one.
 */
export function licenseKeySetting(settings: ExtensionSetting[] | undefined): ExtensionSetting | undefined {
  return settings?.find(s => s.key === 'license_key')
}
