import { request } from './request'
import type { Clock, DateOrder, DateTimeFormat, TimeZoneSetting } from '../lib/datetime-format'

// How the app writes dates and times: the organization's default, the
// person's own choice (null follows the organization) and the one in use.
// The person's route replaces the date and clock, so a caller sends the ones
// it does not change as they are; a body without time_zone keeps the zone.
export interface DateTimeFormatSettings {
  org: DateTimeFormat
  user: { date_format: DateOrder | null; time_format: Clock | null; time_zone: TimeZoneSetting | null }
  effective: DateTimeFormat
}

export const getDateTimeFormat = () =>
  request<{ data: DateTimeFormatSettings }>('/datetime-format').then(r => r.data)

export const updateMyDateTimeFormat = (f: DateTimeFormatSettings['user']) =>
  request<{ data: DateTimeFormatSettings }>('/datetime-format/me', {
    method: 'PUT',
    body: JSON.stringify(f),
  }).then(r => r.data)

export const updateOrgDateTimeFormat = (f: DateTimeFormat) =>
  request<{ data: DateTimeFormatSettings }>('/org/datetime-format', {
    method: 'PUT',
    body: JSON.stringify(f),
  }).then(r => r.data)
