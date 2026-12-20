import {
  CURRENT_PROTOCOL_VERSION,
  decodeAudioFrame as decodeProtocolAudioFrame,
  decodeControlMessage as decodeProtocolControlMessage,
  encodeAudioFrame,
  encodeControlMessage as encodeProtocolControlMessage,
} from "@linkptt/protocol";
import {
  AudioTransmissionService,
  ConnectionSupervisor,
  FloorControlService,
  LinkPTTClient,
  SessionManager,
} from "@linkptt/sdk";

import {
  createAudioFrameCodec,
  createControlMessageCodec,
  WebSocketControlTransport,
} from "@linkptt/sdk-web";

const controlCodec = createControlMessageCodec({
  protocolVersion: CURRENT_PROTOCOL_VERSION,

  encodeControlMessage: (message) => {
    if (message.version !== CURRENT_PROTOCOL_VERSION) {
      throw new TypeError(`Unsupported protocol version: ${message.version}`);
    }

    return encodeProtocolControlMessage({
      ...message,
      version: CURRENT_PROTOCOL_VERSION,
    });
  },

  decodeControlMessage: decodeProtocolControlMessage,
});
const audioCodec = createAudioFrameCodec({
  encodeAudioFrame,

  // O protocolo V1 não possui roomId. Normalizamos para string vazia.
  decodeAudioFrame: (packet) => {
    const frame = decodeProtocolAudioFrame(packet);

    return {
      roomId: frame.roomId ?? "",
      flags: frame.flags,
      sequence: frame.sequence,
      timestamp: frame.timestamp,
      payload: frame.payload,
    };
  },
});

export interface LinkPTTRuntimeOptions {
  endpoint: string;
  getWebSocketTicket: () => Promise<string>;
}

export function createLinkPTTRuntime({
  endpoint,
  getWebSocketTicket,
}: LinkPTTRuntimeOptions) {
  const supervisor = new ConnectionSupervisor({
    createClient: async () => {
      // Cada tentativa de conexão recebe um ticket novo.
      const ticket = await getWebSocketTicket();

      return new LinkPTTClient({
        transport: new WebSocketControlTransport({
          endpoint,
          protocols: `linkptt-ticket.${ticket}`,
          codec: controlCodec,
          audioCodec,
        }),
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

  const audio = new AudioTransmissionService({
    supervisor,
    floorControl,
    sessions,
  });

  let disposePromise: Promise<void> | undefined;

  return {
    supervisor,
    sessions,
    floorControl,
    audio,

    start() {
      return supervisor.start();
    },

    dispose() {
      if (!disposePromise) {
        disposePromise = (async () => {
          audio.dispose();

          try {
            await floorControl.dispose();
          } finally {
            try {
              await supervisor.stop();
            } finally {
              sessions.dispose();
            }
          }
        })();
      }

      return disposePromise;
    },
  };
}

export type LinkPTTRuntime = ReturnType<typeof createLinkPTTRuntime>;
