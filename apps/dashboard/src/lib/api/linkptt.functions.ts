import { createServerFn } from '@tanstack/react-start'

import {
  closeRoomInApi,
  createRoomInApi,
  getHealthFromApi,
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