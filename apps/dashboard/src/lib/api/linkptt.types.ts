export type HealthResponse = {
  status: string
  service: string
}

export type FloorResponse = {
  participant_id: string
  expires_at: string
}

export type RoomResponse = {
  id: string
  status: 'open' | 'closed'
  participants: string[]
  floor?: FloorResponse
}

export type CreateRoomResponse = {
  id: string
  status: 'open'
}

export type RoomParticipant = {
  id: string
  roomId: string
  isTransmitting: boolean
  floorExpiresAt: string | null
}