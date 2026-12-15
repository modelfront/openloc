import type { AssistantStatus } from '@/api'

const PROVIDERS = ['claude', 'openai', 'azure', 'gemini', 'langdock']

/** A GET /api/chat/ready answer: `keyed` names the providers holding a key (Claude when ready, by default). */
export function assistantStatus(ready: boolean, keyed: string[] = ready ? ['claude'] : []): AssistantStatus {
  return { assistant_ready: ready, providers: PROVIDERS.map(provider => ({ provider, has_key: keyed.includes(provider) })) }
}
