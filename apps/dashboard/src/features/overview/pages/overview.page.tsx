import {
  Activity,
  Radio,
  RadioTower,
  Users,
} from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'

import { useParticipantsQuery } from '@/features/participants/components/selector'
import { useHealthQuery } from '#/features/health/hooks/use.health'
import { useRoomsQuery } from '#/features/rooms/hooks/use.rooms'

export function OverviewPage() {
  const healthQuery = useHealthQuery()
  const roomsQuery = useRoomsQuery()
  const participantsQuery = useParticipantsQuery()

  const rooms = roomsQuery.data ?? []
  const participants = participantsQuery.data ?? []

  const isLoading =
    roomsQuery.isPending || participantsQuery.isPending

  const transmitting = participants.filter(
    (participant) => participant.isTransmitting,
  ).length

  const isHealthy =
    healthQuery.data?.status.toUpperCase() === 'OK'

  const metrics = [
    {
      title: 'Salas abertas',
      value: rooms.filter((room) => room.status === 'open').length,
      icon: Radio,
    },
    {
      title: 'Participações',
      value: participants.length,
      icon: Users,
    },
    {
      title: 'Transmissões',
      value: transmitting,
      icon: RadioTower,
    },
    {
      title: 'Salas cadastradas',
      value: rooms.length,
      icon: Activity,
    },
  ]

  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col gap-1">
        <p className="text-sm text-muted-foreground">
          LINKPTT / OVERVIEW
        </p>
        <h2 className="text-2xl font-semibold tracking-tight">
          Visão geral
        </h2>
        <p className="text-sm text-muted-foreground">
          Acompanhe o estado operacional da plataforma.
        </p>
      </section>

      {healthQuery.isError && (
        <div
          role="alert"
          className="rounded-md border border-destructive/30 p-3 text-sm text-destructive"
        >
          API indisponível: {healthQuery.error.message}
        </div>
      )}

      {(roomsQuery.isError || participantsQuery.isError) && (
        <div
          role="alert"
          className="rounded-md border border-destructive/30 p-3 text-sm text-destructive"
        >
          Não foi possível carregar os dados das salas.
          {' '}
          {roomsQuery.error?.message ??
            participantsQuery.error?.message}
        </div>
      )}

      <section className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        {metrics.map((metric) => {
          const Icon = metric.icon

          return (
            <Card key={metric.title}>
              <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
                <CardDescription>{metric.title}</CardDescription>
                <Icon className="size-4 text-muted-foreground" />
              </CardHeader>

              <CardContent>
                {isLoading ? (
                  <Skeleton className="h-8 w-12" />
                ) : (
                  <div className="text-2xl font-semibold">
                    {metric.value}
                  </div>
                )}

                <p className="mt-1 text-xs text-muted-foreground">
                  Dados atuais do servidor
                </p>
              </CardContent>
            </Card>
          )
        })}
      </section>

      <section className="grid gap-4 xl:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>Estado do servidor</CardTitle>
            <CardDescription>
              Verificação do endpoint de saúde.
            </CardDescription>
          </CardHeader>

          <CardContent>
            <div className="flex items-center justify-between gap-4 rounded-lg border p-4">
              <div className="flex flex-col gap-1">
                <span className="text-sm font-medium">
                  LinkPTT Server
                </span>
                <span className="text-xs text-muted-foreground">
                  {healthQuery.data?.service ?? 'Serviço não identificado'}
                </span>
              </div>

              {healthQuery.isPending ? (
                <Badge variant="outline">Verificando</Badge>
              ) : isHealthy ? (
                <Badge className="bg-emerald-600 hover:bg-emerald-600">
                  Online
                </Badge>
              ) : (
                <Badge variant="destructive">
                  Offline
                </Badge>
              )}
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Atividade de transmissão</CardTitle>
            <CardDescription>
              Situação atual dos floors nas salas.
            </CardDescription>
          </CardHeader>

          <CardContent>
            <div className="flex min-h-28 flex-col justify-center gap-2">
              <div className="flex items-center justify-between">
                <span className="text-sm text-muted-foreground">
                  Transmissores ativos
                </span>
                <span className="text-lg font-semibold">
                  {isLoading ? '—' : transmitting}
                </span>
              </div>

              <div className="flex items-center justify-between">
                <span className="text-sm text-muted-foreground">
                  Salas sem transmissão
                </span>
                <span className="text-lg font-semibold">
                  {isLoading
                    ? '—'
                    : rooms.filter(
                      (room) => room.status === 'open' && !room.floor,
                    ).length}
                </span>
              </div>
            </div>
          </CardContent>
        </Card>
      </section>
    </div>
  )
}