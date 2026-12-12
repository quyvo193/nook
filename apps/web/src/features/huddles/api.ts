import { type QueryClient, useQuery } from '@tanstack/react-query'
import { joinChatHuddle, listChatHuddles, syncChatHuddle } from '@orbit/api/generated/sdk.gen'
import type { HuddleJoin, HuddleList, HuddleParticipant } from '@orbit/api/generated/types.gen'
import { apiClient } from '@/api/client'

/**
 * Calls (huddles) of chat conversations. The server keeps who is in each call; the live socket's `huddle` signal
 * replaces a conversation's list (see `signals.ts`), and a resync reads them all again.
 */
export const huddlesKey = (workspaceId: string) => ['workspace', workspaceId, 'chat', 'huddles'] as const

const NOBODY: HuddleParticipant[] = []

export function useHuddleList(workspaceId: string, enabled = true) {
  return useQuery({
    queryKey: huddlesKey(workspaceId),
    queryFn: async () =>
      (await listChatHuddles({ client: apiClient, path: { workspace_id: workspaceId }, throwOnError: true })).data,
    enabled,
    staleTime: 60_000,
  })
}

/** Whether this server has calls; false while the list loads. */
export function useHuddlesEnabled(workspaceId: string): boolean {
  return useHuddleList(workspaceId).data?.enabled ?? false
}

/** Who is in a conversation's call now, first to join first. */
export function useHuddleParticipants(workspaceId: string, conversationId: string): HuddleParticipant[] {
  const { data } = useHuddleList(workspaceId)
  return data?.huddles.find((huddle) => huddle.conversation_id === conversationId)?.participants ?? NOBODY
}

/** Puts one conversation's participants into the cached list (a signal or a sync answer). */
export function setHuddleParticipants(queryClient: QueryClient, workspaceId: string, conversationId: string, participants: HuddleParticipant[]) {
  queryClient.setQueryData<HuddleList>(huddlesKey(workspaceId), (list) => {
    if (!list) return list
    const others = list.huddles.filter((huddle) => huddle.conversation_id !== conversationId)
    return { ...list, huddles: participants.length > 0 ? [...others, { conversation_id: conversationId, participants }] : others }
  })
}

export async function requestJoin(workspaceId: string, conversationId: string): Promise<HuddleJoin> {
  const { data } = await joinChatHuddle({
    client: apiClient,
    path: { workspace_id: workspaceId, conversation_id: conversationId },
    throwOnError: true,
  })
  return data
}

/** Asks the server to read the call from LiveKit now (after joining or leaving), and stores the answer. */
export async function requestSync(queryClient: QueryClient, workspaceId: string, conversationId: string) {
  try {
    const { data } = await syncChatHuddle({
      client: apiClient,
      path: { workspace_id: workspaceId, conversation_id: conversationId },
      throwOnError: true,
    })
    setHuddleParticipants(queryClient, workspaceId, conversationId, data.participants)
  } catch {
    // the webhook and the server's check every minute catch up
  }
}
