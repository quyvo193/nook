import {
  isTrackReference,
  RoomAudioRenderer,
  RoomContext,
  type TrackReferenceOrPlaceholder,
  useAudioPlayback,
  useConnectionState,
  useIsSpeaking,
  useLocalParticipant,
  useTracks,
  VideoTrack,
} from '@livekit/components-react'
import { ConnectionState, type Participant, Track } from 'livekit-client'
import { useState } from 'react'
import { CallSlash, Headphones, Expand, MicrophoneSlash, Microphone, Minimize, ScreenShare, Video, VideoOff } from 'reicon-react'
import { toast } from 'sonner'
import { cn } from 'cn'
import { Tip } from '@/components/common/Tip'
import { UserAvatar } from '@/components/common/UserAvatar'
import { Button } from '@/components/ui/button'
import { useMembers } from '@/features/workspaces/api'
import type { User } from '@/features/workspaces/models'
import { useWorkspace } from '@/features/workspaces/workspaceContext'
import type { ActiveHuddle } from './HuddleProvider'

/**
 * The floating panel of the call this tab is in: everybody's camera (or avatar), who speaks, and the buttons for the
 * microphone, the camera, screen sharing and leaving. It stays on every page; it grows to most of the window.
 */
export function HuddlePanel({ huddle, onLeave }: { huddle: ActiveHuddle; onLeave: () => void }) {
  return (
    <RoomContext value={huddle.room}>
      <PanelBody huddle={huddle} onLeave={onLeave} />
      <RoomAudioRenderer />
    </RoomContext>
  )
}

function PanelBody({ huddle, onLeave }: { huddle: ActiveHuddle; onLeave: () => void }) {
  const [large, setLarge] = useState(false)
  const workspaceId = useWorkspace().workspace.id
  const people = useMembers(workspaceId).data ?? []
  const state = useConnectionState()
  const { canPlayAudio, startAudio } = useAudioPlayback()
  const tracks = useTracks(
    [
      { source: Track.Source.Camera, withPlaceholder: true },
      { source: Track.Source.ScreenShare, withPlaceholder: false },
    ],
    { onlySubscribed: false },
  )
  const screens = tracks.filter((track) => track.source === Track.Source.ScreenShare && isTrackReference(track))
  const cameras = tracks.filter((track) => track.source === Track.Source.Camera)
  const count = cameras.length

  return (
    <section
      data-slot="huddle-panel"
      data-large={large || undefined}
      aria-label={`Huddle in ${huddle.title}`}
      className={cn(
        'fixed z-40 flex flex-col overflow-hidden rounded-xl border border-border bg-popover text-popover-foreground shadow-lg',
        large ? 'inset-4 min-[900px]:inset-10' : 'bottom-16 left-3 w-80 max-[899px]:inset-x-2 max-[899px]:bottom-[calc(5rem+env(safe-area-inset-bottom,0px))] max-[899px]:w-auto',
      )}
    >
      <header className="flex h-10 shrink-0 items-center gap-2 border-b border-border pr-1 pl-3">
        <Headphones size={16} className="shrink-0 text-primary" />
        <span className="min-w-0 flex-1 truncate text-sm font-medium">{huddle.title}</span>
        <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
          {state === ConnectionState.Reconnecting ? 'Reconnecting…' : `${count} ${count === 1 ? 'person' : 'people'}`}
        </span>
        <Tip label={large ? 'Make smaller' : 'Make larger'} side="top">
          <Button type="button" variant="ghost" size="icon-sm" className="text-muted-foreground" aria-label={large ? 'Make the huddle smaller' : 'Make the huddle larger'} onClick={() => setLarge(!large)}>
            {large ? <Minimize size={16} /> : <Expand size={16} />}
          </Button>
        </Tip>
      </header>

      <div className={cn('min-h-0 flex-1 overflow-y-auto p-2', large ? 'flex flex-col gap-2' : '')}>
        {screens.length > 0 ? (
          <div className={cn('grid gap-2', large ? 'min-h-0 flex-1' : 'mb-2')}>
            {screens.map((track) => (
              <Tile key={track.publication?.trackSid} track={track} people={people} screen large={large} />
            ))}
          </div>
        ) : null}
        <div className={cn('grid gap-2', large ? 'grid-cols-[repeat(auto-fill,minmax(220px,1fr))]' : 'grid-cols-2')}>
          {cameras.map((track) => (
            <Tile key={track.participant.identity} track={track} people={people} large={large} />
          ))}
        </div>
      </div>

      {!canPlayAudio ? (
        <button type="button" className="mx-2 mb-2 rounded-md bg-primary/10 px-3 py-2 text-left text-xs text-primary hover:bg-primary/15" onClick={() => void startAudio()}>
          Your browser paused the sound. Click to hear the others.
        </button>
      ) : null}
      <Controls onLeave={onLeave} />
    </section>
  )
}

function personOf(participant: Participant, people: User[]): User | undefined {
  return people.find((person) => person.id === participant.identity)
}

function Tile({ track, people, screen = false, large }: { track: TrackReferenceOrPlaceholder; people: User[]; screen?: boolean; large: boolean }) {
  const participant = track.participant
  const speaking = useIsSpeaking(participant)
  const person = personOf(participant, people)
  const name = person?.name ?? participant.name ?? 'Someone'
  const showVideo = isTrackReference(track) && !track.publication.isMuted
  const muted = !screen && !participant.isMicrophoneEnabled
  return (
    <div
      data-slot="huddle-tile"
      data-speaking={(speaking && !screen) || undefined}
      className={cn(
        'relative flex aspect-video items-center justify-center overflow-hidden rounded-lg bg-muted ring-2 ring-transparent transition-[box-shadow] duration-150 data-speaking:ring-primary',
        screen && large && 'aspect-auto h-full',
      )}
    >
      {showVideo ? (
        <VideoTrack trackRef={track} className={cn('size-full', screen ? 'object-contain' : 'object-cover')} />
      ) : (
        <UserAvatar user={person} name={name} size={large ? 64 : 36} />
      )}
      <span className="absolute bottom-1 left-1 flex max-w-[calc(100%-0.5rem)] items-center gap-1 rounded bg-background/80 px-1.5 py-0.5 text-[11px] font-medium">
        {muted ? <MicrophoneSlash size={12} className="shrink-0 text-muted-foreground" aria-label="Muted" /> : null}
        <span className="truncate">{screen ? `${name}'s screen` : participant.isLocal ? `${name} (you)` : name}</span>
      </span>
    </div>
  )
}

const canShareScreen = typeof navigator !== 'undefined' && typeof navigator.mediaDevices?.getDisplayMedia === 'function'

function Controls({ onLeave }: { onLeave: () => void }) {
  const { localParticipant, isMicrophoneEnabled, isCameraEnabled, isScreenShareEnabled } = useLocalParticipant()
  const [busy, setBusy] = useState<string | null>(null)
  const run = (key: string, action: () => Promise<unknown>, problem: string) => async () => {
    setBusy(key)
    try {
      await action()
    } catch (error) {
      // closing the browser's screen picker is no problem
      if (!(error instanceof Error && error.name === 'NotAllowedError' && key === 'screen')) toast.error(problem)
    } finally {
      setBusy(null)
    }
  }
  return (
    <div className="flex shrink-0 items-center justify-center gap-2 border-t border-border p-2">
      <ToggleButton
        label={isMicrophoneEnabled ? 'Mute' : 'Unmute'}
        on={isMicrophoneEnabled}
        disabled={busy === 'mic'}
        onClick={run('mic', () => localParticipant.setMicrophoneEnabled(!isMicrophoneEnabled), 'The microphone could not start. Check the browser permission.')}
      >
        {isMicrophoneEnabled ? <Microphone size={18} /> : <MicrophoneSlash size={18} />}
      </ToggleButton>
      <ToggleButton
        label={isCameraEnabled ? 'Turn camera off' : 'Turn camera on'}
        on={isCameraEnabled}
        disabled={busy === 'camera'}
        onClick={run('camera', () => localParticipant.setCameraEnabled(!isCameraEnabled), 'The camera could not start. Check the browser permission.')}
      >
        {isCameraEnabled ? <Video size={18} /> : <VideoOff size={18} />}
      </ToggleButton>
      {canShareScreen ? (
        <ToggleButton
          label={isScreenShareEnabled ? 'Stop sharing' : 'Share screen'}
          on={isScreenShareEnabled}
          disabled={busy === 'screen'}
          onClick={run('screen', () => localParticipant.setScreenShareEnabled(!isScreenShareEnabled, { audio: true }), 'Screen sharing could not start.')}
        >
          <ScreenShare size={18} />
        </ToggleButton>
      ) : null}
      <Button type="button" variant="destructive" className="ml-2" onClick={onLeave}>
        <CallSlash size={16} />
        Leave
      </Button>
    </div>
  )
}

function ToggleButton({ label, on, disabled, onClick, children }: { label: string; on: boolean; disabled?: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <Tip label={label} side="top">
      <Button type="button" variant={on ? 'secondary' : 'outline'} size="icon" aria-label={label} aria-pressed={on} disabled={disabled} className={cn(!on && 'text-muted-foreground')} onClick={onClick}>
        {children}
      </Button>
    </Tip>
  )
}
