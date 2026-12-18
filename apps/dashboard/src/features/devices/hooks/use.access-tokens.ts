import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'

import { KEYS } from '#/core/keys'

import {
  createAccessToken,
  getAccessTokens,
  revokeAccessToken,
} from '#/lib/api/linkptt.functions'

import type {
  CreateAccessTokenInput,
} from '#/lib/api/linkptt.types'

export function accessTokensQueryOptions(userId: string) {
  return queryOptions({
    queryKey: KEYS.accessTokens.byUser(userId),

    queryFn: () =>
      getAccessTokens({
        data: { userId },
      }),

    enabled: userId.length > 0,
    staleTime: 5_000,
    refetchOnWindowFocus: true,
  })
}

export function useAccessTokensQuery(userId: string) {
  return useQuery(accessTokensQueryOptions(userId))
}

export function useCreateAccessTokenMutation() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (input: CreateAccessTokenInput) =>
      createAccessToken({
        data: input,
      }),

    onSuccess: async (_result, input) => {
      await queryClient.invalidateQueries({
        queryKey: KEYS.accessTokens.byUser(input.userId),
      })
    },
  })
}

export function useRevokeAccessTokenMutation() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (input: {
      tokenId: string
      userId: string
    }) =>
      revokeAccessToken({
        data: input,
      }),

    onSuccess: async (_result, input) => {
      await queryClient.invalidateQueries({
        queryKey: KEYS.accessTokens.byUser(input.userId),
      })
    },
  })
}