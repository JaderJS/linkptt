import { createFileRoute, getRouteApi, Link } from "@tanstack/react-router";
import { Radio, Users } from "lucide-react";

import { useLinkPTT } from "#/lib/linkptt/linkptt.provider";

const roomsRoute = getRouteApi("/rooms");

export const Route = createFileRoute("/rooms/")({
  component: RoomsIndexPage,
});

function RoomsIndexPage() {
  const { availableRooms, memberships } = roomsRoute.useLoaderData();
  const { rooms, connection } = useLinkPTT();

  const roomSessions = new Map(rooms.map((room) => [room.roomId, room]));

  return (
    <main className="min-h-screen bg-background">
      <div className="mx-auto flex max-w-5xl flex-col gap-6 p-6 md:p-10">
        <header>
          <h1 className="text-2xl font-bold tracking-tight">Minhas salas</h1>
          <p className="mt-1 text-sm text-muted-foreground">
            Salas vinculadas à sua conta.
          </p>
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

        {memberships.length === 0 ? (
          <section className="rounded-xl border border-dashed p-10 text-center">
            <Radio className="mx-auto size-8 text-muted-foreground" />
            <p className="mt-3 font-medium">Nenhuma sala vinculada</p>
            <p className="mt-1 text-sm text-muted-foreground">
              Quando você entrar em uma sala, ela aparecerá aqui.
            </p>
          </section>
        ) : (
          <section className="grid gap-3">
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
          </section>
        )}
      </div>
    </main>
  );
}
