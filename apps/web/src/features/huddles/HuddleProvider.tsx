import { useQueryClient } from '@tanstack/react-query'
import { Room, RoomEvent } from 'livekit-client'
import { createContext, type ReactNode, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { useChatClient } from '@/features/chat/api/chatContext'
import { useWorkspace } from '@/features/workspaces/workspaceContext'
import { huddlesKey, requestJoin, requestSync, setHuddleParticipants, useHuddleList } from './api'
import { HuddlePanel } from './HuddlePanel'
import { onHuddleSignal } from './signals'

/** The call this tab is in: one at a time. */
export interface ActiveHuddle {
  conversationId: string
  title: string
  room: Room
}

interface HuddleContextValue {
  active: ActiveHuddle | null
  /** True while the tab asks for a token and connects. */
  joining: string | null
  join: (conversationId: string, title: string) => Promise<void>
  leave: () => void
}

/** `null` outside `HuddleProvider` (tests that render a header alone). */
export const HuddleContext = createContext<HuddleContextValue | null>(null)

export function useHuddle(): HuddleContextValue {
  const value = useContext(HuddleContext)
  if (!value) throw new Error('useHuddle must be used within HuddleProvider')
  return value
}

/** The browser refused the microphone or has none: the call goes on, muted. */
function microphoneProblem(error: unknown): string {
  const name = error instanceof Error ? error.name : ''
  if (name === 'NotAllowedError') return 'Nook may not use your microphone. Allow it in the browser to talk.'
  if (name === 'NotFoundError') return 'No microphone was found. You can listen and use the chat.'
  return 'The microphone could not start.'
}

/**
 * Calls of chat conversations (LiveKit): keeps the list of calls current from the live socket, and holds the call
 * that this tab is in, whose floating panel stays on every page. Mount inside `ChatProvider`.
 */
export function HuddleProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient()
  const workspaceId = useWorkspace().workspace.id
  const client = useChatClient()
  const enabled = useHuddleList(workspaceId, client !== null).data?.enabled ?? false
  const [active, setActive] = useState<ActiveHuddle | null>(null)
  const [joining, setJoining] = useState<string | null>(null)
  const activeRef = useRef<ActiveHuddle | null>(null)
  activeRef.current = active

  // the socket's signals, and a full read after it missed some
  useEffect(
    () =>
      onHuddleSignal((signalWorkspace, signal) => {
        if (signalWorkspace === workspaceId) setHuddleParticipants(queryClient, workspaceId, signal.conversation_id, signal.participants)
      }),
    [queryClient, workspaceId],
  )
  useEffect(() => {
    if (!client) return
    return client.subscribe((event) => {
      if (event.type === 'resync') void queryClient.invalidateQueries({ queryKey: huddlesKey(workspaceId) })
    })
  }, [client, queryClient, workspaceId])

  const leave = useCallback(() => {
    const current = activeRef.current
    if (!current) return
    void current.room.disconnect()
  }, [])

  const join = useCallback(
    async (conversationId: string, title: string) => {
      const current = activeRef.current
      if (current?.conversationId === conversationId) return
      if (current) await current.room.disconnect()
      setJoining(conversationId)
      const room = new Room({ adaptiveStream: true, dynacast: true })
      try {
        const ticket = await requestJoin(workspaceId, conversationId)
        room.once(RoomEvent.Disconnected, () => {
          setActive((now) => (now?.room === room ? null : now))
          void requestSync(queryClient, workspaceId, conversationId)
        })
        await room.connect(ticket.url, ticket.token)
        setActive({ conversationId, title, room })
        void requestSync(queryClient, workspaceId, conversationId)
        try {
          await room.localParticipant.setMicrophoneEnabled(true)
        } catch (error) {
          toast.error(microphoneProblem(error))
        }
      } catch (error) {
        void room.disconnect()
        const detail = error && typeof error === 'object' && 'detail' in error ? String(error.detail) : null
        toast.error(detail ?? 'Could not join the huddle. Check your connection and try again.')
      } finally {
        setJoining((now) => (now === conversationId ? null : now))
      }
    },
    [queryClient, workspaceId],
  )

  // leave the call when the workspace changes or the tab closes
  useEffect(() => () => void activeRef.current?.room.disconnect(), [workspaceId])
  useEffect(() => {
    const onUnload = () => void activeRef.current?.room.disconnect()
    window.addEventListener('pagehide', onUnload)
    return () => window.removeEventListener('pagehide', onUnload)
  }, [])

  const value = useMemo(() => ({ active: enabled ? active : null, joining, join, leave }), [enabled, active, joining, join, leave])
  return (
    <HuddleContext value={value}>
      {children}
      {active ? <HuddlePanel key={active.room.name || active.conversationId} huddle={active} onLeave={leave} /> : null}
    </HuddleContext>
  )
}
