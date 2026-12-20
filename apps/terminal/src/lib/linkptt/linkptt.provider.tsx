import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  useRef,
  type ReactNode,
} from "react";

import type {
  ConnectionSupervisorSnapshot,
  RoomSessionSnapshot,
} from "@linkptt/sdk";

import { requestWebSocketTicket } from "./websocket-ticket";

import { createLinkPTTRuntime, type LinkPTTRuntime } from "./runtime";

type RoomActivityType =
  | "participant.joined"
  | "participant.left"
  | "floor.granted"
  | "floor.denied"
  | "floor.released"
  | "floor.expired"
  | "floor.lost";

type RoomActivityActor = "self" | "participant";

interface RoomActivityItem {
  readonly id: number;
  readonly type: RoomActivityType;
  readonly roomId: string;
  readonly participantId?: string;
  readonly displayName?: string;
  readonly actor: RoomActivityActor;
  readonly detail?: string;
  readonly receivedAt: number;
}

type RoomFloorStatus = "unknown" | "free" | "held";
type RoomFloorOwner = "self" | "participant";

interface RoomFloorState {
  readonly roomId: string;
  readonly status: RoomFloorStatus;
  readonly owner?: RoomFloorOwner;
  readonly participantId?: string;
  readonly leaseId?: string;
  readonly expiresAt?: string;
}

interface RoomFloorLeaseEvent {
  readonly roomId: string;
  readonly participantId: string;
  readonly leaseId: string;
  readonly expiresAt?: string;
}

interface LinkPTTContextValue {
  runtime: LinkPTTRuntime | null;
  connection: ConnectionSupervisorSnapshot;
  rooms: readonly RoomSessionSnapshot[];
  roomActivity: readonly RoomActivityItem[];
  floorStates: readonly RoomFloorState[];
  error: Error | null;
  joinRoom: (roomId: string) => Promise<RoomSessionSnapshot>;
  leaveRoom: (roomId: string) => Promise<void>;
  refreshAuthorization: () => Promise<void>;
}

const initialConnection: ConnectionSupervisorSnapshot = {
  status: "idle",
  attempt: 0,
  retryInMs: 0,
};

const LinkPTTContext = createContext<LinkPTTContextValue | null>(null);

interface LinkPTTProviderProps {
  children: ReactNode;
  enabled?: boolean;
  initialRoomIds?: readonly string[];
}

function toError(value: unknown): Error {
  return value instanceof Error ? value : new Error(String(value));
}

type Supervisor = LinkPTTRuntime["supervisor"];

type ConnectedClient = NonNullable<ConnectionSupervisorSnapshot["client"]>;

function waitForSupervisorClient(
  supervisor: Supervisor,
  afterDisconnect: boolean,
): Promise<ConnectedClient> {
  const current = supervisor.state;

  if (!afterDisconnect && current.status === "connected" && current.client) {
    return Promise.resolve(current.client);
  }

  return new Promise((resolve, reject) => {
    let disconnected = supervisor.state.status !== "connected";
    let settled = false;

    let timeout: ReturnType<typeof setTimeout>;

    const unsubscribe = supervisor.on("state", (snapshot) => {
      if (snapshot.status !== "connected") {
        disconnected = true;
      }

      if (
        snapshot.status === "connected" &&
        snapshot.client &&
        (!afterDisconnect || disconnected)
      ) {
        settled = true;
        clearTimeout(timeout);
        unsubscribe();
        resolve(snapshot.client);
        return;
      }

      if (snapshot.status === "stopped") {
        settled = true;
        clearTimeout(timeout);
        unsubscribe();
        reject(new Error("O supervisor WebSocket foi encerrado."));
      }
    });

    timeout = setTimeout(() => {
      if (settled) return;

      settled = true;
      unsubscribe();

      reject(new Error("Tempo limite aguardando a reconexão WebSocket."));
    }, 60_000);

    // Revalida o estado depois de instalar o listener.
    const latest = supervisor.state;

    if (latest.status !== "connected") {
      disconnected = true;
    }

    if (!afterDisconnect && latest.status === "connected" && latest.client) {
      settled = true;
      clearTimeout(timeout);
      unsubscribe();
      resolve(latest.client);
    } else if (latest.status === "stopped") {
      settled = true;
      clearTimeout(timeout);
      unsubscribe();
      reject(new Error("O supervisor WebSocket foi encerrado."));
    }
  });
}

export function LinkPTTProvider({
  children,
  enabled = true,
  initialRoomIds = [],
}: LinkPTTProviderProps) {
  const [runtime, setRuntime] = useState<LinkPTTRuntime | null>(null);
  const [connection, setConnection] =
    useState<ConnectionSupervisorSnapshot>(initialConnection);
  const [rooms, setRooms] = useState<readonly RoomSessionSnapshot[]>([]);
  const [roomActivity, setRoomActivity] = useState<readonly RoomActivityItem[]>(
    [],
  );
  const [floorStates, setFloorStates] = useState<readonly RoomFloorState[]>([]);
  const [error, setError] = useState<Error | null>(null);

  const initialRoomsApplied = useRef(false);

  useEffect(() => {
    if (!enabled) return;
    const endpoint = import.meta.env.VITE_LINKPTT_WS_URL?.trim();

    if (!endpoint) {
      setError(new Error("VITE_LINKPTT_WS_URL não foi configurada."));
      return;
    }

    let active = true;
    let nextRoomEventId = 0;

    const instance = createLinkPTTRuntime({
      endpoint,
      getWebSocketTicket: requestWebSocketTicket,
    });

    function syncRoomFloorStates(nextRooms: readonly RoomSessionSnapshot[]) {
      if (!active) return;

      setFloorStates((current) => {
        const existing = new Map<string, RoomFloorState>();

        for (const state of current) {
          existing.set(state.roomId, state);
        }

        return nextRooms.map(
          (room) =>
            existing.get(room.roomId) ?? {
              roomId: room.roomId,
              status: "unknown" as const,
            },
        );
      });
    }

    function syncRoomFloorFromSnapshot(room: RoomSessionSnapshot) {
      if (!active) return;

      let nextState: RoomFloorState = {
        roomId: room.roomId,
        status: "unknown",
      };

      if (room.status === "joined" && room.floor.status === "free") {
        nextState = {
          roomId: room.roomId,
          status: "free",
        };
      }

      if (room.status === "joined" && room.floor.status === "held") {
        const participantId = room.floor.participantId;
        const leaseId = room.floor.leaseId;
        const expiresAt = room.floor.expiresAt;

        // Um estado held precisa ter todos os dados da concessão.
        if (participantId && leaseId && expiresAt) {
          nextState = {
            roomId: room.roomId,
            status: "held",
            owner:
              participantId === room.participantId ? "self" : "participant",
            participantId,
            leaseId,
            expiresAt,
          };
        }
      }

      setFloorStates((current) => {
        const exists = current.some((state) => state.roomId === room.roomId);

        return exists
          ? current.map((state) =>
              state.roomId === room.roomId ? nextState : state,
            )
          : [...current, nextState];
      });
    }

    function markRoomFloorHeld(
      event: RoomFloorLeaseEvent,
      owner: RoomFloorOwner,
    ) {
      if (!active) return;

      const nextState: RoomFloorState = {
        roomId: event.roomId,
        status: "held",
        owner,
        participantId: event.participantId,
        leaseId: event.leaseId,
        ...(event.expiresAt ? { expiresAt: event.expiresAt } : {}),
      };

      setFloorStates((current) => {
        const exists = current.some((state) => state.roomId === event.roomId);

        const next = exists
          ? current.map((state) =>
              state.roomId === event.roomId ? nextState : state,
            )
          : [...current, nextState];

        console.info("[LinkPTT] FLOOR HELD", {
          owner,
          event,
          previous: current,
          next,
        });

        return next;
      });
    }

    function markRoomFloorEnded(
      event: {
        readonly roomId: string;
        readonly leaseId?: string;
      },
      status: "free" | "unknown",
      onlySelf = false,
    ) {
      if (!active) return;

      setFloorStates((current) => {
        const next = current.map((state) => {
          if (state.roomId !== event.roomId) return state;

          if (
            event.leaseId &&
            state.leaseId &&
            event.leaseId !== state.leaseId
          ) {
            return state;
          }

          if (onlySelf && state.status === "held" && state.owner !== "self") {
            return state;
          }

          return {
            roomId: event.roomId,
            status,
          };
        });

        console.info("[LinkPTT] FLOOR ENDED", {
          event,
          status,
          previous: current,
          next,
        });

        return next;
      });
    }

    function markAllRoomFloorsUnknown() {
      if (!active) return;

      setFloorStates((current) =>
        current.map((state) => ({
          roomId: state.roomId,
          status: "unknown",
        })),
      );
    }

    function appendRoomActivity(
      type: RoomActivityType,
      event: {
        roomId: string;
        participantId?: string;
        displayName?: string;
      },
      actor: RoomActivityActor,
      detail?: string,
    ) {
      if (!active) return;

      const activity: RoomActivityItem = {
        id: ++nextRoomEventId,
        type,
        roomId: event.roomId,
        actor,
        receivedAt: Date.now(),
        ...(event.participantId ? { participantId: event.participantId } : {}),
        ...(event.displayName ? { displayName: event.displayName } : {}),
        ...(detail ? { detail } : {}),
      };

      setRoomActivity((current) => [activity, ...current].slice(0, 20));
    }

    const syncRooms = () => {
      if (!active) return;

      const currentRooms = instance.sessions.getRooms();

      setRooms(currentRooms);
      syncRoomFloorStates(currentRooms);
    };

    const unsubscribeConnection = instance.supervisor.on(
      "state",
      (snapshot) => {
        if (!active) return;

        setConnection(snapshot);

        if (snapshot.status !== "connected") {
          markAllRoomFloorsUnknown();
        }

        if (snapshot.status === "connected") {
          setError(null);
        } else if (
          snapshot.status === "reconnecting" &&
          snapshot.lastError !== undefined
        ) {
          setError(toError(snapshot.lastError));
        }
      },
    );

    const unsubscribeRoomState = instance.sessions.on("room.state", syncRooms);

    const unsubscribeRoomJoined = instance.sessions.on(
      "room.joined",
      (room) => {
        syncRooms();
        syncRoomFloorFromSnapshot(room);
      },
    );

    const unsubscribeRoomLeft = instance.sessions.on("room.left", syncRooms);

    const unsubscribeParticipantJoined = instance.sessions.on(
      "room.participant.joined",
      (event) => {
        appendRoomActivity("participant.joined", event, "participant");
      },
    );

    const unsubscribeParticipantLeft = instance.sessions.on(
      "room.participant.left",
      (event) => {
        appendRoomActivity("participant.left", event, "participant");
      },
    );

    const unsubscribeFloorDenied = instance.floorControl.on(
      "floor.denied",
      (event) => {
        appendRoomActivity(
          "floor.denied",
          {
            roomId: event.roomId,
            participantId: instance.sessions.getRoom(event.roomId)
              ?.participantId,
          },
          "self",
          `${event.code}: ${event.message}`,
        );
      },
    );

    const unsubscribeFloorGranted = instance.floorControl.on(
      "floor.granted",
      (event) => {
        markRoomFloorHeld(event, "self");
        appendRoomActivity("floor.granted", event, "self");
      },
    );

    const unsubscribeFloorRenewed = instance.floorControl.on(
      "floor.renewed",
      (event) => {
        markRoomFloorHeld(event, "self");
      },
    );

    const unsubscribeRemoteFloorGranted = instance.floorControl.on(
      "floor.remote.granted",
      (event) => {
        markRoomFloorHeld(event, "participant");
        appendRoomActivity("floor.granted", event, "participant");
      },
    );

    const unsubscribeRemoteFloorRenewed = instance.floorControl.on(
      "floor.remote.renewed",
      (event) => {
        markRoomFloorHeld(event, "participant");
      },
    );

    const unsubscribeFloorReleased = instance.floorControl.on(
      "floor.released",
      (event) => {
        markRoomFloorEnded(event.lease, event.confirmed ? "free" : "unknown");

        appendRoomActivity(
          "floor.released",
          event.lease,
          "self",
          event.confirmed
            ? undefined
            : "Liberação não confirmada pelo servidor.",
        );
      },
    );

    const unsubscribeFloorExpired = instance.floorControl.on(
      "floor.expired",
      (event) => {
        markRoomFloorEnded(event, "free");
        appendRoomActivity("floor.expired", event, "self");
      },
    );

    const unsubscribeFloorLost = instance.floorControl.on(
      "floor.lost",
      (event) => {
        markRoomFloorEnded(
          {
            roomId: event.roomId,
            leaseId: event.lease?.leaseId,
          },
          "unknown",
          true,
        );

        appendRoomActivity(
          "floor.lost",
          {
            roomId: event.roomId,
            participantId: event.lease?.participantId,
          },
          "self",
        );
      },
    );

    const unsubscribeRemoteFloorReleased = instance.floorControl.on(
      "floor.remote.released",
      (event) => {
        markRoomFloorEnded(event, "free");
        appendRoomActivity("floor.released", event, "participant");
      },
    );

    const unsubscribeRemoteFloorExpired = instance.floorControl.on(
      "floor.remote.expired",
      (event) => {
        markRoomFloorEnded(event, "free");
        appendRoomActivity("floor.expired", event, "participant");
      },
    );
    setRuntime(instance);
    setConnection(instance.supervisor.state);
    syncRooms();

    void instance.start().catch((cause: unknown) => {
      if (active) setError(toError(cause));
    });

    return () => {
      active = false;

      unsubscribeConnection();
      unsubscribeRoomState();
      unsubscribeRoomJoined();
      unsubscribeRoomLeft();
      unsubscribeParticipantJoined();
      unsubscribeParticipantLeft();

      unsubscribeFloorDenied();
      unsubscribeFloorReleased();
      unsubscribeFloorExpired();
      unsubscribeFloorLost();

      unsubscribeFloorGranted();
      unsubscribeFloorRenewed();
      unsubscribeRemoteFloorGranted();
      unsubscribeRemoteFloorRenewed();
      unsubscribeRemoteFloorReleased();
      unsubscribeRemoteFloorExpired();

      void instance.dispose().catch((cause: unknown) => {
        console.error("Erro ao descartar LinkPTT SDK:", cause);
      });
    };
  }, [enabled]);

  useEffect(() => {
    if (
      !runtime ||
      connection.status !== "connected" ||
      initialRoomsApplied.current
    ) {
      return;
    }

    initialRoomsApplied.current = true;

    for (const roomId of initialRoomIds) {
      void runtime.sessions.joinRoom(roomId).catch((cause: unknown) => {
        console.error(`[LinkPTT] Falha ao restaurar a sala ${roomId}:`, cause);
      });
    }
  }, [runtime, connection.status, initialRoomIds]);

  const refreshAuthorization = useCallback(async () => {
    if (!runtime) {
      throw new Error("LinkPTT ainda não foi inicializado.");
    }

    const supervisor = runtime.supervisor;

    const currentClient =
      supervisor.currentClient ??
      (await waitForSupervisorClient(supervisor, false));

    // Instala o observador antes de desconectar.
    const nextConnection = waitForSupervisorClient(supervisor, true);

    await currentClient.disconnect();

    // A ConnectionSupervisor tentará conectar novamente.
    // O novo ticket será emitido e os vínculos serão consultados pelo Go.
    await nextConnection;
  }, [runtime]);

  const joinRoom = useCallback(
    async (roomId: string) => {
      if (!runtime) {
        throw new Error("LinkPTT ainda não foi inicializado.");
      }

      return runtime.sessions.joinRoom(roomId);
    },
    [runtime],
  );

  const leaveRoom = useCallback(
    async (roomId: string) => {
      if (!runtime) {
        throw new Error("LinkPTT ainda não foi inicializado.");
      }

      await runtime.sessions.leaveRoom(roomId);
    },
    [runtime],
  );

  const value = useMemo<LinkPTTContextValue>(
    () => ({
      runtime,
      connection,
      rooms,
      roomActivity,
      floorStates,
      error,
      joinRoom,
      leaveRoom,
      refreshAuthorization,
    }),
    [
      runtime,
      connection,
      rooms,
      roomActivity,
      floorStates,
      error,
      joinRoom,
      leaveRoom,
      refreshAuthorization,
    ],
  );

  return (
    <LinkPTTContext.Provider value={value}>{children}</LinkPTTContext.Provider>
  );
}

export function useLinkPTT(): LinkPTTContextValue {
  const context = useContext(LinkPTTContext);

  if (!context) {
    throw new Error("useLinkPTT deve ser utilizado dentro de LinkPTTProvider.");
  }

  return context;
}
