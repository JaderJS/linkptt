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

interface RoomActivityItem {
  readonly id: number
  readonly type: 'participant.joined' | 'participant.left'
  readonly roomId: string
  readonly participantId: string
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

    function appendRoomActivity(
      type: RoomActivityItem['type'],
      event: RoomParticipantEvent,
    ) {
      if (!active) return

      const activity: RoomActivityItem = {
        id: ++nextRoomEventId,
        type,
        roomId: event.roomId,
        participantId: event.participantId,
        receivedAt: Date.now(),
      }

      setRoomActivity((current) =>
        [activity, ...current].slice(0, 20),
      )
    }

    const instance = createLinkPTTRuntime({ endpoint })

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
        appendRoomActivity('participant.joined', event)
      },
    )

    const unsubscribeParticipantLeft = instance.sessions.on(
      'room.participant.left',
      (event) => {
        appendRoomActivity('participant.left', event)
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