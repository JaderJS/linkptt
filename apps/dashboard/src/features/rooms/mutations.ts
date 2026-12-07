import {
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'

import {
  closeRoom,
  createRoom,
} from '@/lib/api/linkptt.functions'
import { KEYS } from '#/core/keys'


export function useCreateRoomMutation() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: () => createRoom(),

    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: KEYS.rooms.all,
      })
    },
  })
}

export function useCloseRoomMutation() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (roomId: string) =>
      closeRoom({
        data: { roomId },
      }),

    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: KEYS.rooms.all,
      })
    },
  })
}