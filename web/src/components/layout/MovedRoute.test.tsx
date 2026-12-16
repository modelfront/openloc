import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import { MemoryRouter, Navigate, Route, Routes, useLocation } from 'react-router-dom'
import { START_TRIAL_PATH } from '@/api/request'
import { SIGN_IN_PATH } from '@/lib/auth-paths'
import { GET_STARTED_PATH } from '@/lib/get-started'
import { MovedRoute } from './MovedRoute'

function Where() {
  const { pathname, search, hash } = useLocation()
  return <p data-testid="where">{pathname + search + hash}</p>
}

// The app's signed-in routes sit inside two catch-all parents (`/*`, then `*`),
// whose `*` param reaches every child route: the redirects are tested inside
// the same nesting.
function landsOn(at: string, routes: React.ReactNode) {
  render(
    <MemoryRouter initialEntries={[at]}>
      <Routes>
        <Route path="/*" element={
          <Routes>
            <Route path="*" element={
              <Routes>
                {routes}
                <Route path="*" element={<Where />} />
              </Routes>
            } />
          </Routes>
        } />
      </Routes>
    </MemoryRouter>,
  )
  return screen.getByTestId('where').textContent
}

// Bookmarks and shared links use old addresses, often with a filter. Which old
// addresses App.tsx keeps is pinned by the assistant's route registry test.
describe('MovedRoute', () => {
  it('sends an old address to the new one, keeping query and hash', () => {
    expect(landsOn('/ai/calls?job_id=7&kind=qe#top', <Route path="/ai/calls" element={<MovedRoute to="/ai/logs" />} />))
      .toBe('/ai/logs?job_id=7&kind=qe#top')
  })

  it('keeps the path after `from`, so a link to one item still opens it', () => {
    expect(landsOn('/llm-logs/a-b_c?x=1#d', <Route path="/llm-logs/*" element={<MovedRoute from="/llm-logs" to="/logs" />} />))
      .toBe('/logs/a-b_c?x=1#d')
  })

  it('sends the bare old address of a `from` route to the bare new one', () => {
    expect(landsOn('/llm-logs?kind=qe', <Route path="/llm-logs/*" element={<MovedRoute from="/llm-logs" to="/logs" />} />))
      .toBe('/logs?kind=qe')
  })
})

// The redirect routes App.tsx declares with a literal or a path constant as
// target, each mounted in the app's nesting, so a wrong target or a lost path
// in App.tsx fails here.
const PATHS: Record<string, string> = { GET_STARTED_PATH, SIGN_IN_PATH, START_TRIAL_PATH }
const appSource = readFileSync(resolve(__dirname, '../../App.tsx'), 'utf8')
const appRedirects = [...appSource.matchAll(/<Route path="([^"]+)" element=\{<(MovedRoute|Navigate)([^>]*)\/>\} \/>/g)]
  .map(([, path, kind, props]) => {
    const prop = (name: string) => props.match(new RegExp(`${name}="([^"]+)"`))?.[1]
    return { path, kind, to: prop('to') ?? PATHS[props.match(/to=\{(\w+)\}/)?.[1] ?? ''], from: prop('from') }
  })
  .filter((r): r is typeof r & { to: string } => r.to !== undefined)

describe('App.tsx redirects', () => {
  it('reads the redirect routes from App.tsx', () => {
    expect(appRedirects.length).toBeGreaterThanOrEqual(8)
  })

  it.each([
    ['/llm-logs?kind=qe#x', '/logs?kind=qe#x'],
    ['/llm-logs/a-b_c?x=1', '/logs/a-b_c?x=1'],
    ['/llm-calls?job_id=7', '/logs?job_id=7'],
    ['/platform/llm-logs?y=2', '/platform/logs?y=2'],
    ['/platform/llm-calls', '/platform/logs'],
    ['/debug/llm', '/platform/logs'],
    ['/mt/calls?job_id=3', '/mt/logs?job_id=3'],
    ['/ai/calls', '/ai/logs'],
    ['/login?error=x&next=%2Fprojects', '/signin?error=x&next=%2Fprojects'],
    ['/start-trial?a=1', '/free-trial?a=1'],
    ['/get-started?a=1', '/start?a=1'],
  ])('sends %s to %s', (from, to) => {
    const routes = appRedirects.map(r => (
      <Route key={r.path} path={r.path} element={r.kind === 'Navigate'
        ? <Navigate to={r.to} replace />
        : <MovedRoute to={r.to} from={r.from} />} />
    ))
    expect(landsOn(from, routes)).toBe(to)
  })
})
