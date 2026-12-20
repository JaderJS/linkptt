import { createFileRoute } from "@tanstack/react-router";
import {
  LogOut,
  Radio,
  RefreshCw,
  Wifi,
  WifiOff,
  Volume2,
  VolumeX,
  Mic,
  MicOff,
  ShieldAlert,
  Unplug,
  UserPlus,
  UserMinus,
  Activity,
  LoaderCircle,
  LockKeyhole,
  Search,
} from "lucide-react";

import { useBrowserAudio } from "#/lib/linkptt/use.browser.audio";
import { Button } from "@/components/ui/button";
import { LinkPTTProvider, useLinkPTT } from "#/lib/linkptt/linkptt.provider";
import { usePushToTalk } from "#/lib/linkptt/use.push.to.talk";
import { useRouteContext } from "@tanstack/react-router";

import { useMemo, useState, type FormEvent } from "react";

import {
  getTerminalRooms,
  getTerminalRoomMemberships,
  joinTerminalRoom,
  type TerminalRoom,
} from "#/lib/linkptt/rooms.functions";

export const Route = createFileRoute("/rooms/$roomId")({
  loader: async () => {
    const [availableRooms, memberships] = await Promise.all([
      getTerminalRooms(),
      getTerminalRoomMemberships(),
    ]);
    return {
      availableRooms,
      memberships,
    };
  },
  component: TerminalRoute,
});

function TerminalRoute() {
  const { availableRooms, memberships } = Route.useLoaderData();

  const initialRoomIds = useMemo(
    () => memberships.map((membership) => membership.room_id),
    [memberships],
  );

  return (
    <LinkPTTProvider enabled={true} initialRoomIds={initialRoomIds}>
      <TerminalPage availableRooms={availableRooms} />
    </LinkPTTProvider>
  );
}

const connectionLabels = {
  idle: "Aguardando inicialização",
  connecting: "Conectando",
  connected: "Conectado",
  reconnecting: "Reconectando",
  stopped: "Desconectado",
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

const roomLabels = {
  desired: "Aguardando conexão",
  joining: "Entrando na sala",
  joined: "Conectado à sala",
  leaving: "Saindo da sala",
  failed: "Falha na operação",
} as const;

function TerminalPage({
  availableRooms,
}: {
  availableRooms: readonly TerminalRoom[];
}) {
  const { user } = useRouteContext({ from: "__root__" });

  const browserAudio = useBrowserAudio();

  const ptt = usePushToTalk();

  const {
    connection,
    rooms,
    roomActivity,
    floorStates,
    error,
    joinRoom,
    leaveRoom,
    refreshAuthorization,
  } = useLinkPTT();

  const [roomSearch, setRoomSearch] = useState("");
  const [selectedRoomId, setSelectedRoomId] = useState<string | null>(null);
  const [roomPassword, setRoomPassword] = useState("");
  const [busyRoomId, setBusyRoomId] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  const connected = connection.status === "connected";

  const selectedRoom = availableRooms.find(
    (room) => room.id === selectedRoomId,
  );

  const filteredAvailableRooms = useMemo(() => {
    const search = roomSearch.trim().toLocaleLowerCase("pt-BR");

    return availableRooms.filter((room) => {
      if (!search) return true;

      return [room.name, room.description, room.id].some((value) =>
        value.toLocaleLowerCase("pt-BR").includes(search),
      );
    });
  }, [availableRooms, roomSearch]);

  const desiredRoomIds = new Set(
    rooms.filter((room) => room.desired).map((room) => room.roomId),
  );

  const floorStateByRoom = new Map(
    floorStates.map((state) => [state.roomId, state]),
  );

  async function handleJoin(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();

    if (!selectedRoom || !connected) return;

    setBusyRoomId(selectedRoom.id);
    setActionError(null);

    try {
      // 1. Cria ou reutiliza o vínculo persistente da sessão.
      await joinTerminalRoom({
        data: {
          roomId: selectedRoom.id,
          password: roomPassword,
        },
      });

      // 2. Reconecta o WebSocket para atualizar AllowedRoomIDs.
      //    As salas anteriormente desejadas serão restauradas pelo SDK.
      await refreshAuthorization();

      // 3. Entra na nova sala pelo protocolo PTT.
      await joinRoom(selectedRoom.id);

      setSelectedRoomId(null);
      setRoomPassword("");
    } catch (cause) {
      setActionError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusyRoomId(null);
    }
  }

  async function handleLeave(targetRoomId: string) {
    setBusyRoomId(targetRoomId);
    setActionError(null);

    try {
      await leaveRoom(targetRoomId);
    } catch (cause) {
      setActionError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusyRoomId(null);
    }
  }

  return (
    <main className="min-h-screen bg-background">
      <div className="mx-auto flex max-w-5xl flex-col gap-8 p-6 md:p-10">
        <header className="flex items-center justify-between">
          <div className="flex items-center gap-3">
            <div className="text-right">
              <p className="text-sm font-medium">
                {user?.name || user?.email || "Usuário autenticado"}
              </p>
              <p className="text-xs text-muted-foreground">
                Sessão autenticada
              </p>
            </div>

            <form method="post" action="/auth/logout">
              <Button type="submit" variant="outline">
                <LogOut />
                Sair
              </Button>
            </form>
          </div>
          <Button
            variant={
              browserAudio.state.status === "playing" ? "secondary" : "outline"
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

          <div className="flex items-center gap-3">
            <div className="flex size-11 items-center justify-center rounded-xl bg-primary text-primary-foreground">
              <Radio className="size-6" />
            </div>

            <div>
              <h1 className="text-xl font-bold tracking-tight">
                LinkPTT Terminal
              </h1>
              <p className="text-sm text-muted-foreground">
                Comunicação Push-to-Talk
              </p>
            </div>
          </div>
        </header>

        <section className="rounded-xl border bg-card p-5">
          <div className="flex items-center justify-between gap-4">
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

          <div className="flex flex-wrap gap-4 text-xs text-muted-foreground">
            <span>Frames recebidos: {browserAudio.state.receivedFrames}</span>

            <span>Frames reproduzidos: {browserAudio.state.playedFrames}</span>

            <span>Frames descartados: {browserAudio.state.droppedFrames}</span>

            <span>Frames no buffer: {browserAudio.state.bufferedFrames}</span>
          </div>

          {browserAudio.error && (
            <p className="rounded-lg bg-destructive/10 p-3 text-sm text-destructive">
              {browserAudio.error.message}
            </p>
          )}

          {error && (
            <p className="mt-4 rounded-lg bg-destructive/10 p-3 text-sm text-destructive">
              {error.message}
            </p>
          )}
        </section>

        <section className="flex flex-col gap-4">
          <div>
            <h2 className="text-lg font-semibold">Descobrir salas</h2>
            <p className="text-sm text-muted-foreground">
              Pesquise as salas disponíveis e solicite acesso.
            </p>
          </div>

          <div className="relative">
            <Search className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />

            <input
              value={roomSearch}
              onChange={(event) => setRoomSearch(event.target.value)}
              placeholder="Pesquisar por nome, descrição ou ID"
              className="h-10 w-full rounded-lg border border-input bg-background pr-3 pl-9 text-sm outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring"
            />
          </div>

          {filteredAvailableRooms.length === 0 ? (
            <div className="rounded-xl border border-dashed p-8 text-center">
              <p className="font-medium">Nenhuma sala encontrada</p>
              <p className="mt-1 text-sm text-muted-foreground">
                Tente outro termo de pesquisa.
              </p>
            </div>
          ) : (
            <div className="grid gap-2">
              {filteredAvailableRooms.map((room) => {
                const alreadyDesired = desiredRoomIds.has(room.id);
                const isSelected = selectedRoomId === room.id;
                const isOpen = room.status === "open";

                return (
                  <article
                    key={room.id}
                    className={[
                      "flex flex-col gap-3 rounded-xl border p-4 sm:flex-row sm:items-center sm:justify-between",
                      isSelected ? "border-primary bg-primary/5" : "bg-card",
                    ].join(" ")}
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <p className="truncate font-medium">{room.name}</p>

                        {room.status !== "open" && (
                          <span className="rounded-md bg-muted px-2 py-0.5 text-xs text-muted-foreground">
                            {room.status === "closed" ? "Fechada" : "Arquivada"}
                          </span>
                        )}
                      </div>

                      {room.description && (
                        <p className="mt-1 text-sm text-muted-foreground">
                          {room.description}
                        </p>
                      )}

                      <p className="mt-1 break-all font-mono text-xs text-muted-foreground">
                        {room.id}
                      </p>

                      <p className="mt-1 text-xs text-muted-foreground">
                        {room.participants.length} participantes
                      </p>
                    </div>

                    {alreadyDesired ? (
                      <span className="shrink-0 rounded-md bg-green-500/10 px-3 py-2 text-xs font-medium text-green-600">
                        Na sua sessão
                      </span>
                    ) : (
                      <Button
                        type="button"
                        variant={isSelected ? "secondary" : "outline"}
                        disabled={!connected || !isOpen || busyRoomId !== null}
                        onClick={() => {
                          setSelectedRoomId(isSelected ? null : room.id);
                          setRoomPassword("");
                          setActionError(null);
                        }}
                      >
                        {isSelected ? "Selecionada" : "Selecionar"}
                      </Button>
                    )}
                  </article>
                );
              })}
            </div>
          )}

          {selectedRoom && (
            <form
              onSubmit={handleJoin}
              className="flex flex-col gap-4 rounded-xl border bg-card p-4"
            >
              <div>
                <h3 className="font-medium">{selectedRoom.name}</h3>
                <p className="text-xs text-muted-foreground">
                  Confirme a entrada nesta sala.
                </p>
              </div>

              <div className="flex flex-col gap-2">
                <label htmlFor="room-password" className="text-sm font-medium">
                  Senha da sala (quando necessária)
                </label>

                <div className="relative">
                  <LockKeyhole className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />

                  <input
                    id="room-password"
                    type="password"
                    autoComplete="off"
                    value={roomPassword}
                    onChange={(event) => setRoomPassword(event.target.value)}
                    placeholder="Deixe vazio para salas públicas"
                    disabled={busyRoomId !== null}
                    className="h-10 w-full rounded-lg border border-input bg-background pr-3 pl-9 text-sm outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50"
                  />
                </div>

                <p className="text-xs text-muted-foreground">
                  A senha diferencia maiúsculas, minúsculas e espaços.
                </p>
              </div>

              {actionError && (
                <p
                  role="alert"
                  className="rounded-lg bg-destructive/10 p-3 text-sm text-destructive"
                >
                  {actionError}
                </p>
              )}

              <div className="flex justify-end gap-2">
                <Button
                  type="button"
                  variant="outline"
                  disabled={busyRoomId !== null}
                  onClick={() => {
                    setSelectedRoomId(null);
                    setRoomPassword("");
                    setActionError(null);
                  }}
                >
                  Cancelar
                </Button>

                <Button
                  type="submit"
                  disabled={!connected || busyRoomId !== null}
                >
                  {busyRoomId === selectedRoom.id ? (
                    <LoaderCircle className="size-4 animate-spin" />
                  ) : (
                    <Radio className="size-4" />
                  )}
                  Entrar na sala
                </Button>
              </div>
            </form>
          )}

          {!connected && (
            <p className="text-xs text-muted-foreground">
              A entrada em salas estará disponível quando a conexão estiver
              ativa.
            </p>
          )}

          {actionError && !selectedRoom && (
            <p
              role="alert"
              className="rounded-lg bg-destructive/10 p-3 text-sm text-destructive"
            >
              {actionError}
            </p>
          )}
        </section>

        <section className="flex flex-col gap-4">
          <div className="flex items-center justify-between">
            <div>
              <h2 className="text-lg font-semibold">Minhas salas</h2>
              <p className="text-sm text-muted-foreground">
                {rooms.length}{" "}
                {rooms.length === 1 ? "sala registrada" : "salas registradas"}
              </p>
            </div>
          </div>

          {rooms.length === 0 ? (
            <div className="flex flex-col items-center gap-3 rounded-xl border border-dashed p-10 text-center">
              <div className="flex size-12 items-center justify-center rounded-full bg-muted">
                <Radio className="size-6 text-muted-foreground" />
              </div>

              <div>
                <p className="font-medium">Nenhuma sala adicionada</p>
                <p className="text-sm text-muted-foreground">
                  Entre em uma sala para começar.
                </p>
              </div>
            </div>
          ) : (
            <div className="grid gap-3">
              {rooms.map((room) => {
                const roomInfo = availableRooms.find(
                  (item) => item.id === room.roomId,
                );

                const floorState = floorStateByRoom.get(room.roomId);

                const floorStatusText =
                  floorState?.status === "held"
                    ? floorState.owner === "self"
                      ? "Você está com o direito de fala"
                      : "Outro participante está falando"
                    : floorState?.status === "free"
                      ? "Canal livre"
                      : "Estado do direito de fala desconhecido";

                const floorStatusTone =
                  floorState?.status === "held"
                    ? floorState.owner === "self"
                      ? "bg-green-500"
                      : "bg-amber-500"
                    : floorState?.status === "free"
                      ? "bg-muted-foreground"
                      : "bg-muted-foreground/50";

                const floorTextTone =
                  floorState?.status === "held"
                    ? floorState.owner === "self"
                      ? "text-green-600 dark:text-green-400"
                      : "text-amber-600 dark:text-amber-400"
                    : "text-muted-foreground";
                return (
                  <article
                    key={room.roomId}
                    className="flex flex-col gap-4 rounded-xl border bg-card p-4 sm:flex-row sm:items-center sm:justify-between"
                  >
                    <div className="min-w-0">
                      <p className="truncate font-medium">
                        {roomInfo?.name ?? `Sala ${room.roomId}`}
                      </p>

                      {roomInfo?.description && (
                        <p className="mt-1 text-sm text-muted-foreground">
                          {roomInfo.description}
                        </p>
                      )}

                      <p className="mt-1 text-sm text-muted-foreground">
                        {roomLabels[room.status]}
                      </p>

                      {room.participantId && (
                        <p className="mt-1 text-xs text-muted-foreground">
                          Participante: {room.participantId}
                        </p>
                      )}

                      {room.participants !== undefined && (
                        <div className="mt-3 rounded-lg border p-3">
                          <div className="mb-2 flex items-center justify-between">
                            <p className="text-sm font-medium">Participantes</p>

                            <span className="text-xs text-muted-foreground">
                              {room.participants.length}
                            </span>
                          </div>

                          <div className="flex flex-wrap gap-2">
                            {room.participants.map((participantId) => (
                              <span
                                key={participantId}
                                className="rounded-md bg-muted px-2 py-1 text-xs"
                              >
                                {participantId === room.participantId
                                  ? "Você"
                                  : participantId}
                              </span>
                            ))}
                          </div>
                        </div>
                      )}

                      <div className="mt-3 flex items-start gap-3 rounded-lg border p-3">
                        <span
                          className={[
                            "mt-1.5 size-2 shrink-0 rounded-full",
                            floorStatusTone,
                            floorState?.status === "held"
                              ? "animate-pulse"
                              : "",
                          ].join(" ")}
                        />

                        <div className="min-w-0">
                          <p className={`text-sm font-medium ${floorTextTone}`}>
                            {floorStatusText}
                          </p>

                          {floorState?.status === "held" && (
                            <>
                              <p className="mt-1 truncate text-xs text-muted-foreground">
                                Titular:{" "}
                                {floorState.owner === "self"
                                  ? "Você"
                                  : (floorState.participantId ??
                                    "Não identificado")}
                              </p>

                              {floorState.expiresAt &&
                                Number.isFinite(
                                  Date.parse(floorState.expiresAt),
                                ) && (
                                  <p className="mt-1 text-xs text-muted-foreground">
                                    Expira às{" "}
                                    {new Date(
                                      floorState.expiresAt,
                                    ).toLocaleTimeString("pt-BR")}
                                  </p>
                                )}
                            </>
                          )}
                        </div>
                      </div>

                      {room.error instanceof Error && (
                        <p className="mt-2 text-sm text-destructive">
                          {room.error.message}
                        </p>
                      )}
                    </div>
                    <Button
                      type="button"
                      size="lg"
                      variant={
                        ptt.activeRoomId === room.roomId &&
                        ptt.status === "transmitting"
                          ? "destructive"
                          : "secondary"
                      }
                      className="touch-none select-none"
                      disabled={
                        !connected ||
                        room.status !== "joined" ||
                        (ptt.activeRoomId !== null &&
                          ptt.activeRoomId !== room.roomId) ||
                        ptt.status === "releasing"
                      }
                      onPointerDown={(event) => {
                        if (event.button !== 0) return;

                        event.currentTarget.setPointerCapture(event.pointerId);

                        void ptt.press(room.roomId);
                      }}
                      onPointerUp={() => {
                        void ptt.release(room.roomId);
                      }}
                      onPointerCancel={() => {
                        void ptt.release(room.roomId);
                      }}
                      onLostPointerCapture={() => {
                        void ptt.release(room.roomId);
                      }}
                      onKeyDown={(event) => {
                        if (
                          (event.key === " " || event.key === "Enter") &&
                          !event.repeat
                        ) {
                          event.preventDefault();
                          void ptt.press(room.roomId);
                        }
                      }}
                      onKeyUp={(event) => {
                        if (event.key === " " || event.key === "Enter") {
                          event.preventDefault();
                          void ptt.release(room.roomId);
                        }
                      }}
                      onBlur={() => {
                        void ptt.release(room.roomId);
                      }}
                      onContextMenu={(event) => event.preventDefault()}
                    >
                      <Radio className="size-5" />

                      {ptt.activeRoomId === room.roomId
                        ? {
                            requesting: "Solicitando transmissão...",
                            starting: "Abrindo microfone...",
                            transmitting: "Transmitindo — solte para encerrar",
                            releasing: "Liberando transmissão...",
                            failed: "Falha na transmissão",
                            idle: "Segure para falar",
                          }[ptt.status]
                        : "Segure para falar"}
                    </Button>
                    {/* <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={
                        busyRoomId !== null || room.status === "leaving"
                      }
                      onClick={() => void handleLeave(room.roomId)}
                    >
                      <LogOut />
                      Sair
                    </Button> */}
                  </article>
                );
              })}
            </div>
          )}
        </section>

        <section className="flex flex-col gap-4">
          <div className="flex items-center justify-between">
            <div>
              <h2 className="text-lg font-semibold">Atividade das salas</h2>

              <p className="text-sm text-muted-foreground">
                Entradas, saídas e movimentações do Push-to-Talk.
              </p>
            </div>

            <Activity className="size-5 text-muted-foreground" />
          </div>

          {roomActivity.length === 0 ? (
            <div className="rounded-xl border border-dashed p-8 text-center">
              <p className="text-sm text-muted-foreground">
                Nenhuma atividade recebida até agora.
              </p>
            </div>
          ) : (
            <div className="flex flex-col divide-y rounded-xl border bg-card">
              {roomActivity.map((event) => {
                const presentation = activityPresentation[event.type];
                const Icon = presentation.Icon;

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
                        Sala: {event.roomId}
                      </p>

                      <p className="truncate text-xs text-muted-foreground">
                        {event.actor === "self"
                          ? "Você"
                          : `Participante: ${event.participantId ?? "não informado"}`}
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
                      {new Date(event.receivedAt).toLocaleTimeString("pt-BR")}
                    </time>
                  </article>
                );
              })}
            </div>
          )}
        </section>

        {ptt.error && (
          <p className="rounded-lg bg-destructive/10 p-3 text-sm text-destructive">
            {ptt.error.message}
          </p>
        )}
      </div>
    </main>
  );
}
