import {
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'

import { KEYS } from '#/core/keys'

import {
  addOrganizationMember,
  changeOrganizationMemberRole,
  createOrganization,
  reactivateOrganization,
  removeOrganizationMember,
  setOrganizationMemberStatus,
  suspendOrganization,
  transferOrganizationOwnership,
} from '#/lib/api/linkptt.functions'

import type {
  AssignableOrganizationRole,
  OrganizationMemberStatus,
} from '#/lib/api/linkptt.types'

function useInvalidateOrganizations() {
  const queryClient = useQueryClient()

  return async () => {
    await queryClient.invalidateQueries({
      queryKey: KEYS.organizations.all,
    })
  }
}

export function useCreateOrganizationMutation() {
  const invalidate = useInvalidateOrganizations()

  return useMutation({
    mutationFn: (input: { name: string }) =>
      createOrganization({
        data: input,
      }),

    onSuccess: invalidate,
  })
}

export function useAddOrganizationMemberMutation() {
  const invalidate = useInvalidateOrganizations()

  return useMutation({
    mutationFn: (input: {
      organizationId: string
      userId: string
      role: AssignableOrganizationRole
    }) =>
      addOrganizationMember({
        data: input,
      }),

    onSuccess: invalidate,
  })
}

export function useChangeOrganizationMemberRoleMutation() {
  const invalidate = useInvalidateOrganizations()

  return useMutation({
    mutationFn: (input: {
      organizationId: string
      userId: string
      role: AssignableOrganizationRole
    }) =>
      changeOrganizationMemberRole({
        data: input,
      }),

    onSuccess: invalidate,
  })
}

export function useSetOrganizationMemberStatusMutation() {
  const invalidate = useInvalidateOrganizations()

  return useMutation({
    mutationFn: (input: {
      organizationId: string
      userId: string
      status: OrganizationMemberStatus
    }) =>
      setOrganizationMemberStatus({
        data: input,
      }),

    onSuccess: invalidate,
  })
}

export function useRemoveOrganizationMemberMutation() {
  const invalidate = useInvalidateOrganizations()

  return useMutation({
    mutationFn: (input: {
      organizationId: string
      userId: string
    }) =>
      removeOrganizationMember({
        data: input,
      }),

    onSuccess: invalidate,
  })
}

export function useTransferOrganizationOwnershipMutation() {
  const invalidate = useInvalidateOrganizations()

  return useMutation({
    mutationFn: (input: {
      organizationId: string
      newOwnerUserId: string
    }) =>
      transferOrganizationOwnership({
        data: input,
      }),

    onSuccess: invalidate,
  })
}

export function useSuspendOrganizationMutation() {
  const invalidate = useInvalidateOrganizations()

  return useMutation({
    mutationFn: (input: { organizationId: string }) =>
      suspendOrganization({
        data: input,
      }),

    onSuccess: invalidate,
  })
}

export function useReactivateOrganizationMutation() {
  const invalidate = useInvalidateOrganizations()

  return useMutation({
    mutationFn: (input: { organizationId: string }) =>
      reactivateOrganization({
        data: input,
      }),

    onSuccess: invalidate,
  })
}