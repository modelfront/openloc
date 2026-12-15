import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ShieldCheck } from 'lucide-react'
import { Combobox } from '@/components/ui/combobox'
import { SaveStatus } from '@/components/ui/save-status'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { QueryBoundary } from '@/components/layout/QueryBoundary'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { useSavedFlash } from '@/hooks/useSavedFlash'
import { queryKeys } from '@/lib/query-keys'
import { getAuthConfig, listSignInRules, previewSignInRule, setSignInRule, type SignInRequirement, type SignInRule, type SignInRuleImpact, type SignInScope } from '../../api'
import ConfirmDialog from '@/components/ConfirmDialog'

const REQUIREMENT_LABEL: Record<SignInRequirement, string> = {
  '2fa': 'Two-step sign-in',
  google: 'Google only',
  microsoft: 'Microsoft only',
}

const ORG_SCOPES: { scope: SignInScope; label: string }[] = [
  { scope: 'org', label: 'Everyone' },
  { scope: 'team', label: 'Team' },
  { scope: 'customers', label: 'Customers' },
]

function useSignInRules() {
  return useQuery({ queryKey: queryKeys.orgSettings.signInRules, queryFn: listSignInRules })
}

/**
 * One scope's rule: how its people must sign in. Saves on change; clearing
 * removes the rule. The server refuses a rule that would lock out the person
 * saving it, or put two providers on the same people, and says why.
 */
function SignInRulePicker({ scope, vendorTenantId, rules, label }: {
  scope: SignInScope
  vendorTenantId?: number
  rules: SignInRule[]
  label: string
}) {
  const queryClient = useQueryClient()
  const config = useQuery({ queryKey: queryKeys.auth.config, queryFn: getAuthConfig })
  const [saved, flashSaved] = useSavedFlash()
  const current = rules.find(r => r.scope === scope && (vendorTenantId == null || r.vendor_tenant_id === vendorTenantId))?.requirement
  const save = useMutationWithToast({
    mutationFn: (req: SignInRequirement | 'none') => setSignInRule(scope, req, vendorTenantId),
    // "Saved ✓" beside the picker says it worked.
    successMessage: () => null,
    errorMessage: 'The sign-in rule was not saved',
    onSuccess: updated => {
      queryClient.setQueryData(queryKeys.orgSettings.signInRules, updated)
      flashSaved()
    },
  })
  // A new rule asks first: it takes effect at once for everyone it covers.
  const [confirm, setConfirm] = useState<{ req: SignInRequirement; impact: SignInRuleImpact } | null>(null)
  const preview = useMutationWithToast({
    mutationFn: (req: SignInRequirement) => previewSignInRule(scope, req, vendorTenantId).then(impact => ({ req, impact })),
    successMessage: () => null,
    errorMessage: 'The sign-in rule was not saved',
    onSuccess: setConfirm,
  })
  const pick = (v: string) => {
    if (v === (current ?? '')) return
    if (!v) save.mutate('none')
    else preview.mutate(v as SignInRequirement)
  }
  const offered: SignInRequirement[] = ['2fa']
  if (config.data?.google_enabled || current === 'google') offered.push('google')
  if (config.data?.microsoft_enabled || current === 'microsoft') offered.push('microsoft')

  return (
    <div className="flex items-center gap-3">
      <span className="w-28 shrink-0 text-sm text-gray-900 dark:text-gray-100">{label}</span>
      <Combobox
        value={current ?? ''}
        onChange={pick}
        options={offered.map(r => ({ value: r, label: REQUIREMENT_LABEL[r] }))}
        placeholder="Any sign-in"
        clearable
        searchable={false}
        disabled={save.isPending || preview.isPending}
        aria-label={`Sign-in rule: ${label}`}
        className="w-60"
        data-testid={`sign-in-rule-${scope}`}
      />
      <SaveStatus saving={save.isPending} saved={saved} />
      {confirm && (
        <ConfirmDialog
          open
          onOpenChange={open => { if (!open) setConfirm(null) }}
          title={`${REQUIREMENT_LABEL[confirm.req]} for ${label}?`}
          description={impactText(confirm.req, confirm.impact)}
          actionLabel="Require it"
          variant="default"
          onConfirm={() => { save.mutate(confirm.req); setConfirm(null) }}
          testId="sign-in-rule-confirm"
        />
      )}
    </div>
  )
}

const people = (n: number) => `${n} ${n === 1 ? 'person' : 'people'}`

/** What saving a rule does to the people it adds, in the confirmation. */
export function impactText(req: SignInRequirement, impact: SignInRuleImpact): string {
  if (impact.people === 0) {
    return 'This adds nobody. The group is empty, or another rule covers its people already.'
  }
  if (req !== '2fa') {
    const provider = req === 'google' ? 'Google' : 'Microsoft'
    return `${people(impact.people)} must sign in with ${provider}. Anyone signed in another way is stopped at their next click and signs in again with ${provider}.`
  }
  const covered = `${people(impact.people)} must use two-step sign-in, or sign in with Google or Microsoft.`
  if (impact.without_two_step === 0) {
    return `${covered} All of them meet it already.`
  }
  const n = impact.without_two_step
  return `${covered} ${n} of them ${n === 1 ? 'signs' : 'sign'} in with a password and ${n === 1 ? 'has' : 'have'} two-step sign-in off: they must set it up at their next click before they can go on.`
}

/** Organization › Settings: how the team, the customers or everyone must sign in. Owner/admin. */
export function SignInRulesSection() {
  const rules = useSignInRules()
  const vendorRules = rules.data?.filter(r => r.scope === 'vendor').length ?? 0
  return (
    <SettingsCard
      title="Sign-in"
      icon={<ShieldCheck />}
      summary={rules.data && (rules.data.length === 0 ? 'Any sign-in' : `${rules.data.length} ${rules.data.length === 1 ? 'rule' : 'rules'}`)}
      data-testid="sign-in-rules"
    >
      <QueryBoundary query={rules} what="sign-in rules">{data => (
        <div className="space-y-3">
          {ORG_SCOPES.map(s => <SignInRulePicker key={s.scope} scope={s.scope} label={s.label} rules={data} />)}
          {vendorRules > 0 && (
            <p className="text-xs text-gray-500 dark:text-gray-400">
              {vendorRules === 1 ? 'One vendor has its own rule' : `${vendorRules} vendors have their own rule`}, on its page.
            </p>
          )}
        </div>
      )}</QueryBoundary>
    </SettingsCard>
  )
}

/** A vendor org's page: how its members must sign in. Owner/admin, like the page. */
export function VendorSignInRuleSection({ vendorTenantId }: { vendorTenantId: number }) {
  const rules = useSignInRules()
  return (
    <SettingsCard title="Sign-in" icon={<ShieldCheck />} data-testid="vendor-sign-in-rule">
      <QueryBoundary query={rules} what="sign-in rule">{data => (
        <SignInRulePicker scope="vendor" vendorTenantId={vendorTenantId} label="Vendor members" rules={data} />
      )}</QueryBoundary>
    </SettingsCard>
  )
}
