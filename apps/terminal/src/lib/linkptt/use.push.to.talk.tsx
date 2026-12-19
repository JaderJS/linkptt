import { useCallback, useEffect, useRef, useState } from "react";

import type { FloorControlSnapshot } from "@linkptt/sdk";

import {
  AudioPublisher,
  BrowserMicrophoneCapture,
  createLibOpusEncoder,
  type AudioPublisherSnapshot,
} from "@linkptt/sdk-web";

import { useLinkPTT } from "./linkptt.provider";

export type PushToTalkStatus =
  "idle" | "requesting" | "starting" | "transmitting" | "releasing" | "failed";

interface PushToTalkState {
  status: PushToTalkStatus;
  activeRoomId: string | null;
  floor: FloorControlSnapshot;
  publisher: AudioPublisherSnapshot | null;
  error: Error | null;
}

function toError(value: unknown): Error {
  return value instanceof Error ? value : new Error(String(value));
}

const initialFloor: FloorControlSnapshot = {
  status: "idle",
};

export function usePushToTalk() {
  const { runtime } = useLinkPTT();

  const [state, setState] = useState<PushToTalkState>({
    status: "idle",
    activeRoomId: null,
    floor: initialFloor,
    publisher: null,
    error: null,
  });

  const publisherRef = useRef<AudioPublisher | null>(null);
  const publisherPromiseRef = useRef<Promise<AudioPublisher> | null>(null);

  const activeRoomRef = useRef<string | null>(null);
  const activeSessionRef = useRef<number | null>(null);
  const sessionCounterRef = useRef(0);

  const captureControllerRef = useRef<AbortController | null>(null);
  const releasePromiseRef = useRef<Promise<void> | null>(null);
  const disposedRef = useRef(false);

  const publishState = useCallback((patch: Partial<PushToTalkState>) => {
    setState((current) => ({
      ...current,
      ...patch,
    }));
  }, []);

  const release = useCallback(
    async (roomId: string) => {
      if (releasePromiseRef.current) {
        return releasePromiseRef.current;
      }

      if (activeRoomRef.current !== roomId) return;

      // Invalidates any asynchronous operation still starting.
      activeSessionRef.current = null;

      captureControllerRef.current?.abort(
        new DOMException("PTT released.", "AbortError"),
      );
      captureControllerRef.current = null;

      publishState({ status: "releasing" });

      const operation = (async () => {
        let failure: unknown;

        // Stop capture and flush the final authorized Opus packet first.
        try {
          await publisherRef.current?.stop({ flush: true });
        } catch (error) {
          failure = error;
        }

        // Release the floor even if microphone shutdown failed.
        try {
          await runtime?.floorControl.releaseFloor(roomId);
        } catch (error) {
          failure ??= error;
        }

        if (failure !== undefined) {
          publishState({ error: toError(failure) });
        }

        activeRoomRef.current = null;

        publishState({
          status: "idle",
          activeRoomId: null,
          publisher: publisherRef.current?.state ?? null,
        });
      })();

      releasePromiseRef.current = operation;

      try {
        await operation;
      } finally {
        if (releasePromiseRef.current === operation) {
          releasePromiseRef.current = null;
        }
      }
    },
    [publishState, runtime],
  );

  const getPublisher = useCallback(async () => {
    if (!runtime) {
      throw new Error("LinkPTT ainda não foi inicializado.");
    }

    if (publisherRef.current) return publisherRef.current;
    if (publisherPromiseRef.current) return publisherPromiseRef.current;

    const creation = (async () => {
      const encoder = await createLibOpusEncoder();

      if (disposedRef.current) {
        encoder.dispose();
        throw new Error("O terminal foi encerrado.");
      }

      const capture = new BrowserMicrophoneCapture();

      try {
        const publisher = new AudioPublisher({
          capture,
          encoder,
          transmission: runtime.audio,
        });

        publisher.on("state", (snapshot) => {
          publishState({ publisher: snapshot });
        });

        publisher.on("error", ({ error }) => {
          publishState({ error: toError(error) });

          const roomId = activeRoomRef.current;

          if (roomId) {
            void release(roomId);
          }
        });

        publisherRef.current = publisher;

        publishState({
          publisher: publisher.state,
        });

        return publisher;
      } catch (error) {
        encoder.dispose();
        await capture.dispose();
        throw error;
      }
    })();

    publisherPromiseRef.current = creation;

    try {
      return await creation;
    } finally {
      if (publisherPromiseRef.current === creation) {
        publisherPromiseRef.current = null;
      }
    }
  }, [publishState, release, runtime]);

  const press = useCallback(
    async (roomId: string) => {
      if (!runtime || disposedRef.current) return;

      if (activeRoomRef.current) return;

      if (releasePromiseRef.current) {
        await releasePromiseRef.current;
      }

      if (activeRoomRef.current) return;

      const room = runtime.sessions.getRoom(roomId);

      if (room?.status !== "joined") {
        publishState({
          error: new Error("Entre na sala antes de transmitir."),
        });
        return;
      }

      const sessionId = ++sessionCounterRef.current;
      const controller = new AbortController();

      activeSessionRef.current = sessionId;
      activeRoomRef.current = roomId;
      captureControllerRef.current = controller;

      publishState({
        status: "requesting",
        activeRoomId: roomId,
        error: null,
      });

      try {
        // Do not open the microphone before receiving the floor grant.
        const floor = await runtime.floorControl.requestFloor(roomId);

        if (activeSessionRef.current !== sessionId) return;

        if (
          (floor.status !== "granted" && floor.status !== "renewing") ||
          !runtime.floorControl.canTransmit
        ) {
          throw new Error(
            floor.denial?.message ?? "O servidor não autorizou a transmissão.",
          );
        }

        publishState({ status: "starting" });

        const publisher = await getPublisher();

        if (activeSessionRef.current !== sessionId) return;

        await publisher.start(roomId, controller.signal);

        if (activeSessionRef.current !== sessionId) {
          await publisher.stop({ flush: false });
          return;
        }

        publishState({
          status: "transmitting",
          publisher: publisher.state,
        });
      } catch (cause) {
        if (activeSessionRef.current !== sessionId) return;

        publishState({
          status: "failed",
          error: toError(cause),
        });

        await release(roomId);
      }
    },
    [getPublisher, publishState, release, runtime],
  );

  useEffect(() => {
    disposedRef.current = false;

    if (!runtime) return;

    const unsubscribe = runtime.floorControl.on("state", (floor) => {
      publishState({ floor });

      const roomId = activeRoomRef.current;

      if (!roomId || floor.roomId !== roomId) return;

      if (
        floor.status === "lost" ||
        floor.status === "expired" ||
        floor.status === "failed" ||
        floor.status === "denied"
      ) {
        publishState({
          error: toError(
            floor.denial?.message ??
              floor.error ??
              new Error("A autorização de transmissão foi perdida."),
          ),
        });

        void release(roomId);
      }
    });

    publishState({
      floor: runtime.floorControl.state,
    });

    return () => {
      unsubscribe();
      disposedRef.current = true;

      const roomId = activeRoomRef.current;
      const publisher = publisherRef.current;

      activeSessionRef.current = null;
      captureControllerRef.current?.abort();
      publisherRef.current = null;

      // Stop local media before asking the server to release the floor.
      void (async () => {
        await publisher?.dispose();

        if (roomId) {
          await runtime.floorControl.releaseFloor(roomId);
        }
      })().catch((error: unknown) => {
        console.error("Erro ao encerrar publicação PTT:", error);
      });
    };
  }, [publishState, release, runtime]);

  return {
    ...state,
    press,
    release,
  };
}
