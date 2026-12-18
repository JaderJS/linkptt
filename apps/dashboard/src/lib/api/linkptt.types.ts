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


export type RecordingStatus =
  | 'recording'
  | 'completed'
  | 'no_audio'
  | 'incomplete'
  | 'failed'

export type RecordingResponse = {
  id: string
  room_id: string
  participant_id: string
  started_at: string
  ended_at?: string
  duration_ms: number
  audio_samples: number
  file_size_bytes: number
  status: RecordingStatus
  end_reason?: string
}

export type RoomRecordingsResponse = {
  recordings: RecordingResponse[]
  total: number
  limit: number
  offset: number
}

export type OrganizationStatus = 'active' | 'suspended'

export type OrganizationRole =
  | 'owner'
  | 'admin'
  | 'operator'
  | 'viewer'

export type AssignableOrganizationRole = Exclude<
  OrganizationRole,
  'owner'
>

export type OrganizationMemberStatus = 'active' | 'suspended'

export type OrganizationMemberResponse = {
  user_id: string
  role: OrganizationRole
  status: OrganizationMemberStatus
  joined_at: string
}

export type OrganizationResponse = {
  id: string
  name: string
  owner_user_id: string
  status: OrganizationStatus
  created_at: string
  members: OrganizationMemberResponse[]
}

export type CreateOrganizationResponse = {
  id: string
  name: string
  status: OrganizationStatus
}