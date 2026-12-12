import { type QueryClient, useQuery } from '@tanstack/react-query'
import { listChatHuddles } from '@orbit/api/generated/sdk.gen'
import type { HuddleList, HuddleParticipant } from '@orbit/api/generated/types.gen'

import { useOrbit } from '../orbit-context'

/**
 * Calls (huddles) of chat conversations, as on the web (`features/huddles`). The app shows who is in a call; joining
 * needs the native LiveKit SDK (a development build), which comes later, so it points to the web app.
 */
export const huddlesKey = (workspaceId: string) => ['workspace', workspaceId, 'chat', 'huddles'] as const

const NOBODY: HuddleParticipant[] = []

export function useHuddleParticipants(conversationId: string): { enabled: boolean; participants: HuddleParticipant[] } {
  const { client, workspaceId } = useOrbit()
  const { data } = useQuery({
    queryKey: huddlesKey(workspaceId),
    queryFn: async () => (await listChatHuddles({ client, path: { workspace_id: workspaceId }, throwOnError: true })).data,
    staleTime: 60_000,
  })
  return {
    enabled: data?.enabled ?? false,
    participants: data?.huddles.find((huddle) => huddle.conversation_id === conversationId)?.participants ?? NOBODY,
  }
}

/** The live socket's `huddle` signal: who is in a conversation's call now. */
export interface HuddleSignal {
  type: 'huddle'
  conversation_id: string
  participants: HuddleParticipant[]
}

export const isHuddleSignal = (event: unknown): event is HuddleSignal =>
  typeof event === 'object' && event !== null && (event as { type?: unknown }).type === 'huddle'

export function applyHuddleSignal(queryClient: QueryClient, workspaceId: string, signal: HuddleSignal) {
  queryClient.setQueryData<HuddleList>(huddlesKey(workspaceId), (list) => {
    if (!list) return list
    const others = list.huddles.filter((huddle) => huddle.conversation_id !== signal.conversation_id)
    return {
      ...list,
      huddles: signal.participants.length > 0 ? [...others, { conversation_id: signal.conversation_id, participants: signal.participants }] : others,
    }
  })
}
