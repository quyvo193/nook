import { useContext } from 'react'
import { Headphones } from 'reicon-react'
import { useHuddleParticipants } from './api'
import { HuddleContext } from './HuddleProvider'

/** A headphones icon after a sidebar row's name while somebody is in the conversation's call. */
export function HuddleMark({ conversationId, workspaceId }: { conversationId: string; workspaceId: string }) {
  if (!useContext(HuddleContext)) return null
  return <HuddleMarkInner conversationId={conversationId} workspaceId={workspaceId} />
}

function HuddleMarkInner({ conversationId, workspaceId }: { conversationId: string; workspaceId: string }) {
  const count = useHuddleParticipants(workspaceId, conversationId).length
  if (count === 0) return null
  return (
    <span data-slot="huddle-mark" className="ml-1 flex shrink-0 items-center text-primary" title={`Huddle: ${count} in it`}>
      <Headphones className="size-3.5" aria-label="Huddle going on" />
    </span>
  )
}
