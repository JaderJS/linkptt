import { Users, Radio, RadioTower } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

import { useParticipantsQuery } from './../components/selector'

export function ParticipantsPage() {
  const participantsQuery = useParticipantsQuery()
  const participants = participantsQuery.data ?? []

  const transmitting = participants.filter(
    (participant) => participant.isTransmitting,
  ).length

  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col gap-1">
        <p className="text-sm text-muted-foreground">
          LINKPTT / GERENCIAMENTO
        </p>
        <h2 className="text-2xl font-semibold tracking-tight">
          Participantes
        </h2>
        <p className="text-sm text-muted-foreground">
          Acompanhe as participações e transmissões por sala.
        </p>
      </section>

      {participantsQuery.isError && (
        <div
          role="alert"
          className="rounded-md border border-destructive/30 p-3 text-sm text-destructive"
        >
          {participantsQuery.error.message}
        </div>
      )}

      <section className="grid gap-4 sm:grid-cols-3">
        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Participações</CardDescription>
            <Users className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            {participantsQuery.isPending ? (
              <Skeleton className="h-8 w-12" />
            ) : (
              <div className="text-2xl font-semibold">
                {participants.length}
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Transmitindo</CardDescription>
            <RadioTower className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            {participantsQuery.isPending ? (
              <Skeleton className="h-8 w-12" />
            ) : (
              <div className="text-2xl font-semibold">
                {transmitting}
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Ouvindo</CardDescription>
            <Radio className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            {participantsQuery.isPending ? (
              <Skeleton className="h-8 w-12" />
            ) : (
              <div className="text-2xl font-semibold">
                {participants.length - transmitting}
              </div>
            )}
          </CardContent>
        </Card>
      </section>

      <Card>
        <CardHeader>
          <CardTitle>Participações nas salas</CardTitle>
          <CardDescription>
            Cada linha representa um participante em uma sala.
            O mesmo terminal pode aparecer em mais de uma sala.
          </CardDescription>
        </CardHeader>

        <CardContent>
          {participantsQuery.isPending ? (
            <div className="flex flex-col gap-3">
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-12 w-full" />
              <Skeleton className="h-12 w-full" />
            </div>
          ) : participants.length === 0 ? (
            <div className="flex min-h-44 flex-col items-center justify-center gap-2 text-center">
              <Users className="size-8 text-muted-foreground" />
              <p className="font-medium">
                Nenhum participante conectado
              </p>
              <p className="text-sm text-muted-foreground">
                Os participantes serão exibidos quando entrarem em uma sala.
              </p>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Participante</TableHead>
                    <TableHead>Sala</TableHead>
                    <TableHead>Estado</TableHead>
                    <TableHead>Expiração do floor</TableHead>
                  </TableRow>
                </TableHeader>

                <TableBody>
                  {participants.map((participant) => (
                    <TableRow
                      key={`${participant.roomId}:${participant.id}`}
                    >
                      <TableCell>
                        <span className="font-mono text-xs">
                          {participant.id}
                        </span>
                      </TableCell>

                      <TableCell>
                        <span className="font-mono text-xs">
                          {participant.roomId}
                        </span>
                      </TableCell>

                      <TableCell>
                        {participant.isTransmitting ? (
                          <Badge className="gap-1">
                            <RadioTower className="size-3" />
                            Transmitindo
                          </Badge>
                        ) : (
                          <Badge variant="secondary">
                            Ouvindo
                          </Badge>
                        )}
                      </TableCell>

                      <TableCell className="text-xs text-muted-foreground">
                        {participant.floorExpiresAt
                          ? new Date(
                            participant.floorExpiresAt,
                          ).toLocaleString('pt-BR')
                          : '—'}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  )
}