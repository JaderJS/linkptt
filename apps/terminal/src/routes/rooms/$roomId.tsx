/** biome-ignore-all lint/suspicious/useIterableCallbackReturn: <explanation> */
import {
  createFileRoute,
  getRouteApi,
  Link,
  useRouteContext,
} from "@tanstack/react-router";
import {
  Activity,
  ArrowLeft,
  History,
  LoaderCircle,
  Mic,
  MicOff,
  Radio,
  RefreshCw,
  ShieldAlert,
  Unplug,
  UserMinus,
  UserPlus,
  Volume2,
  VolumeX,
  Wifi,
  WifiOff,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { useLinkPTT } from "#/lib/linkptt/linkptt.provider";
import { useBrowserAudio } from "#/lib/linkptt/use.browser.audio";
import { usePushToTalk } from "#/lib/linkptt/use.push.to.talk";

const roomsRoute = getRouteApi("/rooms");

export const Route = createFileRoute("/rooms/$roomId")({
  component: RoomPage,
});

const connectionLabels = {
  idle: "Aguardando inicialização",
  connecting: "Conectando",
  connected: "Conectado",
  reconnecting: "Reconectando",
  stopped: "Desconectado",
} as const;

const roomLabels = {
  desired: "Aguardando conexão",
  joining: "Entrando na sala",
  joined: "Conectado à sala",
  leaving: "Saindo da sala",
  failed: "Falha na conexão",
} as const;

const pttLabels = {
  idle: "Segure para falar",
  requesting: "Solicitando transmissão...",
  starting: "Abrindo microfone...",
  transmitting: "Transmitindo — solte para encerrar",
  releasing: "Liberando transmissão...",
  failed: "Falha na transmissão",
} as const;

const activityPresentation = {
  "participant.joined": {
    label: "Participante entrou na sala",
    Icon: UserPlus,
    tone: "success",
  },
  "participant.left": {
    label: "Participante saiu da sala",
    Icon: UserMinus,
    tone: "muted",
  },
  "floor.granted": {
    label: "Direito de fala concedido",
    Icon: Mic,
    tone: "success",
  },
  "floor.denied": {
    label: "Solicitação de fala negada",
    Icon: ShieldAlert,
    tone: "warning",
  },
  "floor.released": {
    label: "Direito de fala liberado",
    Icon: MicOff,
    tone: "muted",
  },
  "floor.expired": {
    label: "Concessão de fala expirada",
    Icon: ShieldAlert,
    tone: "warning",
  },
  "floor.lost": {
    label: "Concessão de fala perdida",
    Icon: Unplug,
    tone: "warning",
  },
} as const;

type ActivityItem = {
  id: number;
  type: keyof typeof activityPresentation;
  roomId: string;
  participantId?: string;
  displayName?: string;
  actor: "self" | "participant";
  detail?: string;
  receivedAt: number;
};

type RoomTab = "events" | "history";

function RoomPage() {
  const { roomId } = Route.useParams();
  const { availableRooms, memberships } = roomsRoute.useLoaderData();
  const { user } = useRouteContext({ from: "__root__" });

  const browserAudio = useBrowserAudio();
  const ptt = usePushToTalk();

  const {
    connection,
    rooms,
    roomActivity,
    floorStates,
    error: connectionError,
    joinRoom,
  } = useLinkPTT();

  const [activeTab, setActiveTab] = useState<RoomTab>("events");
  const [retrying, setRetrying] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [notifications, setNotifications] = useState<readonly ActivityItem[]>(
    [],
  );

  const lastSeenEventId = useRef<number | null>(null);

  const roomInfo = availableRooms.find((room) => room.id === roomId);
  const roomSession = rooms.find((room) => room.roomId === roomId);
  const floorState = floorStates.find((state) => state.roomId === roomId);

  const isLinked = memberships.some(
    (membership) => membership.room_id === roomId,
  );

  const connected = connection.status === "connected";
  const joined = roomSession?.status === "joined";

  const participants =
    roomSession?.participants ?? roomInfo?.participants ?? [];

  const participantItems = participants.map((participantId) => {
    const displayName = roomSession?.participantDetails
      ?.find((participant) => participant.participantId === participantId)
      ?.displayName?.trim();

    return {
      participantId,
      displayName: displayName || participantId,
      isSelf: participantId === roomSession?.participantId,
    };
  });

  const roomEvents = useMemo(
    () => roomActivity.filter((event) => event.roomId === roomId),
    [roomActivity, roomId],
  );

  const isCurrentPTT = ptt.activeRoomId === roomId;

  const anotherRoomIsTransmitting = ptt.activeRoomId !== null && !isCurrentPTT;

  const floorAvailable =
    floorState?.status === "free" ||
    (floorState?.status === "held" && floorState.owner === "self") ||
    isCurrentPTT;

  const canUsePTT =
    connected &&
    joined &&
    floorAvailable &&
    !anotherRoomIsTransmitting &&
    ptt.status !== "releasing";

  const floorDescription =
    floorState?.status === "free"
      ? "Canal livre"
      : floorState?.status === "held"
        ? floorState.owner === "self"
          ? "Você está com o direito de fala"
          : "Outro participante está falando"
        : "Aguardando estado do canal";

  const floorTone =
    floorState?.status === "free"
      ? "bg-green-500"
      : floorState?.status === "held"
        ? floorState.owner === "self"
          ? "bg-green-500"
          : "bg-amber-500"
        : "bg-muted-foreground/50";

  const floorTextTone =
    floorState?.status === "held" && floorState.owner === "participant"
      ? "text-amber-600 dark:text-amber-400"
      : floorState?.status === "free" ||
          (floorState?.status === "held" && floorState.owner === "self")
        ? "text-green-600 dark:text-green-400"
        : "text-muted-foreground";

  useEffect(() => {
    const newestEventId = roomActivity.reduce(
      (latest, event) => Math.max(latest, event.id),
      0,
    );

    // Não exibe notificações antigas ao abrir ou trocar de sala.
    if (lastSeenEventId.current === null) {
      lastSeenEventId.current = newestEventId;
      return;
    }

    const newEvents = roomActivity.filter(
      (event) => event.roomId === roomId && event.id > lastSeenEventId.current!,
    );

    if (newEvents.length > 0) {
      setNotifications((current) => [...newEvents, ...current].slice(0, 3));
    }

    lastSeenEventId.current = Math.max(lastSeenEventId.current, newestEventId);
  }, [roomActivity, roomId]);

  useEffect(() => {
    if (notifications.length === 0) return;

    const timers = notifications.map((notification) =>
      window.setTimeout(() => {
        setNotifications((current) =>
          current.filter((item) => item.id !== notification.id),
        );
      }, 5_000),
    );

    return () => {
      timers.forEach((timer) => window.clearTimeout(timer));
    };
  }, [notifications]);

  async function handleRetryJoin() {
    setRetrying(true);
    setActionError(null);

    try {
      await joinRoom(roomId);
    } catch (cause) {
      setActionError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setRetrying(false);
    }
  }

  function handlePTTPress() {
    void ptt.press(roomId);
  }

  function handlePTTRelease() {
    void ptt.release(roomId);
  }

  if (!isLinked) {
    return (
      <main className="min-h-screen bg-background">
        <div className="mx-auto flex max-w-3xl flex-col gap-4 p-6 md:p-10">
          <Link
            to="/rooms"
            className="flex items-center gap-2 text-sm text-muted-foreground hover:text-foreground"
          >
            <ArrowLeft className="size-4" />
            Voltar às salas
          </Link>

          <section className="rounded-xl border border-dashed p-10 text-center">
            <ShieldAlert className="mx-auto size-9 text-muted-foreground" />
            <h1 className="mt-4 font-semibold">
              Sala não vinculada à sua conta
            </h1>
            <p className="mt-2 text-sm text-muted-foreground">
              Solicite acesso à sala antes de tentar utilizá-la.
            </p>
          </section>
        </div>
      </main>
    );
  }

  return (
    <main className="min-h-screen bg-background">
      {/* Notificações de eventos em tempo real */}
      <div
        aria-live="polite"
        aria-relevant="additions"
        className="pointer-events-none fixed top-4 right-4 z-50 flex w-[min(24rem,calc(100vw-2rem))] flex-col gap-2"
      >
        {notifications.map((event) => {
          const presentation = activityPresentation[event.type];
          const Icon = presentation.Icon;

          return (
            <div
              key={event.id}
              className="pointer-events-auto flex items-start gap-3 rounded-xl border bg-card p-4 shadow-lg"
            >
              <div className="flex size-9 shrink-0 items-center justify-center rounded-full bg-primary/10 text-primary">
                <Icon className="size-4" />
              </div>

              <div className="min-w-0 flex-1">
                <p className="text-sm font-semibold">{presentation.label}</p>
                <p className="mt-1 truncate text-xs text-muted-foreground">
                  {event.actor === "self"
                    ? "Você"
                    : `Participante: ${event.participantId ?? "não identificado"}`}
                </p>
              </div>
            </div>
          );
        })}
      </div>

      <div className="mx-auto flex max-w-5xl flex-col gap-6 p-6 md:p-10">
        <header className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex flex-col gap-3">
            <Link
              to="/rooms"
              className="flex items-center gap-2 text-sm text-muted-foreground hover:text-foreground"
            >
              <ArrowLeft className="size-4" />
              Voltar às salas
            </Link>

            <div className="flex items-center gap-3">
              <div className="flex size-12 items-center justify-center rounded-xl bg-primary text-primary-foreground">
                <Radio className="size-6" />
              </div>

              <div>
                <h1 className="text-2xl font-bold tracking-tight">
                  {roomInfo?.name ?? `Sala ${roomId}`}
                </h1>
                <p className="text-sm text-muted-foreground">
                  {roomInfo?.description || "Comunicação Push-to-Talk"}
                </p>
              </div>
            </div>
          </div>

          <div className="flex items-center gap-3">
            <div className="hidden text-right sm:block">
              <p className="text-sm font-medium">
                {user?.name || user?.email || "Usuário autenticado"}
              </p>
              <p className="text-xs text-muted-foreground">
                Sessão autenticada
              </p>
            </div>

            <Button
              type="button"
              variant={
                browserAudio.state.status === "playing"
                  ? "secondary"
                  : "outline"
              }
              disabled={!browserAudio.ready}
              onClick={() => {
                if (browserAudio.state.status === "playing") {
                  void browserAudio.stopAudio();
                } else {
                  void browserAudio.enableAudio();
                }
              }}
            >
              {browserAudio.state.status === "playing" ? (
                <Volume2 />
              ) : (
                <VolumeX />
              )}
              {browserAudio.state.status === "playing"
                ? "Áudio ativado"
                : "Ativar áudio"}
            </Button>
          </div>
        </header>

        {/* Estado da conexão */}
        <section className="rounded-xl border bg-card p-4">
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div className="flex items-center gap-3">
              <div
                className={[
                  "flex size-10 items-center justify-center rounded-full",
                  connected
                    ? "bg-green-500/10 text-green-600"
                    : "bg-muted text-muted-foreground",
                ].join(" ")}
              >
                {connected ? (
                  <Wifi className="size-5" />
                ) : (
                  <WifiOff className="size-5" />
                )}
              </div>

              <div>
                <p className="font-medium">Conexão com o servidor</p>
                <p className="text-sm text-muted-foreground">
                  {connectionLabels[connection.status]}
                </p>
              </div>
            </div>

            {connection.status === "reconnecting" && (
              <div className="text-right text-sm text-muted-foreground">
                <p>Tentativa {connection.attempt}</p>
                <p>
                  Nova tentativa em {Math.ceil(connection.retryInMs / 1000)}s
                </p>
              </div>
            )}

            {connection.status === "connecting" && (
              <RefreshCw className="size-5 animate-spin text-muted-foreground" />
            )}
          </div>

          {(connectionError || browserAudio.error) && (
            <p className="mt-3 rounded-lg bg-destructive/10 p-3 text-sm text-destructive">
              {(connectionError ?? browserAudio.error)?.message}
            </p>
          )}
        </section>

        {/* Informações da sala */}
        <section className="grid gap-3 sm:grid-cols-2">
          <div className="rounded-xl border bg-card p-4">
            <p className="text-sm text-muted-foreground">Estado da sala</p>
            <p className="mt-1 font-medium">
              {roomSession
                ? roomLabels[roomSession.status]
                : connected
                  ? "Aguardando entrada na sala"
                  : "Aguardando conexão"}
            </p>

            {roomSession?.error instanceof Error && (
              <p className="mt-2 text-sm text-destructive">
                {roomSession.error.message}
              </p>
            )}

            {roomSession?.status === "failed" && connected && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="mt-3"
                disabled={retrying}
                onClick={() => void handleRetryJoin()}
              >
                {retrying ? (
                  <LoaderCircle className="size-4 animate-spin" />
                ) : (
                  <RefreshCw className="size-4" />
                )}
                Tentar novamente
              </Button>
            )}
          </div>

          <div className="rounded-xl border bg-card p-4">
            <p className="text-sm text-muted-foreground">Participantes</p>
            <p className="mt-1 font-medium">
              {participants.length}{" "}
              {participants.length === 1
                ? "participante conectado"
                : "participantes conectados"}
            </p>
            <div className="mt-3 flex flex-wrap gap-2">
              {participantItems.map(
                ({ participantId, displayName, isSelf }) => (
                  <span
                    key={participantId}
                    title={`ID: ${participantId}`}
                    className="inline-flex items-center gap-1 rounded-md bg-muted px-2 py-1 text-xs"
                  >
                    <span>{displayName}</span>

                    {isSelf && (
                      <span className="text-muted-foreground">(você)</span>
                    )}
                  </span>
                ),
              )}

              {participantItems.length === 0 && (
                <span className="text-xs text-muted-foreground">
                  Nenhum participante informado.
                </span>
              )}
            </div>
          </div>
        </section>

        {/* Controle PTT */}
        <section className="flex flex-col items-center gap-5 rounded-2xl border bg-card p-6 md:p-10">
          <div className="text-center">
            <h2 className="text-lg font-semibold">Push-to-Talk</h2>
            <p className="mt-1 text-sm text-muted-foreground">
              Pressione e mantenha pressionado para transmitir.
            </p>
          </div>

          <div className="flex items-center gap-2">
            <span
              className={[
                "size-2.5 rounded-full",
                floorTone,
                floorState?.status === "held" ? "animate-pulse" : "",
              ].join(" ")}
            />
            <span className={`text-sm font-medium ${floorTextTone}`}>
              {floorDescription}
            </span>
          </div>

          <Button
            type="button"
            size="lg"
            variant={
              isCurrentPTT && ptt.status === "transmitting"
                ? "destructive"
                : "default"
            }
            className="h-44 w-full max-w-sm touch-none select-none rounded-3xl text-xl font-semibold shadow-lg"
            disabled={!canUsePTT}
            aria-label={
              isCurrentPTT ? pttLabels[ptt.status] : "Segure para falar"
            }
            aria-pressed={isCurrentPTT && ptt.status === "transmitting"}
            onPointerDown={(event) => {
              if (event.button !== 0) return;

              event.currentTarget.setPointerCapture(event.pointerId);
              handlePTTPress();
            }}
            onPointerUp={handlePTTRelease}
            onPointerCancel={handlePTTRelease}
            onLostPointerCapture={handlePTTRelease}
            onKeyDown={(event) => {
              if (
                (event.key === " " || event.key === "Enter") &&
                !event.repeat
              ) {
                event.preventDefault();
                handlePTTPress();
              }
            }}
            onKeyUp={(event) => {
              if (event.key === " " || event.key === "Enter") {
                event.preventDefault();
                handlePTTRelease();
              }
            }}
            onBlur={handlePTTRelease}
            onContextMenu={(event) => event.preventDefault()}
          >
            <span className="flex flex-col items-center gap-3 text-center">
              {isCurrentPTT && ptt.status === "transmitting" ? (
                <Mic className="size-12" />
              ) : (
                <MicOff className="size-12" />
              )}

              {isCurrentPTT ? pttLabels[ptt.status] : "Segure para falar"}
            </span>
          </Button>

          {!connected && (
            <p className="text-center text-sm text-muted-foreground">
              Aguarde a conexão com o servidor.
            </p>
          )}

          {connected && !joined && (
            <p className="text-center text-sm text-muted-foreground">
              A transmissão estará disponível após entrar na sala.
            </p>
          )}

          {joined &&
            floorState?.status === "held" &&
            floorState.owner === "participant" && (
              <p className="text-center text-sm text-muted-foreground">
                O canal está sendo utilizado por outro participante.
              </p>
            )}

          {joined && floorState?.status === "unknown" && (
            <p className="text-center text-sm text-muted-foreground">
              Aguardando confirmação do estado do canal.
            </p>
          )}

          {anotherRoomIsTransmitting && (
            <p className="text-center text-sm text-muted-foreground">
              Você já está transmitindo ou solicitando fala em outra sala.
            </p>
          )}

          {(ptt.error || actionError) && (
            <p
              role="alert"
              className="w-full max-w-sm rounded-lg bg-destructive/10 p-3 text-sm text-destructive"
            >
              {actionError ?? ptt.error?.message}
            </p>
          )}
        </section>

        {/* Abas de atividade e histórico */}
        <section className="flex flex-col gap-4">
          <div
            role="tablist"
            aria-label="Conteúdo da sala"
            className="flex border-b"
          >
            <button
              type="button"
              role="tab"
              id="room-events-tab"
              aria-selected={activeTab === "events"}
              aria-controls="room-events-panel"
              onClick={() => setActiveTab("events")}
              className={[
                "flex items-center gap-2 border-b-2 px-4 py-3 text-sm font-medium transition-colors",
                activeTab === "events"
                  ? "border-primary text-foreground"
                  : "border-transparent text-muted-foreground hover:text-foreground",
              ].join(" ")}
            >
              <Activity className="size-4" />
              Eventos WebSocket
            </button>

            <button
              type="button"
              role="tab"
              id="room-history-tab"
              aria-selected={activeTab === "history"}
              aria-controls="room-history-panel"
              onClick={() => setActiveTab("history")}
              className={[
                "flex items-center gap-2 border-b-2 px-4 py-3 text-sm font-medium transition-colors",
                activeTab === "history"
                  ? "border-primary text-foreground"
                  : "border-transparent text-muted-foreground hover:text-foreground",
              ].join(" ")}
            >
              <History className="size-4" />
              Histórico de áudio
            </button>
          </div>

          {activeTab === "events" && (
            <div
              id="room-events-panel"
              role="tabpanel"
              aria-labelledby="room-events-tab"
              className="flex flex-col gap-4"
            >
              <div>
                <h2 className="font-semibold">Atividade da sala</h2>
                <p className="text-sm text-muted-foreground">
                  Entradas, saídas e movimentações do Push-to-Talk.
                </p>
              </div>

              {roomEvents.length === 0 ? (
                <div className="rounded-xl border border-dashed p-10 text-center">
                  <Activity className="mx-auto size-8 text-muted-foreground" />
                  <p className="mt-3 font-medium">Nenhum evento recebido</p>
                  <p className="mt-1 text-sm text-muted-foreground">
                    Os eventos desta sala aparecerão aqui em tempo real.
                  </p>
                </div>
              ) : (
                <div className="flex flex-col divide-y rounded-xl border bg-card">
                  {roomEvents.map((event) => {
                    const presentation = activityPresentation[event.type];

                    const Icon = presentation.Icon;

                    const participantDisplayName =
                      event.displayName?.trim() ||
                      roomSession?.participantDetails
                        ?.find(
                          (participant) =>
                            participant.participantId === event.participantId,
                        )
                        ?.displayName?.trim() ||
                      event.participantId ||
                      "não informado";

                    const toneClass = {
                      success: "bg-green-500/10 text-green-600",
                      muted: "bg-muted text-muted-foreground",
                      warning: "bg-amber-500/10 text-amber-600",
                    }[presentation.tone];

                    return (
                      <article
                        key={event.id}
                        className="flex items-center gap-3 p-4"
                      >
                        <div
                          className={[
                            "flex size-9 shrink-0 items-center justify-center rounded-full",
                            toneClass,
                          ].join(" ")}
                        >
                          <Icon className="size-4" />
                        </div>

                        <div className="min-w-0 flex-1">
                          <p className="text-sm font-medium">
                            {presentation.label}
                          </p>

                          <p className="truncate text-xs text-muted-foreground">
                            {event.actor === "self"
                              ? "Você"
                              : `Participante: ${participantDisplayName}`}
                          </p>

                          {event.detail && (
                            <p className="mt-1 text-xs text-muted-foreground">
                              {event.detail}
                            </p>
                          )}
                        </div>

                        <time
                          dateTime={new Date(event.receivedAt).toISOString()}
                          className="shrink-0 text-xs text-muted-foreground"
                        >
                          {new Date(event.receivedAt).toLocaleTimeString(
                            "pt-BR",
                          )}
                        </time>
                      </article>
                    );
                  })}
                </div>
              )}
            </div>
          )}

          {activeTab === "history" && (
            <div
              id="room-history-panel"
              role="tabpanel"
              aria-labelledby="room-history-tab"
              className="rounded-xl border border-dashed p-10 text-center"
            >
              <History className="mx-auto size-8 text-muted-foreground" />
              <p className="mt-3 font-medium">Histórico de áudio</p>
              <p className="mt-1 text-sm text-muted-foreground">
                O histórico de transmissões desta sala será disponibilizado
                nesta aba.
              </p>
            </div>
          )}
        </section>

        <footer className="flex flex-wrap items-center justify-between gap-3 border-t pt-4 text-xs text-muted-foreground">
          <span className="break-all">ID da sala: {roomId}</span>

          <Link
            to="/rooms"
            className="font-medium text-primary hover:underline"
          >
            Voltar à lista de salas
          </Link>
        </footer>
      </div>
    </main>
  );
}
