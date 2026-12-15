import { request } from './request'
import type { Info } from '../types/about'

export type AboutInfo = Info

/** This instance's version, host and connections, for the About page. */
export const getAbout = () => request<{ data: AboutInfo }>('/about').then(r => r.data)
