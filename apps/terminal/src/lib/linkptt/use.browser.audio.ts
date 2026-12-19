import { useCallback, useEffect, useRef, useState } from "react";

import {
  BrowserAudioPlayer,
  type BrowserAudioPlayerSnapshot,
} from "@linkptt/sdk-web";

import { useLinkPTT } from "./linkptt.provider";

const initialState: BrowserAudioPlayerSnapshot = {
  status: "locked",
  receivedFrames: 0,
  playedFrames: 0,
  droppedFrames: 0,
  activeRooms: 0,
  bufferedFrames: 0,
};

export function useBrowserAudio() {
  const { runtime } = useLinkPTT();

  const playerRef = useRef<BrowserAudioPlayer | null>(null);

  const [ready, setReady] = useState(false);
  const [state, setState] = useState<BrowserAudioPlayerSnapshot>(initialState);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    if (!runtime) return;

    let active = true;

    const player = new BrowserAudioPlayer({
      transmission: runtime.audio,
      sessions: runtime.sessions,
    });

    playerRef.current = player;

    let stateUpdateTimer: ReturnType<typeof setTimeout> | undefined;
    const unsubscribeState = player.on("state", () => {
      if (!active || stateUpdateTimer !== undefined) return;

      stateUpdateTimer = setTimeout(() => {
        stateUpdateTimer = undefined;

        if (active) {
          setState(player.state);
        }
      }, 250);
    });

    const unsubscribeError = player.on("error", ({ error }) => {
      if (active) {
        setError(error instanceof Error ? error : new Error(String(error)));
      }
    });

    setState(player.state);
    setReady(true);

    return () => {
      active = false;
      setReady(false);

      if (stateUpdateTimer !== undefined) {
        clearTimeout(stateUpdateTimer);
      }

      unsubscribeState();
      unsubscribeError();

      playerRef.current = null;

      void player.dispose();
    };
  }, [runtime]);

  const enableAudio = useCallback(async () => {
    const player = playerRef.current;

    if (!player) {
      throw new Error("O receptor de áudio ainda não foi inicializado.");
    }

    setError(null);
    await player.start();
  }, []);

  const stopAudio = useCallback(async () => {
    await playerRef.current?.stop();
  }, []);

  return {
    ready,
    state,
    error,
    enableAudio,
    stopAudio,
  };
}
