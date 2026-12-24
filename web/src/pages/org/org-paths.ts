import { attentionHref } from '@/lib/attention'

// The Organization page's tabs and the People lists, one route each: the tab
// rows, the redirects and the account menu link here. Each `<Route path>` in
// App.tsx stays a string literal, because the assistant's page-registry tests
// read the routes as text.
export const ORG_PATH = '/org'
export const ORG_SETTINGS_PATH = '/org/settings'
export const ORG_ANALYSIS_BANDS_KEY = 'analysis-bands'
export const ORG_ANALYSIS_BANDS_PATH = attentionHref(ORG_SETTINGS_PATH, ORG_ANALYSIS_BANDS_KEY)
/** The Usage tab: the numbers the daily report sends the Store. */
export const ORG_USAGE_PATH = '/org/usage'

/** The People tab: the Team, Vendors and Customers lists on one page. */
export const ORG_PEOPLE_PATH = '/org/people'
export const ORG_TEAM_PATH = '/org/people/team'
export const ORG_VENDORS_LIST_PATH = '/org/people/vendors'
export const ORG_CUSTOMERS_PATH = '/org/people/customers'
/** The org's email domain on the Customers list: who joins through it, and their rights. */
export const ORG_CUSTOMER_DOMAIN_PATH = '/org/people/customers/domain'

/** The People tab's first list: where the Organization page opens. */
export const ORG_MEMBERS_PATH = ORG_PEOPLE_PATH

/** One team member's page. */
export const orgTeamMemberPath = (userId: number) => `${ORG_TEAM_PATH}/${userId}`
/** One vendor organization's page. */
export const orgVendorPath = (vendorId: number) => `${ORG_VENDORS_LIST_PATH}/${vendorId}`
/** One customer's page. */
export const orgCustomerPath = (userId: number) => `${ORG_CUSTOMERS_PATH}/${userId}`

/** Attention key of the Vendors list. */
export const ORG_VENDORS_KEY = 'org-vendors'
/** The Vendors list: the bell's vendor notices open it. */
export const ORG_VENDORS_PATH = attentionHref(ORG_VENDORS_LIST_PATH, ORG_VENDORS_KEY)
