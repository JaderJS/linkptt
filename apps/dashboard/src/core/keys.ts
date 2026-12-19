export const KEYS = {
  auth: {
    currentUser: ["auth", "current-user"] as const,
  } as const,

  organizations: {
    all: ["organization"] as const,
    list: () => [...KEYS.organizations.all, "list"] as const,
    detail: (organizationId: string) => [
      ...KEYS.organizations.all,
      "detail",
      organizationId,
    ],
  } as const,

  accessTokens: {
    all: ["access-tokens"] as const,

    byUser: (userId: string) =>
      [...KEYS.accessTokens.all, "user", userId] as const,
  } as const,

  health: ["health"] as const,

  rooms: {
    all: ["rooms"] as const,
    list: ["rooms", "list"] as const,
  } as const,

  recordings: {
    all: ["recordings"] as const,

    byRoom: (roomId: string, limit: number, offset: number) =>
      [...KEYS.recordings.all, "room", roomId, limit, offset] as const,

    detail: (recordingId: string) =>
      ["recordings", "detail", recordingId] as const,
  } as const,
} as const;
