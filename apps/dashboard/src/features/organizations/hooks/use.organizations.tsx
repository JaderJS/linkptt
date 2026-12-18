import { queryOptions, useQuery } from '@tanstack/react-query'

import { KEYS } from '#/core/keys'
import {
  getCurrentDashboardUser,
} from '#/lib/auth.functions'
import {
  getOrganization,
  getOrganizations,
} from '#/lib/api/linkptt.functions'

export const organizationsQueryOptions = queryOptions({
  queryKey: KEYS.organizations.list(),
  queryFn: () => getOrganizations(),
  staleTime: 10_000,
  refetchOnWindowFocus: true,
})

export function useOrganizationsQuery() {
  return useQuery(organizationsQueryOptions)
}

export function organizationQueryOptions(organizationId: string) {
  return queryOptions({
    queryKey: KEYS.organizations.detail(organizationId),

    queryFn: () =>
      getOrganization({
        data: { organizationId },
      }),

    enabled: organizationId.length > 0,
    staleTime: 10_000,
    refetchOnWindowFocus: true,
  })
}

export function useOrganizationQuery(organizationId: string) {
  return useQuery(
    organizationQueryOptions(organizationId),
  )
}

export const dashboardUserQueryOptions = queryOptions({
  queryKey: KEYS.auth.currentUser,
  queryFn: () => getCurrentDashboardUser(),
  staleTime: 30_000,
})

export function useDashboardUserQuery() {
  return useQuery(dashboardUserQueryOptions)
}