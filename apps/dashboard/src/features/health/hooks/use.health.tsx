import { queryOptions, useQuery } from "@tanstack/react-query";

import { getHealth } from "#/lib/api/linkptt.functions";
import { KEYS } from "#/core/keys";

export const healthQueryOptions = queryOptions({
  queryKey: KEYS.health,
  queryFn: () => getHealth(),
  staleTime: 10_000,
  refetchInterval: 15_000,
  refetchIntervalInBackground: false,
  retry: false,
});

export function useHealthQuery() {
  return useQuery(healthQueryOptions);
}
