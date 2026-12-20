import { useState, type FormEvent } from "react";
import {
  AlertCircle,
  Archive,
  LoaderCircle,
  Plus,
  Radio,
  RefreshCw,
  Users,
  KeyRound,
  X,
} from "lucide-react";

import { RoomPasswordSheet } from "../components/room-password-sheet";

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";

import type { RoomResponse } from "@/lib/api/linkptt.types";
import { useRoomsQuery } from "../hooks/use.rooms";
import {
  useCloseRoomMutation,
  useCreateRoomMutation,
} from "../hooks/use.rooms.mutations";
import { Input } from "#/components/ui/input";

function ErrorMessage({ message }: { message: string }) {
  return (
    <div
      role="alert"
      className="flex items-start gap-2 rounded-md border border-destructive/30 bg-destructive/5 p-3 text-sm text-destructive"
    >
      <AlertCircle className="mt-0.5 size-4 shrink-0" />
      <span>{message}</span>
    </div>
  );
}

function RoomStatus({ status }: { status: RoomResponse["status"] }) {
  const labels: Record<RoomResponse["status"], string> = {
    open: "Aberta",
    closed: "Fechada",
    archived: "Arquivada",
  };

  return (
    <Badge variant={status === "open" ? "secondary" : "outline"}>
      <span
        className={
          status === "open"
            ? "mr-1.5 size-1.5 rounded-full bg-emerald-500"
            : "mr-1.5 size-1.5 rounded-full bg-muted-foreground"
        }
      />
      {labels[status]}
    </Badge>
  );
}

function RoomFloor({ room }: { room: RoomResponse }) {
  if (!room.floor) {
    return <span className="text-sm text-muted-foreground">Livre</span>;
  }

  return (
    <div className="flex flex-col gap-1">
      <Badge className="w-fit" variant="default">
        Transmitindo
      </Badge>
      <span className="max-w-44 truncate font-mono text-xs text-muted-foreground">
        {room.floor.participant_id}
      </span>
    </div>
  );
}

export function RoomsPage() {
  const roomsQuery = useRoomsQuery();
  const createMutation = useCreateRoomMutation();
  const closeMutation = useCloseRoomMutation();

  const [roomToClose, setRoomToClose] = useState<RoomResponse | null>(null);
  const [isCreateFormOpen, setIsCreateFormOpen] = useState(false);
  const [newRoomName, setNewRoomName] = useState("");
  const [newRoomDescription, setNewRoomDescription] = useState("");

  const [roomForPassword, setRoomForPassword] = useState<RoomResponse | null>(
    null,
  );

  const [passwordUpdatedRoomName, setPasswordUpdatedRoomName] = useState<
    string | null
  >(null);

  const rooms = roomsQuery.data ?? [];
  const openRooms = rooms.filter((room) => room.status === "open");
  const totalParticipants = rooms.reduce(
    (total, room) => total + room.participants.length,
    0,
  );

  function openRoomPasswordSheet(room: RoomResponse) {
    setPasswordUpdatedRoomName(null);
    setRoomForPassword(room);
  }

  function openCreateForm() {
    createMutation.reset();
    setIsCreateFormOpen(true);
  }

  function handleCreateRoom(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();

    const name = newRoomName.trim();
    const description = newRoomDescription.trim();

    if (!name) return;

    createMutation.mutate(
      {
        name,
        description,
      },
      {
        onSuccess: () => {
          setNewRoomName("");
          setNewRoomDescription("");
          setIsCreateFormOpen(false);
        },
      },
    );
  }

  function handleCloseRoom() {
    if (!roomToClose) return;

    closeMutation.mutate(roomToClose.id, {
      onSuccess: () => {
        setRoomToClose(null);
      },
    });
  }

  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col justify-between gap-4 sm:flex-row sm:items-center">
        <div className="flex flex-col gap-1">
          <p className="text-sm text-muted-foreground">
            LINKPTT / GERENCIAMENTO
          </p>
          <h2 className="text-2xl font-semibold tracking-tight">Salas</h2>
          <p className="text-sm text-muted-foreground">
            Crie e acompanhe as salas de comunicação.
          </p>
        </div>

        <div className="flex flex-wrap gap-2">
          <Button
            variant="outline"
            size="icon"
            aria-label="Atualizar salas"
            onClick={() => roomsQuery.refetch()}
            disabled={roomsQuery.isFetching}
          >
            <RefreshCw
              className={
                roomsQuery.isFetching ? "size-4 animate-spin" : "size-4"
              }
            />
          </Button>

          <Button
            onClick={() => {
              if (isCreateFormOpen) {
                setIsCreateFormOpen(false);
                createMutation.reset();
              } else {
                openCreateForm();
              }
            }}
            disabled={createMutation.isPending}
          >
            {isCreateFormOpen ? (
              <X className="size-4" />
            ) : (
              <Plus className="size-4" />
            )}

            {isCreateFormOpen ? "Cancelar" : "Criar sala"}
          </Button>
        </div>
      </section>

      {(roomsQuery.isError ||
        createMutation.isError ||
        closeMutation.isError) && (
        <ErrorMessage
          message={
            roomsQuery.error?.message ??
            createMutation.error?.message ??
            closeMutation.error?.message ??
            "Ocorreu um erro inesperado."
          }
        />
      )}

      {isCreateFormOpen && (
        <Card>
          <CardHeader>
            <CardTitle>Nova sala</CardTitle>
            <CardDescription>
              Informe os dados da sala de comunicação.
            </CardDescription>
          </CardHeader>

          <CardContent>
            <form className="flex flex-col gap-4" onSubmit={handleCreateRoom}>
              <div className="flex flex-col gap-2">
                <label htmlFor="room-name" className="text-sm font-medium">
                  Nome da sala
                </label>

                <Input
                  id="room-name"
                  value={newRoomName}
                  onChange={(event) => setNewRoomName(event.target.value)}
                  placeholder="Ex.: Operações"
                  maxLength={120}
                  required
                  disabled={createMutation.isPending}
                />
              </div>

              <div className="flex flex-col gap-2">
                <label
                  htmlFor="room-description"
                  className="text-sm font-medium"
                >
                  Descrição
                </label>

                <Input
                  id="room-description"
                  value={newRoomDescription}
                  onChange={(event) =>
                    setNewRoomDescription(event.target.value)
                  }
                  placeholder="Descreva a finalidade desta sala"
                  maxLength={500}
                  disabled={createMutation.isPending}
                />
              </div>

              <div className="flex flex-wrap justify-end gap-2">
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => {
                    setIsCreateFormOpen(false);
                    createMutation.reset();
                  }}
                  disabled={createMutation.isPending}
                >
                  Cancelar
                </Button>

                <Button
                  type="submit"
                  disabled={!newRoomName.trim() || createMutation.isPending}
                >
                  {createMutation.isPending ? (
                    <LoaderCircle className="size-4 animate-spin" />
                  ) : (
                    <Plus className="size-4" />
                  )}
                  Criar sala
                </Button>
              </div>
            </form>
          </CardContent>
        </Card>
      )}

      {createMutation.isSuccess && (
        <div className="rounded-md border border-emerald-500/30 bg-emerald-500/5 p-3 text-sm">
          <p className="font-medium text-emerald-600 dark:text-emerald-400">
            Sala criada com sucesso.
          </p>
          <p className="mt-1 break-all font-mono text-xs text-muted-foreground">
            ID: {createMutation.data.id}
          </p>
        </div>
      )}

      <section className="grid gap-4 sm:grid-cols-3">
        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Total de salas</CardDescription>
            <Radio className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            {roomsQuery.isPending ? (
              <Skeleton className="h-8 w-12" />
            ) : (
              <div className="text-2xl font-semibold">{rooms.length}</div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Salas abertas</CardDescription>
            <Radio className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            {roomsQuery.isPending ? (
              <Skeleton className="h-8 w-12" />
            ) : (
              <div className="text-2xl font-semibold">{openRooms.length}</div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Participações</CardDescription>
            <Users className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            {roomsQuery.isPending ? (
              <Skeleton className="h-8 w-12" />
            ) : (
              <div className="text-2xl font-semibold">{totalParticipants}</div>
            )}
          </CardContent>
        </Card>
      </section>

      <Card>
        <CardHeader>
          <CardTitle>Salas cadastradas</CardTitle>
          <CardDescription>
            Identificadores, participantes e estado do floor.
          </CardDescription>
        </CardHeader>

        <CardContent>
          {roomsQuery.isPending ? (
            <div className="flex flex-col gap-3">
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-12 w-full" />
              <Skeleton className="h-12 w-full" />
            </div>
          ) : rooms.length === 0 ? (
            <div className="flex min-h-48 flex-col items-center justify-center gap-2 text-center">
              <Radio className="size-8 text-muted-foreground" />
              <p className="font-medium">Nenhuma sala cadastrada</p>
              <p className="text-sm text-muted-foreground">
                Crie sua primeira sala para começar.
              </p>
              <Button
                className="mt-2"
                onClick={openCreateForm}
                disabled={createMutation.isPending}
              >
                <Plus className="size-4" />
                Criar primeira sala
              </Button>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Sala</TableHead>
                    <TableHead>Status</TableHead>
                    <TableHead>Participantes</TableHead>
                    <TableHead>Floor</TableHead>
                    <TableHead className="text-right">Ações</TableHead>
                  </TableRow>
                </TableHeader>

                <TableBody>
                  {rooms.map((room) => (
                    <TableRow key={room.id}>
                      <TableCell>
                        <div className="flex min-w-48 flex-col gap-1">
                          <span className="font-medium">{room.name}</span>

                          {room.description && (
                            <span className="text-xs text-muted-foreground">
                              {room.description}
                            </span>
                          )}

                          <span className="break-all font-mono text-xs text-muted-foreground">
                            {room.id}
                          </span>
                        </div>
                      </TableCell>

                      <TableCell>
                        <RoomStatus status={room.status} />
                      </TableCell>

                      <TableCell>
                        <span className="inline-flex items-center gap-2">
                          <Users className="size-4 text-muted-foreground" />
                          {room.participants.length}
                        </span>
                      </TableCell>

                      <TableCell>
                        <RoomFloor room={room} />
                      </TableCell>

                      <TableCell className="text-right">
                        <div className="flex justify-end gap-1">
                          <Button
                            variant="ghost"
                            size="icon"
                            aria-label={`Configurar ou alterar senha de ${room.name}`}
                            title="Configurar ou alterar senha"
                            disabled={room.status !== "open"}
                            onClick={() => openRoomPasswordSheet(room)}
                          >
                            <KeyRound className="size-4" />
                          </Button>

                          <Button
                            variant="ghost"
                            size="icon"
                            aria-label={`Encerrar sala ${room.id}`}
                            disabled={
                              room.status !== "open" ||
                              room.participants.length > 0 ||
                              closeMutation.isPending
                            }
                            onClick={() => setRoomToClose(room)}
                          >
                            <Archive className="size-4 text-destructive" />
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}

          {roomsQuery.isError && !roomsQuery.data && (
            <Button
              className="mt-4"
              variant="outline"
              onClick={() => roomsQuery.refetch()}
            >
              Tentar novamente
            </Button>
          )}
        </CardContent>
      </Card>

      {passwordUpdatedRoomName && (
        <div
          role="status"
          className="rounded-md border border-emerald-500/30 bg-emerald-500/5 p-3 text-sm"
        >
          A senha da sala <strong>{passwordUpdatedRoomName}</strong> foi
          atualizada com sucesso.
        </div>
      )}

      <RoomPasswordSheet
        room={roomForPassword}
        open={roomForPassword !== null}
        onOpenChange={(open) => {
          if (!open) {
            setRoomForPassword(null);
          }
        }}
        onSaved={setPasswordUpdatedRoomName}
      />

      <AlertDialog
        open={roomToClose !== null}
        onOpenChange={(open) => {
          if (!open && !closeMutation.isPending) {
            setRoomToClose(null);
          }
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Encerrar esta sala?</AlertDialogTitle>

            <AlertDialogDescription>
              A sala será removida do cadastro do servidor. Esta operação não
              pode ser desfeita.
              {roomToClose && (
                <span className="mt-2 block break-all font-mono text-xs">
                  {roomToClose.id}
                </span>
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>

          <AlertDialogFooter>
            <AlertDialogCancel disabled={closeMutation.isPending}>
              Cancelar
            </AlertDialogCancel>

            <AlertDialogAction
              render={<Button variant="destructive" />}
              disabled={closeMutation.isPending}
              onClick={(event) => {
                event.preventDefault();
                handleCloseRoom();
              }}
            >
              {closeMutation.isPending && (
                <LoaderCircle className="size-4 animate-spin" />
              )}
              Encerrar sala
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
