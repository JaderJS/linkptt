export type HealthResponse = {
  status: string;
  service: string;
};

export type FloorResponse = {
  participant_id: string;
  expires_at: string;
};

export type RoomResponse = {
  id: string;
  name: string;
  description: string;
  status: "open" | "closed" | "archived";
  archived_at?: string;
  participants: string[];
  floor?: FloorResponse;
};

export type RoomParticipant = {
  id: string;
  roomId: string;
  isTransmitting: boolean;
  floorExpiresAt: string | null;
};

export type RecordingStatus =
  "recording" | "completed" | "no_audio" | "incomplete" | "failed";

export type RecordingResponse = {
  id: string;
  room_id: string;
  participant_id: string;
  started_at: string;
  ended_at?: string;
  duration_ms: number;
  audio_samples: number;
  file_size_bytes: number;
  status: RecordingStatus;
  end_reason?: string;
};

export type RoomRecordingsResponse = {
  recordings: RecordingResponse[];
  total: number;
  limit: number;
  offset: number;
};

export type OrganizationStatus = "active" | "suspended";

export type OrganizationRole = "owner" | "admin" | "operator" | "viewer";

export type AssignableOrganizationRole = Exclude<OrganizationRole, "owner">;

export type OrganizationMemberStatus = "active" | "suspended";

export type OrganizationMemberResponse = {
  user_id: string;
  role: OrganizationRole;
  status: OrganizationMemberStatus;
  joined_at: string;
};

export type OrganizationResponse = {
  id: string;
  name: string;
  owner_user_id: string;
  status: OrganizationStatus;
  created_at: string;
  members: OrganizationMemberResponse[];
};

export type CreateOrganizationResponse = {
  id: string;
  name: string;
  status: OrganizationStatus;
};

export type AccessTokenListItem = {
  id: string;
  user_id: string;
  name: string;
  token_prefix: string;
  created_by_user_id: string;
  created_at: string;
  expires_at?: string;
  revoked_at?: string;
  last_used_at?: string;
  room_ids: string[];
  active: boolean;
};

export type AccessTokenListResponse = {
  user_id: string;
  tokens: AccessTokenListItem[];
};

export type CreateAccessTokenResponse = {
  id: string;
  user_id: string;
  name: string;
  token: string;
  token_prefix: string;
  created_at: string;
  expires_at?: string;
  room_ids: string[];
};

export type CreateAccessTokenInput = {
  userId: string;
  name: string;
  roomIds: string[];
  expiresAt?: string;
};
export type CreateRoomInput = {
  name: string;
  description: string;
};

export type CreateRoomResponse = {
  id: string;
  name: string;
  description: string;
  status: "open";
};

export type SetRoomPasswordInput = {
  roomId: string;
  password: string;
};

export type SetRoomPasswordResponse = {
  room_id: string;
  updated_at: string;
};
