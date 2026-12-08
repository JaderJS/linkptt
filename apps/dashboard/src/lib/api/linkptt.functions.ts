import { createServerFn } from '@tanstack/react-start'

import {
  closeRoomInApi,
  createRoomInApi,
  getHealthFromApi,
  getRecordingFromApi,
  getRoomRecordingsFromApi,
  getRoomsFromApi,
} from './linkptt.api.server'

export const getHealth = createServerFn({
  method: 'GET',
}).handler(async () => {
  return getHealthFromApi()
})

export const getRooms = createServerFn({
  method: 'GET',
}).handler(async () => {
  return getRoomsFromApi()
})

export const createRoom = createServerFn({
  method: 'POST',
}).handler(async () => {
  return createRoomInApi()
})

export const closeRoom = createServerFn({
  method: 'POST',
})
  .validator((data: { roomId: string }) => {
    const roomId = data.roomId.trim()

    if (!roomId || roomId.length > 128) {
      throw new Error('Identificador de sala inválido.')
    }

    return { roomId }
  })
  .handler(async ({ data }) => {
    await closeRoomInApi(data.roomId)

    return {
      success: true as const,
      roomId: data.roomId,
    }
  })


export const getRoomRecordings = createServerFn({
  method: 'GET',
})
  .validator(
    (data: {
      roomId: string
      limit?: number
      offset?: number
    }) => {
      const roomId = data.roomId.trim()
      const limit = data.limit ?? 20
      const offset = data.offset ?? 0

      if (!roomId || roomId.length > 128) {
        throw new Error('Identificador de sala inválido.')
      }

      if (
        !Number.isInteger(limit) ||
        limit < 1 ||
        limit > 100 ||
        !Number.isInteger(offset) ||
        offset < 0
      ) {
        throw new Error('Paginação inválida.')
      }

      return { roomId, limit, offset }
    },
  )
  .handler(async ({ data }) => {
    return getRoomRecordingsFromApi(data)
  })

export const getRecording = createServerFn({
  method: 'GET',
})
  .validator((data: { recordingId: string }) => {
    const recordingId = data.recordingId.trim()

    if (!recordingId || recordingId.length > 128) {
      throw new Error('Identificador de gravação inválido.')
    }

    return { recordingId }
  })
  .handler(async ({ data }) => {
    return getRecordingFromApi(data.recordingId)
  })
