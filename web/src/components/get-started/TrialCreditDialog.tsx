// The trial AI credit's dialog on the Start page: what one of its two credits
// is, the assistant's or translation's, and its Accept button, or Turn off
// while it is on. It sits beside the steps, not in Set up AI: turning the
// assistant's on can close that step.
import { useState } from 'react'
import type { GetStartedStatus } from '@/api/get-started'
import type { TrialAICreditUse } from '@/api/trial-ai-credit'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { TextLink } from '@/components/ui/text-link'
import { useSetTrialAICredit } from '@/hooks/useTrialAICredit'
import { regionCode, regionName } from '@/lib/regions'
import { creditAmount, creditLeft, creditUsedUp } from './AIStep'

/** What each credit pays for, and that the other one is apart. */
const FOR: Record<TrialAICreditUse, string> = {
  assistant: 'For the AI assistant in the chat here. AI translation has a free credit of its own.',
  translation: 'For AI translation in your projects: AI translates and checks your files. The AI assistant has a free credit of its own.',
}

const OFFER = 'We’re gifting you a free credit for secure AI, to help you get started without adding a key.'
const USED_UP = 'This credit is used up. Add your own key to go on.'

/** What a credit does while it is on. */
const RUNNING: Record<TrialAICreditUse, string> = {
  assistant: 'The AI assistant runs on this credit, without a key of your own.',
  translation: 'AI translates in your projects with this credit, without a key of your own.',
}

export function TrialCreditDialog({ status, use, open, onOpenChange }: {
  status: GetStartedStatus; use: TrialAICreditUse; open: boolean; onOpenChange: (open: boolean) => void
}) {
  const set = useSetTrialAICredit()
  const code = status.trial_ai_credit_area
  const area = code ? [`the ${regionName(code)}`, `the ${regionCode(code)}`] : undefined
  const saved = !!(use === 'assistant' ? status.trial_ai_credit_assistant_on : status.trial_ai_credit_translation_on)
  // Kept while the dialog fades out, so its button does not change on the way.
  const [on, setOn] = useState(saved)
  if (open && on !== saved) setOn(saved)
  return (
    <Dialog open={open} onOpenChange={onOpenChange} keepOpen={set.isPending}>
      <DialogContent className="sm:max-w-lg" data-testid="get-started-trial-dialog" data-use={use}>
        <DialogHeader>
          <DialogTitle>{`${on ? 'Your' : 'Get'} ${creditAmount(status, use)} free credit${use === 'translation' ? ' for translation' : ''}`}</DialogTitle>
          <DialogDescription>{!on ? OFFER : creditUsedUp(status, use) ? USED_UP : RUNNING[use]}</DialogDescription>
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
        <DialogFooter className="sm:items-center">
          {on && <span className="text-sm text-muted-foreground sm:mr-auto" data-testid="get-started-trial-left">{creditLeft(status, use)}</span>}
          <Button
            variant={on ? 'outline' : 'default'}
            onClick={() => set.mutate({ use, on: !on }, { onSuccess: () => onOpenChange(false) })}
            loading={set.isPending}
            data-testid={on ? 'get-started-trial-turn-off' : 'get-started-trial-accept'}
          >
            {on ? 'Turn off' : 'Accept'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
