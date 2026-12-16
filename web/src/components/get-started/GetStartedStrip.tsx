// The strip at the top of every page but Start's own, while a step is
// left: the next step and a link to Start. It stays until setup is finished.
// When a step sent the person to another page (a trip), it names that step,
// and on the step's page the guide marks the control to use. A test
// organization has no strip, since the strip speaks of real work; its Start page
// and the marks work as anywhere.
import { useEffect, useRef } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Rocket } from 'lucide-react'
import { getMe } from '@/api'
import { SessionBanner, SessionBannerAction } from '@/components/layout/SessionBanner'
import { useGetStarted } from '@/hooks/useGetStarted'
import { useRefreshOnFocus } from '@/hooks/useRefreshOnFocus'
import { runGuide, stopGuide } from '@/lib/guide'
import { queryKeys } from '@/lib/query-keys'
import {
  currentTrip, endTrip, GET_STARTED_PATH, guideLeft, openStep, stripLine, TRIPS, tripPathname, tripStep, type Trip,
} from '@/lib/get-started'

export function GetStartedStrip() {
  const location = useLocation()
  const navigate = useNavigate()
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const { data, refetch } = useGetStarted()
  const onSetup = location.pathname === GET_STARTED_PATH
  // Read again on every render: a step starts the trip right before it
  // navigates, and the strip's own buttons end it.
  const stored = currentTrip()
  // A trip is over on the Start page, where the card takes over, and
  // once its step is finished: the strip then names the open step.
  const over = onSetup || (!!stored && !!data && !data.steps.some(st => st.id === tripStep(stored) && st.state === 'todo'))
  const trip = over ? null : stored
  const marked = useRef<Trip | null>(null)

  useEffect(() => {
    if (!over) return
    endTrip()
    marked.current = null
  }, [over])

  const show = !onSetup && guideLeft(data)
  // A step done on another page ticks on the server: ask again on each page.
  useEffect(() => {
    if (show) void refetch()
  }, [location.pathname]) // eslint-disable-line react-hooks/exhaustive-deps -- only a new page asks again, not every answer

  // An AI tool connects in another window: ask again when the person is back.
  // Also on the Start page, for the card there: the strip is always mounted.
  useRefreshOnFocus(() => { if (guideLeft(data)) void refetch() })

  const onPage = show && !!trip && location.pathname === tripPathname(trip)
  // Mark the control once per trip, when its page is open.
  useEffect(() => {
    if (!onPage || marked.current === trip) return
    marked.current = trip
    const t = TRIPS[trip!]
    runGuide([{ anchor: t.anchor, title: t.title, body: t.body }], navigate, undefined, { interactive: true })
  }, [onPage, trip, navigate])

  if (!show || me?.test_of != null) return null
  const s = data!
  const backToSetup = () => {
    stopGuide()
    endTrip()
    marked.current = null
    navigate(GET_STARTED_PATH)
  }
  return (
    <SessionBanner
      tone="blue"
      icon={Rocket}
      data-testid="get-started-strip"
      action={<SessionBannerAction onClick={backToSetup}>Start</SessionBannerAction>}
    >
      {stripLine(trip ? tripStep(trip) : openStep(s)!.id)}
    </SessionBanner>
  )
}
