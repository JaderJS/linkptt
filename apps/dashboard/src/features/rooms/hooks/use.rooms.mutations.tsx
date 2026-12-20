import { KEYS } from "#/core/keys";
import { closeRoom, createRoom } from "#/lib/api/linkptt.functions";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import type { CreateRoomInput } from "#/lib/api/linkptt.types";
import { setRoomPassword } from "#/lib/api/linkptt.functions";
import type { SetRoomPasswordInput } from "#/lib/api/linkptt.types";

export function useCreateRoomMutation() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (input: CreateRoomInput) =>
      createRoom({
        data: input,
      }),

    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: KEYS.rooms.all,
      });
    },
  });
}
export function useCloseRoomMutation() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (roomId: string) =>
      closeRoom({
        data: { roomId },
      }),

    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: KEYS.rooms.all,
      });
    },
  });
}
export function useSetRoomPasswordMutation() {
  return useMutation({
    mutationFn: (input: SetRoomPasswordInput) =>
      setRoomPassword({
        data: input,
      }),
  });
}
