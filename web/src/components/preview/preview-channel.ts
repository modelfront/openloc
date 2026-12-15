import { useCallback, useEffect, useRef, useState } from 'react'
import { useLatestRef } from '@/hooks/useLatestRef'

/**
 * A popped-out document preview runs in its own window (preview-window) and
 * follows the editor tab over a BroadcastChannel named for the job. The editor sends its
 * state whenever it changes and when a preview says hello; the preview sends
 * the segment a click in it names, which the editor opens.
 */

/** What the editor tab tells a popped-out preview. */
export interface PreviewEditorState {
  activeSegmentId: number | null
  /** The open segment's text as typed, and its source. */
  draftText: string
  sourceText: string
  /** Translations the editor has loaded, by segment id. */
  saved: [number, string][]
}

type Message =
  | { type: 'hello' }
  | { type: 'state'; state: PreviewEditorState }
  | { type: 'select'; segmentId: number }

/** Name of the job's channel, and of the window a pop out opens or reuses. */
export const previewChannelName = (jobId: number) => `openloc-preview-${jobId}`

export const previewPath = (projectId: number, jobId: number) => `/projects/${projectId}/jobs/${jobId}/preview`

function openChannel(jobId: number): BroadcastChannel | null {
  return typeof BroadcastChannel === 'undefined' ? null : new BroadcastChannel(previewChannelName(jobId))
}

/**
 * Editor side: keeps any popped-out preview of these jobs in step, each with
 * its own job's state, and opens the segments they name with onSelect. The
 * multi-file editor passes every file's job, so each file's window shows its
 * file, highlights the open segment when it is in that file, and is sent only
 * that file's rows.
 */
export function usePreviewBroadcast(states: ReadonlyMap<number, PreviewEditorState>, onSelect: (segmentId: number) => void): void {
  const channelsRef = useRef<Map<number, BroadcastChannel>>(new Map())
  const statesRef = useLatestRef(states)
  const onSelectRef = useLatestRef(onSelect)
  const jobKey = [...states.keys()].join(',')

  useEffect(() => {
    const channels = new Map<number, BroadcastChannel>()
    for (const id of jobKey.split(',').filter(Boolean).map(Number)) {
      const channel = openChannel(id)
      if (!channel) break
      channel.onmessage = (e: MessageEvent<Message>) => {
        const state = statesRef.current.get(id)
        if (e.data.type === 'hello' && state) channel.postMessage({ type: 'state', state } satisfies Message)
        else if (e.data.type === 'select') onSelectRef.current(e.data.segmentId)
      }
      channels.set(id, channel)
    }
    channelsRef.current = channels
    return () => {
      channelsRef.current = new Map()
      for (const channel of channels.values()) channel.close()
    }
  }, [jobKey, statesRef, onSelectRef])

  useEffect(() => {
    for (const [id, channel] of channelsRef.current) {
      const state = states.get(id)
      if (state) channel.postMessage({ type: 'state', state } satisfies Message)
    }
  }, [states])
}

/**
 * Preview side: the editor tab's state (null until an editor of the job
 * answers), and select, which asks the editor to open a segment.
 */
export function usePreviewReceiver(jobId: number): { state: PreviewEditorState | null; select: (segmentId: number) => void } {
  const [state, setState] = useState<PreviewEditorState | null>(null)
  const channelRef = useRef<BroadcastChannel | null>(null)

  useEffect(() => {
    const channel = openChannel(jobId)
    if (!channel) return
    channelRef.current = channel
    channel.onmessage = (e: MessageEvent<Message>) => {
      if (e.data.type === 'state') setState(e.data.state)
    }
    channel.postMessage({ type: 'hello' } satisfies Message)
    return () => {
      channelRef.current = null
      channel.close()
    }
  }, [jobId])

  const select = useCallback((segmentId: number) => {
    channelRef.current?.postMessage({ type: 'select', segmentId } satisfies Message)
  }, [])
  return { state, select }
}
