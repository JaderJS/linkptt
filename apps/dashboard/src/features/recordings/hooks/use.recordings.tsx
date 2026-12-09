
import { queryOptions } from '@tanstack/react-query'
import { useQuery } from '@tanstack/react-query'
import {
  getRecording,
  getRoomRecordings,
} from '#/lib/api/linkptt.functions'
import { KEYS } from '#/core/keys'

export const RECORDINGS_PAGE_SIZE = 20

export function roomRecordingsQueryOptions(
  roomId: string,
  limit = RECORDINGS_PAGE_SIZE,
  offset = 0,
) {
  return queryOptions({
    queryKey: KEYS.recordings.byRoom(roomId, limit, offset),

    queryFn: () =>
      getRoomRecordings({
        data: {
          roomId,
          limit,
          offset,
        },
      }),

    enabled: roomId.length > 0,
    staleTime: 5_000,
    refetchOnWindowFocus: true,
  })
}

export function recordingQueryOptions(recordingId: string) {
  return queryOptions({
    queryKey: KEYS.recordings.detail(recordingId),

    queryFn: () =>
      getRecording({
        data: { recordingId },
      }),

    enabled: recordingId.length > 0,
    staleTime: 15_000,
  })
}



export function useRoomRecordingsQuery(
  roomId: string,
  limit: number,
  offset: number,
) {
  return useQuery(
    roomRecordingsQueryOptions(roomId, limit, offset),
  )
}

export function useRecordingQuery(recordingId: string) {
  return useQuery(recordingQueryOptions(recordingId))
}
