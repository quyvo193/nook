import { Alert, Platform, Pressable } from 'react-native'

import { useHuddleParticipants } from '../../data/huddles'
import { Text } from '../../ui'

/**
 * A pill in a conversation's header while somebody is in its call (huddle). The app cannot join yet (that needs the
 * native LiveKit SDK in a development build), so a tap says to use the web app.
 */
export function HuddlePill({ conversationId }: { conversationId: string }) {
  const { enabled, participants } = useHuddleParticipants(conversationId)
  if (!enabled || participants.length === 0) return null
  const count = participants.length
  const explain = () => {
    const message = `${count} ${count === 1 ? 'person is' : 'people are'} in this conversation's huddle. Join it from Nook on the web for now.`
    if (Platform.OS === 'web') window.alert(message)
    else Alert.alert('Huddle', message)
  }
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={`Huddle: ${count} in it`}
      onPress={explain}
      hitSlop={6}
      className="h-6 flex-row items-center rounded-full bg-primary/10 px-2"
    >
      <Text className="font-noto-semibold text-[12px] text-primary">
        Huddle · {count}
      </Text>
    </Pressable>
  )
}
