import { createContext, useContext } from 'react'

/** The URL params one People list keeps its search, page and status in. */
export interface PeopleKeys { q: string; page: string; status: string }

/** The Team list's params. The other lists on the People page use their own. */
export const TEAM_KEYS: PeopleKeys = { q: 'q', page: 'page', status: 'status' }
export const VENDOR_KEYS: PeopleKeys = { q: 'vq', page: 'vpage', status: 'vstatus' }
export const CUSTOMER_KEYS: PeopleKeys = { q: 'cq', page: 'cpage', status: 'cstatus' }
/** The page number of who joined through the email domain, in its dialog. */
export const DOMAIN_JOINED_PAGE_KEY = 'dpage'

/** Which list's params the status filter and the invites read. */
export const PeopleKeysContext = createContext<PeopleKeys>(TEAM_KEYS)
export const usePeopleKeys = () => useContext(PeopleKeysContext)
