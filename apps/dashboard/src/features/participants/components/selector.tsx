import { useQuery } from '@tanstack/react-query'

import type {
  RoomParticipant,
  RoomResponse,
} from '@/lib/api/linkptt.types'
import { roomsQueryOptions } from '#/features/rooms/queries'


export function selectRoomParticipants(
  rooms: RoomResponse[],
): RoomParticipant[] {
  return rooms
    .flatMap((room) =>
      room.participants.map((participantId) => ({
        id: participantId,
        roomId: room.id,
        isTransmitting:
          room.floor?.participant_id === participantId,
        floorExpiresAt:
          room.floor?.participant_id === participantId
            ? room.floor.expires_at
            : null,
      })),
    )
    .sort((a, b) => {
      const roomComparison = a.roomId.localeCompare(b.roomId)

      if (roomComparison !== 0) {
        return roomComparison
      }

      return a.id.localeCompare(b.id)
    })
}

export function useParticipantsQuery() {
  return useQuery({
    ...roomsQueryOptions,
    select: selectRoomParticipants,
  })
}