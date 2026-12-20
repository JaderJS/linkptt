import {
  createFileRoute,
  getRouteApi,
  Link,
  useNavigate,
  useRouter,
  useRouteContext,
} from "@tanstack/react-router";
import {
  LoaderCircle,
  LockKeyhole,
  LogOut,
  Radio,
  Search,
  Users,
} from "lucide-react";
import { useMemo, useState, type FormEvent } from "react";

import { Button } from "@/components/ui/button";
import { joinTerminalRoom } from "#/lib/linkptt/rooms.functions";
import { useLinkPTT } from "#/lib/linkptt/linkptt.provider";

const roomsRoute = getRouteApi("/rooms");

export const Route = createFileRoute("/rooms/")({
  component: RoomsIndexPage,
});

function RoomsIndexPage() {
  const { availableRooms, memberships } = roomsRoute.useLoaderData();
  const { user } = useRouteContext({ from: "__root__" });

  const { rooms, connection, joinRoom, refreshAuthorization } = useLinkPTT();

  const navigate = useNavigate();
  const router = useRouter();

  const [roomSearch, setRoomSearch] = useState("");
  const [selectedRoomId, setSelectedRoomId] = useState<string | null>(null);
  const [roomPassword, setRoomPassword] = useState("");
  const [busyRoomId, setBusyRoomId] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  const connected = connection.status === "connected";

  const linkedRoomIds = new Set(
    memberships.map((membership) => membership.room_id),
  );

  const roomSessions = new Map(rooms.map((room) => [room.roomId, room]));

  const selectedRoom = availableRooms.find(
    (room) => room.id === selectedRoomId,
  );

  const filteredAvailableRooms = useMemo(() => {
    const search = roomSearch.trim().toLocaleLowerCase("pt-BR");

    const membershipIds = new Set(
      memberships.map((membership) => membership.room_id),
    );

    return availableRooms.filter((room) => {
      if (membershipIds.has(room.id)) return false;

      if (!search) return true;

      return [room.name, room.description, room.id].some((value) =>
        value.toLocaleLowerCase("pt-BR").includes(search),
      );
    });
  }, [availableRooms, memberships, roomSearch]);

  async function handleJoin(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();

    if (!selectedRoom || !connected) return;

    setBusyRoomId(selectedRoom.id);
    setActionError(null);

    try {
      // 1. Cria ou reutiliza o vínculo persistente da conta.
      await joinTerminalRoom({
        data: {
          roomId: selectedRoom.id,
          password: roomPassword,
        },
      });

      // 2. Atualiza a autorização da conexão WebSocket.
      await refreshAuthorization();

      // 3. Entra na sala pelo protocolo PTT.
      await joinRoom(selectedRoom.id);

      // Atualiza os dados do layout, incluindo os vínculos da conta.
      await router.invalidate();

      setSelectedRoomId(null);
      setRoomPassword("");

      // Abre a página individual da sala.
      await navigate({
        to: "/rooms/$roomId",
        params: { roomId: selectedRoom.id },
      });
    } catch (cause) {
      setActionError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusyRoomId(null);
    }
  }

  return (
    <main className="min-h-screen bg-background">
      <div className="mx-auto flex max-w-5xl flex-col gap-8 p-6 md:p-10">
        <header className="flex items-center justify-between gap-4">
          <div>
            <h1 className="text-2xl font-bold tracking-tight">Minhas salas</h1>
            <p className="mt-1 text-sm text-muted-foreground">
              Salas vinculadas à sua conta.
            </p>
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

            <form method="post" action="/auth/logout">
              <Button type="submit" variant="outline" size="sm">
                <LogOut />
                Sair
              </Button>
            </form>
          </div>
        </header>

        <section className="rounded-xl border bg-card p-4">
          <p className="text-sm font-medium">Conexão</p>
          <p className="mt-1 text-sm text-muted-foreground">
            {connection.status === "connected"
              ? "Conectado ao servidor"
              : connection.status === "reconnecting"
                ? "Reconectando..."
                : connection.status === "connecting"
                  ? "Conectando..."
                  : "Desconectado"}
          </p>
        </section>

        <section className="flex flex-col gap-4">
          <div>
            <h2 className="text-lg font-semibold">Salas vinculadas</h2>
            <p className="text-sm text-muted-foreground">
              Estas salas pertencem à sua conta e ficam disponíveis nos seus
              outros dispositivos.
            </p>
          </div>

          {memberships.length === 0 ? (
            <div className="rounded-xl border border-dashed p-10 text-center">
              <Radio className="mx-auto size-8 text-muted-foreground" />
              <p className="mt-3 font-medium">Nenhuma sala vinculada</p>
              <p className="mt-1 text-sm text-muted-foreground">
                Descubra uma sala abaixo para começar.
              </p>
            </div>
          ) : (
            <div className="grid gap-3">
              {memberships.map((membership) => {
                const room = availableRooms.find(
                  (item) => item.id === membership.room_id,
                );

                const session = roomSessions.get(membership.room_id);

                return (
                  <Link
                    key={membership.room_id}
                    to="/rooms/$roomId"
                    params={{ roomId: membership.room_id }}
                    className="flex items-center justify-between gap-4 rounded-xl border bg-card p-4 transition-colors hover:bg-accent"
                  >
                    <div className="flex min-w-0 items-center gap-3">
                      <div className="flex size-11 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
                        <Radio className="size-5" />
                      </div>

                      <div className="min-w-0">
                        <p className="truncate font-medium">
                          {room?.name ?? `Sala ${membership.room_id}`}
                        </p>

                        <p className="mt-1 truncate text-sm text-muted-foreground">
                          {room?.description || membership.room_id}
                        </p>

                        <div className="mt-2 flex items-center gap-2 text-xs text-muted-foreground">
                          <Users className="size-3.5" />
                          {room?.participants.length ?? 0} participantes
                          <span>·</span>
                          {session?.status === "joined"
                            ? "Conectado à sala"
                            : session?.status === "joining"
                              ? "Entrando..."
                              : "Aguardando conexão"}
                        </div>
                      </div>
                    </div>

                    <span className="shrink-0 text-sm font-medium text-primary">
                      Abrir
                    </span>
                  </Link>
                );
              })}
            </div>
          )}
        </section>

        <section className="flex flex-col gap-4">
          <div>
            <h2 className="text-lg font-semibold">Descobrir salas</h2>
            <p className="text-sm text-muted-foreground">
              Pesquise outras salas e solicite acesso.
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
              <p className="font-medium">
                Nenhuma sala disponível para entrada
              </p>
              <p className="mt-1 text-sm text-muted-foreground">
                Tente outro termo de pesquisa ou confira suas salas vinculadas.
              </p>
            </div>
          ) : (
            <div className="grid gap-2">
              {filteredAvailableRooms.map((room) => {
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

                        {!isOpen && (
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
      </div>
    </main>
  );
}
