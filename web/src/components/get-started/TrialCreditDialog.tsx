// The trial AI credit's dialog on the Start page: what one of its two credits
// is, the assistant's or translation's, and its switch. It sits beside the
// steps, not in Set up AI: turning the assistant's on can close that step.
import type { GetStartedStatus } from '@/api/get-started'
import type { TrialAICreditUse } from '@/api/trial-ai-credit'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Switch } from '@/components/ui/switch'
import { TextLink } from '@/components/ui/text-link'
import { useSetTrialAICredit } from '@/hooks/useTrialAICredit'
import { regionCode, regionName } from '@/lib/regions'
import { creditAmount, creditLeft } from './AIStep'

const ACCEPT = 'Accept free credit'

/** What each credit pays for, and that the other one is apart. */
const FOR: Record<TrialAICreditUse, string> = {
  assistant: 'For the AI assistant in the chat here. AI translation has a free credit of its own.',
  translation: 'For AI translation in your projects: AI translates and checks your files. The AI assistant has a free credit of its own.',
}

export function TrialCreditDialog({ status, use, open, onOpenChange }: {
  status: GetStartedStatus; use: TrialAICreditUse; open: boolean; onOpenChange: (open: boolean) => void
}) {
  const set = useSetTrialAICredit()
  const code = status.trial_ai_credit_area
  const area = code ? [`the ${regionName(code)}`, `the ${regionCode(code)}`] : undefined
  const on = use === 'assistant' ? status.trial_ai_credit_assistant_on : status.trial_ai_credit_translation_on
  return (
    <Dialog open={open} onOpenChange={onOpenChange} keepOpen={set.isPending}>
      <DialogContent className="sm:max-w-lg" data-testid="get-started-trial-dialog" data-use={use}>
        <DialogHeader>
          <DialogTitle>{`Get ${creditAmount(status, use)} free credit${use === 'translation' ? ' for translation' : ''}`}</DialogTitle>
          <DialogDescription>We’re gifting you a free credit for secure AI, to help you get started without adding a key.</DialogDescription>
        </DialogHeader>
        <ul className="list-disc space-y-1 pl-5 text-sm">
          <li data-testid="get-started-trial-for">{FOR[use]}</li>
          <li>
            {'Uses '}<TextLink href="https://aws.amazon.com/bedrock/" newTab underlined>Amazon Bedrock</TextLink>
            {` to access Claude models running on Amazon Web Services${area ? ` in ${area[0]}` : ''}.`}
          </li>
          <li>{`No data leaves Amazon Web Services${area ? ` or ${area[1]}` : ''}. No data is sent to Anthropic. No data is used for training.`}</li>
          <li>Provided as-is, and may be turned off at any time.</li>
        </ul>
        {status.trial_ai_credit_privacy_url && (
          <TextLink href={status.trial_ai_credit_privacy_url} newTab underlined className="w-fit text-sm">OpenLoc Privacy Policy</TextLink>
        )}
        <div className="flex items-center gap-3 text-sm font-medium">
          <Switch
            checked={!!on}
            onCheckedChange={checked => set.mutate({ use, on: checked })}
            disabled={set.isPending}
            aria-label={ACCEPT}
            data-testid="get-started-trial-on"
          />
          <span aria-hidden>{ACCEPT}</span>
          {on && <span className="ml-auto font-normal text-muted-foreground" data-testid="get-started-trial-left">{creditLeft(status, use)}</span>}
        </div>
      </DialogContent>
    </Dialog>
  )
}
