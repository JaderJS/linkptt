import * as Crypto from "expo-crypto";

import {
  ConnectionSupervisor,
  FloorControlService,
  LinkPTTClient,
  SessionManager,
  ConnectionSupervisorStatus,
  FloorControlSnapshot,
  RoomSessionSnapshot,
} from "@linkptt/sdk";

import { env } from "@/env";
import { requestWebSocketTicket } from "@/lib/linkptt.api";
import { ReactNativeWebSocketTransport } from "@/lib/react-native-websocket-transport";

export interface MobileLinkPTTRuntime {
  readonly supervisor: ConnectionSupervisor;
  readonly sessions: SessionManager;
  readonly floorControl: FloorControlService;

  start(roomIds: readonly string[]): void;
  dispose(): Promise<void>;
}

function getWebSocketEndpoint(): string {
  const resource = new URL(env.EXPO_PUBLIC_LINKPTT_RESOURCE);

  if (
    resource.protocol !== "https:" ||
    resource.username ||
    resource.password ||
    resource.search ||
    resource.hash
  ) {
    throw new Error("URL do servidor LinkPTT inválida.");
  }

  const endpoint = new URL("/ws", resource);
  endpoint.protocol = "wss:";

  return endpoint.toString();
}

export function createMobileLinkPTTRuntime(options?: {
  onFatalError?: (error: unknown) => void;
}): MobileLinkPTTRuntime {
  let started = false;
  let disposed = false;
  let unsubscribeOnConnected: (() => void) | undefined;

  const supervisor = new ConnectionSupervisor({
    createClient: async () => {
      // Cada tentativa, inclusive reconexões, recebe um ticket novo.
      const ticket = await requestWebSocketTicket();

      const transport = new ReactNativeWebSocketTransport({
        endpoint: getWebSocketEndpoint(),
        protocols: `linkptt-ticket.${ticket.ticket}`,
      });

      return new LinkPTTClient({
        transport,
        requestIdFactory: () => Crypto.randomUUID(),
      });
    },
  });

  const sessions = new SessionManager({
    supervisor,
  });

  // O FloorControlService acompanha o supervisor e as sessões.
  // Ele também gerencia renovação automática do lease.
  const floorControl = new FloorControlService({
    supervisor,
    sessions,
  });

  function start(roomIds: readonly string[]): void {
    if (disposed) {
      throw new Error("O runtime mobile já foi encerrado.");
    }

    if (started) return;

    started = true;

    const desiredRoomIds = [
      ...new Set(roomIds.map((roomId) => roomId.trim()).filter(Boolean)),
    ];

    // Registra as salas desejadas assim que houver conexão.
    // O SessionManager também restaura essas salas nas reconexões futuras.
    const joinRooms = (snapshot: typeof supervisor.state) => {
      if (snapshot.status !== "connected") return;

      unsubscribeOnConnected?.();
      unsubscribeOnConnected = undefined;

      for (const roomId of desiredRoomIds) {
        void sessions.joinRoom(roomId).catch(() => {
          // A falha é publicada pelo próprio SessionManager.
        });
      }
    };

    unsubscribeOnConnected = supervisor.on("state", joinRooms);

    // Evita perder uma conexão já estabelecida antes do listener.
    joinRooms(supervisor.state);

    void supervisor.start().catch((error: unknown) => {
      options?.onFatalError?.(error);
    });
  }

  async function dispose(): Promise<void> {
    if (disposed) return;

    disposed = true;

    unsubscribeOnConnected?.();
    unsubscribeOnConnected = undefined;

    // Ordem importante:
    // 1. tenta liberar o lease enquanto a conexão está disponível;
    // 2. encerra o gerenciamento de salas;
    // 3. encerra o WebSocket e o supervisor.
    await floorControl.dispose();

    sessions.dispose();

    await supervisor.stop();
  }

  return {
    supervisor,
    sessions,
    floorControl,
    start,
    dispose,
  };
}
