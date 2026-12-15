import type { ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { upsertQARule, upsertQARules, type QAProfileWithRules, type QARuleWrite } from '@/api'
import type { QaRule } from '@/types/generated'
import { queryKeys } from '@/lib/query-keys'
import { QA_CHECK_GROUPS, QA_CHECKS, groupState, groupWrites } from '@/lib/qa-checks'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { SlimCollapsibleSection } from '@/components/layout/SlimCollapsibleSection'
import { QARuleSeverityToggle } from '@/components/QARuleSeverityToggle'
import { QARegexRules } from '@/components/QARegexRules'
import { QACheckRow } from './QACheckRow'

/** `saved` in place of the rule with its id, or of the built-in rule of its check type. */
function withRule(rules: QaRule[], saved: QaRule): QaRule[] {
  const same = (r: QaRule) => r.id === saved.id || (saved.check_type !== 'regex' && r.check_type === saved.check_type)
  return rules.some(same) ? rules.map(r => (same(r) ? saved : r)) : [...rules, saved]
}

/**
 * The checks of a QA profile, in collapsible groups. Each group can switch all
 * its checks on or off, or put them all at one severity, in one request that
 * saves all of them or none.
 *
 * `checkExtras` adds an option row under a check while it is on, keyed by
 * check type: the page passes the terminology check's options this way. Each
 * one gets the check's rule and saves a new config for it through this
 * editor, so its save takes the same path as every other rule change.
 */
export type QACheckExtra = (ctx: {
  rule: QaRule
  saving: boolean
  saveConfig: (config: Record<string, unknown>) => void
}) => ReactNode

export function QARulesEditor({ profileId, rules, checkExtras }: {
  profileId: number
  rules: QaRule[]
  checkExtras?: Partial<Record<string, QACheckExtra>>
}) {
  const queryClient = useQueryClient()
  const detailKey = queryKeys.qaProfile.detail(profileId)
  // A save sends a rule's whole config, so the next one must start from the
  // rules just saved, not from the profile as last fetched.
  const store = (saved: QaRule[]) => queryClient.setQueryData<QAProfileWithRules>(detailKey,
    old => old && { ...old, rules: saved.reduce(withRule, old.rules) })

  const ruleMut = useMutationWithToast({
    mutationFn: (w: QARuleWrite) => upsertQARule(profileId, w.checkType, w.enabled, w.severity, w.config),
    successMessage: 'Rule updated',
    errorMessage: 'Failed to update rule',
    invalidateKeys: [detailKey],
    onSuccess: saved => store([saved]),
  })
  const groupMut = useMutationWithToast({
    mutationFn: (writes: QARuleWrite[]) => upsertQARules(profileId, writes),
    successMessage: saved => (saved.length === 1 ? 'Rule updated' : `${saved.length} rules updated`),
    errorMessage: 'Failed to update the rules',
    invalidateKeys: [detailKey],
    onSuccess: store,
  })
  const saving = ruleMut.isPending || groupMut.isPending

  const ruleMap = new Map(rules.map(r => [r.check_type, r]))
  const regexRules = rules.filter(r => r.check_type === 'regex')

  return (
    <div data-testid="qa-rules-panel" data-guide="quality.checks">
      {QA_CHECK_GROUPS.map(group => {
        const checks = QA_CHECKS.filter(c => c.group === group.id)
        const groupRegex = group.id === 'custom' ? regexRules : []
        const members = [
          ...checks.map(c => ({ enabled: ruleMap.get(c.type)?.enabled ?? false, severity: ruleMap.get(c.type)?.severity ?? 'warning' })),
          ...groupRegex,
        ]
        const state = groupState(members)
        return (
          <SlimCollapsibleSection key={group.id} title={group.label} variant="grouped" size="compact" defaultOpen
            description={'note' in group ? group.note : undefined}
            action={members.length > 0 && (
              <span role="group" aria-label={`All checks in ${group.label}`} data-guide="quality.group_actions" className="flex items-center gap-2" data-testid={`qa-group-actions-${group.id}`}>
                <span className="text-xs text-muted-foreground">All</span>
                <QARuleSeverityToggle enabled={state.enabled} severity={state.severity} disabled={saving}
                  onChange={next => groupMut.mutate(groupWrites(checks, ruleMap, groupRegex, next))} />
              </span>
            )}
            data-testid={`qa-group-${group.id}`}>
            <div className="divide-y divide-gray-200 dark:divide-gray-800">
              {checks.map(check => {
                const rule = ruleMap.get(check.type)
                const extra = rule && checkExtras?.[check.type]?.({
                  rule, saving,
                  saveConfig: config => ruleMut.mutate({ checkType: rule.check_type, enabled: rule.enabled, severity: rule.severity, config }),
                })
                return (
                  <QACheckRow key={check.type} check={check} rule={rule} saving={saving}
                    onSave={w => ruleMut.mutateAsync(w)} extra={extra} />
                )
              })}
            </div>
            {group.id === 'custom' && <QARegexRules profileId={profileId} rules={rules} />}
          </SlimCollapsibleSection>
        )
      })}
    </div>
  )
}
