import { queryOptions, useQuery } from "@tanstack/react-query";

import { getRooms } from "@/lib/api/linkptt.functions";
import { KEYS } from "#/core/keys";

export const roomsQueryOptions = queryOptions({
  queryKey: KEYS.rooms.list,
  queryFn: () => getRooms(),
  staleTime: 2_000,
  refetchInterval: 5_000,
  refetchIntervalInBackground: false,
});

export function useRoomsQuery() {
  return useQuery(roomsQueryOptions);
}
