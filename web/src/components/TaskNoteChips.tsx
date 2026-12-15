// What the CAT editor's task in progress carries for whoever works it, as two
// chips beside the toolbar buttons: the comment the previous step left on
// completing, and what the step's last AI run sent and left out. Each opens
// its text in a popover, so neither costs the segment grid a row.

import { useState } from 'react'
import { MessageSquare, Sparkles } from 'lucide-react'
import type { JobStepAssignment } from '../api'
import { HANDOFF_NOTE_TITLE, type CurrentTask } from '../lib/current-task'
import { aiRunShortText, skippedLines } from '../lib/ai-run-summary'
import { readStorage, writeStorage } from '../lib/safe-storage'
import { isAutomatedStep } from '../lib/workflow-steps'
import { ChipButton } from '@/components/ui/chip'
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover'

export interface TaskNoteChipsProps {
  task: CurrentTask
  steps: JobStepAssignment[]
}

export function TaskNoteChips({ task, steps }: TaskNoteChipsProps) {
  const step = task.step?.status === 'in_progress' ? task.step : null
  if (!step) return null
  return (
    <>
      {/* Keyed by task and note: a new comment while the editor stays open
          mounts a fresh chip, which opens by itself unless already read. */}
      {step.handoff_note && (
        <HandoffNoteChip key={handoffSeenKey(step.id, step.handoff_note)} step={step} steps={steps} note={step.handoff_note} />
      )}
      {step.ai_last_run && <AIRunChip summary={step.ai_last_run} />}
    </>
  )
}

/** The storage key that marks a task's hand-off note as read. A new note on
 *  the same task (the step came back round) has other text, so it opens again. */
export function handoffSeenKey(stepId: number, note: string): string {
  let h = 0
  for (let i = 0; i < note.length; i++) h = (h * 31 + note.charCodeAt(i)) | 0
  return `handoff-note-seen:${stepId}:${h}`
}

/** "Comment from Translation": the last step before this one that a person
 *  works names the chip. An automated step only passes the comment on. */
function previousStepName(step: JobStepAssignment, steps: JobStepAssignment[]): string | undefined {
  return steps
    .filter(s => s.step_order < step.step_order && !isAutomatedStep(s.step_type))
    .sort((a, b) => b.step_order - a.step_order)[0]?.step_name
}

function HandoffNoteChip({ step, steps, note }: { step: JobStepAssignment; steps: JobStepAssignment[]; note: string }) {
  const key = handoffSeenKey(step.id, note)
  // The comment is meant to be read before the work starts: it opens by itself
  // the first time this person opens the task, and stays a chip after that.
  const [open, setOpen] = useState(() => readStorage(key) === null)
  const onOpenChange = (next: boolean) => {
    if (!next) writeStorage(key, '1')
    setOpen(next)
  }
  const from = previousStepName(step, steps)
  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger render={
        <ChipButton color="blue" icon={<MessageSquare />} data-testid="task-handoff-chip" />
      }>
        {from ? `Comment from ${from}` : 'Comment'}
      </PopoverTrigger>
      <PopoverContent align="end" size="compact" className="w-80" data-testid="task-handoff-note">
        <PopoverTitle>{HANDOFF_NOTE_TITLE}</PopoverTitle>
        <p className="whitespace-pre-wrap wrap-anywhere">{note}</p>
      </PopoverContent>
    </Popover>
  )
}

function AIRunChip({ summary }: { summary: NonNullable<JobStepAssignment['ai_last_run']> }) {
  const lines = skippedLines(summary.skipped)
  return (
    <Popover>
      <PopoverTrigger render={
        <ChipButton icon={<Sparkles />} data-testid="task-ai-run-chip" tooltip="Last AI run" />
      }>
        {aiRunShortText(summary)}
      </PopoverTrigger>
      <PopoverContent align="end" size="compact" className="w-80" data-testid="task-ai-run-note">
        <PopoverTitle>Last AI run</PopoverTitle>
        <p>{summary.sent === 0 ? 'Nothing sent to the AI' : `${summary.sent.toLocaleString()} sent to the AI`}</p>
        {lines.length > 0 && (
          <div>
            <p>Skipped:</p>
            <ul className="list-disc pl-4">
              {lines.map(line => <li key={line}>{line}</li>)}
            </ul>
          </div>
        )}
      </PopoverContent>
    </Popover>
  )
}
