import { useEffect, useState, type ReactNode } from 'react'
import { ApiError, getAuthConfig, type AuthConfig } from '@/api'
import { AuthScreen } from '@/components/auth/AuthCard'
import { AuthLoadCard } from '@/components/auth/AuthLoadCard'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { setPortalHost } from '@/lib/portal-host'

/** Waits before asking again when the server is briefly away (a rollout). */
const RETRY_MS = [300, 1000]

const NO_ANSWER = new Error('the server did not answer. Try again in a moment.')

/**
 * Asks the server whether this address is the Portal's host, and where that
 * is. A refusal (the documentation server has no such route) means no at once.
 * Null when there is no answer after the retries.
 */
async function askPortalHost(): Promise<Pick<AuthConfig, 'portal_host' | 'portal_url'> | null> {
  for (let attempt = 0; ; attempt++) {
    try {
      return await getAuthConfig()
    } catch (err) {
      if (err instanceof ApiError && err.status < 500) return {}
      if (attempt >= RETRY_MS.length) return null
      await new Promise(resolve => setTimeout(resolve, RETRY_MS[attempt]))
    }
  }
}

/**
 * Holds the app back until it knows which host it is on, so no route decides
 * before that. With no answer it says so and offers Retry: a guess would show
 * the team's pages on the Portal's host until the next reload.
 */
export function PortalHostGate({ children }: { children: ReactNode }) {
  const [state, setState] = useState<'asking' | 'known' | 'failed'>('asking')
  useEffect(() => {
    if (state !== 'asking') return
    let gone = false
    void askPortalHost().then(answer => {
      if (gone) return
      if (answer) setPortalHost(answer.portal_host === true, answer.portal_url)
      setState(answer ? 'known' : 'failed')
    })
    return () => { gone = true }
  }, [state])
  if (state === 'known') return children
  if (state === 'failed') {
    return <AuthScreen><AuthLoadCard failed={{ what: 'app', query: { error: NO_ANSWER, refetch: () => setState('asking') } }} /></AuthScreen>
  }
  return (
    <div className="min-h-screen bg-background flex items-center justify-center">
      <LoadingPlaceholder continues />
    </div>
  )
}
