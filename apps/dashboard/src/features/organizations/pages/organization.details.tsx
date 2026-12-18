import { Link } from '@tanstack/react-router'
import {
  AlertCircle,
  ArrowLeft,
  Building2,
  CalendarDays,
  Users,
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

import {
  useDashboardUserQuery,
  useOrganizationQuery,
} from '../hooks/use.organizations'

import type {
  OrganizationMemberResponse,
  OrganizationResponse,
} from '#/lib/api/linkptt.types'

const roleLabels: Record<OrganizationMemberResponse['role'], string> = {
  owner: 'Proprietário',
  admin: 'Administrador',
  operator: 'Operador',
  viewer: 'Visualizador',
}

function OrganizationStatus({
  status,
}: {
  status: OrganizationResponse['status']
}) {
  return (
    <Badge variant={status === 'active' ? 'secondary' : 'outline'}>
      <span
        className={
          status === 'active'
            ? 'mr-1.5 size-1.5 rounded-full bg-emerald-500'
            : 'mr-1.5 size-1.5 rounded-full bg-muted-foreground'
        }
      />
      {status === 'active' ? 'Ativa' : 'Suspensa'}
    </Badge>
  )
}

function MemberRole({
  role,
}: {
  role: OrganizationMemberResponse['role']
}) {
  return (
    <Badge variant={role === 'owner' ? 'default' : 'secondary'}>
      {roleLabels[role]}
    </Badge>
  )
}

function MemberStatus({
  status,
}: {
  status: OrganizationMemberResponse['status']
}) {
  return (
    <Badge variant={status === 'active' ? 'outline' : 'destructive'}>
      {status === 'active' ? 'Ativo' : 'Suspenso'}
    </Badge>
  )
}

function formatDate(value: string) {
  return new Intl.DateTimeFormat('pt-BR', {
    dateStyle: 'short',
    timeStyle: 'short',
  }).format(new Date(value))
}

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

export function OrganizationDetailsPage({
  organizationId,
}: {
  organizationId: string
}) {
  const organizationQuery = useOrganizationQuery(organizationId)
  const userQuery = useDashboardUserQuery()

  const organization = organizationQuery.data
  const currentUser = userQuery.data

  const currentMembership = organization?.members.find(
    (member) => member.user_id === currentUser?.sub,
  )

  if (organizationQuery.isPending || userQuery.isPending) {
    return (
      <div className="flex flex-col gap-6">
        <Skeleton className="h-8 w-56" />
        <Skeleton className="h-32 w-full" />
        <Skeleton className="h-64 w-full" />
      </div>
    )
  }

  if (organizationQuery.isError || !organization) {
    return (
      <div className="flex flex-col gap-4">
        <Button
          variant="outline"
          render={<Link to="/organizations" />}
        >
          <ArrowLeft className="size-4" />
          Voltar para organizações
        </Button>

        <ErrorMessage
          message={
            organizationQuery.error?.message ??
            'Não foi possível carregar a organização.'
          }
        />
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col justify-between gap-4 sm:flex-row sm:items-start">
        <div className="flex flex-col gap-2">
          <Button
            variant="ghost"
            size="sm"
            className="w-fit px-0"
            render={<Link to="/organizations" />}
          >
            <ArrowLeft className="size-4" />
            Organizações
          </Button>

          <p className="text-sm text-muted-foreground">
            LINKPTT / ORGANIZAÇÕES / DETALHES
          </p>

          <h2 className="text-2xl font-semibold tracking-tight">
            {organization.name}
          </h2>

          <p className="break-all font-mono text-xs text-muted-foreground">
            {organization.id}
          </p>
        </div>

        <OrganizationStatus status={organization.status} />
      </section>

      {userQuery.isError && (
        <ErrorMessage
          message="Não foi possível identificar o usuário autenticado."
        />
      )}

      <section className="grid gap-4 sm:grid-cols-3">
        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Membros</CardDescription>
            <Users className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-semibold">
              {organization.members.length}
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Seu papel</CardDescription>
            <Building2 className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            {currentMembership ? (
              <MemberRole role={currentMembership.role} />
            ) : (
              <span className="text-sm text-muted-foreground">
                Não identificado
              </span>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Criada em</CardDescription>
            <CalendarDays className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            <div className="text-sm font-medium">
              {formatDate(organization.created_at)}
            </div>
          </CardContent>
        </Card>
      </section>

      <Card>
        <CardHeader>
          <CardTitle>Membros da organização</CardTitle>
          <CardDescription>
            Usuários associados e seus respectivos papéis e status.
          </CardDescription>
        </CardHeader>

        <CardContent>
          {organization.members.length === 0 ? (
            <div className="flex min-h-32 items-center justify-center text-sm text-muted-foreground">
              Nenhum membro encontrado.
            </div>
          ) : (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Usuário</TableHead>
                    <TableHead>Papel</TableHead>
                    <TableHead>Status</TableHead>
                    <TableHead>Ingresso</TableHead>
                  </TableRow>
                </TableHeader>

                <TableBody>
                  {organization.members.map((member) => (
                    <TableRow key={member.user_id}>
                      <TableCell>
                        <div className="flex flex-col gap-1">
                          <span className="break-all font-mono text-xs">
                            {member.user_id}
                          </span>

                          {member.user_id === currentUser?.sub && (
                            <span className="text-xs text-muted-foreground">
                              Você
                            </span>
                          )}
                        </div>
                      </TableCell>

                      <TableCell>
                        <MemberRole role={member.role} />
                      </TableCell>

                      <TableCell>
                        <MemberStatus status={member.status} />
                      </TableCell>

                      <TableCell>
                        <span className="text-sm text-muted-foreground">
                          {formatDate(member.joined_at)}
                        </span>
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