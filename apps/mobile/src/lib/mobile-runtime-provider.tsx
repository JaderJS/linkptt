import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type PropsWithChildren,
} from "react";

import type { MobileAudioPlayerSnapshot } from "@/lib/mobile-audio-player";

import type {
  ConnectionSupervisorStatus,
  FloorControlSnapshot,
  RoomSessionSnapshot,
} from "@linkptt/sdk";

import { getMyRooms, type LinkPTTRoom } from "@/lib/linkptt.api";
import { getStoredSession } from "@/lib/device-auth";
import { createMobileLinkPTTRuntime } from "@/lib/mobile-linkptt-runtime";

type BackendStatus = "idle" | "checking" | "ready";

type RuntimeEvent = {
  id: number;
  message: string;
};

interface MobileRuntimeContextValue {
  audioPlayerState: MobileAudioPlayerSnapshot;
  audioError: string | null;

  startAudio(): Promise<void>;
  stopAudio(): Promise<void>;

  rooms: readonly LinkPTTRoom[];
  backendStatus: BackendStatus;
  backendError: string | null;

  connectionStatus: ConnectionSupervisorStatus;
  roomSessions: readonly RoomSessionSnapshot[];
  runtimeError: string | null;
  runtimeEvents: readonly RuntimeEvent[];

  floorState: FloorControlSnapshot;

  connectRuntime(): Promise<void>;
  retryRoomsLoading(): Promise<void>;
  requestFloor(roomId: string): Promise<FloorControlSnapshot>;
  releaseFloor(roomId: string): Promise<void>;
}

const MobileRuntimeContext = createContext<MobileRuntimeContextValue | null>(
  null,
);

function describeError(cause: unknown, fallback: string): string {
  return cause instanceof Error && cause.message ? cause.message : fallback;
}

export function MobileRuntimeProvider({ children }: PropsWithChildren) {
  const [audioPlayerState, setAudioPlayerState] =
    useState<MobileAudioPlayerSnapshot>({
      status: "locked",
      receivedFrames: 0,
      playedFrames: 0,
      droppedFrames: 0,
      activeRooms: 0,
      bufferedFrames: 0,
    });

  const [audioError, setAudioError] = useState<string | null>(null);

  const [rooms, setRooms] = useState<LinkPTTRoom[]>([]);
  const [backendStatus, setBackendStatus] = useState<BackendStatus>("idle");
  const [backendError, setBackendError] = useState<string | null>(null);

  const [connectionStatus, setConnectionStatus] =
    useState<ConnectionSupervisorStatus>("idle");
  const [roomSessions, setRoomSessions] = useState<
    readonly RoomSessionSnapshot[]
  >([]);
  const [runtimeError, setRuntimeError] = useState<string | null>(null);
  const [runtimeEvents, setRuntimeEvents] = useState<RuntimeEvent[]>([]);

  const [floorState, setFloorState] = useState<FloorControlSnapshot>({
    status: "idle",
  });

  const runtimeRef = useRef<ReturnType<
    typeof createMobileLinkPTTRuntime
  > | null>(null);

  const initializationRef = useRef<Promise<void> | null>(null);
  const unsubscribeRef = useRef<Array<() => void>>([]);
  const eventIdRef = useRef(0);
  const mountedRef = useRef(true);

  const appendEvent = useCallback((message: string) => {
    const event: RuntimeEvent = {
      id: ++eventIdRef.current,
      message,
    };

    setRuntimeEvents((current) => [event, ...current].slice(0, 12));
  }, []);

  const connectRuntime = useCallback((): Promise<void> => {
    if (runtimeRef.current) {
      return Promise.resolve();
    }

    if (initializationRef.current) {
      return initializationRef.current;
    }

    setBackendStatus("checking");
    setBackendError(null);
    setRuntimeError(null);

    const operation = (async () => {
      try {
        const authorizedRooms = await getMyRooms();

        if (!mountedRef.current) return;

        const runtime = createMobileLinkPTTRuntime({
          onFatalError: (cause) => {
            if (!mountedRef.current) return;

            const message = describeError(
              cause,
              "Falha inesperada no runtime mobile.",
            );

            setRuntimeError(message);
            appendEvent(message);
          },
        });

        setAudioPlayerState(runtime.audioPlayer.state);

        runtimeRef.current = runtime;

        const syncRooms = () => {
          setRoomSessions([...runtime.sessions.getRooms()]);
        };

        unsubscribeRef.current = [
          runtime.audioPlayer.on("state", (snapshot) => {
            setAudioPlayerState(snapshot);
          }),

          runtime.audioPlayer.on("error", (event) => {
            const message = describeError(
              event.error,
              "Falha na reprodução de áudio.",
            );

            setAudioError(message);

            appendEvent(
              event.roomId
                ? `Falha na reprodução de áudio em ${event.roomId}.`
                : message,
            );
          }),

          runtime.supervisor.on("state", (snapshot) => {
            setConnectionStatus(snapshot.status);

            if (snapshot.status === "connected") {
              setRuntimeError(null);
              appendEvent("Conexão com o servidor estabelecida.");
            }

            if (snapshot.status === "reconnecting") {
              appendEvent("Conexão perdida. Tentando reconectar.");

              setRuntimeError(
                describeError(
                  snapshot.lastError,
                  "Não foi possível manter a conexão.",
                ),
              );
            }
          }),

          runtime.sessions.on("room.state", syncRooms),

          runtime.sessions.on("room.joined", (session) => {
            appendEvent(`Entrada confirmada na sala ${session.roomId}.`);
          }),

          runtime.sessions.on("room.error", (event) => {
            const message = describeError(
              event.error,
              "Falha ao entrar na sala.",
            );

            setRuntimeError(message);
            appendEvent(
              `Falha na operação ${event.operation}: ${event.roomId}.`,
            );
          }),

          runtime.sessions.on("room.participant.joined", (event) => {
            appendEvent(
              `${event.displayName || event.participantId} entrou em ${event.roomId}.`,
            );
          }),

          runtime.sessions.on("room.participant.left", (event) => {
            appendEvent(
              `${event.displayName || event.participantId} saiu de ${event.roomId}.`,
            );
          }),

          runtime.floorControl.on("state", (snapshot) => {
            setFloorState(snapshot);
          }),

          runtime.floorControl.on("floor.granted", (lease) => {
            appendEvent(`Piso concedido na sala ${lease.roomId}.`);
          }),

          runtime.floorControl.on("floor.denied", (denial) => {
            appendEvent(`Piso negado em ${denial.roomId}: ${denial.message}`);
          }),

          runtime.floorControl.on("floor.released", (event) => {
            appendEvent(
              event.confirmed
                ? `Piso liberado na sala ${event.lease.roomId}.`
                : `Liberação não confirmada em ${event.lease.roomId}.`,
            );
          }),

          runtime.floorControl.on("floor.expired", (lease) => {
            appendEvent(`Piso expirado na sala ${lease.roomId}.`);
          }),

          runtime.floorControl.on("floor.lost", (event) => {
            appendEvent(`Piso perdido na sala ${event.roomId}.`);
          }),

          runtime.floorControl.on("floor.error", (event) => {
            const message = describeError(
              event.error,
              `Falha ao ${event.operation} o piso.`,
            );

            setRuntimeError(message);
            appendEvent(`Erro no controle do piso em ${event.roomId}.`);
          }),

          runtime.floorControl.on("floor.remote.granted", (event) => {
            appendEvent(
              `Participante ${event.participantId} obteve o piso em ${event.roomId}.`,
            );
          }),

          runtime.floorControl.on("floor.remote.released", (event) => {
            appendEvent(
              `Participante ${event.participantId} liberou o piso em ${event.roomId}.`,
            );
          }),

          runtime.floorControl.on("floor.remote.expired", (event) => {
            appendEvent(
              `O piso de ${event.participantId} expirou em ${event.roomId}.`,
            );
          }),
        ];

        setRooms(authorizedRooms);
        setRoomSessions([...runtime.sessions.getRooms()]);
        setConnectionStatus(runtime.supervisor.state.status);
        setFloorState(runtime.floorControl.state);

        setBackendStatus("ready");

        // Todas as salas autorizadas são registradas no mesmo runtime.
        runtime.start(authorizedRooms.map((room) => room.id));
      } catch (cause) {
        if (!mountedRef.current) return;

        setBackendError(
          describeError(cause, "Falha ao carregar as salas do LinkPTT."),
        );

        setBackendStatus("idle");
      }
    })();

    let tracked: Promise<void>;

    tracked = operation.finally(() => {
      if (initializationRef.current === tracked) {
        initializationRef.current = null;
      }
    });

    initializationRef.current = tracked;

    return tracked;
  }, [appendEvent]);

  const requestFloor = useCallback(
    (roomId: string): Promise<FloorControlSnapshot> => {
      const runtime = runtimeRef.current;

      if (!runtime) {
        return Promise.reject(
          new Error("O runtime do LinkPTT ainda não está conectado."),
        );
      }

      return runtime.floorControl.requestFloor(roomId);
    },
    [],
  );

  const releaseFloor = useCallback((roomId: string): Promise<void> => {
    const runtime = runtimeRef.current;

    if (!runtime) {
      return Promise.resolve();
    }

    return runtime.floorControl.releaseFloor(roomId);
  }, []);

  const startAudio = useCallback(async (): Promise<void> => {
    const runtime = runtimeRef.current;

    if (!runtime) {
      throw new Error("O runtime do LinkPTT ainda não está conectado.");
    }

    setAudioError(null);

    await runtime.audioPlayer.start();
  }, []);

  const stopAudio = useCallback(async (): Promise<void> => {
    const runtime = runtimeRef.current;

    if (!runtime) {
      throw new Error("O runtime do LinkPTT ainda não está conectado.");
    }

    await runtime.audioPlayer.stop();
  }, []);

  useEffect(() => {
    mountedRef.current = true;

    // Permite abrir o app diretamente em uma rota de sala.
    void getStoredSession()
      .then((session) => {
        if (session && mountedRef.current) {
          void connectRuntime();
        }
      })
      .catch((cause: unknown) => {
        if (mountedRef.current) {
          setBackendError(describeError(cause, "Falha ao recuperar a sessão."));
        }
      });

    return () => {
      mountedRef.current = false;

      for (const unsubscribe of unsubscribeRef.current) {
        unsubscribe();
      }

      unsubscribeRef.current = [];

      const runtime = runtimeRef.current;
      runtimeRef.current = null;

      if (runtime) {
        void runtime.dispose();
      }
    };
  }, [connectRuntime]);

  const value = useMemo<MobileRuntimeContextValue>(
    () => ({
      rooms,
      backendStatus,
      backendError,
      connectionStatus,
      roomSessions,
      runtimeError,
      runtimeEvents,
      floorState,
      connectRuntime,
      retryRoomsLoading: connectRuntime,
      requestFloor,
      releaseFloor,
      audioPlayerState,
      audioError,
      startAudio,
      stopAudio,
    }),
    [
      rooms,
      backendStatus,
      backendError,
      connectionStatus,
      roomSessions,
      runtimeError,
      runtimeEvents,
      floorState,
      connectRuntime,
      requestFloor,
      releaseFloor,
      audioPlayerState,
      audioError,
      startAudio,
      stopAudio,
    ],
  );

  return (
    <MobileRuntimeContext.Provider value={value}>
      {children}
    </MobileRuntimeContext.Provider>
  );
}

export function useMobileRuntime(): MobileRuntimeContextValue {
  const context = useContext(MobileRuntimeContext);

  if (!context) {
    throw new Error(
      "useMobileRuntime deve ser utilizado dentro de MobileRuntimeProvider.",
    );
  }

  return context;
}
