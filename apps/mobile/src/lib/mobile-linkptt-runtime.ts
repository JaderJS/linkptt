import * as Crypto from "expo-crypto";

import {
  ConnectionSupervisor,
  LinkPTTClient,
  SessionManager,
} from "@linkptt/sdk";

import { env } from "@/env";
import { requestWebSocketTicket } from "@/lib/linkptt.api";
import { ReactNativeWebSocketTransport } from "@/lib/react-native-websocket-transport";

export interface MobileLinkPTTRuntime {
  readonly supervisor: ConnectionSupervisor;
  readonly sessions: SessionManager;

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
      // Cada tentativa, inclusive uma reconexão, recebe um ticket novo.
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

  const sessions = new SessionManager({ supervisor });

  function start(roomIds: readonly string[]): void {
    if (disposed) {
      throw new Error("O runtime mobile já foi encerrado.");
    }

    if (started) return;

    started = true;

    const desiredRoomIds = [
      ...new Set(roomIds.map((roomId) => roomId.trim()).filter(Boolean)),
    ];

    // Só podemos registrar as salas depois que o client estiver conectado.
    // Depois disso, o SessionManager mantém as salas desejadas e as restaura
    // automaticamente quando o ConnectionSupervisor reconectar.
    const joinRooms = (status: typeof supervisor.state) => {
      if (status.status !== "connected") return;

      unsubscribeOnConnected?.();
      unsubscribeOnConnected = undefined;

      for (const roomId of desiredRoomIds) {
        void sessions.joinRoom(roomId).catch(() => {
          // O SessionManager publica room.error e room.state.
          // A interface poderá apresentar a falha sem gerar rejeição solta.
        });
      }
    };

    unsubscribeOnConnected = supervisor.on("state", joinRooms);

    // Protege contra o caso de o supervisor já estar conectado.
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

    // Primeiro removemos os listeners da camada de salas; depois encerramos
    // o supervisor e sua conexão WebSocket.
    sessions.dispose();

    await supervisor.stop();
  }

  return {
    supervisor,
    sessions,
    start,
    dispose,
  };
}
