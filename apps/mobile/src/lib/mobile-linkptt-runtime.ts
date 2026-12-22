import * as Crypto from "expo-crypto";

import {
  AudioTransmissionService,
  ConnectionSupervisor,
  FloorControlService,
  LinkPTTClient,
  SessionManager,
} from "@linkptt/sdk";

import { env } from "@/env";
import { requestWebSocketTicket } from "@/lib/linkptt.api";
import { ReactNativeWebSocketTransport } from "@/lib/react-native-websocket-transport";

export interface MobileLinkPTTRuntime {
  readonly supervisor: ConnectionSupervisor;
  readonly sessions: SessionManager;
  readonly floorControl: FloorControlService;
  readonly audioTransmission: AudioTransmissionService;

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

  const floorControl = new FloorControlService({
    supervisor,
    sessions,
  });

  // O serviço acompanha o transporte de áudio da conexão atual.
  // Também distribui os frames recebidos por seus consumidores.
  const audioTransmission = new AudioTransmissionService({
    supervisor,
    floorControl,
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

    // A ordem de encerramento é importante:
    // 1. encerra a assinatura do transporte de áudio;
    // 2. tenta liberar o piso enquanto a conexão está ativa;
    // 3. encerra o gerenciamento de salas;
    // 4. encerra o WebSocket.
    audioTransmission.dispose();

    await floorControl.dispose();

    sessions.dispose();

    await supervisor.stop();
  }

  return {
    supervisor,
    sessions,
    floorControl,
    audioTransmission,
    start,
    dispose,
  };
}
