import { createServerFn } from '@tanstack/react-start'

import type {
  AssignableOrganizationRole,
  OrganizationMemberStatus,
} from './linkptt.types'

import {
  closeRoomInApi,
  createRoomInApi,
  getHealthFromApi,
  getRecordingFromApi,
  getRoomRecordingsFromApi,
  getRoomsFromApi,
  getOrganizationsFromApi,
  createOrganizationInApi,
  getOrganizationFromApi,
  addOrganizationMemberInApi,
  changeOrganizationMemberRoleInApi,
  setOrganizationMemberStatusInApi,
  removeOrganizationMemberInApi,
  transferOrganizationOwnershipInApi,
  suspendOrganizationInApi,
  reactivateOrganizationInApi,
} from './linkptt.api.server'

export const getHealth = createServerFn({
  method: 'GET',
}).handler(async () => {
  return getHealthFromApi()
})

export const getRooms = createServerFn({
  method: 'GET',
}).handler(async () => {
  return getRoomsFromApi()
})

export const createRoom = createServerFn({
  method: 'POST',
}).handler(async () => {
  return createRoomInApi()
})

export const closeRoom = createServerFn({
  method: 'POST',
})
  .validator((data: { roomId: string }) => {
    const roomId = data.roomId.trim()

    if (!roomId || roomId.length > 128) {
      throw new Error('Identificador de sala inválido.')
    }

    return { roomId }
  })
  .handler(async ({ data }) => {
    await closeRoomInApi(data.roomId)

    return {
      success: true as const,
      roomId: data.roomId,
    }
  })


export const getRoomRecordings = createServerFn({
  method: 'GET',
})
  .validator(
    (data: {
      roomId: string
      limit?: number
      offset?: number
    }) => {
      const roomId = data.roomId.trim()
      const limit = data.limit ?? 20
      const offset = data.offset ?? 0

      if (!roomId || roomId.length > 128) {
        throw new Error('Identificador de sala inválido.')
      }

      if (
        !Number.isInteger(limit) ||
        limit < 1 ||
        limit > 100 ||
        !Number.isInteger(offset) ||
        offset < 0
      ) {
        throw new Error('Paginação inválida.')
      }

      return { roomId, limit, offset }
    },
  )
  .handler(async ({ data }) => {
    return getRoomRecordingsFromApi(data)
  })

export const getRecording = createServerFn({
  method: 'GET',
})
  .validator((data: { recordingId: string }) => {
    const recordingId = data.recordingId.trim()

    if (!recordingId || recordingId.length > 128) {
      throw new Error('Identificador de gravação inválido.')
    }

    return { recordingId }
  })
  .handler(async ({ data }) => {
    return getRecordingFromApi(data.recordingId)
  })

const ASSIGNABLE_ROLES = [
  'admin',
  'operator',
  'viewer',
] as const

const MEMBER_STATUSES = [
  'active',
  'suspended',
] as const

function validateOrganizationId(value: string): string {
  const organizationId = value.trim()

  if (!organizationId || organizationId.length > 128) {
    throw new Error('Identificador de organização inválido.')
  }

  return organizationId
}

function validateUserId(value: string): string {
  const userId = value.trim()

  if (!userId || userId.length > 128) {
    throw new Error('Identificador de usuário inválido.')
  }

  return userId
}

function validateRole(
  value: AssignableOrganizationRole,
): AssignableOrganizationRole {
  if (!ASSIGNABLE_ROLES.includes(value)) {
    throw new Error('Papel de organização inválido.')
  }

  return value
}

function validateMemberStatus(
  value: OrganizationMemberStatus,
): OrganizationMemberStatus {
  if (!MEMBER_STATUSES.includes(value)) {
    throw new Error('Status de membro inválido.')
  }

  return value
}

export const getOrganizations = createServerFn({
  method: 'GET',
}).handler(async () => {
  return getOrganizationsFromApi()
})

export const createOrganization = createServerFn({
  method: 'POST',
})
  .validator((data: { name: string }) => {
    const name = data.name.trim()

    if (!name) {
      throw new Error('O nome da organização é obrigatório.')
    }

    return { name }
  })
  .handler(async ({ data }) => {
    return createOrganizationInApi(data.name)
  })

export const getOrganization = createServerFn({
  method: 'GET',
})
  .validator((data: { organizationId: string }) => ({
    organizationId: validateOrganizationId(data.organizationId),
  }))
  .handler(async ({ data }) => {
    return getOrganizationFromApi(data.organizationId)
  })

export const addOrganizationMember = createServerFn({
  method: 'POST',
})
  .validator((data: {
    organizationId: string
    userId: string
    role: AssignableOrganizationRole
  }) => ({
    organizationId: validateOrganizationId(data.organizationId),
    userId: validateUserId(data.userId),
    role: validateRole(data.role),
  }))
  .handler(async ({ data }) => {
    await addOrganizationMemberInApi(
      data.organizationId,
      data.userId,
      data.role,
    )

    return { success: true as const }
  })

export const changeOrganizationMemberRole = createServerFn({
  method: 'POST',
})
  .validator((data: {
    organizationId: string
    userId: string
    role: AssignableOrganizationRole
  }) => ({
    organizationId: validateOrganizationId(data.organizationId),
    userId: validateUserId(data.userId),
    role: validateRole(data.role),
  }))
  .handler(async ({ data }) => {
    await changeOrganizationMemberRoleInApi(
      data.organizationId,
      data.userId,
      data.role,
    )

    return { success: true as const }
  })

export const setOrganizationMemberStatus = createServerFn({
  method: 'POST',
})
  .validator((data: {
    organizationId: string
    userId: string
    status: OrganizationMemberStatus
  }) => ({
    organizationId: validateOrganizationId(data.organizationId),
    userId: validateUserId(data.userId),
    status: validateMemberStatus(data.status),
  }))
  .handler(async ({ data }) => {
    await setOrganizationMemberStatusInApi(
      data.organizationId,
      data.userId,
      data.status,
    )

    return { success: true as const }
  })

export const removeOrganizationMember = createServerFn({
  method: 'POST',
})
  .validator((data: {
    organizationId: string
    userId: string
  }) => ({
    organizationId: validateOrganizationId(data.organizationId),
    userId: validateUserId(data.userId),
  }))
  .handler(async ({ data }) => {
    await removeOrganizationMemberInApi(
      data.organizationId,
      data.userId,
    )

    return { success: true as const }
  })

export const transferOrganizationOwnership = createServerFn({
  method: 'POST',
})
  .validator((data: {
    organizationId: string
    newOwnerUserId: string
  }) => ({
    organizationId: validateOrganizationId(data.organizationId),
    newOwnerUserId: validateUserId(data.newOwnerUserId),
  }))
  .handler(async ({ data }) => {
    await transferOrganizationOwnershipInApi(
      data.organizationId,
      data.newOwnerUserId,
    )

    return { success: true as const }
  })

export const suspendOrganization = createServerFn({
  method: 'POST',
})
  .validator((data: { organizationId: string }) => ({
    organizationId: validateOrganizationId(data.organizationId),
  }))
  .handler(async ({ data }) => {
    await suspendOrganizationInApi(data.organizationId)

    return { success: true as const }
  })

export const reactivateOrganization = createServerFn({
  method: 'POST',
})
  .validator((data: { organizationId: string }) => ({
    organizationId: validateOrganizationId(data.organizationId),
  }))
  .handler(async ({ data }) => {
    await reactivateOrganizationInApi(data.organizationId)

    return { success: true as const }
  })