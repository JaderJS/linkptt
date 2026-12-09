
import { useEffect, useState } from 'react'
import { Link } from '@tanstack/react-router'
import {
  AlertCircle,
  AudioLines,
  ChevronLeft,
  ChevronRight,
  Clock3,
  RefreshCw,
} from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

import type {
  RecordingResponse,
} from '#/lib/api/linkptt.types'
import { useRoomsQuery } from '#/features/rooms/hooks/use.rooms'

import { RECORDINGS_PAGE_SIZE, useRoomRecordingsQuery } from '../hooks/use.recordings'

function ErrorMessage({ message }: { message: string }) {
  return (
    <div
      role="alert"
      className="flex items-start gap-2 rounded-md border border-destructive/30 bg-destructive/5 p-3 text-sm text-destructive"
    >
      <AlertCircle className="mt-0.5 size-4 shrink-0" />
      <span>{message}</span>
    </div>
  )
}

function formatDate(value: string) {
  return new Intl.DateTimeFormat('pt-BR', {
    dateStyle: 'short',
    timeStyle: 'medium',
  }).format(new Date(value))
}

function formatDuration(durationMS: number) {
  const totalSeconds = Math.floor(durationMS / 1000)
  const hours = Math.floor(totalSeconds / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const seconds = totalSeconds % 60

  if (hours > 0) {
    return [
      hours,
      String(minutes).padStart(2, '0'),
      String(seconds).padStart(2, '0'),
    ].join(':')
  }

  return [
    minutes,
    String(seconds).padStart(2, '0'),
  ].join(':')
}

function formatFileSize(bytes: number) {
  if (bytes <= 0) return '—'

  return new Intl.NumberFormat('pt-BR', {
    style: 'unit',
    unit: 'byte',
    notation: 'compact',
    maximumFractionDigits: 1,
  }).format(bytes)
}

function RecordingStatus({
  status,
}: {
  status: RecordingResponse['status']
}) {
  const labels: Record<RecordingResponse['status'], string> = {
    recording: 'Gravando',
    completed: 'Concluída',
    no_audio: 'Sem áudio',
    incomplete: 'Incompleta',
    failed: 'Falhou',
  }

  const variants: Record<
    RecordingResponse['status'],
    'default' | 'secondary' | 'outline' | 'destructive'
  > = {
    recording: 'default',
    completed: 'secondary',
    no_audio: 'outline',
    incomplete: 'outline',
    failed: 'destructive',
  }

  return (
    <Badge variant={variants[status]}>
      {labels[status]}
    </Badge>
  )
}

function RecordingRow({
  recording,
}: {
  recording: RecordingResponse
}) {
  return (
    <TableRow>
      <TableCell>
        <div className="flex flex-col gap-1">
          <span className="font-medium">
            {formatDate(recording.started_at)}
          </span>
          <span className="font-mono text-xs text-muted-foreground">
            {recording.id}
          </span>
        </div>
      </TableCell>

      <TableCell>
        <span className="font-mono text-xs">
          {recording.participant_id}
        </span>
      </TableCell>

      <TableCell>
        <span className="inline-flex items-center gap-2 text-sm">
          <Clock3 className="size-4 text-muted-foreground" />
          {formatDuration(recording.duration_ms)}
        </span>
      </TableCell>

      <TableCell>
        <span className="text-sm">
          {formatFileSize(recording.file_size_bytes)}
        </span>
      </TableCell>

      <TableCell>
        <RecordingStatus status={recording.status} />
      </TableCell>

      <TableCell className="text-right">
        <Button
          variant="outline"
          size="sm"
          render={
            <Link
              to="/recordings/$recordingId"
              params={{ recordingId: recording.id }}
            />
          }
        >
          Detalhes
        </Button>
      </TableCell>
    </TableRow>
  )
}

export function RecordingsPage() {
  const roomsQuery = useRoomsQuery()

  const [selectedRoomId, setSelectedRoomId] = useState('')
  const [page, setPage] = useState(0)

  const rooms = roomsQuery.data ?? []

  useEffect(() => {
    if (
      selectedRoomId === '' &&
      rooms.length > 0
    ) {
      setSelectedRoomId(rooms[0]!.id)
    }
  }, [rooms, selectedRoomId])

  const limit = RECORDINGS_PAGE_SIZE
  const offset = page * limit

  const recordingsQuery = useRoomRecordingsQuery(
    selectedRoomId,
    limit,
    offset,
  )

  const recordings = recordingsQuery.data?.recordings ?? []
  const total = recordingsQuery.data?.total ?? 0
  const totalPages = Math.ceil(total / limit)

  const firstItem = total === 0 ? 0 : offset + 1
  const lastItem = Math.min(offset + recordings.length, total)

  function handleRoomChange(roomId: string) {
    setSelectedRoomId(roomId)
    setPage(0)
  }

  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col justify-between gap-4 sm:flex-row sm:items-end">
        <div className="flex flex-col gap-1">
          <p className="text-sm text-muted-foreground">
            LINKPTT / HISTÓRICO
          </p>

          <h2 className="text-2xl font-semibold tracking-tight">
            Gravações
          </h2>

          <p className="text-sm text-muted-foreground">
            Consulte e reproduza o histórico de transmissões PTT.
          </p>
        </div>

        <div className="flex flex-wrap gap-2">
          <Button
            variant="outline"
            size="icon"
            aria-label="Atualizar gravações"
            onClick={() => recordingsQuery.refetch()}
            disabled={
              !selectedRoomId ||
              recordingsQuery.isFetching
            }
          >
            <RefreshCw
              className={
                recordingsQuery.isFetching
                  ? 'size-4 animate-spin'
                  : 'size-4'
              }
            />
          </Button>

          <div className="flex flex-col gap-1">
            <label
              htmlFor="recording-room"
              className="text-xs font-medium text-muted-foreground"
            >
              Sala
            </label>

            <select
              id="recording-room"
              value={selectedRoomId}
              onChange={(event) =>
                handleRoomChange(event.target.value)
              }
              disabled={roomsQuery.isPending || rooms.length === 0}
              className="h-9 min-w-64 rounded-md border border-input bg-background px-3 text-sm shadow-xs outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50"
            >
              <option value="" disabled>
                {roomsQuery.isPending
                  ? 'Carregando salas...'
                  : 'Selecione uma sala'}
              </option>

              {rooms.map((room) => (
                <option key={room.id} value={room.id}>
                  {room.id}
                  {room.status === 'closed' ? ' (encerrada)' : ''}
                </option>
              ))}
            </select>
          </div>
        </div>
      </section>

      {(roomsQuery.isError || recordingsQuery.isError) && (
        <ErrorMessage
          message={
            roomsQuery.error?.message ??
            recordingsQuery.error?.message ??
            'Não foi possível carregar as gravações.'
          }
        />
      )}

      <section className="grid gap-4 sm:grid-cols-3">
        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Gravações encontradas</CardDescription>
            <AudioLines className="size-4 text-muted-foreground" />
          </CardHeader>

          <CardContent>
            {recordingsQuery.isPending && selectedRoomId ? (
              <Skeleton className="h-8 w-16" />
            ) : (
              <div className="text-2xl font-semibold tabular-nums">
                {total}
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Tamanho da página</CardDescription>
            <Clock3 className="size-4 text-muted-foreground" />
          </CardHeader>

          <CardContent>
            <div className="text-2xl font-semibold tabular-nums">
              {limit}
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <CardDescription>Página atual</CardDescription>
          </CardHeader>

          <CardContent>
            <div className="text-2xl font-semibold tabular-nums">
              {totalPages === 0 ? 0 : page + 1}
              <span className="ml-1 text-base font-normal text-muted-foreground">
                / {totalPages}
              </span>
            </div>
          </CardContent>
        </Card>
      </section>

      <Card>
        <CardHeader>
          <CardTitle>Histórico de transmissões</CardTitle>
          <CardDescription>
            As gravações são apresentadas da mais recente para a mais antiga.
          </CardDescription>
        </CardHeader>

        <CardContent>
          {roomsQuery.isPending || (
            recordingsQuery.isPending && selectedRoomId
          ) ? (
            <div className="flex flex-col gap-3">
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-12 w-full" />
              <Skeleton className="h-12 w-full" />
              <Skeleton className="h-12 w-full" />
            </div>
          ) : rooms.length === 0 ? (
            <div className="flex min-h-48 flex-col items-center justify-center gap-2 text-center">
              <AudioLines className="size-8 text-muted-foreground" />
              <p className="font-medium">Nenhuma sala cadastrada</p>
              <p className="text-sm text-muted-foreground">
                Crie uma sala antes de consultar o histórico.
              </p>
              <Button
                variant="outline"
                render={<Link to="/rooms" />}
              >
                Ir para salas
              </Button>
            </div>
          ) : !selectedRoomId ? (
            <div className="flex min-h-48 items-center justify-center text-sm text-muted-foreground">
              Selecione uma sala para consultar as gravações.
            </div>
          ) : recordings.length === 0 ? (
            <div className="flex min-h-48 flex-col items-center justify-center gap-2 text-center">
              <AudioLines className="size-8 text-muted-foreground" />
              <p className="font-medium">
                Nenhuma gravação encontrada
              </p>
              <p className="text-sm text-muted-foreground">
                Esta sala ainda não possui transmissões gravadas.
              </p>
            </div>
          ) : (
            <>
              <div className="overflow-x-auto">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Início</TableHead>
                      <TableHead>Participante</TableHead>
                      <TableHead>Duração</TableHead>
                      <TableHead>Arquivo</TableHead>
                      <TableHead>Status</TableHead>
                      <TableHead className="text-right">
                        Ações
                      </TableHead>
                    </TableRow>
                  </TableHeader>

                  <TableBody>
                    {recordings.map((recording) => (
                      <RecordingRow
                        key={recording.id}
                        recording={recording}
                      />
                    ))}
                  </TableBody>
                </Table>
              </div>

              <div className="mt-4 flex flex-col justify-between gap-3 border-t pt-4 sm:flex-row sm:items-center">
                <p className="text-sm text-muted-foreground">
                  Mostrando {firstItem}–{lastItem} de {total}
                </p>

                <div className="flex items-center gap-2">
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={page === 0 || recordingsQuery.isFetching}
                    onClick={() => setPage((current) => current - 1)}
                  >
                    <ChevronLeft className="size-4" />
                    Anterior
                  </Button>

                  <Button
                    variant="outline"
                    size="sm"
                    disabled={
                      page + 1 >= totalPages ||
                      recordingsQuery.isFetching
                    }
                    onClick={() => setPage((current) => current + 1)}
                  >
                    Próxima
                    <ChevronRight className="size-4" />
                  </Button>
                </div>
              </div>
            </>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
