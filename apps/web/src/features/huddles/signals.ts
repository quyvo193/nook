import type { HuddleParticipant } from '@orbit/api/generated/types.gen'

/** The live socket's `huddle` signal: who is in a conversation's call now. */
export interface HuddleSignal {
  type: 'huddle'
  conversation_id: string
  participants: HuddleParticipant[]
}

type Listener = (workspaceId: string, signal: HuddleSignal) => void

const listeners = new Set<Listener>()

/** The chat client calls it for each `huddle` signal of its socket; `HuddleProvider` listens. */
export function emitHuddleSignal(workspaceId: string, signal: HuddleSignal) {
  for (const listener of [...listeners]) listener(workspaceId, signal)
}

export function onHuddleSignal(listener: Listener): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export const isHuddleSignal = (event: { type?: unknown }): event is HuddleSignal => event.type === 'huddle'
