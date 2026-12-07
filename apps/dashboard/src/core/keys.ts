export const KEYS = {
  health: ['health'],
  rooms: {
    all: ["rooms"] as const,
    list: ["rooms", "list"] as const
  } as const
} as const
