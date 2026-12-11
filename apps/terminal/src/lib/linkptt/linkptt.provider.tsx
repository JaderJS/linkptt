import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'

import type {
  ConnectionSupervisorSnapshot,
  RoomSessionSnapshot,
  RoomParticipantEvent,
} from '@linkptt/sdk'

import {
  createLinkPTTRuntime,
  type LinkPTTRuntime,
} from './runtime'

type RoomActivityType =
  | 'participant.joined'
  | 'participant.left'
  | 'floor.granted'
  | 'floor.denied'
  | 'floor.released'
  | 'floor.expired'
  | 'floor.lost'

type RoomActivityActor = 'self' | 'participant'

interface RoomActivityItem {
  readonly id: number
  readonly type: RoomActivityType
  readonly roomId: string
  readonly participantId?: string
  readonly actor: RoomActivityActor
  readonly detail?: string
  readonly receivedAt: number
}
interface LinkPTTContextValue {
  runtime: LinkPTTRuntime | null
  connection: ConnectionSupervisorSnapshot
  rooms: readonly RoomSessionSnapshot[]
  roomActivity: readonly RoomActivityItem[]
  error: Error | null
  joinRoom: (roomId: string) => Promise<RoomSessionSnapshot>
  leaveRoom: (roomId: string) => Promise<void>
}


const initialConnection: ConnectionSupervisorSnapshot = {
  status: 'idle',
  attempt: 0,
  retryInMs: 0,
}

const LinkPTTContext = createContext<LinkPTTContextValue | null>(null)

interface LinkPTTProviderProps {
  children: ReactNode
}

function toError(value: unknown): Error {
  return value instanceof Error ? value : new Error(String(value))
}

export function LinkPTTProvider({
  children,
}: LinkPTTProviderProps) {
  const [runtime, setRuntime] = useState<LinkPTTRuntime | null>(null)
  const [connection, setConnection] =
    useState<ConnectionSupervisorSnapshot>(initialConnection)
  const [rooms, setRooms] = useState<readonly RoomSessionSnapshot[]>([])
  const [roomActivity, setRoomActivity] = useState<
    readonly RoomActivityItem[]
  >([])
  const [error, setError] = useState<Error | null>(null)

  useEffect(() => {
    const endpoint = import.meta.env.VITE_LINKPTT_WS_URL?.trim()

    if (!endpoint) {
      setError(new Error('VITE_LINKPTT_WS_URL não foi configurada.'))
      return
    }

    let active = true
    let nextRoomEventId = 0

    const instance = createLinkPTTRuntime({ endpoint })

    function appendRoomActivity(
      type: RoomActivityType,
      event: {
        roomId: string
        participantId?: string
      },
      actor: RoomActivityActor,
      detail?: string,
    ) {
      if (!active) return

      const activity: RoomActivityItem = {
        id: ++nextRoomEventId,
        type,
        roomId: event.roomId,
        actor,
        receivedAt: Date.now(),
        ...(event.participantId
          ? { participantId: event.participantId }
          : {}),
        ...(detail ? { detail } : {}),
      }

      setRoomActivity((current) =>
        [activity, ...current].slice(0, 20),
      )
    }

    const syncRooms = () => {
      if (active) {
        setRooms(instance.sessions.getRooms())
      }
    }

    const unsubscribeConnection = instance.supervisor.on(
      'state',
      (snapshot) => {
        if (!active) return

        setConnection(snapshot)

        if (snapshot.status === 'connected') {
          setError(null)
        } else if (
          snapshot.status === 'reconnecting' &&
          snapshot.lastError !== undefined
        ) {
          setError(toError(snapshot.lastError))
        }
      },
    )

    const unsubscribeRoomState =
      instance.sessions.on('room.state', syncRooms)

    const unsubscribeRoomLeft =
      instance.sessions.on('room.left', syncRooms)

    const unsubscribeParticipantJoined = instance.sessions.on(
      'room.participant.joined',
      (event) => {
        appendRoomActivity(
          'participant.joined',
          event,
          'participant',
        )
      },
    )

    const unsubscribeParticipantLeft = instance.sessions.on(
      'room.participant.left',
      (event) => {
        appendRoomActivity(
          'participant.left',
          event,
          'participant',
        )
      },
    )

    // Nosso terminal recebeu autorização para falar.
    const unsubscribeFloorGranted = instance.floorControl.on(
      'floor.granted',
      (event) => {
        appendRoomActivity('floor.granted', event, 'self')
      },
    )

    // Nossa solicitação de fala foi negada.
    const unsubscribeFloorDenied = instance.floorControl.on(
      'floor.denied',
      (event) => {
        appendRoomActivity(
          'floor.denied',
          {
            roomId: event.roomId,
            participantId:
              instance.sessions.getRoom(event.roomId)?.participantId,
          },
          'self',
          `${event.code}: ${event.message}`,
        )
      },
    )

    // Nosso terminal liberou a autorização.
    const unsubscribeFloorReleased = instance.floorControl.on(
      'floor.released',
      (event) => {
        appendRoomActivity(
          'floor.released',
          event.lease,
          'self',
          event.confirmed
            ? undefined
            : 'Liberação não confirmada pelo servidor.',
        )
      },
    )

    // Nossa autorização expirou.
    const unsubscribeFloorExpired = instance.floorControl.on(
      'floor.expired',
      (event) => {
        appendRoomActivity('floor.expired', event, 'self')
      },
    )

    // Perdemos a autorização, por exemplo, devido à desconexão.
    const unsubscribeFloorLost = instance.floorControl.on(
      'floor.lost',
      (event) => {
        appendRoomActivity(
          'floor.lost',
          {
            roomId: event.roomId,
            participantId:
              event.lease?.participantId ??
              instance.sessions.getRoom(event.roomId)?.participantId,
          },
          'self',
        )
      },
    )

    // Outro participante recebeu autorização.
    const unsubscribeRemoteFloorGranted = instance.floorControl.on(
      'floor.remote.granted',
      (event) => {
        appendRoomActivity('floor.granted', event, 'participant')
      },
    )

    // Outro participante liberou a autorização.
    const unsubscribeRemoteFloorReleased = instance.floorControl.on(
      'floor.remote.released',
      (event) => {
        appendRoomActivity('floor.released', event, 'participant')
      },
    )

    // A autorização de outro participante expirou.
    const unsubscribeRemoteFloorExpired = instance.floorControl.on(
      'floor.remote.expired',
      (event) => {
        appendRoomActivity('floor.expired', event, 'participant')
      },
    )

    setRuntime(instance)
    setConnection(instance.supervisor.state)
    syncRooms()

    void instance.start().catch((cause: unknown) => {
      if (active) setError(toError(cause))
    })

    return () => {
      active = false

      unsubscribeConnection()
      unsubscribeRoomState()
      unsubscribeRoomLeft()
      unsubscribeParticipantJoined()
      unsubscribeParticipantLeft()

      unsubscribeFloorGranted()
      unsubscribeFloorDenied()
      unsubscribeFloorReleased()
      unsubscribeFloorExpired()
      unsubscribeFloorLost()

      unsubscribeRemoteFloorGranted()
      unsubscribeRemoteFloorReleased()
      unsubscribeRemoteFloorExpired()

      void instance.dispose().catch((cause: unknown) => {
        console.error('Erro ao descartar LinkPTT SDK:', cause)
      })
    }
  }, [])

  const joinRoom = useCallback(
    async (roomId: string) => {
      if (!runtime) {
        throw new Error('LinkPTT ainda não foi inicializado.')
      }

      return runtime.sessions.joinRoom(roomId)
    },
    [runtime],
  )

  const leaveRoom = useCallback(
    async (roomId: string) => {
      if (!runtime) {
        throw new Error('LinkPTT ainda não foi inicializado.')
      }

      await runtime.sessions.leaveRoom(roomId)
    },
    [runtime],
  )

  const value = useMemo<LinkPTTContextValue>(
    () => ({
      runtime,
      connection,
      rooms,
      roomActivity,
      error,
      joinRoom,
      leaveRoom,
    }),
    [runtime, connection, rooms, roomActivity, error, joinRoom, leaveRoom],
  )

  return (
    <LinkPTTContext.Provider value={value}>
      {children}
    </LinkPTTContext.Provider>
  )
}

export function useLinkPTT(): LinkPTTContextValue {
  const context = useContext(LinkPTTContext)

  if (!context) {
    throw new Error(
      'useLinkPTT deve ser utilizado dentro de LinkPTTProvider.',
    )
  }

  return context
}