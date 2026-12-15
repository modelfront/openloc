import { useQueryClient } from '@tanstack/react-query'
import { CalendarClock } from 'lucide-react'
import { Combobox, type ComboboxOption } from '@/components/ui/combobox'
import { FormField } from '@/components/ui/form-field'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { QueryBoundary } from '@/components/layout/QueryBoundary'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import {
  AUTO_FORMAT,
  formatDate,
  formatDateTime,
  formatTime,
  withDateTimeFormat,
  type Clock,
  type DateOrder,
  type DateTimeFormat,
  type TimeZoneSetting,
} from '@/lib/datetime-format'
import { browserTimeZone, settingTimeZone, timeZoneOffsetLabel, timeZoneOptions, timeZoneShortLabel } from '@/lib/time-zone'
import {
  updateMyDateTimeFormat,
  updateOrgDateTimeFormat,
  type DateTimeFormatSettings,
} from '../../api/datetime-format'
import { useDateTimeFormatSettings } from '../DateTimeFormatScope'

// 15 September, 17:30 UTC, written in UTC: day and month can't be mixed up,
// and the sample shows the format whatever the zone.
const SAMPLE = Date.UTC(2026, 8, 15, 17, 30)
const UTC = { timeZone: 'UTC' }

const sample = (f: DateTimeFormat) => withDateTimeFormat(f, () => formatDateTime(SAMPLE, UTC))

// "Browser default" shows what this browser writes, so the choice is not a guess.
const browserDate = withDateTimeFormat(AUTO_FORMAT, () => formatDate(SAMPLE, UTC))
const browserTime = withDateTimeFormat(AUTO_FORMAT, () => formatTime(SAMPLE, UTC))

const DATE_LABELS: Record<DateOrder, string> = {
  auto: `Browser default (${browserDate})`,
  dmy: 'Day first: DD/MM/YYYY',
  mdy: 'Month first: MM/DD/YYYY',
  ymd: 'Year first: YYYY-MM-DD',
}
const CLOCK_LABELS: Record<Clock, string> = {
  auto: `Browser default (${browserTime})`,
  '24h': '24-hour: 17:30',
  '12h': '12-hour: 5:30 PM',
}
// The organization's choice, short, inside "Organization default (…)".
const DATE_SHORT: Record<DateOrder, string> = { auto: 'browser', dmy: 'DD/MM/YYYY', mdy: 'MM/DD/YYYY', ymd: 'YYYY-MM-DD' }
const CLOCK_SHORT: Record<Clock, string> = { auto: 'browser', '24h': '24-hour', '12h': '12-hour' }
const zoneShort = (z: TimeZoneSetting) => (z === 'auto' ? 'browser' : timeZoneShortLabel(z))

/** The zone a setting writes in, as people read it: "Dubai GMT+4"; the browser's for 'auto' or an unknown zone. */
const zoneSummary = (z: TimeZoneSetting) => timeZoneShortLabel(settingTimeZone(z))

// A person's choice may also be "follow the organization" (null on the server).
const FOLLOW_ORG = 'org'

function options<K extends string>(labels: Record<K, string>, orgLabel?: string) {
  const own = (Object.keys(labels) as K[]).map(value => ({ value: value as string, label: labels[value] }))
  return orgLabel ? [{ value: FOLLOW_ORG, label: `Organization default (${orgLabel})` }, ...own] : own
}

/**
 * The time zone choices: "Organization default" on a person's own choice
 * (`org` given), the browser's zone, then every IANA zone. A stored `value`
 * this browser does not list is offered under its raw name, so the field
 * still names it.
 */
function timeZoneChoices(org?: DateTimeFormat, value?: string): ComboboxOption[] {
  const browser = browserTimeZone()
  const head: ComboboxOption[] = [{
    value: 'auto',
    label: "Browser's time zone",
    chip: timeZoneShortLabel(browser),
    keywords: `browser ${browser} ${timeZoneOffsetLabel(browser)}`,
  }]
  if (org) head.unshift({ value: FOLLOW_ORG, label: `Organization default (${zoneShort(org.time_zone)})`, keywords: 'organization' })
  const zones = timeZoneOptions()
  if (value && value !== FOLLOW_ORG && value !== 'auto' && !zones.some(o => o.value === value)) head.push({ value, label: value })
  return [...head, ...zones]
}

interface FieldsProps {
  date: string
  time: string
  zone: string
  onChange: (change: { date?: string; time?: string; zone?: string }) => void
  disabled: boolean
  /** The organization's default, offered as "Organization default" on a person's own card. */
  org?: DateTimeFormat
  testIdPrefix: string
}

function DateTimeFormatFields({ date, time, zone, onChange, disabled, org, testIdPrefix }: FieldsProps) {
  return (
    <div className="flex flex-wrap gap-4">
      <FormField label="Date" className="w-full sm:w-80">
        <Combobox
          value={date}
          onChange={v => { if (v && v !== date) onChange({ date: v }) }}
          options={options(DATE_LABELS, org && DATE_SHORT[org.date_format])}
          searchable={false}
          disabled={disabled}
          className="w-full"
          aria-label="Date format"
          data-testid={`${testIdPrefix}-date`}
        />
      </FormField>
      <FormField label="Time" className="w-full sm:w-80">
        <Combobox
          value={time}
          onChange={v => { if (v && v !== time) onChange({ time: v }) }}
          options={options(CLOCK_LABELS, org && CLOCK_SHORT[org.time_format])}
          searchable={false}
          disabled={disabled}
          className="w-full"
          aria-label="Time format"
          data-testid={`${testIdPrefix}-time`}
        />
      </FormField>
      <FormField label="Time zone" className="w-full sm:w-80">
        <Combobox
          value={zone}
          onChange={v => { if (v && v !== zone) onChange({ zone: v }) }}
          options={timeZoneChoices(org, zone)}
          searchPlaceholder="Search time zones…"
          disabled={disabled}
          className="w-full"
          aria-label="Time zone"
          data-testid={`${testIdPrefix}-zone`}
        />
      </FormField>
    </div>
  )
}

/** `shown` picks the format the card is about: the person's own, or the organization's default. */
function useSave<T>(save: (v: T) => Promise<DateTimeFormatSettings>, shown: (s: DateTimeFormatSettings) => DateTimeFormat, errorMessage: string) {
  const queryClient = useQueryClient()
  return useMutationWithToast({
    mutationFn: save,
    successMessage: (updated: DateTimeFormatSettings) => {
      const f = shown(updated)
      return `Dates now read like ${sample(f)}, ${zoneSummary(f.time_zone)}`
    },
    errorMessage,
    invalidateKeys: [queryKeys.dateTimeFormat.current],
    // The scope at the app's root re-renders every page in the new format.
    onSuccess: (updated: DateTimeFormatSettings) => queryClient.setQueryData(queryKeys.dateTimeFormat.current, updated),
  })
}

const summaryOf = (f: DateTimeFormat) => `e.g. ${sample(f)} · ${zoneSummary(f.time_zone)}`

/**
 * Settings → Date and time: the person's own choice, which follows them into
 * every organization. Any member. `readOnly` while an operator is logged in as
 * an organization (the server refuses it too).
 */
export function MyDateTimeFormatSection({ readOnly = false }: { readOnly?: boolean }) {
  const query = useDateTimeFormatSettings()
  const save = useSave(updateMyDateTimeFormat, s => s.effective, 'Failed to save the date and time format')
  return (
    <SettingsCard
      title="Date and time"
      icon={<CalendarClock />}
      summary={query.data && summaryOf(query.data.effective)}
      description="How dates and times read for you, everywhere in the app, and in which time zone. Organization default follows what your organization's admins chose."
      data-testid="my-datetime-format"
    >
      <QueryBoundary query={query} what="date and time format">{s => (
        <DateTimeFormatFields
          date={s.user.date_format ?? FOLLOW_ORG}
          time={s.user.time_format ?? FOLLOW_ORG}
          zone={s.user.time_zone ?? FOLLOW_ORG}
          org={s.org}
          disabled={readOnly || save.isPending}
          testIdPrefix="my-datetime-format"
          onChange={c => {
            const pick = <V,>(v: string | undefined, kept: V | null) => (v === undefined ? kept : v === FOLLOW_ORG ? null : (v as V))
            save.mutate({
              date_format: pick<DateOrder>(c.date, s.user.date_format),
              time_format: pick<Clock>(c.time, s.user.time_format),
              time_zone: pick<TimeZoneSetting>(c.zone, s.user.time_zone),
            })
          }}
        />
      )}</QueryBoundary>
    </SettingsCard>
  )
}

/** Organization → Settings: the default for every member. Owner/admin. */
export function OrgDateTimeFormatSection() {
  const query = useDateTimeFormatSettings()
  const save = useSave(updateOrgDateTimeFormat, s => s.org, 'Failed to save the organization’s date and time format')
  return (
    <SettingsCard
      title="Date and time"
      icon={<CalendarClock />}
      summary={query.data && summaryOf(query.data.org)}
      description="How dates and times read for everyone in the organization, and in which time zone. Each person can choose their own in their Settings."
      data-testid="org-datetime-format"
    >
      <QueryBoundary query={query} what="date and time format">{s => (
        <DateTimeFormatFields
          date={s.org.date_format}
          time={s.org.time_format}
          zone={s.org.time_zone}
          disabled={save.isPending}
          testIdPrefix="org-datetime-format"
          onChange={c => save.mutate({
            date_format: (c.date ?? s.org.date_format) as DateOrder,
            time_format: (c.time ?? s.org.time_format) as Clock,
            time_zone: c.zone ?? s.org.time_zone,
          })}
        />
      )}</QueryBoundary>
    </SettingsCard>
  )
}
