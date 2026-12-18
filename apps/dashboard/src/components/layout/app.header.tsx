import { useRouterState } from '@tanstack/react-router'

import { Badge } from '@/components/ui/badge'
import { Separator } from '@/components/ui/separator'
import { SidebarTrigger } from '@/components/ui/sidebar'
import { useHealthQuery } from '#/features/health/hooks/use.health'

const pageTitles: Record<string, string> = {
  '/': 'Visão geral',
  '/rooms': 'Salas',
  '/participants': 'Participantes',
  '/monitoring': 'Monitoramento',
  '/recordings': 'Gravações',
  '/organizations': 'Organizações',
  '/devices': 'Dispositivos',
}

export function AppHeader() {
  const pathname = useRouterState({
    select: (state) => state.location.pathname,
  })

  const healthQuery = useHealthQuery()
  const isHealthy =
    healthQuery.data?.status.toUpperCase() === 'OK'

  const title =
    pageTitles[pathname] ??
    (pathname.startsWith('/organizations/')
      ? 'Detalhes da organização'
      : pathname.startsWith('/recordings/')
        ? 'Detalhes da gravação'
        : 'Gerenciamento')

  return (
    <header className="flex h-14 shrink-0 items-center gap-3 border-b px-4">
      <SidebarTrigger />

      <Separator orientation="vertical" className="h-4" />

      <div className="flex flex-1 items-center">
        <h1 className="text-sm font-semibold">{title}</h1>
      </div>

      <form method="post" action="/auth/logout">
        <button
          type="submit"
          className="rounded-md border px-3 py-1.5 text-xs font-medium transition-colors hover:bg-accent"
        >
          Sair
        </button>
      </form>

      {healthQuery.isPending ? (
        <Badge variant="outline">Verificando API</Badge>
      ) : isHealthy ? (
        <Badge className="bg-emerald-600 hover:bg-emerald-600">
          <span className="mr-1.5 size-1.5 rounded-full bg-white" />
          Servidor online
        </Badge>
      ) : (
        <Badge variant="destructive">
          Servidor indisponível
        </Badge>
      )}
    </header>
  )
}