
import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import {
  AlertCircle,
  ArrowLeft,
  AudioLines,
  Clock3,
  Download,
  FileAudio,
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

import type { RecordingResponse } from '#/lib/api/linkptt.types'
import { useRecordingQuery } from '../hooks/use.recordings'

function formatDate(value: string) {
  return new Intl.DateTimeFormat('pt-BR', {
    dateStyle: 'full',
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
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`
  }

  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
}

function getStatus(status: RecordingResponse['status']) {
  const values: Record<
    RecordingResponse['status'],
    { label: string; variant: 'default' | 'secondary' | 'outline' | 'destructive' }
  > = {
    recording: { label: 'Gravando', variant: 'default' },
    completed: { label: 'Concluída', variant: 'secondary' },
    no_audio: { label: 'Sem áudio', variant: 'outline' },
    incomplete: { label: 'Incompleta', variant: 'outline' },
    failed: { label: 'Falhou', variant: 'destructive' },
  }

  return values[status]
}

function getEndReason(reason?: string) {
  if (!reason) return '—'

  const labels: Record<string, string> = {
    released: 'PTT liberado',
    expired: 'Tempo de transmissão expirado',
    participant_left: 'Participante saiu da sala',
    disconnected: 'Conexão encerrada',
    audio_error: 'Falha no áudio',
    server_shutdown: 'Servidor encerrado',
    startup_recovery: 'Recuperação após reinicialização',
  }

  return labels[reason] ?? reason
}

function MetadataItem({
  label,
  value,
  mono = false,
}: {
  label: string
  value: string
  mono?: boolean
}) {
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <span className="text-xs text-muted-foreground">
        {label}
      </span>

      <span
        className={
          mono
            ? 'break-all font-mono text-sm'
            : 'text-sm font-medium'
        }
      >
        {value}
      </span>
    </div>
  )
}

function RecordingPlayer({
  recordingId,
}: {
  recordingId: string
}) {
  const [audioError, setAudioError] = useState(false)

  const audioURL =
    `/api/recordings/${encodeURIComponent(recordingId)}/audio`

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center gap-2">
          <AudioLines className="size-5 text-muted-foreground" />

          <div>
            <CardTitle>Reprodução</CardTitle>
            <CardDescription>
              Áudio original da transmissão em OGG/Opus.
            </CardDescription>
          </div>
        </div>
      </CardHeader>

      <CardContent className="flex flex-col gap-4">
        {audioError && (
          <div
            role="alert"
            className="flex items-start gap-2 rounded-md border border-destructive/30 bg-destructive/5 p-3 text-sm text-destructive"
          >
            <AlertCircle className="mt-0.5 size-4 shrink-0" />
            <span>
              Não foi possível reproduzir o áudio. Verifique a conexão
              com o servidor ou tente recarregar a página.
            </span>
          </div>
        )}

        <audio
          key={recordingId}
          controls
          preload="metadata"
          className="w-full"
          src={audioURL}
          onError={() => setAudioError(true)}
          onCanPlay={() => setAudioError(false)}
        >
          Seu navegador não oferece suporte à reprodução de áudio.
        </audio>

        <div className="flex justify-end">
          <Button
            variant="outline"
            size="sm"
            render={
              <a
                href={audioURL}
                download={`${recordingId}.ogg`}
              />
            }
          >
            <Download className="size-4" />
            Baixar OGG
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}

export function RecordingDetailsPage({
  recordingId,
}: {
  recordingId: string
}) {
  const recordingQuery = useRecordingQuery(recordingId)

  if (recordingQuery.isPending) {
    return (
      <div className="flex flex-col gap-6">
        <Skeleton className="h-20 w-full" />
        <Skeleton className="h-40 w-full" />
        <Skeleton className="h-48 w-full" />
      </div>
    )
  }

  if (recordingQuery.isError || !recordingQuery.data) {
    return (
      <div className="flex flex-col gap-4">
        <Button
          variant="outline"
          className="w-fit"
          render={<Link to="/recordings" />}
        >
          <ArrowLeft className="size-4" />
          Voltar às gravações
        </Button>

        <div
          role="alert"
          className="flex items-start gap-2 rounded-md border border-destructive/30 bg-destructive/5 p-3 text-sm text-destructive"
        >
          <AlertCircle className="mt-0.5 size-4 shrink-0" />
          <span>
            {recordingQuery.error?.message ??
              'Não foi possível localizar esta gravação.'}
          </span>
        </div>

        <Button
          variant="outline"
          className="w-fit"
          onClick={() => recordingQuery.refetch()}
        >
          <RefreshCw className="size-4" />
          Tentar novamente
        </Button>
      </div>
    )
  }

  const recording = recordingQuery.data
  const status = getStatus(recording.status)

  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col justify-between gap-4 sm:flex-row sm:items-center">
        <div className="flex flex-col gap-2">
          <Button
            variant="ghost"
            className="-ml-3 w-fit"
            render={<Link to="/recordings" />}
          >
            <ArrowLeft className="size-4" />
            Histórico de gravações
          </Button>

          <div className="flex flex-wrap items-center gap-3">
            <h2 className="text-2xl font-semibold tracking-tight">
              Detalhes da gravação
            </h2>

            <Badge variant={status.variant}>
              {status.label}
            </Badge>
          </div>

          <p className="break-all font-mono text-xs text-muted-foreground">
            {recording.id}
          </p>
        </div>

        <Button
          variant="outline"
          size="icon"
          aria-label="Atualizar gravação"
          onClick={() => recordingQuery.refetch()}
          disabled={recordingQuery.isFetching}
        >
          <RefreshCw
            className={
              recordingQuery.isFetching
                ? 'size-4 animate-spin'
                : 'size-4'
            }
          />
        </Button>
      </section>

      <section className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Duração</CardDescription>
            <Clock3 className="size-4 text-muted-foreground" />
          </CardHeader>

          <CardContent>
            <p className="text-2xl font-semibold tabular-nums">
              {formatDuration(recording.duration_ms)}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Tamanho do arquivo</CardDescription>
            <FileAudio className="size-4 text-muted-foreground" />
          </CardHeader>

          <CardContent>
            <p className="text-2xl font-semibold tabular-nums">
              {formatFileSize(recording.file_size_bytes)}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <CardDescription>Amostras de áudio</CardDescription>
          </CardHeader>

          <CardContent>
            <p className="text-2xl font-semibold tabular-nums">
              {recording.audio_samples.toLocaleString('pt-BR')}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <CardDescription>Status</CardDescription>
          </CardHeader>

          <CardContent>
            <div className="pt-1">
              <Badge variant={status.variant}>
                {status.label}
              </Badge>
            </div>
          </CardContent>
        </Card>
      </section>

      <Card>
        <CardHeader>
          <CardTitle>Informações da transmissão</CardTitle>
          <CardDescription>
            Dados registrados durante a sessão PTT.
          </CardDescription>
        </CardHeader>

        <CardContent>
          <div className="grid gap-x-8 gap-y-6 sm:grid-cols-2 xl:grid-cols-3">
            <MetadataItem
              label="Sala"
              value={recording.room_id}
              mono
            />

            <MetadataItem
              label="Participante"
              value={recording.participant_id}
              mono
            />

            <MetadataItem
              label="Início"
              value={formatDate(recording.started_at)}
            />

            <MetadataItem
              label="Término"
              value={
                recording.ended_at
                  ? formatDate(recording.ended_at)
                  : 'Em andamento'
              }
            />

            <MetadataItem
              label="Motivo do encerramento"
              value={getEndReason(recording.end_reason)}
            />

            <MetadataItem
              label="Formato"
              value="OGG / Opus · Mono · 48 kHz"
            />
          </div>
        </CardContent>
      </Card>

      {recording.status === 'completed' ? (
        <RecordingPlayer recordingId={recording.id} />
      ) : (
        <Card>
          <CardContent className="flex min-h-32 flex-col items-center justify-center gap-2 text-center">
            <AudioLines className="size-8 text-muted-foreground" />

            <p className="font-medium">
              Áudio indisponível
            </p>

            <p className="text-sm text-muted-foreground">
              Apenas gravações concluídas possuem reprodução disponível.
            </p>
          </CardContent>
        </Card>
      )}
    </div>
  )
}
