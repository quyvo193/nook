import { useContext } from 'react'
import { Headphones } from 'reicon-react'
import { Tip } from '@/components/common/Tip'
import { UserAvatarStack } from '@/components/common/UserAvatar'
import { Button } from '@/components/ui/button'
import type { Conversation } from '@/features/chat/api/types'
import { useMembers } from '@/features/workspaces/api'
import { useHuddleParticipants, useHuddlesEnabled } from './api'
import { HuddleContext } from './HuddleProvider'

/**
 * The huddle button of a conversation's header: start a call, or join the one going on (with the avatars of who is
 * in it), or leave it. Nothing when the server has no calls, outside `HuddleProvider`, and for a conversation that
 * the user cannot talk in.
 */
export function HuddleButton({ conversation, title, workspaceId }: { conversation: Conversation; title: string; workspaceId: string }) {
  const huddle = useContext(HuddleContext)
  if (!huddle || conversation.archived || !conversation.isMember) return null
  return <HuddleButtonInner conversationId={conversation.id} title={title} workspaceId={workspaceId} />
}

function HuddleButtonInner({ conversationId, title, workspaceId }: { conversationId: string; title: string; workspaceId: string }) {
  const huddle = useContext(HuddleContext)!
  const enabled = useHuddlesEnabled(workspaceId)
  const participants = useHuddleParticipants(workspaceId, conversationId)
  const people = useMembers(workspaceId).data ?? []
  if (!enabled) return null
  const here = huddle.active?.conversationId === conversationId
  const joining = huddle.joining === conversationId
  if (here) {
    return (
      <Tip label="Leave the huddle" side="bottom">
        <Button type="button" variant="secondary" size="sm" className="text-primary" aria-label={`Leave the huddle in ${title}`} onClick={huddle.leave}>
          <Headphones size={16} />
          In huddle
        </Button>
      </Tip>
    )
  }
  if (participants.length > 0) {
    const users = participants.flatMap((p) => people.filter((person) => person.id === p.user_id))
    return (
      <Tip label={`Join the huddle (${participants.length} in it)`} side="bottom">
        <Button type="button" variant="outline" size="sm" disabled={joining} aria-label={`Join the huddle in ${title}`} onClick={() => void huddle.join(conversationId, title)}>
          <UserAvatarStack users={users} size={16} max={3} />
          {joining ? 'Joining…' : 'Join'}
        </Button>
      </Tip>
    )
  }
  return (
    <Tip label="Start a huddle" side="bottom">
      <Button type="button" variant="ghost" size="icon" className="text-muted-foreground" disabled={joining} aria-label={`Start a huddle in ${title}`} onClick={() => void huddle.join(conversationId, title)}>
        <Headphones size={20} />
      </Button>
    </Tip>
  )
}
