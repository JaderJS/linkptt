export const KEYS = {
  health: ['health'] as const,
  rooms: {
    all: ["rooms"] as const,
    list: ["rooms", "list"] as const
  } as const,
  recordings: {
    all: ['recordings'] as const,

    byRoom: (
      roomId: string,
      limit: number,
      offset: number,
    ) => [...KEYS.recordings.all, 'room', roomId, limit, offset] as const,

    detail: (recordingId: string) =>
      ['recordings', 'detail', recordingId] as const,
  } as const,
} as const
