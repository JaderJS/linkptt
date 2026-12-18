import { useState, type FormEvent } from 'react'

import {
  AlertCircle,
  Building2,
  LoaderCircle,
  Plus,
  RefreshCw,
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
import { Input } from '@/components/ui/input'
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
  OrganizationResponse,
} from '#/lib/api/linkptt.types'

import { useOrganizationsQuery } from '../hooks/use.organizations'
import { useCreateOrganizationMutation } from '../hooks/use.organizations.mutations'
import { Link } from '@tanstack/react-router'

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

function formatDate(value: string) {
  return new Intl.DateTimeFormat('pt-BR', {
    dateStyle: 'short',
    timeStyle: 'short',
  }).format(new Date(value))
}

export function OrganizationsPage() {
  const organizationsQuery = useOrganizationsQuery()
  const createMutation = useCreateOrganizationMutation()

  const [name, setName] = useState('')

  const organizations = organizationsQuery.data ?? []

  const activeOrganizations = organizations.filter(
    (organization) => organization.status === 'active',
  )

  const totalMembers = organizations.reduce(
    (total, organization) =>
      total + organization.members.length,
    0,
  )

  function handleCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()

    const organizationName = name.trim()

    if (!organizationName) return

    createMutation.mutate(
      { name: organizationName },
      {
        onSuccess: () => {
          setName('')
        },
      },
    )
  }

  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col justify-between gap-4 sm:flex-row sm:items-end">
        <div className="flex flex-col gap-1">
          <p className="text-sm text-muted-foreground">
            LINKPTT / ADMINISTRAÇÃO
          </p>

          <h2 className="text-2xl font-semibold tracking-tight">
            Organizações
          </h2>

          <p className="text-sm text-muted-foreground">
            Gerencie organizações, membros e permissões de acesso.
          </p>
        </div>

        <Button
          variant="outline"
          size="icon"
          aria-label="Atualizar organizações"
          onClick={() => organizationsQuery.refetch()}
          disabled={organizationsQuery.isFetching}
        >
          <RefreshCw
            className={
              organizationsQuery.isFetching
                ? 'size-4 animate-spin'
                : 'size-4'
            }
          />
        </Button>
      </section>

      {(organizationsQuery.isError || createMutation.isError) && (
        <ErrorMessage
          message={
            organizationsQuery.error?.message ??
            createMutation.error?.message ??
            'Não foi possível carregar as organizações.'
          }
        />
      )}

      {createMutation.isSuccess && (
        <div className="rounded-md border border-emerald-500/30 bg-emerald-500/5 p-3 text-sm">
          <p className="font-medium text-emerald-600 dark:text-emerald-400">
            Organização criada com sucesso.
          </p>

          <p className="mt-1 break-all font-mono text-xs text-muted-foreground">
            ID: {createMutation.data.id}
          </p>
        </div>
      )}

      <section className="grid gap-4 sm:grid-cols-3">
        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Total de organizações</CardDescription>
            <Building2 className="size-4 text-muted-foreground" />
          </CardHeader>

          <CardContent>
            {organizationsQuery.isPending ? (
              <Skeleton className="h-8 w-12" />
            ) : (
              <div className="text-2xl font-semibold">
                {organizations.length}
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Organizações ativas</CardDescription>
            <Building2 className="size-4 text-muted-foreground" />
          </CardHeader>

          <CardContent>
            {organizationsQuery.isPending ? (
              <Skeleton className="h-8 w-12" />
            ) : (
              <div className="text-2xl font-semibold">
                {activeOrganizations.length}
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Total de membros</CardDescription>
            <Users className="size-4 text-muted-foreground" />
          </CardHeader>

          <CardContent>
            {organizationsQuery.isPending ? (
              <Skeleton className="h-8 w-12" />
            ) : (
              <div className="text-2xl font-semibold">
                {totalMembers}
              </div>
            )}
          </CardContent>
        </Card>
      </section>

      <Card>
        <CardHeader>
          <CardTitle>Criar organização</CardTitle>
          <CardDescription>
            A conta autenticada será definida automaticamente como proprietária.
          </CardDescription>
        </CardHeader>

        <CardContent>
          <form
            className="flex flex-col gap-3 sm:flex-row"
            onSubmit={handleCreate}
          >
            <Input
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder="Nome da organização"
              maxLength={120}
              required
              disabled={createMutation.isPending}
            />

            <Button
              type="submit"
              disabled={!name.trim() || createMutation.isPending}
            >
              {createMutation.isPending ? (
                <LoaderCircle className="size-4 animate-spin" />
              ) : (
                <Plus className="size-4" />
              )}

              Criar organização
            </Button>
          </form>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Minhas organizações</CardTitle>
          <CardDescription>
            Organizações nas quais sua conta possui associação ativa ou registrada.
          </CardDescription>
        </CardHeader>

        <CardContent>
          {organizationsQuery.isPending ? (
            <div className="flex flex-col gap-3">
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-12 w-full" />
              <Skeleton className="h-12 w-full" />
            </div>
          ) : organizations.length === 0 ? (
            <div className="flex min-h-48 flex-col items-center justify-center gap-2 text-center">
              <Building2 className="size-8 text-muted-foreground" />

              <p className="font-medium">
                Nenhuma organização encontrada
              </p>

              <p className="text-sm text-muted-foreground">
                Crie sua primeira organização para começar.
              </p>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Organização</TableHead>
                    <TableHead>Status</TableHead>
                    <TableHead>Membros</TableHead>
                    <TableHead>Proprietário</TableHead>
                    <TableHead>Criada em</TableHead>
                  </TableRow>
                </TableHeader>

                <TableBody>
                  {organizations.map((organization) => (
                    <TableRow key={organization.id}>
                      <TableCell>
                        <div className="flex flex-col gap-1">
                          <Link
                            to="/organizations/$organizationId"
                            params={{ organizationId: organization.id }}
                            className="font-medium text-foreground hover:underline"
                          >
                            {organization.name}
                          </Link>

                          <span className="break-all font-mono text-xs text-muted-foreground">
                            {organization.id}
                          </span>
                        </div>
                      </TableCell>

                      <TableCell>
                        <OrganizationStatus
                          status={organization.status}
                        />
                      </TableCell>

                      <TableCell>
                        <span className="inline-flex items-center gap-2">
                          <Users className="size-4 text-muted-foreground" />
                          {organization.members.length}
                        </span>
                      </TableCell>

                      <TableCell>
                        <span className="font-mono text-xs">
                          {organization.owner_user_id}
                        </span>
                      </TableCell>

                      <TableCell>
                        <span className="text-sm text-muted-foreground">
                          {formatDate(organization.created_at)}
                        </span>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}

          {organizationsQuery.isError && !organizationsQuery.data && (
            <Button
              className="mt-4"
              variant="outline"
              onClick={() => organizationsQuery.refetch()}
            >
              Tentar novamente
            </Button>
          )}
        </CardContent>
      </Card>
    </div>
  )
}